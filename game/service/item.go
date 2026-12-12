package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

// 道具/货币业务错误
var (
	ErrItemUnknown    = errors.New("item not found")
	ErrItemNotUsable  = errors.New("item not usable")
	ErrGoodsNotEnough = errors.New("goods not enough")
	ErrGoodsKind      = errors.New("invalid goods kind")
)

// ItemEffectResult 使用效果结果
type ItemEffectResult struct {
	GainedExp int64
	NewLevel  int32
}

// ItemEffect 道具使用效果（可扩展：exp/add_goods/buff 等）
type ItemEffect interface {
	Type() gamedata.ItemEffectType
	Apply(ctx context.Context, uid int64, value, count int64) (ItemEffectResult, error)
}

// ExpGainer 经验发放函数（UserManager.GainExp 的方法值）
type ExpGainer func(ctx context.Context, uid int64, amount int64) (*model.Role, int, error)

type expItemEffect struct {
	gain ExpGainer
}

// NewExpItemEffect 经验效果：每次使用获得 value*count 经验（走 GainExp 可升级）
func NewExpItemEffect(gain ExpGainer) ItemEffect {
	return &expItemEffect{gain: gain}
}

func (e *expItemEffect) Type() gamedata.ItemEffectType { return gamedata.ItemEffectTypeExp }

func (e *expItemEffect) Apply(ctx context.Context, uid int64, value, count int64) (ItemEffectResult, error) {
	if value <= 0 || count <= 0 {
		return ItemEffectResult{}, fmt.Errorf("invalid exp effect value=%d count=%d", value, count)
	}
	if value > math.MaxInt64/count {
		return ItemEffectResult{}, fmt.Errorf("exp effect overflow value=%d count=%d", value, count)
	}
	total := value * count
	role, _, err := e.gain(ctx, uid, total)
	if err != nil {
		return ItemEffectResult{}, err
	}
	return ItemEffectResult{GainedExp: total, NewLevel: role.Level}, nil
}

// ItemEngine 道具规则引擎（纯计算，不碰 IO）
type ItemEngine struct {
	defs    map[int64]*datapb.Item
	order   []int64
	effects map[gamedata.ItemEffectType]ItemEffect
}

// NewItemEngine 校验道具表并注册使用效果；数据非法时返回 error
func NewItemEngine(defs []*datapb.Item, effects ...ItemEffect) (*ItemEngine, error) {
	e := &ItemEngine{
		defs:    make(map[int64]*datapb.Item, len(defs)),
		order:   make([]int64, 0, len(defs)),
		effects: make(map[gamedata.ItemEffectType]ItemEffect, len(effects)),
	}
	for _, eff := range effects {
		if eff == nil || eff.Type() == "" {
			return nil, fmt.Errorf("item effect type required")
		}
		if _, dup := e.effects[eff.Type()]; dup {
			return nil, fmt.Errorf("duplicate item effect type %q", eff.Type())
		}
		e.effects[eff.Type()] = eff
	}
	for _, def := range defs {
		if def.Id <= 0 {
			return nil, fmt.Errorf("item id must be > 0")
		}
		if _, dup := e.defs[def.Id]; dup {
			return nil, fmt.Errorf("duplicate item id %d", def.Id)
		}
		if def.Usable {
			effectType := gamedata.ItemEffectType(def.EffectType)
			if effectType == "" {
				return nil, fmt.Errorf("item %d effect type required", def.Id)
			}
			if _, ok := e.effects[effectType]; !ok {
				return nil, fmt.Errorf("item %d unsupported effect type %q", def.Id, def.EffectType)
			}
			if def.EffectValue <= 0 {
				return nil, fmt.Errorf("item %d effect value must be > 0", def.Id)
			}
		}
		e.defs[def.Id] = def
		e.order = append(e.order, def.Id)
	}
	return e, nil
}

// Def 按 ID 取道具定义
func (e *ItemEngine) Def(id int64) (*datapb.Item, bool) {
	def, ok := e.defs[id]
	return def, ok
}

// Has 道具是否在配置表中
func (e *ItemEngine) Has(id int64) bool {
	_, ok := e.defs[id]
	return ok
}

// Defs 按配置顺序返回全部道具定义
func (e *ItemEngine) Defs() []*datapb.Item {
	out := make([]*datapb.Item, 0, len(e.order))
	for _, id := range e.order {
		out = append(out, e.defs[id])
	}
	return out
}

// Effect 按类型取使用效果
func (e *ItemEngine) Effect(t gamedata.ItemEffectType) (ItemEffect, bool) {
	eff, ok := e.effects[t]
	return eff, ok
}

// ItemView 道具定义 + 持有数量（回包用）
type ItemView struct {
	Def   *datapb.Item
	Count int64
}

// CurrencyView 货币持有量（回包用）
type CurrencyView struct {
	CurrencyID int64
	Count      int64
}

// ItemUseResult 使用道具结果
type ItemUseResult struct {
	ItemID    int64
	Remaining int64
	GainedExp int64
	NewLevel  int32
}

func (m *UserManager) SetItemEngine(e *ItemEngine) {
	m.itemEngine = e
	m.inventory.SetEngine(e)
}

func (m *UserManager) ListItems(ctx context.Context, uid int64) ([]ItemView, []CurrencyView, error) {
	role, ok := m.OnlineRole(uid)
	if !ok {
		return nil, nil, repo.ErrNotOnline
	}
	items, currencies := m.inventory.List(role)
	return items, currencies, nil
}

func (m *UserManager) AddGoods(ctx context.Context, uid int64, kind model.GoodsKind, id, count int64) error {
	role, ok := m.OnlineRole(uid)
	if !ok {
		return repo.ErrNotOnline
	}
	return m.inventory.Add(ctx, role, kind, id, count)
}

func (m *UserManager) RemoveGoods(ctx context.Context, uid int64, kind model.GoodsKind, id, count int64) error {
	role, ok := m.OnlineRole(uid)
	if !ok {
		return repo.ErrNotOnline
	}
	return m.inventory.Remove(ctx, role, kind, id, count)
}

func (m *UserManager) UseItem(ctx context.Context, uid int64, itemID, count int64) (ItemUseResult, error) {
	role, ok := m.OnlineRole(uid)
	if !ok {
		return ItemUseResult{}, repo.ErrNotOnline
	}
	return m.inventory.Use(ctx, uid, role, itemID, count)
}

func (m *UserManager) GrantGoods(ctx context.Context, uid int64, rewards []model.TaskReward) error {
	role, ok := m.OnlineRole(uid)
	if !ok {
		return repo.ErrNotOnline
	}
	return m.inventory.Grant(ctx, role, rewards)
}

func (m *UserManager) GrantTaskReward(ctx context.Context, uid int64, role *model.Role,
	_ *datapb.Task, rewards []model.TaskReward) error {
	return m.inventory.Grant(ctx, role, rewards)
}

// GrantPayRewards 支付订单发货：按订单号幂等，奖励与 pay_orders 一次持久化。
// 返回 already=true 表示该订单此前已发货。
func (m *UserManager) GrantPayRewards(ctx context.Context, uid, roleID, orderID int64, rewards []model.TaskReward) (bool, error) {
	ou, ok := m.online.Get(uid)
	if !ok || ou.User.OnlineRole == nil {
		return false, repo.ErrNotOnline
	}
	role := ou.User.OnlineRole
	if role.ID != roleID {
		return false, fmt.Errorf("role %d not online", roleID)
	}
	key := strconv.FormatInt(orderID, 10)
	for _, id := range role.PayOrders {
		if id == key {
			return true, nil
		}
	}
	before := append([]string(nil), role.PayOrders...)
	role.PayOrders = append(role.PayOrders, key)
	if err := m.inventory.Grant(ctx, role, rewards); err != nil {
		role.PayOrders = before
		return false, err
	}
	return false, nil
}
