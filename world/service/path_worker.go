package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	pathpkg "github.com/zhenhuasu/mgame/world/path"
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

// pathPool 把 A* 计算移出事件队列；寻路只读地图快照，可安全并发。
type pathPool struct {
	workers int
	jobs    chan pathRequest
	started atomic.Bool
	once    sync.Once
	wg      sync.WaitGroup
}

func newPathPool(workers int) *pathPool {
	if workers <= 0 {
		workers = 1
	}
	return &pathPool{workers: workers, jobs: make(chan pathRequest, workers*64)}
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
	if p == nil || !p.started.Load() {
		return pathpkg.Find(grid, sx, sz, tx, tz, maxSteps)
	}
	req := pathRequest{
		grid: grid, sx: sx, sz: sz, tx: tx, tz: tz, maxSteps: maxSteps,
		result: make(chan pathResult, 1),
	}
	select {
	case p.jobs <- req:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case res := <-req.result:
		return res.steps, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *Manager) findPath(ctx context.Context, sx, sz, tx, tz int32) ([]int32, error) {
	return m.paths.find(ctx, worldGrid{m: m}, sx, sz, tx, tz, int(m.opts.March.MaxPathSteps))
}
