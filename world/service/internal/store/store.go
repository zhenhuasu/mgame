// Package store 提供 world 进程内按 chunk 分片的地块与主城内存快照。
package store

import (
	"sync"

	"github.com/zhenhuasu/mgame/world/model"
)

// Store 是 world 进程内地图快照。
// 动态地块按 chunk 分区加锁，视口读取只阻塞命中的 chunk shard；主城索引单独加锁。
type Store struct {
	chunkSize int32
	shards    []*storeShard

	cityMu         sync.RWMutex
	citiesByRole   map[int64]*model.City
	cityRoleByTile map[int64]int64
}

type storeShard struct {
	mu            sync.RWMutex
	chunks        map[int64]map[int64]*model.Tile
	tilesByID     map[int64]*model.Tile
	chunkVersions map[int64]uint32
}

// New 创建分片地图快照存储；shards 非法时回退为单分片。
func New(chunkSize int32, shards int) *Store {
	if shards <= 0 {
		shards = 1
	}
	s := &Store{
		chunkSize:      chunkSize,
		shards:         make([]*storeShard, shards),
		citiesByRole:   make(map[int64]*model.City),
		cityRoleByTile: make(map[int64]int64),
	}
	for i := range s.shards {
		s.shards[i] = &storeShard{
			chunks:        make(map[int64]map[int64]*model.Tile),
			tilesByID:     make(map[int64]*model.Tile),
			chunkVersions: make(map[int64]uint32),
		}
	}
	return s
}

func (s *Store) shardForChunk(chunkID int64) *storeShard {
	if len(s.shards) == 1 {
		return s.shards[0]
	}
	v := uint64(chunkID)
	v ^= v >> 33
	v *= 0xff51afd7ed558ccd
	v ^= v >> 33
	return s.shards[v%uint64(len(s.shards))]
}

func (s *Store) chunkIDOfTile(tileID int64) int64 {
	x, z := model.TileCoords(tileID)
	return model.TileChunkID(x, z, s.chunkSize)
}

// Load 用仓储数据重建内存快照。启动阶段单线程调用。
func (s *Store) Load(tiles []model.Tile, cities []model.City) {
	for i := range cities {
		s.PutCity(&cities[i])
	}
	for i := range tiles {
		s.PutTile(&tiles[i])
	}
}

// City 返回角色主城副本；不存在返回 nil。
func (s *Store) City(roleID int64) *model.City {
	s.cityMu.RLock()
	defer s.cityMu.RUnlock()
	city := s.citiesByRole[roleID]
	if city == nil {
		return nil
	}
	copyCity := *city
	return &copyCity
}

// CityRoleAt 返回占用指定地块的角色；不存在返回 0。
func (s *Store) CityRoleAt(tileID int64) int64 {
	s.cityMu.RLock()
	defer s.cityMu.RUnlock()
	return s.cityRoleByTile[tileID]
}

// Tile 返回动态地块副本；不存在返回 nil。
func (s *Store) Tile(tileID int64) *model.Tile {
	shard := s.shardForChunk(s.chunkIDOfTile(tileID))
	shard.mu.RLock()
	defer shard.mu.RUnlock()
	tile := shard.tilesByID[tileID]
	if tile == nil {
		return nil
	}
	copyTile := cloneTileValue(tile)
	return &copyTile
}

func cloneTileValue(tile *model.Tile) model.Tile {
	c := *tile
	c.Garrison = append([]model.UnitStack(nil), tile.Garrison...)
	c.Garrisons = cloneGarrisons(tile.Garrisons)
	return c
}

func cloneGarrisons(in []model.GarrisonEntry) []model.GarrisonEntry {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.GarrisonEntry, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Units = append([]model.UnitStack(nil), in[i].Units...)
	}
	return out
}

// Chunk 返回指定 chunk 的动态地块副本与版本号。
func (s *Store) Chunk(chunkID int64) ([]model.Tile, uint32) {
	shard := s.shardForChunk(chunkID)
	shard.mu.RLock()
	defer shard.mu.RUnlock()
	chunk := shard.chunks[chunkID]
	out := make([]model.Tile, 0, len(chunk))
	for _, tile := range chunk {
		copyTile := cloneTileValue(tile)
		out = append(out, copyTile)
	}
	return out, shard.chunkVersions[chunkID]
}

// PutCity 登记主城并更新 tile 占用索引。
func (s *Store) PutCity(city *model.City) {
	if city == nil {
		return
	}
	copyCity := *city
	s.cityMu.Lock()
	s.citiesByRole[city.RoleID] = &copyCity
	s.cityRoleByTile[city.TileID] = city.RoleID
	s.cityMu.Unlock()
}

// AllTiles 返回当前所有动态地块副本；公会解散清理时使用。
func (s *Store) AllTiles() []model.Tile {
	var out []model.Tile
	for _, shard := range s.shards {
		shard.mu.RLock()
		for _, t := range shard.tilesByID {
			copyTile := cloneTileValue(t)
			out = append(out, copyTile)
		}
		shard.mu.RUnlock()
	}
	return out
}

// PutTile 写入/覆盖动态地块并推进 chunk 版本。
func (s *Store) PutTile(tile *model.Tile) {
	if tile == nil {
		return
	}
	shard := s.shardForChunk(tile.ChunkID)
	copyTile := cloneTileValue(tile)
	shard.mu.Lock()
	chunk, ok := shard.chunks[tile.ChunkID]
	if !ok {
		chunk = make(map[int64]*model.Tile)
		shard.chunks[tile.ChunkID] = chunk
	}
	chunk[tile.TileID] = &copyTile
	shard.tilesByID[tile.TileID] = &copyTile
	shard.chunkVersions[tile.ChunkID]++
	shard.mu.Unlock()
}
