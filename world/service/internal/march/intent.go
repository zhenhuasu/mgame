package march

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"
)

// IntentCreateInput 是创建行军时交给 Intent 校验的只读上下文。
type IntentCreateInput struct {
	RoleID       int64
	GuildID      int64
	City         *model.City
	TargetTileID int64
	Tile         *model.Tile
	Now          int64
}

// IntentEnv 把 Intent 需要的跨域动作（地块、战斗、返程、事件）抽象为回调，
// 避免 internal/march 反向依赖根 service.Manager。
type IntentEnv interface {
	EnsureTileGarrison(*model.Tile)
	DeriveTargetType(*model.Tile) model.TargetType
	TargetMatches(model.TargetSnapshot, *model.Tile) bool
	StartBattle(context.Context, *model.March, *model.Tile, int64) error
	FailMarch(context.Context, *model.March, int64, string)
	OccupyTile(context.Context, *model.March, *model.Tile, int64)
	StartMarchReturn(context.Context, *model.March, map[int64][]model.UnitStack, int64)
	StartCollect(context.Context, *model.March, *model.Tile, int64)
	FinishCollect(context.Context, *model.March, int64)
	FinishReinforce(context.Context, *model.March, map[int64][]model.UnitStack, int64)
	JoinBattleDefender(context.Context, *model.March, *model.Tile, int64) bool
	SaveTile(context.Context, *model.Tile)
	MarkChunkDirty(int64)
	ScheduleMonsterDue(*model.Tile, uint32)
	DefeatMonster(context.Context, *model.March, *model.Tile, int64)
}

// IntentHandler 把不同 March Intent 的到达/计时/取消/战后行为拆开，
// 避免到达逻辑继续按 Purpose 写死 switch。
type IntentHandler interface {
	ValidateCreate(env IntentEnv, in *IntentCreateInput) error
	OnArrive(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, now int64)
	OnTimer(ctx context.Context, env IntentEnv, march *model.March, now int64)
	OnCancel(ctx context.Context, env IntentEnv, march *model.March, now int64)
	OnBattleEnd(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64)
}

// noopIntent 提供不关心的事件默认实现。
type noopIntent struct{}

func (noopIntent) ValidateCreate(IntentEnv, *IntentCreateInput) error { return nil }
func (noopIntent) OnArrive(context.Context, IntentEnv, *model.March, *model.Tile, int64) {
}
func (noopIntent) OnTimer(context.Context, IntentEnv, *model.March, int64) {}
func (noopIntent) OnCancel(context.Context, IntentEnv, *model.March, int64) {
}
func (noopIntent) OnBattleEnd(context.Context, IntentEnv, *model.March, *model.Tile, int32, map[int64][]model.UnitStack, int64) {
}

var intentHandlers = map[model.MarchIntent]IntentHandler{
	model.MarchIntentAttack:   combatIntent{intent: model.MarchIntentAttack},
	model.MarchIntentOccupy:   combatIntent{intent: model.MarchIntentOccupy},
	model.MarchIntentCollect:  collectIntent{},
	model.MarchIntentHunt:     huntIntent{},
	model.MarchIntentGarrison: garrisonIntent{},
	model.MarchIntentWithdraw: withdrawIntent{},
	model.MarchIntentReturn:   noopIntent{},
}

// HandlerFor 返回 Intent 对应处理器，未知类型保守回退为进攻。
func HandlerFor(intent model.MarchIntent) IntentHandler {
	if h, ok := intentHandlers[intent]; ok {
		return h
	}
	return combatIntent{intent: model.MarchIntentAttack}
}

// IntentOf 兼容未写入 Intent 的存量 March，按旧 Purpose 推导。
func IntentOf(march *model.March) model.MarchIntent {
	if march == nil {
		return model.MarchIntentUnspecified
	}
	if march.Intent != model.MarchIntentUnspecified {
		return march.Intent
	}
	return model.IntentFromPurpose(march.Purpose)
}

// SameTileOwner 判断角色或公会是否已拥有目标地块。
func SameTileOwner(tile *model.Tile, roleID, guildID int64) bool {
	if tile == nil {
		return false
	}
	return tile.OwnerRoleID == roleID || (guildID != 0 && tile.OwnerGuildID == guildID)
}

// ValidateOwnedTarget 校验驻防/撤退类 Intent 必须指向己方地块。
func ValidateOwnedTarget(tile *model.Tile, roleID, guildID int64) error {
	if tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	if !SameTileOwner(tile, roleID, guildID) {
		return fmt.Errorf("target not owned")
	}
	return nil
}
