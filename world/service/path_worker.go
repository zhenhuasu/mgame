package service

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	pathpkg "github.com/zhenhuasu/mgame/world/path"
)

const (
	MaxPathSteps        = 2048
	pathCacheMaxEntries = 2048
	pathCacheTTL        = 250 * time.Millisecond
)

var (
	ErrPathBusy    = errors.New("world path queue busy")
	ErrPathTooLong = errors.New("world path max steps exceeds limit")
)

type pathRequest struct {
	grid     pathpkg.Grid
	sx, sz   int32
	tx, tz   int32
	maxSteps int
	result   chan pathResult
}

type pathResult struct {
	steps []int32
	err   error
}

type pathCacheKey struct {
	sx, sz, tx, tz int32
	maxSteps       int
}

type pathCacheEntry struct {
	key       pathCacheKey
	steps     []int32
	err       error
	expiresAt time.Time
	elem      *list.Element
}

// pathPool 把 A* 计算移出事件队列；寻路只读地图快照，可安全并发。
type pathPool struct {
	workers int
	jobs    chan pathRequest
	started atomic.Bool
	once    sync.Once
	wg      sync.WaitGroup

	cacheMu sync.Mutex
	cache   map[pathCacheKey]*pathCacheEntry
	lru     *list.List
}

func newPathPool(workers int) *pathPool {
	if workers <= 0 {
		workers = 1
	}
	return &pathPool{
		workers: workers,
		jobs:    make(chan pathRequest, workers*64),
		cache:   make(map[pathCacheKey]*pathCacheEntry),
		lru:     list.New(),
	}
}

func (p *pathPool) start(ctx context.Context) {
	if p == nil {
		return
	}
	p.once.Do(func() {
		p.started.Store(true)
		for i := 0; i < p.workers; i++ {
			p.wg.Add(1)
			go p.worker(ctx)
		}
	})
}

func (p *pathPool) worker(ctx context.Context) {
	defer p.wg.Done()
	for {
		select {
		case <-ctx.Done():
			p.started.Store(false)
			return
		case req := <-p.jobs:
			steps, err := pathpkg.Find(req.grid, req.sx, req.sz, req.tx, req.tz, req.maxSteps)
			select {
			case req.result <- pathResult{steps: steps, err: err}:
			case <-ctx.Done():
				p.started.Store(false)
				return
			}
		}
	}
}

func (p *pathPool) cacheGet(key pathCacheKey) ([]int32, error, bool) {
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	entry, ok := p.cache[key]
	if !ok {
		return nil, nil, false
	}
	if time.Now().After(entry.expiresAt) {
		p.removeCacheEntryLocked(entry)
		return nil, nil, false
	}
	p.lru.MoveToFront(entry.elem)
	return append([]int32(nil), entry.steps...), entry.err, true
}

func (p *pathPool) cachePut(key pathCacheKey, steps []int32, err error) {
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if entry, ok := p.cache[key]; ok {
		p.removeCacheEntryLocked(entry)
	}
	entry := &pathCacheEntry{
		key: key, steps: append([]int32(nil), steps...), err: err,
		expiresAt: time.Now().Add(pathCacheTTL),
	}
	entry.elem = p.lru.PushFront(entry)
	p.cache[key] = entry
	for p.lru.Len() > pathCacheMaxEntries {
		oldest := p.lru.Back()
		if oldest == nil {
			break
		}
		p.removeCacheEntryLocked(oldest.Value.(*pathCacheEntry))
	}
}

func (p *pathPool) removeCacheEntryLocked(entry *pathCacheEntry) {
	delete(p.cache, entry.key)
	if entry.elem != nil {
		p.lru.Remove(entry.elem)
		entry.elem = nil
	}
}

func (p *pathPool) find(ctx context.Context, grid pathpkg.Grid, sx, sz, tx, tz int32, maxSteps int) (steps []int32, err error) {
	start := time.Now()
	defer func() {
		result := "ok"
		if err != nil {
			result = "error"
		}
		pathTotal.WithLabelValues(result).Inc()
		pathDuration.WithLabelValues(result).Observe(time.Since(start).Seconds())
	}()
	if maxSteps > MaxPathSteps {
		return nil, ErrPathTooLong
	}
	if maxSteps <= 0 {
		maxSteps = MaxPathSteps
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	key := pathCacheKey{sx: sx, sz: sz, tx: tx, tz: tz, maxSteps: maxSteps}
	if steps, err, ok := p.cacheGet(key); ok {
		return steps, err
	}
	if p == nil || !p.started.Load() {
		return pathpkg.Find(grid, sx, sz, tx, tz, maxSteps)
	}
	req := pathRequest{
		grid: grid, sx: sx, sz: sz, tx: tx, tz: tz, maxSteps: maxSteps,
		result: make(chan pathResult, 1),
	}
	select {
	case p.jobs <- req:
	default:
		return nil, ErrPathBusy
	}
	select {
	case res := <-req.result:
		p.cachePut(key, res.steps, res.err)
		return res.steps, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *Manager) findPath(ctx context.Context, sx, sz, tx, tz int32) ([]int32, error) {
	return m.paths.find(ctx, worldGrid{m: m}, sx, sz, tx, tz, int(m.opts.March.MaxPathSteps))
}
