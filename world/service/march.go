package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/zhenhuasu/mgame/world/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

var (
	ErrMarchUnavailable = errors.New("march unavailable")
	ErrMarchInvalid     = errors.New("invalid march")
	ErrMarchNotFound    = errors.New("march not found")
	ErrMarchLimit       = errors.New("march limit reached")
	ErrMarchBusy        = errors.New("tile battle in progress")
)

func marchClientKey(roleID, seq int64) string {
	return fmt.Sprintf("%d:%d", roleID, seq)
}

// CreateMarch 创建一次行军并写入持久层。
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
		if id := m.marchByClient[marchClientKey(roleID, req.ClientSeq)]; id != 0 {
			march := m.marches[id]
			m.mu.Unlock()
			if march != nil {
				return march, nil
			}
		}
		m.mu.Unlock()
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
	purpose := model.MarchPurpose(req.Purpose)
	switch purpose {
	case model.MarchPurposeNone:
		purpose = model.MarchPurposeAttack
	case model.MarchPurposeOccupy, model.MarchPurposeAttack, model.MarchPurposeCollect:
		if target == nil {
			return nil, fmt.Errorf("target tile has no object")
		}
	case model.MarchPurposeReinforce, model.MarchPurposeWithdraw:
		if target == nil || (target.OwnerRoleID != roleID && target.OwnerGuildID != guildID) {
			return nil, fmt.Errorf("target not owned")
		}
	default:
		return nil, fmt.Errorf("unsupported purpose")
	}
	if target != nil && target.BattleID != 0 && purpose != model.MarchPurposeReinforce {
		return nil, ErrMarchBusy
	}
	m.mu.Lock()
	if int32(len(m.marchesByRole[roleID])) >= m.opts.March.MaxPerRole {
		m.mu.Unlock()
		return nil, ErrMarchLimit
	}
	m.mu.Unlock()

	steps, err := m.findPath(ctx, city.X, city.Z, tx, tz)
	if err != nil {
		return nil, fmt.Errorf("find path: %w", err)
	}
	now := time.Now().UnixMilli()
	marchID, err := m.repo.NextID(ctx, m.opts.WorldID, "march")
	if err != nil {
		return nil, fmt.Errorf("allocate march id: %w", err)
	}
	travel := m.travelMS(steps, speed)
	march := &model.March{
		MarchID:     marchID,
		WorldID:     m.opts.WorldID,
		RoleID:      roleID,
		GuildID:     guildID,
		FromTileID:  city.TileID,
		ToTileID:    targetID,
		Path:        steps,
		PathVersion: m.opts.MapVersion,
		Purpose:     purpose,
		Units:       units,
		Speed:       speed,
		DepartAtMS:  now,
		ArriveAtMS:  now + travel,
		State:       model.MarchMarching,
		ClientSeq:   req.ClientSeq,
		Version:     1,
		CreatedAtMS: now,
		UpdatedAtMS: now,
	}
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		return nil, fmt.Errorf("save march: %w", err)
	}
	m.mu.Lock()
	m.putMarchLocked(march)
	m.mu.Unlock()
	m.push([]int64{roleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return march, nil
}

// CancelMarch 取消行军/采集并立即生成返程事件。
func (m *Manager) CancelMarch(ctx context.Context, roleID, marchID int64) (*model.March, error) {
	m.mu.Lock()
	march := m.marches[marchID]
	if march == nil || march.RoleID != roleID {
		m.mu.Unlock()
		return nil, ErrMarchNotFound
	}
	if march.State != model.MarchMarching && march.State != model.MarchCollecting {
		m.mu.Unlock()
		return nil, fmt.Errorf("march cannot be cancelled in state %d", march.State)
	}
	march.State = model.MarchCancelled
	march.Loot = nil
	march.UpdatedAtMS = time.Now().UnixMilli()
	march.Version++
	m.removeMarchLocked(march)
	m.mu.Unlock()
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save cancelled march=%d: %v", march.MarchID, err)
	}
	m.emitReturn(roleID, march, march.Units, nil, "cancelled")
	m.push([]int64{roleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return march, nil
}

// Marches 返回角色当前行军快照。
func (m *Manager) Marches(roleID int64) []*pb.MarchInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.marchesByRole[roleID]
	out := make([]*pb.MarchInfo, 0, len(set))
	for id := range set {
		if march := m.marches[id]; march != nil {
			out = append(out, m.marchPB(march))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MarchId < out[j].MarchId })
	return out
}

func (m *Manager) normalizeUnits(in []*pb.UnitStack) ([]model.UnitStack, int32, error) {
	if len(in) == 0 || len(in) > int(m.opts.March.MaxUnitsPerSide) {
		return nil, 0, fmt.Errorf("unit stack count must be 1..%d", m.opts.March.MaxUnitsPerSide)
	}
	seen := make(map[int64]bool, len(in))
	out := make([]model.UnitStack, 0, len(in))
	speed := int32(0)
	for _, stack := range in {
		if stack == nil || stack.UnitId <= 0 || stack.Count <= 0 {
			return nil, 0, fmt.Errorf("invalid unit stack")
		}
		if seen[stack.UnitId] {
			return nil, 0, fmt.Errorf("duplicate unit id %d", stack.UnitId)
		}
		seen[stack.UnitId] = true
		tpl := m.units[stack.UnitId]
		if tpl == nil {
			return nil, 0, fmt.Errorf("unknown unit %d", stack.UnitId)
		}
		if speed == 0 || tpl.Speed < speed {
			speed = tpl.Speed
		}
		hp := stack.Hp
		if hp <= 0 {
			hp = stack.Count * tpl.Hp
		}
		out = append(out, model.UnitStack{UnitID: stack.UnitId, Count: stack.Count, HP: hp, Morale: stack.Morale})
	}
	if speed <= 0 {
		speed = 60
	}
	return out, speed, nil
}

func (m *Manager) travelMS(pathXY []int32, speed int32) int64 {
	steps := len(pathXY)/2 - 1
	if steps <= 0 {
		return 0
	}
	if speed <= 0 {
		speed = 60
	}
	return int64(steps) * m.opts.March.MsPerTile * 60 / int64(speed)
}

func (m *Manager) marchPB(march *model.March) *pb.MarchInfo {
	units := make([]*pb.UnitStack, 0, len(march.Units))
	for _, u := range march.Units {
		units = append(units, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return &pb.MarchInfo{
		MarchId:      march.MarchID,
		RoleId:       march.RoleID,
		FromTileId:   march.FromTileID,
		ToTileId:     march.ToTileID,
		Purpose:      pb.MarchPurpose(march.Purpose),
		State:        pb.MarchState(march.State),
		Units:        units,
		DepartAtMs:   march.DepartAtMS,
		ArriveAtMs:   march.ArriveAtMS,
		BattleId:     march.BattleID,
		ClientSeq:    march.ClientSeq,
		Version:      march.Version,
		Path:         march.Path,
		CollectEndMs: march.CollectEndMS,
	}
}

func (m *Manager) emitReturn(roleID int64, march *model.March, survivors, losses []model.UnitStack, reason string) {
	ev := m.newEvent(roleID, pb.WorldEventType_WORLD_EVENT_RETURN, march.MarchID, 0, march.ToTileID, march.ClientSeq, reason)
	if ev != nil {
		ev.Return = &pb.WorldReturnResult{Survivors: m.pbUnits(survivors), Losses: m.pbUnits(losses), Reason: reason}
		m.dispatchEvent(ev)
	}
}

func (m *Manager) pbUnits(in []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(in))
	for _, u := range in {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

func (m *Manager) startReturn(ctx context.Context, march *model.March, survivors []model.UnitStack, now int64) {
	march.Units = survivors
	march.State = model.MarchReturning
	march.ArriveAtMS = now
	fromX, fromZ := model.TileCoords(march.ToTileID)
	toX, toZ := model.TileCoords(march.FromTileID)
	if p, err := m.findPath(ctx, fromX, fromZ, toX, toZ); err == nil {
		march.Path = p
		march.ReturnArriveMS = now + m.travelMS(p, march.Speed)
	} else {
		march.ReturnArriveMS = now + m.opts.March.MsPerTile
	}
	march.UpdatedAtMS = now
	march.Version++
	m.scheduleMarchDue(march)
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save returning march=%d: %v", march.MarchID, err)
	}
	m.push([]int64{march.RoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) tickMarches(ctx context.Context, now int64) {
	due := m.due.popDue(now)
	for _, entry := range due {
		m.mu.Lock()
		march := m.marches[entry.marchID]
		valid := march != nil && march.RoleID == entry.roleID &&
			march.State == entry.state && march.Version == entry.version
		m.mu.Unlock()
		if !valid {
			continue
		}
		marchDueTotal.WithLabelValues(fmt.Sprint(entry.state)).Inc()
		switch entry.state {
		case model.MarchMarching:
			m.arriveMarch(ctx, march, now)
		case model.MarchCollecting:
			m.finishCollect(ctx, march, now)
		case model.MarchReturning:
			m.finishMarch(ctx, march, now)
		}
	}
}

func (m *Manager) arriveMarch(ctx context.Context, march *model.March, now int64) {
	tile := m.store.Tile(march.ToTileID)
	if tile == nil {
		m.failMarch(ctx, march, now, "target gone")
		return
	}
	sameOwner := tile.OwnerRoleID == march.RoleID || (march.GuildID != 0 && tile.OwnerGuildID == march.GuildID)
	switch march.Purpose {
	case model.MarchPurposeReinforce:
		if !sameOwner {
			m.failMarch(ctx, march, now, "target not owned")
			return
		}
		if tile.BattleID != 0 && m.joinBattleDefender(ctx, march, tile, now) {
			return
		}
		tile.Garrison = append(tile.Garrison, march.Units...)
		tile.GarrisonRoleID = march.RoleID
		tile.GarrisonGuildID = march.GuildID
		tile.StateFlags |= 1
		tile.Version++
		tile.UpdatedAtMS = now
		m.saveTile(ctx, tile)
		m.finishReinforce(march, now)
		return
	case model.MarchPurposeWithdraw:
		if !sameOwner || len(tile.Garrison) == 0 {
			m.failMarch(ctx, march, now, "no garrison to withdraw")
			return
		}
		march.Units = append(march.Units, tile.Garrison...)
		tile.Garrison = nil
		tile.GarrisonRoleID = 0
		tile.GarrisonGuildID = 0
		tile.StateFlags &^= 1
		tile.Version++
		tile.UpdatedAtMS = now
		m.saveTile(ctx, tile)
		m.startReturn(ctx, march, march.Units, now)
		return
	}

	hasDefender := len(tile.Garrison) > 0 && !sameOwner
	if !hasDefender {
		if tile.Structure == uint8(model.StructureMainCity) && !sameOwner {
			m.failMarch(ctx, march, now, "city is protected")
			return
		}
		if sameOwner {
			if march.Purpose == model.MarchPurposeCollect && tile.Structure == uint8(model.StructureResource) {
				m.startCollect(ctx, march, tile, now)
				return
			}
			m.failMarch(ctx, march, now, "target already owned")
			return
		}
		m.occupyTile(ctx, march, tile, now)
		if march.Purpose == model.MarchPurposeCollect && tile.Structure == uint8(model.StructureResource) {
			m.startCollect(ctx, march, tile, now)
		} else {
			m.startReturn(ctx, march, march.Units, now)
		}
		return
	}
	if err := m.startBattle(ctx, march, tile, now); err != nil {
		m.failMarch(ctx, march, now, err.Error())
	}
}

// joinBattleDefender 把增援部队并入进行中战斗的防守方；返回 true 表示已并入。
func (m *Manager) joinBattleDefender(ctx context.Context, march *model.March, tile *model.Tile, now int64) bool {
	m.mu.Lock()
	battle := m.battles[tile.BattleID]
	if battle == nil || battle.State != model.BattleRunning {
		m.mu.Unlock()
		return false
	}
	next := battle.NextUnitID
	units := m.battleUnits(battle.DefenderRoleID, model.SideDefender, march.Units, now, &next)
	battle.Defender = append(battle.Defender, units...)
	battle.NextUnitID = next
	battle.Version++
	m.mu.Unlock()

	march.State = model.MarchReinforcing
	march.BattleID = battle.BattleID
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save reinforce march=%d: %v", march.MarchID, err)
	}
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	m.push([]int64{march.RoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return true
}

func (m *Manager) occupyTile(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	if march.Purpose != model.MarchPurposeOccupy && march.Purpose != model.MarchPurposeCollect {
		return
	}
	tile.OwnerRoleID = march.RoleID
	tile.OwnerGuildID = march.GuildID
	tile.OccupyRoleID = march.RoleID
	tile.ProtectUntilMS = now + objectProtectMS(m, tile)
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
	ev := m.newEvent(march.RoleID, pb.WorldEventType_WORLD_EVENT_OCCUPY, march.MarchID, 0, tile.TileID, march.ClientSeq, "")
	if ev != nil {
		ev.Occupy = &pb.WorldOccupyResult{TileId: tile.TileID, OwnerRoleId: tile.OwnerRoleID, OwnerGuildId: tile.OwnerGuildID, ProtectUntilMs: tile.ProtectUntilMS}
		m.dispatchEvent(ev)
	}
	m.push([]int64{march.RoleID}, &pb.WorldChunkNotify{World: m.Info(), Chunks: m.chunkForTile(tile.TileID)})
}

func objectProtectMS(m *Manager, tile *model.Tile) int64 {
	if obj, ok := genObjectAt(m.gen, tile.TileID); ok {
		return obj.ProtectMS
	}
	return 0
}

func (m *Manager) startCollect(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	stock := m.resourceStockAt(tile, now)
	rate, carry := m.collectRates(march.Units)
	amount := stock
	if carry > 0 && amount > carry {
		amount = carry
	}
	if rate <= 0 || amount <= 0 {
		m.failMarch(ctx, march, now, "nothing to collect")
		return
	}
	duration := amount * 1000 / rate
	if duration > m.opts.March.CollectMaxMs {
		duration = m.opts.March.CollectMaxMs
		amount = duration * rate / 1000
	}
	if duration <= 0 {
		duration = m.opts.March.MsPerTile
	}
	march.State = model.MarchCollecting
	march.CollectEndMS = now + duration
	march.Loot = []model.Loot{{CurrencyID: tile.ResourceCurrencyID, Amount: amount}}
	march.UpdatedAtMS = now
	march.Version++
	m.scheduleMarchDue(march)
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save collecting march=%d: %v", march.MarchID, err)
	}
	m.push([]int64{march.RoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) finishCollect(ctx context.Context, march *model.March, now int64) {
	tile := m.store.Tile(march.ToTileID)
	if tile == nil || len(march.Loot) == 0 {
		m.failMarch(ctx, march, now, "collect target gone")
		return
	}
	remaining := m.resourceStockAt(tile, now)
	amount := march.Loot[0].Amount
	if amount > remaining {
		amount = remaining
	}
	if amount < 0 {
		amount = 0
	}
	tile.ResourceStock = remaining - amount
	tile.ResourceStockAtMS = now
	tile.Version++
	tile.UpdatedAtMS = now
	m.saveTile(ctx, tile)
	march.Loot[0].Amount = amount
	ev := m.newEvent(march.RoleID, pb.WorldEventType_WORLD_EVENT_COLLECT, march.MarchID, 0, tile.TileID, march.ClientSeq, "")
	if ev != nil {
		ev.Collect = &pb.WorldCollectResult{TileId: tile.TileID, CurrencyId: tile.ResourceCurrencyID, Amount: amount, RemainingStock: tile.ResourceStock}
		m.dispatchEvent(ev)
	}
	m.startReturn(ctx, march, march.Units, now)
}

func (m *Manager) finishMarch(ctx context.Context, march *model.March, now int64) {
	ev := m.newEvent(march.RoleID, pb.WorldEventType_WORLD_EVENT_RETURN, march.MarchID, 0, march.ToTileID, march.ClientSeq, "arrived")
	if ev != nil {
		ev.Return = &pb.WorldReturnResult{Survivors: m.pbUnits(march.Units), Reason: "arrived"}
		m.dispatchEvent(ev)
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save done march=%d: %v", march.MarchID, err)
	}
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	m.push([]int64{march.RoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) failMarch(ctx context.Context, march *model.March, now int64, reason string) {
	m.emitReturn(march.RoleID, march, march.Units, nil, reason)
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save failed march=%d: %v", march.MarchID, err)
	}
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	m.push([]int64{march.RoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) finishReinforce(march *model.March, now int64) {
	ev := m.newEvent(march.RoleID, pb.WorldEventType_WORLD_EVENT_REINFORCE, march.MarchID, 0, march.ToTileID, march.ClientSeq, "")
	if ev != nil {
		ev.Transferred = m.pbUnits(march.Units)
		m.dispatchEvent(ev)
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(context.Background(), march); err != nil {
		log.Warnf("save reinforced march=%d: %v", march.MarchID, err)
	}
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	m.push([]int64{march.RoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) collectRates(units []model.UnitStack) (int64, int64) {
	var rate, carry int64
	for _, u := range units {
		tpl := m.units[u.UnitID]
		if tpl == nil || u.Count <= 0 {
			continue
		}
		rate += tpl.CollectRate * u.Count
		carry += tpl.Carry * u.Count
	}
	return rate, carry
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
	m.store.PutTile(tile)
	if m.persist != nil {
		if err := m.persist.flushTile(ctx, tile); err != nil {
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

func (m *Manager) chunkForTile(tileID int64) []*pb.WorldChunk {
	x, z := model.TileCoords(tileID)
	chunkID := model.TileChunkID(x, z, m.gen.ChunkSize())
	return m.chunkForChunkID(chunkID, model.ChunkX(x, m.gen.ChunkSize()), model.ChunkY(z, m.gen.ChunkSize()), m.gen.ChunkSize())
}

func (m *Manager) chunkForChunkID(chunkID int64, cx, cy, chunkSize int32) []*pb.WorldChunk {
	tiles, version := m.store.Chunk(chunkID)
	changes := make([]*pb.WorldTile, 0, len(tiles))
	for i := range tiles {
		changes = append(changes, m.tilePB(&tiles[i]))
	}
	rle, ok := m.gen.ChunkRLE(cx, cy)
	if !ok {
		return nil
	}
	return []*pb.WorldChunk{{
		ChunkId: chunkID, ChunkX: cx, ChunkY: cy, TerrainRle: rle,
		Version: version, Changes: changes,
	}}
}

// StartTicker 启动 world 定时推进；ctx 取消后退出。
func (m *Manager) StartTicker(ctx context.Context) {
	m.runtimeOnce.Do(func() {
		m.paths.start(ctx)
		m.persist.start(ctx)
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
				m.flushOutbox(tctx)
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
		m.persist.shutdown(ctx)
	}
}

// NotifyMarchFailed 通知 game 释放因创建失败而预锁定的单位。
func (m *Manager) NotifyMarchFailed(roleID, clientSeq int64, reason string) {
	if roleID <= 0 {
		return
	}
	m.dispatchEvent(m.newEvent(roleID, pb.WorldEventType_WORLD_EVENT_MARCH_FAILED, 0, 0, 0, clientSeq, reason))
}
