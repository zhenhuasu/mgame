package service

import (
	"sync"

	"github.com/zhenhuasu/mgame/world/model"
)

// store 是 world 进程内地图快照。
// 动态地块按 chunk 分组，视口读取只访问本 chunk；主城额外建 role/tile 两个索引。
// P1 的写操作全部在事件队列串行执行，但读视口可能在其它 goroutine，因此仍用 RWMutex。
type store struct {
	mu sync.RWMutex

	chunks         map[int64]map[int64]*model.Tile
	tilesByID      map[int64]*model.Tile
	chunkVersions  map[int64]uint32
	citiesByRole   map[int64]*model.City
	cityRoleByTile map[int64]int64
}

func newStore() *store {
	return &store{
		chunks:         make(map[int64]map[int64]*model.Tile),
		tilesByID:      make(map[int64]*model.Tile),
		chunkVersions:  make(map[int64]uint32),
		citiesByRole:   make(map[int64]*model.City),
		cityRoleByTile: make(map[int64]int64),
	}
}

// load 用仓储数据重建内存快照。启动阶段单线程调用，无需额外加锁。
func (s *store) load(tiles []model.Tile, cities []model.City) {
	for i := range cities {
		s.putCityLocked(&cities[i])
	}
	for i := range tiles {
		s.putTileLocked(&tiles[i])
	}
}

func (s *store) putCityLocked(city *model.City) {
	copyCity := *city
	s.citiesByRole[city.RoleID] = &copyCity
	s.cityRoleByTile[city.TileID] = city.RoleID
}

func (s *store) putTileLocked(tile *model.Tile) {
	chunk, ok := s.chunks[tile.ChunkID]
	if !ok {
		chunk = make(map[int64]*model.Tile)
		s.chunks[tile.ChunkID] = chunk
	}
	copyTile := *tile
	chunk[tile.TileID] = &copyTile
	s.tilesByID[tile.TileID] = &copyTile
	s.chunkVersions[tile.ChunkID]++
}

// City 返回角色主城副本；不存在返回 nil。
func (s *store) City(roleID int64) *model.City {
	s.mu.RLock()
	defer s.mu.RUnlock()
	city := s.citiesByRole[roleID]
	if city == nil {
		return nil
	}
	copyCity := *city
	return &copyCity
}

// CityRoleAt 返回占用指定地块的角色；不存在返回 0。
func (s *store) CityRoleAt(tileID int64) int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cityRoleByTile[tileID]
}

// Tile 返回动态地块副本；不存在返回 nil。
func (s *store) Tile(tileID int64) *model.Tile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tile := s.tilesByID[tileID]
	if tile == nil {
		return nil
	}
	copyTile := *tile
	return &copyTile
}

// Chunk 返回指定 chunk 的动态地块副本与版本号。
func (s *store) Chunk(chunkID int64) ([]model.Tile, uint32) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	chunk := s.chunks[chunkID]
	out := make([]model.Tile, 0, len(chunk))
	for _, tile := range chunk {
		out = append(out, *tile)
	}
	return out, s.chunkVersions[chunkID]
}

// PutCity 登记主城并更新 tile 占用索引。
func (s *store) PutCity(city *model.City) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putCityLocked(city)
}

// PutTile 写入/覆盖动态地块并推进 chunk 版本。
func (s *store) PutTile(tile *model.Tile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putTileLocked(tile)
}
