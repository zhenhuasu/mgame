// Package viewport 负责世界元信息、视口/地块协议组装与脏 chunk 批量推送。
// 视口订阅与脏 chunk 状态由独立锁保护，不占用根包世界状态锁。
package viewport

import (
	"errors"
	"sync"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/service/internal/store"
)

var (
	// ErrViewportOutOfRange 表示视口半径非法。
	ErrViewportOutOfRange = errors.New("viewport radius out of range")
	// ErrTileNotFound 表示 tile_id 越界或格式非法。
	ErrTileNotFound = errors.New("tile not found")
)

// Options 是视口域不可变配置，由根包从 service.Options 转换后传入。
type Options struct {
	WorldID            int64
	MapVersion         int32
	WorldConfigVersion int32
	MaxViewportRadius  int32
}

// Host 提供动态资源与目标类型推导等跨域读取，以及推送出口。
type Host interface {
	Push(roleIDs []int64, msg interface{})
	ResourceStockAt(tile *model.Tile, now int64) int64
	TargetType(tile *model.Tile) model.TargetType
}

type viewSub struct {
	roleID int64
	cx     int32
	cz     int32
	radius int32
}

// Service 持有视口订阅、脏 chunk 与协议格式化依赖。
type Service struct {
	mu    sync.Mutex
	opts  Options
	gen   *mapgen.Generator
	store *store.Store
	host  Host
	subs  map[int64]*viewSub
	dirty map[int64]struct{}
}

// New 构造视口服务。
func New(opts Options, gen *mapgen.Generator, st *store.Store, host Host) *Service {
	return &Service{
		opts: opts, gen: gen, store: st, host: host,
		subs:  make(map[int64]*viewSub),
		dirty: make(map[int64]struct{}),
	}
}

// Info 返回客户端缓存世界所需的元信息。
func (s *Service) Info() *pb.WorldInfo {
	return &pb.WorldInfo{
		WorldId:            s.opts.WorldID,
		MapVersion:         s.opts.MapVersion,
		WorldConfigVersion: s.opts.WorldConfigVersion,
		Width:              s.gen.Width(),
		Height:             s.gen.Height(),
		ChunkSize:          s.gen.ChunkSize(),
		TerrainHash:        s.gen.Hash(),
		ServerTimeMs:       time.Now().UnixMilli(),
		ObjectHash:         s.gen.ObjectHash(),
	}
}

func (s *Service) recordSub(roleID int64, cx, cy, radius int32) {
	if roleID <= 0 {
		return
	}
	s.mu.Lock()
	s.subs[roleID] = &viewSub{roleID: roleID, cx: cx, cz: cy, radius: radius}
	s.mu.Unlock()
}

// MarkDirty 标记 chunk 已变化，等待批量推送。
func (s *Service) MarkDirty(chunkID int64) {
	if chunkID == 0 {
		return
	}
	s.mu.Lock()
	s.dirty[chunkID] = struct{}{}
	s.mu.Unlock()
}

// FlushChanges 按 200ms 批量把脏 chunk 推给订阅视口的在线角色。
func (s *Service) FlushChanges() {
	s.mu.Lock()
	if len(s.dirty) == 0 || len(s.subs) == 0 {
		s.mu.Unlock()
		return
	}
	dirty := make([]int64, 0, len(s.dirty))
	for id := range s.dirty {
		dirty = append(dirty, id)
	}
	s.dirty = make(map[int64]struct{})
	subs := make([]viewSub, 0, len(s.subs))
	for _, sub := range s.subs {
		subs = append(subs, *sub)
	}
	s.mu.Unlock()

	chunkSize := s.gen.ChunkSize()
	var byChunk []*pb.WorldChunk
	world := s.Info()
	for i := range subs {
		sub := subs[i]
		roleID := sub.roleID
		byChunk = byChunk[:0]
		for _, chunkID := range dirty {
			cx := int32(uint32(chunkID >> 32))
			cy := int32(uint32(chunkID))
			if absInt32(cx-sub.cx) > sub.radius || absInt32(cy-sub.cz) > sub.radius {
				continue
			}
			chunks := s.chunkForChunkID(chunkID, cx, cy, chunkSize)
			byChunk = append(byChunk, chunks...)
		}
		if len(byChunk) > 0 {
			s.host.Push([]int64{roleID}, &pb.WorldChunkNotify{World: world, Chunks: byChunk})
		}
	}
}

func absInt32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
