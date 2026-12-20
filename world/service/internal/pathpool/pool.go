// Package pathpool 提供 world 寻路的 worker 池、短时 LRU 缓存与并发限流。
package pathpool

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	pathpkg "github.com/zhenhuasu/mgame/world/path"
	svcmetrics "github.com/zhenhuasu/mgame/world/service/internal/metrics"
)

// MaxPathSteps 是单次寻路允许的最大步数，超过直接返回 ErrPathTooLong。
const (
	MaxPathSteps        = 2048
	pathCacheMaxEntries = 2048
	pathCacheTTL        = 250 * time.Millisecond
)

var (
	// ErrPathBusy 表示寻路 worker 队列已满，调用方应快速失败而非阻塞事件队列。
	ErrPathBusy = errors.New("world path queue busy")
	// ErrPathTooLong 表示请求步数上限超过 MaxPathSteps。
	ErrPathTooLong = errors.New("world path max steps exceeds limit")
)

// Grid 是寻路算法依赖的只读地图视图。
type Grid = pathpkg.Grid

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

// Pool 把 A* 计算移出事件队列；寻路只读地图快照，可安全并发。
type Pool struct {
	workers int
	jobs    chan pathRequest
	started atomic.Bool
	once    sync.Once
	wg      sync.WaitGroup

	cacheMu sync.Mutex
	cache   map[pathCacheKey]*pathCacheEntry
	lru     *list.List
}

// New 创建寻路 worker 池；workers 非法时回退为 1。
func New(workers int) *Pool {
	if workers <= 0 {
		workers = 1
	}
	return &Pool{
		workers: workers,
		jobs:    make(chan pathRequest, workers*64),
		cache:   make(map[pathCacheKey]*pathCacheEntry),
		lru:     list.New(),
	}
}

// Start 启动寻路 worker；重复调用幂等。
func (p *Pool) Start(ctx context.Context) {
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

func (p *Pool) worker(ctx context.Context) {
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

func (p *Pool) cacheGet(key pathCacheKey) ([]int32, error, bool) {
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

func (p *Pool) cachePut(key pathCacheKey, steps []int32, err error) {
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

func (p *Pool) removeCacheEntryLocked(entry *pathCacheEntry) {
	delete(p.cache, entry.key)
	if entry.elem != nil {
		p.lru.Remove(entry.elem)
		entry.elem = nil
	}
}

// Find 在缓存未命中时把寻路任务投递到 worker 池；队列满返回 ErrPathBusy。
func (p *Pool) Find(ctx context.Context, grid Grid, sx, sz, tx, tz int32, maxSteps int) (steps []int32, err error) {
	start := time.Now()
	defer func() {
		result := "ok"
		if err != nil {
			result = "error"
		}
		svcmetrics.PathTotal.WithLabelValues(result).Inc()
		svcmetrics.PathDuration.WithLabelValues(result).Observe(time.Since(start).Seconds())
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
