// Package persist 提供 world 异步批量持久化 worker：合并高频战斗/回放写入并支持关键转换同步 flush。
package persist

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/repo"
	svcmetrics "github.com/zhenhuasu/mgame/world/service/internal/metrics"
)

// 保持原日志 logger 名，避免分包后运维查询规则变化。
var log = logx.New("world.service")

type persistJob struct {
	tiles   []*model.Tile
	battles []*model.Battle
	frames  []*model.BattleReplayFrame
	done    chan struct{}
}

// Worker 合并高频战斗/回放写入，关键状态仍可同步 flush。
type Worker struct {
	repo     repo.Repo
	workers  int
	batch    int
	interval time.Duration

	mu            sync.Mutex
	tiles         map[int64]*model.Tile
	battles       map[int64]*model.Battle
	frames        map[string]*model.BattleReplayFrame
	latestTile    map[int64]uint32
	latestBattle  map[int64]uint32
	jobs          chan persistJob
	flushMu       sync.Mutex
	writeTileMu   sync.Mutex
	writeBattleMu sync.Mutex
	started       atomic.Bool
	once          sync.Once
	runDone       chan struct{}
	cancel        context.CancelFunc
	wg            sync.WaitGroup
}

// New 创建持久化 worker；参数非法时按默认值兜底。
func New(r repo.Repo, workers, batch int, interval time.Duration) *Worker {
	if workers <= 0 {
		workers = 1
	}
	if batch <= 0 {
		batch = 128
	}
	if interval <= 0 {
		interval = time.Second
	}
	return &Worker{
		repo:         r,
		workers:      workers,
		batch:        batch,
		interval:     interval,
		tiles:        make(map[int64]*model.Tile),
		battles:      make(map[int64]*model.Battle),
		frames:       make(map[string]*model.BattleReplayFrame),
		latestTile:   make(map[int64]uint32),
		latestBattle: make(map[int64]uint32),
		jobs:         make(chan persistJob, workers*4),
		runDone:      make(chan struct{}),
	}
}

// Start 启动后台定时 flush 与写 worker；重复调用幂等。
func (p *Worker) Start(parent context.Context) {
	if p == nil || p.repo == nil {
		return
	}
	p.once.Do(func() {
		ctx, cancel := context.WithCancel(parent)
		p.cancel = cancel
		p.started.Store(true)
		for i := 0; i < p.workers; i++ {
			p.wg.Add(1)
			go p.worker(ctx)
		}
		go p.loop(ctx)
	})
}

func (p *Worker) worker(ctx context.Context) {
	defer p.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-p.jobs:
			p.runJob(ctx, job)
			if job.done != nil {
				job.done <- struct{}{}
			}
		}
	}
}

func (p *Worker) loop(ctx context.Context) {
	defer close(p.runDone)
	t := time.NewTicker(p.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.Flush(ctx)
		}
	}
}

// MarkTile 登记地块最新快照；旧版本不会覆盖队列中的新版本。
func (p *Worker) MarkTile(tile *model.Tile) {
	if p == nil || tile == nil {
		return
	}
	c := cloneTile(tile)
	p.mu.Lock()
	if c.Version >= p.latestTile[c.TileID] {
		p.tiles[c.TileID] = c
		p.latestTile[c.TileID] = c.Version
	}
	svcmetrics.PersistQueueDepth.Set(float64(len(p.tiles) + len(p.battles) + len(p.frames)))
	p.mu.Unlock()
}

// MarkBattle 登记战斗最新快照；版本单调更新并压缩高频 tick 写入。
func (p *Worker) MarkBattle(battle *model.Battle) {
	if p == nil || battle == nil {
		return
	}
	c := cloneBattle(battle)
	p.mu.Lock()
	if c.Version >= p.latestBattle[c.BattleID] {
		p.battles[c.BattleID] = c
		p.latestBattle[c.BattleID] = c.Version
	}
	svcmetrics.PersistQueueDepth.Set(float64(len(p.tiles) + len(p.battles) + len(p.frames)))
	p.mu.Unlock()
}

// MarkFrame 登记战斗回放帧；同战斗同 tick 仅保留最新快照。
func (p *Worker) MarkFrame(frame *model.BattleReplayFrame) {
	if p == nil || frame == nil {
		return
	}
	c := *frame
	c.Snapshot = append([]byte(nil), frame.Snapshot...)
	p.mu.Lock()
	p.frames[fmt.Sprintf("%d:%d", c.BattleID, c.Tick)] = &c
	svcmetrics.PersistQueueDepth.Set(float64(len(p.tiles) + len(p.battles) + len(p.frames)))
	p.mu.Unlock()
	svcmetrics.ReplayFramesTotal.Inc()
}

// Depth 返回当前待持久化的去重记录数，供测试与运维观测使用。
func (p *Worker) Depth() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.tiles) + len(p.battles) + len(p.frames)
}

// Flush 将当前 dirty 数据交给后台 worker 异步写库；并发调用串行化快照交换。
func (p *Worker) Flush(ctx context.Context) {
	if p == nil || p.repo == nil {
		return
	}
	p.flushMu.Lock()
	defer p.flushMu.Unlock()
	start := time.Now()
	defer func() { svcmetrics.PersistFlushDuration.WithLabelValues("flush").Observe(time.Since(start).Seconds()) }()

	p.mu.Lock()
	tiles := make([]*model.Tile, 0, len(p.tiles))
	for _, t := range p.tiles {
		tiles = append(tiles, t)
	}
	battles := make([]*model.Battle, 0, len(p.battles))
	for _, b := range p.battles {
		battles = append(battles, b)
	}
	frames := make([]*model.BattleReplayFrame, 0, len(p.frames))
	for _, f := range p.frames {
		frames = append(frames, f)
	}
	p.tiles = make(map[int64]*model.Tile)
	p.battles = make(map[int64]*model.Battle)
	p.frames = make(map[string]*model.BattleReplayFrame)
	svcmetrics.PersistQueueDepth.Set(0)
	p.mu.Unlock()

	if !p.started.Load() {
		p.persistAll(ctx, tiles, battles, frames)
		return
	}
	var jobs []persistJob
	for _, chunk := range chunkTiles(tiles, p.batch) {
		jobs = append(jobs, persistJob{tiles: chunk, done: make(chan struct{}, 1)})
	}
	for _, chunk := range chunkBattles(battles, p.batch) {
		jobs = append(jobs, persistJob{battles: chunk, done: make(chan struct{}, 1)})
	}
	for _, chunk := range chunkFrames(frames, p.batch) {
		jobs = append(jobs, persistJob{frames: chunk, done: make(chan struct{}, 1)})
	}
	for _, job := range jobs {
		select {
		case p.jobs <- job:
		case <-ctx.Done():
			p.persistAll(ctx, job.tiles, job.battles, job.frames)
		}
	}
	for i := range jobs {
		select {
		case <-jobs[i].done:
		case <-ctx.Done():
			return
		}
	}
}

func (p *Worker) runJob(ctx context.Context, job persistJob) {
	p.persistAll(ctx, job.tiles, job.battles, job.frames)
}

func (p *Worker) persistAll(ctx context.Context, tiles []*model.Tile, battles []*model.Battle, frames []*model.BattleReplayFrame) {
	if len(tiles) > 0 {
		p.writeTileMu.Lock()
		p.mu.Lock()
		latest := make(map[int64]uint32, len(tiles))
		for _, t := range tiles {
			latest[t.TileID] = p.latestTile[t.TileID]
		}
		p.mu.Unlock()
		fresh := tiles[:0]
		for _, t := range tiles {
			if t.Version >= latest[t.TileID] {
				fresh = append(fresh, t)
			}
		}
		if len(fresh) > 0 {
			if err := p.repo.SaveTiles(ctx, fresh); err != nil {
				log.Warnf("persist tiles: %v", err)
				svcmetrics.PersistTotal.WithLabelValues("tile", "error").Add(float64(len(fresh)))
				for _, t := range fresh {
					p.MarkTile(t)
				}
			} else {
				svcmetrics.PersistTotal.WithLabelValues("tile", "ok").Add(float64(len(fresh)))
				if err := p.repo.CacheTiles(ctx, fresh); err != nil {
					log.Warnf("cache tiles: %v", err)
				}
			}
		}
		p.writeTileMu.Unlock()
	}
	for _, b := range battles {
		if err := p.writeBattle(ctx, b); err != nil {
			log.Warnf("persist battle=%d: %v", b.BattleID, err)
			svcmetrics.PersistTotal.WithLabelValues("battle", "error").Inc()
			p.MarkBattle(b)
		} else {
			svcmetrics.PersistTotal.WithLabelValues("battle", "ok").Inc()
		}
	}
	for _, f := range frames {
		if err := p.repo.SaveBattleReplayFrame(ctx, f); err != nil {
			log.Warnf("persist replay battle=%d tick=%d: %v", f.BattleID, f.Tick, err)
			svcmetrics.PersistTotal.WithLabelValues("replay", "error").Inc()
			p.MarkFrame(f)
		} else {
			svcmetrics.PersistTotal.WithLabelValues("replay", "ok").Inc()
		}
	}
}

func (p *Worker) writeBattle(ctx context.Context, battle *model.Battle) error {
	if p == nil || p.repo == nil || battle == nil {
		return nil
	}
	p.writeBattleMu.Lock()
	defer p.writeBattleMu.Unlock()
	p.mu.Lock()
	latest := p.latestBattle[battle.BattleID]
	p.mu.Unlock()
	if latest > battle.Version {
		return nil
	}
	if err := p.repo.SaveBattle(ctx, battle); err != nil {
		return err
	}
	p.mu.Lock()
	if cur := p.battles[battle.BattleID]; cur != nil && cur.Version <= battle.Version {
		delete(p.battles, battle.BattleID)
	}
	p.mu.Unlock()
	return nil
}

// FlushBattle 在战斗开始/结束时同步落库，并阻止更旧的异步快照覆盖新状态。
func (p *Worker) FlushBattle(ctx context.Context, battle *model.Battle) error {
	if p == nil || p.repo == nil || battle == nil {
		return nil
	}
	p.MarkBattle(battle)
	return p.writeBattle(ctx, battle)
}

// FlushTile 同步写入单个地块并清理队列，失败由调用方决定告警或重试。
func (p *Worker) FlushTile(ctx context.Context, tile *model.Tile) error {
	if p == nil || p.repo == nil || tile == nil {
		return nil
	}
	p.MarkTile(tile)
	p.writeTileMu.Lock()
	defer p.writeTileMu.Unlock()
	p.mu.Lock()
	latest := p.latestTile[tile.TileID]
	p.mu.Unlock()
	if latest > tile.Version {
		return nil
	}
	if err := p.repo.SaveTile(ctx, tile); err != nil {
		return err
	}
	if err := p.repo.CacheTile(ctx, tile); err != nil {
		log.Warnf("cache world tile=%d: %v", tile.TileID, err)
	}
	p.mu.Lock()
	if cur := p.tiles[tile.TileID]; cur != nil && cur.Version <= tile.Version {
		delete(p.tiles, tile.TileID)
	}
	p.mu.Unlock()
	return nil
}

// Shutdown 停止后台 worker 并把剩余 dirty 数据同步写完。
func (p *Worker) Shutdown(ctx context.Context) {
	if p == nil || p.repo == nil {
		return
	}
	if p.cancel != nil {
		p.cancel()
	}
	if p.started.Load() {
		<-p.runDone
		p.wg.Wait()
		p.started.Store(false)
	}
	p.FlushSync(ctx)
}

// FlushSync 在当前 goroutine 同步写完所有 dirty 数据，用于关停与关键状态落库。
func (p *Worker) FlushSync(ctx context.Context) {
	if p == nil || p.repo == nil {
		return
	}
	p.flushMu.Lock()
	defer p.flushMu.Unlock()
	start := time.Now()
	defer func() {
		svcmetrics.PersistFlushDuration.WithLabelValues("shutdown").Observe(time.Since(start).Seconds())
	}()
	p.mu.Lock()
	tiles := make([]*model.Tile, 0, len(p.tiles))
	for _, t := range p.tiles {
		tiles = append(tiles, t)
	}
	battles := make([]*model.Battle, 0, len(p.battles))
	for _, b := range p.battles {
		battles = append(battles, b)
	}
	frames := make([]*model.BattleReplayFrame, 0, len(p.frames))
	for _, f := range p.frames {
		frames = append(frames, f)
	}
	p.tiles = make(map[int64]*model.Tile)
	p.battles = make(map[int64]*model.Battle)
	p.frames = make(map[string]*model.BattleReplayFrame)
	p.mu.Unlock()
	p.persistAll(ctx, tiles, battles, frames)
}

func chunkTiles(in []*model.Tile, batch int) [][]*model.Tile {
	if len(in) == 0 {
		return nil
	}
	var out [][]*model.Tile
	for len(in) > 0 {
		n := batch
		if n > len(in) {
			n = len(in)
		}
		out = append(out, in[:n])
		in = in[n:]
	}
	return out
}

func chunkBattles(in []*model.Battle, batch int) [][]*model.Battle {
	if len(in) == 0 {
		return nil
	}
	var out [][]*model.Battle
	for len(in) > 0 {
		n := batch
		if n > len(in) {
			n = len(in)
		}
		out = append(out, in[:n])
		in = in[n:]
	}
	return out
}

func chunkFrames(in []*model.BattleReplayFrame, batch int) [][]*model.BattleReplayFrame {
	if len(in) == 0 {
		return nil
	}
	var out [][]*model.BattleReplayFrame
	for len(in) > 0 {
		n := batch
		if n > len(in) {
			n = len(in)
		}
		out = append(out, in[:n])
		in = in[n:]
	}
	return out
}

func cloneTile(tile *model.Tile) *model.Tile {
	if tile == nil {
		return nil
	}
	c := *tile
	c.Garrison = append([]model.UnitStack(nil), tile.Garrison...)
	c.Garrisons = cloneGarrisons(tile.Garrisons)
	return &c
}

func cloneBattle(battle *model.Battle) *model.Battle {
	if battle == nil {
		return nil
	}
	c := *battle
	c.Attacker = cloneBattleUnits(battle.Attacker)
	c.Defender = cloneBattleUnits(battle.Defender)
	c.Events = append([]model.BattleEvent(nil), battle.Events...)
	c.CastResults = append([]model.BattleCastResult(nil), battle.CastResults...)
	if battle.CommandSeen != nil {
		c.CommandSeen = make(map[string]int32, len(battle.CommandSeen))
		for k, v := range battle.CommandSeen {
			c.CommandSeen[k] = v
		}
	}
	return &c
}

func cloneBattleUnits(in []model.BattleUnit) []model.BattleUnit {
	if in == nil {
		return nil
	}
	out := make([]model.BattleUnit, len(in))
	for i, u := range in {
		out[i] = u
		out[i].Statuses = append([]model.BattleStatus(nil), u.Statuses...)
		if u.Cooldowns != nil {
			out[i].Cooldowns = make(map[int64]int32, len(u.Cooldowns))
			for k, v := range u.Cooldowns {
				out[i].Cooldowns[k] = v
			}
		}
	}
	return out
}

// cloneGarrisons 深拷贝驻军账本单位切片，避免持久化快照与主状态共享底层数组。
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
