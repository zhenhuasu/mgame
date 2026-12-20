package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/service/internal/march"
	svcmetrics "github.com/zhenhuasu/mgame/world/service/internal/metrics"
	svctimer "github.com/zhenhuasu/mgame/world/service/internal/timer"

	pb "github.com/zhenhuasu/mgame/proto"
)

var (
	ErrMarchUnavailable = errors.New("march unavailable")
	ErrMarchInvalid     = errors.New("invalid march")
	ErrMarchNotFound    = errors.New("march not found")
	ErrMarchLimit       = errors.New("march limit reached")
	ErrMarchBusy        = errors.New("tile battle in progress")
)

// CreateMarch 创建一次通用行军并写入持久层。Intent 决定到达后的处理器。
func (m *Manager) CreateMarch(ctx context.Context, roleID, guildID int64, req *pb.MarchCreateReq) (*model.March, error) {
	if req == nil {
		return nil, ErrMarchInvalid
	}
	if m.data == nil {
		return nil, ErrMarchUnavailable
	}
	city := m.store.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	if req.ClientSeq != 0 {
		m.mu.Lock()
		march := m.marchSvc.ByClientLocked(roleID, req.ClientSeq)
		m.mu.Unlock()
		if march != nil {
			return march, nil
		}
	}
	intent := model.MarchIntent(req.Intent)
	if intent == model.MarchIntentUnspecified {
		intent = model.IntentFromPurpose(model.MarchPurpose(req.Purpose))
	}
	if intent == model.MarchIntentUnspecified {
		intent = model.MarchIntentAttack
	}
	if intent == model.MarchIntentReturn {
		return nil, fmt.Errorf("unsupported intent")
	}
	units, speed, err := m.normalizeUnits(req.Units)
	if err != nil {
		return nil, err
	}
	tx, tz := int32(req.TargetX), int32(req.TargetZ)
	if req.TargetTileId != 0 {
		tx, tz = model.TileCoords(req.TargetTileId)
	}
	if tx < 0 || tz < 0 || tx >= m.gen.Width() || tz >= m.gen.Height() {
		return nil, ErrTileNotFound
	}
	targetID := model.TileID(tx, tz)
	if targetID == city.TileID {
		return nil, fmt.Errorf("target is departure city")
	}
	target := m.store.Tile(targetID)
	now := time.Now().UnixMilli()
	handler := m.intentHandler(intent)
	if err := handler.ValidateCreate(marchHost{m: m}, &march.IntentCreateInput{
		RoleID: roleID, GuildID: guildID, City: city, TargetTileID: targetID, Tile: target, Now: now,
	}); err != nil {
		return nil, err
	}
	if target != nil && target.BattleID != 0 && intent != model.MarchIntentGarrison {
		return nil, ErrMarchBusy
	}
	m.mu.Lock()
	if int32(m.marchSvc.ActiveCountLocked(roleID)) >= m.opts.March.MaxPerRole {
		m.mu.Unlock()
		return nil, ErrMarchLimit
	}
	m.mu.Unlock()

	steps, err := m.findPath(ctx, city.X, city.Z, tx, tz)
	if err != nil {
		return nil, fmt.Errorf("find path: %w", err)
	}
	marchID, err := m.repo.NextID(ctx, m.opts.WorldID, "march")
	if err != nil {
		return nil, fmt.Errorf("allocate march id: %w", err)
	}
	travel := m.travelMS(steps, speed)
	member := model.MarchMember{
		RoleID: roleID, GuildID: guildID, LockID: req.LockId, ClientSeq: req.ClientSeq,
		OriginTileID: city.TileID, Units: model.CloneUnits(units), JoinedAtMS: now,
	}
	march := &model.March{
		MarchID:        marchID,
		WorldID:        m.opts.WorldID,
		RoleID:         roleID,
		GuildID:        guildID,
		FromTileID:     city.TileID,
		ToTileID:       targetID,
		Path:           steps,
		PathVersion:    m.opts.MapVersion,
		Purpose:        model.PurposeFromIntent(intent),
		Intent:         intent,
		Members:        []model.MarchMember{member},
		Units:          units,
		Speed:          speed,
		DepartAtMS:     now,
		ArriveAtMS:     now + travel,
		NextActionAtMS: now + travel,
		State:          model.MarchMarching,
		ClientSeq:      req.ClientSeq,
		Version:        1,
		CreatedAtMS:    now,
		UpdatedAtMS:    now,
	}
	if target != nil {
		march.Target = m.targetSnapshot(march, target, now)
	} else {
		march.Target = model.TargetSnapshot{TileID: targetID, CapturedAtMS: now}
	}
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		return nil, fmt.Errorf("save march: %w", err)
	}
	m.mu.Lock()
	m.marchSvc.PutLocked(march)
	m.mu.Unlock()
	m.push([]int64{roleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return march, nil
}

// CancelMarch 取消行军/采集；多成员时普通成员只撤回自己，队长取消整支行军。
func (m *Manager) CancelMarch(ctx context.Context, roleID, marchID int64) (*model.March, error) {
	m.mu.Lock()
	march := m.marchSvc.GetLocked(marchID)
	if march == nil || (march.RoleID != roleID && marchMemberIndex(march, roleID) < 0) {
		m.mu.Unlock()
		return nil, ErrMarchNotFound
	}
	if march.State != model.MarchMarching && march.State != model.MarchCollecting {
		m.mu.Unlock()
		return nil, fmt.Errorf("march cannot be cancelled in state %d", march.State)
	}
	normalizeMarch(march)
	if march.RoleID != roleID && len(march.Members) > 1 {
		idx := marchMemberIndex(march, roleID)
		member := march.Members[idx]
		march.Members = append(march.Members[:idx], march.Members[idx+1:]...)
		march.Units = aggregateMemberUnits(march.Members)
		march.Version++
		march.UpdatedAtMS = time.Now().UnixMilli()
		m.mu.Unlock()
		if err := m.repo.SaveMarch(ctx, march); err != nil {
			log.Warnf("save march after member leave=%d: %v", march.MarchID, err)
		}
		m.emitMemberReturn(march, member, member.Units, nil, "cancelled")
		m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
		m.push([]int64{roleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
		return march, nil
	}
	members := append([]model.MarchMember(nil), march.Members...)
	march.State = model.MarchCancelled
	march.Loot = nil
	march.UpdatedAtMS = time.Now().UnixMilli()
	march.Version++
	m.marchSvc.RemoveLocked(march)
	m.mu.Unlock()
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save cancelled march=%d: %v", march.MarchID, err)
	}
	for _, member := range members {
		m.emitMemberReturn(march, member, member.Units, nil, "cancelled")
	}
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return march, nil
}

// Marches 返回角色当前行军快照（包括作为集结成员被带上的队长 March）。
func (m *Manager) Marches(roleID int64) []*pb.MarchInfo { return m.marchSvc.Marches(roleID) }

func (m *Manager) pbUnits(in []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(in))
	for _, u := range in {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

func (m *Manager) tickMarches(ctx context.Context, now int64) {
	due := m.due.PopDue(now)
	for _, entry := range due {
		switch entry.Kind {
		case svctimer.KindRally:
			svcmetrics.TimerDueTotal.WithLabelValues("rally").Inc()
			m.rallySvc.Expire(ctx, entry.TargetID, now)
		case svctimer.KindMonster:
			svcmetrics.TimerDueTotal.WithLabelValues("monster").Inc()
			m.respawnMonster(ctx, entry.TargetID, now)
		default:
			m.mu.Lock()
			march := m.marchSvc.GetLocked(entry.TargetID)
			valid := march != nil && march.RoleID == entry.RoleID &&
				march.State == entry.State && march.Version == entry.Version
			m.mu.Unlock()
			if !valid {
				continue
			}
			svcmetrics.MarchDueTotal.WithLabelValues(fmt.Sprint(entry.State)).Inc()
			switch entry.State {
			case model.MarchMarching:
				m.arriveMarch(ctx, march, now)
			case model.MarchCollecting:
				m.intentHandler(marchIntentOf(march)).OnTimer(ctx, marchHost{m: m}, march, now)
			case model.MarchReturning:
				m.finishMarch(ctx, march, now)
			}
		}
	}
}

func (m *Manager) arriveMarch(ctx context.Context, march *model.March, now int64) {
	tile := m.store.Tile(march.ToTileID)
	if tile == nil {
		m.failMarch(ctx, march, now, "target gone")
		return
	}
	if march.Target.TileID == 0 {
		march.Target = m.targetSnapshot(march, tile, now)
	}
	handler := m.intentHandler(marchIntentOf(march))
	handler.OnArrive(ctx, marchHost{m: m}, march, tile, now)
}

// joinBattleDefender 把增援部队并入进行中战斗的防守方；返回 true 表示已并入。
func (m *Manager) joinBattleDefender(ctx context.Context, march *model.March, tile *model.Tile, now int64) bool {
	m.mu.Lock()
	battle := m.battleSvc.GetLocked(tile.BattleID)
	if battle == nil || battle.State != model.BattleRunning {
		m.mu.Unlock()
		return false
	}
	normalizeMarch(march)
	for _, member := range march.Members {
		units := model.CloneUnits(member.Units)
		if len(units) == 0 {
			continue
		}
		m.battleSvc.AddDefenderUnitsLocked(battle, member, march.MarchID, units, now)
	}
	m.mu.Unlock()

	march.State = model.MarchReinforcing
	march.BattleID = battle.BattleID
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save reinforce march=%d: %v", march.MarchID, err)
	}
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return true
}

func (m *Manager) occupyTile(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	tile.OwnerRoleID = march.RoleID
	tile.OwnerGuildID = march.GuildID
	tile.OccupyRoleID = march.RoleID
	tile.ProtectUntilMS = now + objectProtectMS(m, tile)
	tile.Garrisons = nil
	tile.Garrison = nil
	tile.GarrisonRoleID = 0
	tile.GarrisonGuildID = 0
	tile.StateFlags &^= 1
	if tile.ResourceStockMax > 0 {
		tile.ResourceStock = m.resourceStockAt(tile, now)
		tile.ResourceStockAtMS = now
	}
	tile.Version++
	tile.UpdatedAtMS = now
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)
	occs := make([]model.MarchMember, 0, len(march.Members))
	if len(march.Members) == 0 {
		normalizeMarch(march)
	}
	occs = append(occs, march.Members...)
	for _, member := range occs {
		ev := m.newEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_OCCUPY, march.MarchID, 0, tile.TileID, member.ClientSeq, "")
		if ev == nil {
			continue
		}
		attachSettlementFields(ev, march, member, "occupy")
		ev.Occupy = &pb.WorldOccupyResult{TileId: tile.TileID, OwnerRoleId: tile.OwnerRoleID, OwnerGuildId: tile.OwnerGuildID, ProtectUntilMs: tile.ProtectUntilMS}
		m.dispatchEvent(ev)
	}
	m.push(marchRoles(march), &pb.WorldChunkNotify{World: m.Info(), Chunks: m.chunkForTile(tile.TileID)})
}

func objectProtectMS(m *Manager, tile *model.Tile) int64 {
	if obj, ok := genObjectAt(m.gen, tile.TileID); ok {
		return obj.ProtectMS
	}
	return 0
}

func (m *Manager) resourceStockAt(tile *model.Tile, now int64) int64 {
	stock := tile.ResourceStock
	if tile.ResourceStockMax <= 0 {
		return 0
	}
	if stock > tile.ResourceStockMax {
		stock = tile.ResourceStockMax
	}
	if tile.ResourceRegenPerHr > 0 && tile.ResourceStockAtMS > 0 && now > tile.ResourceStockAtMS {
		add := (now - tile.ResourceStockAtMS) * tile.ResourceRegenPerHr / 3600000
		stock += add
		if stock > tile.ResourceStockMax {
			stock = tile.ResourceStockMax
		}
	}
	return stock
}

func (m *Manager) saveTile(ctx context.Context, tile *model.Tile) {
	if tile == nil {
		return
	}
	tile.NormalizeGarrison()
	m.store.PutTile(tile)
	if m.persist != nil {
		if err := m.persist.FlushTile(ctx, tile); err != nil {
			log.Warnf("save world tile=%d: %v", tile.TileID, err)
		}
		return
	}
	if err := m.repo.SaveTile(ctx, tile); err != nil {
		log.Warnf("save world tile=%d: %v", tile.TileID, err)
	}
	if err := m.repo.CacheTile(ctx, tile); err != nil {
		log.Warnf("cache world tile=%d: %v", tile.TileID, err)
	}
}

// StartTicker 启动 world 定时推进；ctx 取消后退出。
func (m *Manager) StartTicker(ctx context.Context) {
	m.runtimeOnce.Do(func() {
		m.paths.Start(ctx)
		m.persist.Start(ctx)
	})
	interval := time.Duration(m.opts.Battle.TickMs) * time.Millisecond
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				tctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				m.tickMarches(tctx, now.UnixMilli())
				cancel()
			}
		}
	}()
	for shard := 0; shard < m.opts.BattleShards; shard++ {
		go m.battleTickLoop(ctx, shard, interval)
	}
	go func() {
		interval := time.Duration(m.opts.ViewportBatchMs) * time.Millisecond
		if interval <= 0 {
			interval = 200 * time.Millisecond
		}
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.flushViewChanges()
			}
		}
	}()
	go func() {
		t := time.NewTicker(m.opts.Outbox.Retry)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				m.outboxSvc.Flush(tctx)
				cancel()
			}
		}
	}()
}

func (m *Manager) battleTickLoop(ctx context.Context, shard int, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			tctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			m.AdvanceBattleShard(tctx, now.UnixMilli(), shard)
			cancel()
		}
	}
}

// Shutdown 停止后台 worker 并 flush 剩余持久化数据。
func (m *Manager) Shutdown(ctx context.Context) {
	if m.persist != nil {
		m.persist.Shutdown(ctx)
	}
}

// NotifyMarchFailed 通知 game 释放因创建失败而预锁定的单位。
func (m *Manager) NotifyMarchFailed(roleID, clientSeq int64, reason string) {
	if roleID <= 0 {
		return
	}
	m.dispatchEvent(m.newEvent(roleID, pb.WorldEventType_WORLD_EVENT_MARCH_FAILED, 0, 0, 0, clientSeq, reason))
}
