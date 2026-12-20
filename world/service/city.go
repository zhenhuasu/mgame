package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/repo"
	"github.com/zhenhuasu/mgame/world/service/internal/viewport"

	pb "github.com/zhenhuasu/mgame/proto"
)

// Sync 返回角色主城；首次同步时在大地图上分配落点并创建主城。
func (m *Manager) Sync(ctx context.Context, roleID int64, roleName string) (*pb.WorldInfo, *pb.WorldCity, error) {
	city := m.store.City(roleID)
	if city == nil {
		existing, ok, err := m.repo.GetCityByRole(ctx, m.opts.WorldID, roleID)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			m.store.PutCity(existing)
			city = existing
		}
	}
	if city == nil {
		created, err := m.createCity(ctx, roleID, roleName)
		if err != nil {
			return nil, nil, err
		}
		city = created
	}
	return m.Info(), viewport.CityPB(city), nil
}

func (m *Manager) createCity(ctx context.Context, roleID int64, roleName string) (*model.City, error) {
	x, z, ok := m.pickSpawn(roleID)
	if !ok {
		return nil, ErrNoSpawn
	}
	tileID := model.TileID(x, z)
	now := time.Now().UnixMilli()
	if roleName == "" {
		roleName = fmt.Sprintf("City-%d", roleID)
	}
	city := &model.City{
		WorldID:       m.opts.WorldID,
		RoleID:        roleID,
		TileID:        tileID,
		X:             x,
		Z:             z,
		MapVersion:    m.opts.MapVersion,
		ConfigVersion: m.opts.WorldConfigVersion,
		Name:          roleName,
		Level:         1,
		CreatedAtMS:   now,
		UpdatedAtMS:   now,
	}
	tile := &model.Tile{
		WorldID:       m.opts.WorldID,
		TileID:        tileID,
		X:             x,
		Z:             z,
		ChunkID:       model.TileChunkID(x, z, m.gen.ChunkSize()),
		MapVersion:    m.opts.MapVersion,
		ConfigVersion: m.opts.WorldConfigVersion,
		OwnerRoleID:   roleID,
		Structure:     uint8(model.StructureMainCity),
		TargetType:    model.TargetPlayerCity,
		Level:         1,
		Version:       1,
		UpdatedAtMS:   now,
	}

	if err := m.repo.InsertCity(ctx, city); err != nil {
		// 并发/重试场景：已有主城时回读并直接复用，保证接口幂等。
		if errors.Is(err, repo.ErrCityExists) {
			if existing, ok, getErr := m.repo.GetCityByRole(ctx, m.opts.WorldID, roleID); getErr == nil && ok {
				m.store.PutCity(existing)
				return existing, nil
			}
		}
		return nil, err
	}
	if err := m.repo.SaveTile(ctx, tile); err != nil {
		_ = m.repo.DeleteCity(ctx, m.opts.WorldID, roleID)
		return nil, err
	}

	m.store.PutCity(city)
	m.store.PutTile(tile)
	if err := m.repo.CacheTile(ctx, tile); err != nil {
		// Mongo 已是权威数据，Redis 缓存失败只告警，不回滚主城。
		log.Warnf("cache world tile role=%d tile=%d: %v", roleID, tileID, err)
	}
	log.Infof("world city created role=%d tile=%d x=%d z=%d", roleID, tileID, x, z)
	return city, nil
}

// pickSpawn 在中心 spawnRadius 方框内做确定性扫描。
// 起点由 roleID 哈希决定，既避免所有玩家挤在一起，又保证重试可复现。
func (m *Manager) pickSpawn(roleID int64) (int32, int32, bool) {
	radius := m.gen.SpawnRadius()
	span := radius*2 + 1
	if span <= 0 {
		return 0, 0, false
	}
	total := int(span) * int(span)
	centerX := m.gen.Width() / 2
	centerZ := m.gen.Height() / 2
	start := int(spawnHash(roleID) % uint64(total))
	for i := 0; i < total; i++ {
		idx := (start + i) % total
		x := centerX - radius + int32(idx%int(span))
		z := centerZ - radius + int32(idx/int(span))
		if x < 0 || z < 0 || x >= m.gen.Width() || z >= m.gen.Height() {
			continue
		}
		tileID := model.TileID(x, z)
		if !m.gen.Passable(x, z) || m.store.CityRoleAt(tileID) != 0 || m.store.Tile(tileID) != nil {
			continue
		}
		return x, z, true
	}
	return 0, 0, false
}

func spawnHash(roleID int64) uint64 {
	v := uint64(roleID) + 0x9e3779b97f4a7c15
	v = (v ^ (v >> 30)) * 0xbf58476d1ce4e5b9
	v = (v ^ (v >> 27)) * 0x94d049bb133111eb
	return v ^ (v >> 31)
}
