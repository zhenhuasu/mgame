package viewport

import (
	"context"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

// Viewport 按中心坐标返回 chunk 半径内的静态 RLE 与动态地块。
// centerX/centerZ 为 0 且角色已有主城时，自动以主城为中心。
func (s *Service) Viewport(ctx context.Context, roleID int64, centerX, centerZ, radius int32) (*pb.WorldInfo, []*pb.WorldChunk, error) {
	if radius <= 0 {
		radius = 1
	}
	if radius > s.opts.MaxViewportRadius {
		return nil, nil, ErrViewportOutOfRange
	}
	if centerX == 0 && centerZ == 0 {
		if city := s.store.City(roleID); city != nil {
			centerX, centerZ = city.X, city.Z
		}
	}
	if centerX < 0 || centerZ < 0 || centerX >= s.gen.Width() || centerZ >= s.gen.Height() {
		return nil, nil, ErrTileNotFound
	}

	chunkSize := s.gen.ChunkSize()
	maxCX := (s.gen.Width() / chunkSize) - 1
	maxCY := (s.gen.Height() / chunkSize) - 1
	cx := model.ChunkX(centerX, chunkSize)
	cy := model.ChunkY(centerZ, chunkSize)
	fromX := maxInt32(0, cx-radius)
	toX := minInt32(maxCX, cx+radius)
	fromY := maxInt32(0, cy-radius)
	toY := minInt32(maxCY, cy+radius)

	chunks := make([]*pb.WorldChunk, 0, int((toX-fromX+1)*(toY-fromY+1)))
	for y := fromY; y <= toY; y++ {
		for x := fromX; x <= toX; x++ {
			rle, ok := s.gen.ChunkRLE(x, y)
			if !ok {
				continue
			}
			chunkID := model.ChunkID(x, y)
			tiles, version := s.store.Chunk(chunkID)
			changes := make([]*pb.WorldTile, 0, len(tiles))
			for i := range tiles {
				changes = append(changes, s.TilePB(&tiles[i]))
			}
			chunks = append(chunks, &pb.WorldChunk{
				ChunkId:    chunkID,
				ChunkX:     x,
				ChunkY:     y,
				TerrainRle: rle,
				Version:    version,
				Changes:    changes,
			})
		}
	}
	s.recordSub(roleID, cx, cy, radius)
	return s.Info(), chunks, nil
}

// TileDetail 返回单个地块详情。静态地形即使没有动态状态也会返回。
func (s *Service) TileDetail(ctx context.Context, tileID int64) (*pb.WorldTile, *pb.WorldCity, error) {
	x, z := model.TileCoords(tileID)
	terrain, ok := s.gen.TerrainAt(x, z)
	if !ok {
		return nil, nil, ErrTileNotFound
	}
	if tile := s.store.Tile(tileID); tile != nil {
		city := s.store.City(tile.OwnerRoleID)
		return s.TilePB(tile), CityPB(city), nil
	}
	tile := &pb.WorldTile{
		TileId:  tileID,
		X:       x,
		Z:       z,
		Terrain: pb.WorldTerrain(terrain),
	}
	return tile, nil, nil
}

func unitsPB(units []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(units))
	for _, u := range units {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

// TilePB 把动态地块组装为客户端协议结构。
func (s *Service) TilePB(tile *model.Tile) *pb.WorldTile {
	terrain := pb.WorldTerrain_WORLD_TERRAIN_PLAIN
	if t, ok := s.gen.TerrainAt(tile.X, tile.Z); ok {
		terrain = pb.WorldTerrain(t)
	}
	garrison := unitsPB(tile.Garrison)
	entries := make([]*pb.GarrisonEntryInfo, 0, len(tile.Garrisons))
	for _, g := range tile.Garrisons {
		entries = append(entries, &pb.GarrisonEntryInfo{
			RoleId: g.RoleID, GuildId: g.GuildID, SourceMarchId: g.SourceMarchID,
			Units: unitsPB(g.Units), JoinedAtMs: g.JoinedAtMS, Contribution: g.Contribution, Npc: g.NPC,
		})
	}
	targetType := tile.TargetType
	if targetType == model.TargetUnspecified {
		targetType = s.host.TargetType(tile)
	}
	return &pb.WorldTile{
		TileId:             tile.TileID,
		X:                  tile.X,
		Z:                  tile.Z,
		Terrain:            terrain,
		OwnerRoleId:        tile.OwnerRoleID,
		OwnerGuildId:       tile.OwnerGuildID,
		Structure:          pb.WorldStructure(tile.Structure),
		Level:              int32(tile.Level),
		OccupyRoleId:       tile.OccupyRoleID,
		ProtectUntilMs:     tile.ProtectUntilMS,
		BattleId:           tile.BattleID,
		StateFlags:         tile.StateFlags,
		Version:            tile.Version,
		UpdatedAtMs:        tile.UpdatedAtMS,
		ObjectId:           tile.ObjectID,
		ResourceCurrencyId: tile.ResourceCurrencyID,
		ResourceStock:      s.host.ResourceStockAt(tile, time.Now().UnixMilli()),
		ResourceStockMax:   tile.ResourceStockMax,
		ResourceStockAtMs:  tile.ResourceStockAtMS,
		Garrison:           garrison,
		GarrisonRoleId:     tile.GarrisonRoleID,
		GarrisonGuildId:    tile.GarrisonGuildID,
		Name:               tile.Name,
		Garrisons:          entries,
		MonsterRespawnAtMs: tile.MonsterRespawnAtMS,
		TargetType:         pb.WorldTargetType(targetType),
	}
}

// CityPB 把主城领域结构转换为协议结构。
func CityPB(city *model.City) *pb.WorldCity {
	if city == nil {
		return nil
	}
	return &pb.WorldCity{
		RoleId:  city.RoleID,
		TileId:  city.TileID,
		X:       city.X,
		Z:       city.Z,
		Name:    city.Name,
		Level:   city.Level,
		GuildId: city.GuildID,
	}
}

// ChunkForTile 返回包含指定地块的动态 chunk。
func (s *Service) ChunkForTile(tileID int64) []*pb.WorldChunk {
	x, z := model.TileCoords(tileID)
	chunkSize := s.gen.ChunkSize()
	chunkID := model.TileChunkID(x, z, chunkSize)
	return s.chunkForChunkID(chunkID, model.ChunkX(x, chunkSize), model.ChunkY(z, chunkSize), chunkSize)
}

func (s *Service) chunkForChunkID(chunkID int64, cx, cy, chunkSize int32) []*pb.WorldChunk {
	tiles, version := s.store.Chunk(chunkID)
	changes := make([]*pb.WorldTile, 0, len(tiles))
	for i := range tiles {
		changes = append(changes, s.TilePB(&tiles[i]))
	}
	rle, ok := s.gen.ChunkRLE(cx, cy)
	if !ok {
		return nil
	}
	return []*pb.WorldChunk{{
		ChunkId: chunkID, ChunkX: cx, ChunkY: cy, TerrainRle: rle,
		Version: version, Changes: changes,
	}}
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func minInt32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}
