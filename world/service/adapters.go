package service

import (
	"context"
	"fmt"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/service/internal/march"
)

// marchHost 把行军包的跨域动作适配到根包服务。
type marchHost struct{ m *Manager }

func (h marchHost) NewEvent(roleID int64, typ pb.WorldEventType, marchID, battleID, tileID, clientSeq int64, reason string) *pb.WorldEvent {
	return h.m.newEvent(roleID, typ, marchID, battleID, tileID, clientSeq, reason)
}
func (h marchHost) DispatchEvent(ev *pb.WorldEvent)       { h.m.dispatchEvent(ev) }
func (h marchHost) Push(roleIDs []int64, msg interface{}) { h.m.push(roleIDs, msg) }
func (h marchHost) RetireRally(ctx context.Context, rallyID int64) {
	h.m.rallySvc.RetireForMarch(ctx, rallyID)
}
func (h marchHost) FindPath(ctx context.Context, x1, z1, x2, z2 int32) ([]int32, error) {
	return h.m.findPath(ctx, x1, z1, x2, z2)
}
func (h marchHost) ResourceStockAt(tile *model.Tile, now int64) int64 {
	return h.m.resourceStockAt(tile, now)
}
func (h marchHost) Tile(tileID int64) *model.Tile                  { return h.m.store.Tile(tileID) }
func (h marchHost) SaveTile(ctx context.Context, tile *model.Tile) { h.m.saveTile(ctx, tile) }
func (h marchHost) MarkChunkDirty(chunkID int64)                   { h.m.markChunkDirty(chunkID) }

func marchClientKey(roleID, seq int64) string           { return march.ClientKey(roleID, seq) }
func marchMemberIndex(m *model.March, roleID int64) int { return march.MemberIndex(m, roleID) }
func marchRoles(m *model.March) []int64                 { return march.Roles(m) }
func aggregateMemberUnits(members []model.MarchMember) []model.UnitStack {
	return march.AggregateMemberUnits(members)
}

func (m *Manager) normalizeUnits(in []*pb.UnitStack) ([]model.UnitStack, int32, error) {
	return m.marchSvc.NormalizeUnits(in)
}
func (m *Manager) travelMS(pathXY []int32, speed int32) int64 {
	return m.marchSvc.TravelMS(pathXY, speed)
}
func (m *Manager) marchPB(march *model.March) *pb.MarchInfo { return m.marchSvc.PB(march) }
func (m *Manager) activeMarchCountLocked(roleID int64) int {
	return m.marchSvc.ActiveCountLocked(roleID)
}
func (m *Manager) emitMemberReturn(ms *model.March, member model.MarchMember, survivors, losses []model.UnitStack, reason string) {
	m.marchSvc.EmitMemberReturn(ms, member, survivors, losses, reason)
}
func (m *Manager) emitMemberReinforce(ms *model.March, member model.MarchMember, units []model.UnitStack) {
	m.marchSvc.EmitMemberReinforce(ms, member, units)
}
func (m *Manager) startMarchReturn(ctx context.Context, march *model.March, survivors map[int64][]model.UnitStack, now int64) {
	m.marchSvc.StartMarchReturn(ctx, march, survivors, now)
}
func (m *Manager) startCollect(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	m.marchSvc.StartCollect(ctx, march, tile, now)
}
func (m *Manager) finishCollect(ctx context.Context, march *model.March, now int64) {
	m.marchSvc.FinishCollect(ctx, march, now)
}
func (m *Manager) finishMarch(ctx context.Context, march *model.March, now int64) {
	m.marchSvc.FinishMarch(ctx, march, now)
}
func (m *Manager) failMarch(ctx context.Context, march *model.March, now int64, reason string) {
	m.marchSvc.FailMarch(ctx, march, now, reason)
}
func (m *Manager) finishReinforce(ctx context.Context, march *model.March, transferred map[int64][]model.UnitStack, now int64) {
	m.marchSvc.FinishReinforce(ctx, march, transferred, now)
}
func (m *Manager) collectRates(units []model.UnitStack) (int64, int64) {
	return m.marchSvc.CollectRates(units)
}

func attachSettlementFields(ev *pb.WorldEvent, ms *model.March, member model.MarchMember, kind string) {
	march.AttachSettlementFields(ev, ms, member, kind)
}

// IntentEnv 适配：Intent 在 internal/march 内通过该接口驱动根包跨域逻辑。
func (h marchHost) EnsureTileGarrison(tile *model.Tile) { h.m.ensureTileGarrison(tile) }
func (h marchHost) DeriveTargetType(tile *model.Tile) model.TargetType {
	return h.m.deriveTargetType(tile)
}
func (h marchHost) TargetMatches(snap model.TargetSnapshot, tile *model.Tile) bool {
	return h.m.targetMatches(snap, tile)
}
func (h marchHost) StartBattle(ctx context.Context, march *model.March, tile *model.Tile, now int64) error {
	return h.m.startBattle(ctx, march, tile, now)
}
func (h marchHost) FailMarch(ctx context.Context, march *model.March, now int64, reason string) {
	h.m.failMarch(ctx, march, now, reason)
}
func (h marchHost) OccupyTile(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	h.m.occupyTile(ctx, march, tile, now)
}
func (h marchHost) StartMarchReturn(ctx context.Context, march *model.March, survivors map[int64][]model.UnitStack, now int64) {
	h.m.startMarchReturn(ctx, march, survivors, now)
}
func (h marchHost) StartCollect(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	h.m.startCollect(ctx, march, tile, now)
}
func (h marchHost) FinishCollect(ctx context.Context, march *model.March, now int64) {
	h.m.finishCollect(ctx, march, now)
}
func (h marchHost) FinishReinforce(ctx context.Context, march *model.March, survivors map[int64][]model.UnitStack, now int64) {
	h.m.finishReinforce(ctx, march, survivors, now)
}
func (h marchHost) JoinBattleDefender(ctx context.Context, march *model.March, tile *model.Tile, now int64) bool {
	return h.m.joinBattleDefender(ctx, march, tile, now)
}
func (h marchHost) ScheduleMonsterDue(tile *model.Tile, version uint32) {
	h.m.scheduleMonsterDue(tile, version)
}

func (h marchHost) DefeatMonster(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	h.m.defeatMonster(ctx, march, tile, now)
}

// rallyDue 把集结过期登记到统一 timer。
type rallyDue struct{ m *Manager }

func (d rallyDue) ScheduleRally(rally *model.Rally) { d.m.scheduleRallyDue(rally) }

// rallyHost 把集结包的跨域动作适配到根包服务。
type rallyHost struct{ m *Manager }

func (h rallyHost) HasData() bool { return h.m.data != nil }
func (h rallyHost) NormalizeUnits(in []*pb.UnitStack) ([]model.UnitStack, int32, error) {
	return h.m.normalizeUnits(in)
}
func (h rallyHost) ValidateTarget(roleID, guildID, targetTileID int64, intent model.MarchIntent) (*model.Tile, error) {
	return h.m.validateRallyTarget(roleID, guildID, targetTileID, intent)
}
func (h rallyHost) City(roleID int64) *model.City { return h.m.store.City(roleID) }
func (h rallyHost) Tile(tileID int64) *model.Tile { return h.m.store.Tile(tileID) }
func (h rallyHost) CheckTileIdle(tile *model.Tile) error {
	if tile != nil && tile.BattleID != 0 {
		return ErrMarchBusy
	}
	return nil
}
func (h rallyHost) FindPath(ctx context.Context, x1, z1, x2, z2 int32) ([]int32, error) {
	return h.m.findPath(ctx, x1, z1, x2, z2)
}
func (h rallyHost) TravelMS(path []int32, speed int32) int64 { return h.m.travelMS(path, speed) }
func (h rallyHost) TargetSnapshot(march *model.March, tile *model.Tile, now int64) model.TargetSnapshot {
	return h.m.targetSnapshot(march, tile, now)
}
func (h rallyHost) CheckMarchLimitLocked(roleID int64) error {
	if int32(h.m.activeMarchCountLocked(roleID)) >= h.m.opts.March.MaxPerRole {
		return ErrMarchLimit
	}
	return nil
}
func (h rallyHost) PutMarchLocked(march *model.March) { h.m.marchSvc.PutLocked(march) }
func (h rallyHost) CancelMarch(ctx context.Context, roleID, marchID int64) (*model.March, error) {
	return h.m.CancelMarch(ctx, roleID, marchID)
}
func (h rallyHost) PushMarch(march *model.March) {
	h.m.push(marchRoles(march), &pb.MarchUpdateNotify{March: h.m.marchPB(march)})
}
func (h rallyHost) NewEvent(roleID int64, typ pb.WorldEventType, marchID, battleID, tileID, clientSeq int64, reason string) *pb.WorldEvent {
	return h.m.newEvent(roleID, typ, marchID, battleID, tileID, clientSeq, reason)
}
func (h rallyHost) DispatchEvent(ev *pb.WorldEvent)       { h.m.dispatchEvent(ev) }
func (h rallyHost) Push(roleIDs []int64, msg interface{}) { h.m.push(roleIDs, msg) }

// validateRallyTarget 校验集结目标；需要复用 March Intent 规则，因此保留在根包。
func (m *Manager) validateRallyTarget(roleID, guildID, targetTileID int64, intent model.MarchIntent) (*model.Tile, error) {
	if intent != model.MarchIntentAttack && intent != model.MarchIntentOccupy && intent != model.MarchIntentHunt {
		return nil, fmt.Errorf("rally supports attack/occupy/hunt only")
	}
	if targetTileID == 0 {
		return nil, ErrTileNotFound
	}
	tile := m.store.Tile(targetTileID)
	city := m.store.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	if tile != nil {
		m.ensureTileGarrison(tile)
	}
	handler := m.intentHandler(intent)
	if err := handler.ValidateCreate(marchHost{m: m}, &march.IntentCreateInput{
		RoleID: roleID, GuildID: guildID, City: city, TargetTileID: targetTileID, Tile: tile, Now: time.Now().UnixMilli(),
	}); err != nil {
		return nil, err
	}
	if tile != nil && tile.BattleID != 0 {
		return nil, ErrMarchBusy
	}
	return tile, nil
}

// viewportHost 把视口包的跨域读取和推送适配到根包。
type viewportHost struct{ m *Manager }

func (h viewportHost) Push(roleIDs []int64, msg interface{}) { h.m.push(roleIDs, msg) }
func (h viewportHost) ResourceStockAt(tile *model.Tile, now int64) int64 {
	return h.m.resourceStockAt(tile, now)
}
func (h viewportHost) TargetType(tile *model.Tile) model.TargetType {
	return h.m.deriveTargetType(tile)
}

// outboxSink 把可靠事件的实时下发动态适配到根包 Notifier。
type outboxSink struct{ m *Manager }

func (s outboxSink) Enabled() bool { return s.m != nil && s.m.notifier != nil }
func (s outboxSink) WorldEvent(roleID int64, ev *pb.WorldEvent) {
	if s.m != nil && s.m.notifier != nil {
		s.m.notifier.WorldEvent(roleID, ev)
	}
}

func (m *Manager) newEvent(roleID int64, typ pb.WorldEventType, marchID, battleID, tileID, clientSeq int64, reason string) *pb.WorldEvent {
	return m.outboxSvc.NewEvent(roleID, typ, marchID, battleID, tileID, clientSeq, reason)
}
func (m *Manager) dispatchEvent(ev *pb.WorldEvent) { m.outboxSvc.Dispatch(ev) }
