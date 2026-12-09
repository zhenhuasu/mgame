package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
	"github.com/zhenhuasu/mgame/gamedata"
)

// 道具/货币业务错误
var (
	ErrItemUnknown    = errors.New("item not found")
	ErrItemNotUsable  = errors.New("item not usable")
	ErrGoodsNotEnough = errors.New("goods not enough")
	ErrGoodsKind      = errors.New("invalid goods kind")
)

// ItemDef 道具定义（由 items.pb 转换而来）
type ItemDef struct {
	ID          int64
	Name        string
	Desc        string
	Type        gamedata.ItemType // 分类：consumable/material/...
	Usable      bool
	EffectType  gamedata.ItemEffectType // 使用效果类型（V1: exp）
	EffectValue int64                   // 单次使用效果值（exp 为经验量）
}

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
	defs    map[int64]ItemDef
	order   []int64
	effects map[gamedata.ItemEffectType]ItemEffect
}

// NewItemEngine 校验道具表并注册使用效果；数据非法时返回 error
func NewItemEngine(defs []ItemDef, effects ...ItemEffect) (*ItemEngine, error) {
	e := &ItemEngine{
		defs:    make(map[int64]ItemDef, len(defs)),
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
		if def.ID <= 0 {
			return nil, fmt.Errorf("item id must be > 0")
		}
		if _, dup := e.defs[def.ID]; dup {
			return nil, fmt.Errorf("duplicate item id %d", def.ID)
		}
		if def.Usable {
			if def.EffectType == "" {
				return nil, fmt.Errorf("item %d effect type required", def.ID)
			}
			if _, ok := e.effects[def.EffectType]; !ok {
				return nil, fmt.Errorf("item %d unsupported effect type %q", def.ID, def.EffectType)
			}
			if def.EffectValue <= 0 {
				return nil, fmt.Errorf("item %d effect value must be > 0", def.ID)
			}
		}
		e.defs[def.ID] = def
		e.order = append(e.order, def.ID)
	}
	return e, nil
}

// Def 按 ID 取道具定义
func (e *ItemEngine) Def(id int64) (ItemDef, bool) {
	def, ok := e.defs[id]
	return def, ok
}

// Has 道具是否在配置表中
func (e *ItemEngine) Has(id int64) bool {
	_, ok := e.defs[id]
	return ok
}

// Defs 按配置顺序返回全部道具定义
func (e *ItemEngine) Defs() []ItemDef {
	out := make([]ItemDef, 0, len(e.order))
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
	Def   ItemDef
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

// SetItemEngine 注入道具引擎（nil = 不启用道具系统）
func (m *UserManager) SetItemEngine(e *ItemEngine) { m.itemEngine = e }

// ListItems 返回在线角色的道具与货币（按 ID 升序）
func (m *UserManager) ListItems(ctx context.Context, uid int64) ([]ItemView, []CurrencyView, error) {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return nil, nil, repo.ErrNotOnline
	}
	role := ou.User.OnlineRole

	items := make([]ItemView, 0, len(role.Items))
	for _, it := range role.Items {
		if it.Count <= 0 {
			continue
		}
		def := ItemDef{ID: it.ItemID}
		if m.itemEngine != nil {
			if d, ok := m.itemEngine.Def(it.ItemID); ok {
				def = d
			}
		}
		items = append(items, ItemView{Def: def, Count: it.Count})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Def.ID < items[j].Def.ID })

	currencies := make([]CurrencyView, 0, len(role.Currencies))
	for _, c := range role.Currencies {
		if c.Count > 0 {
			currencies = append(currencies, CurrencyView{CurrencyID: c.CurrencyID, Count: c.Count})
		}
	}
	sort.Slice(currencies, func(i, j int) bool { return currencies[i].CurrencyID < currencies[j].CurrencyID })
	return items, currencies, nil
}

// AddGoods 增加道具/货币（服务端内部接口，如任务奖励）
func (m *UserManager) AddGoods(ctx context.Context, uid int64, kind model.GoodsKind, id, count int64) error {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return repo.ErrNotOnline
	}
	if count <= 0 {
		return fmt.Errorf("goods count must be > 0")
	}
	return m.changeGoods(ctx, ou.User.OnlineRole, kind, id, count)
}

// RemoveGoods 扣减道具/货币（服务端内部接口）
func (m *UserManager) RemoveGoods(ctx context.Context, uid int64, kind model.GoodsKind, id, count int64) error {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return repo.ErrNotOnline
	}
	if count <= 0 {
		return fmt.Errorf("goods count must be > 0")
	}
	return m.changeGoods(ctx, ou.User.OnlineRole, kind, id, -count)
}

// changeGoods 增减并持久化；失败回滚内存
func (m *UserManager) changeGoods(ctx context.Context, role *model.Role, kind model.GoodsKind, id, delta int64) error {
	if delta == 0 {
		return fmt.Errorf("goods count must not be 0")
	}
	prevItems, prevCurrencies := cloneInventory(role)
	if err := applyGoods(role, kind, id, delta); err != nil {
		return err
	}
	if err := m.repo.UpdateRoleInventory(ctx, role); err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		return err
	}
	return nil
}

// UseItem 使用道具：扣减 → 持久化 → 执行效果（失败回补库存）
func (m *UserManager) UseItem(ctx context.Context, uid int64, itemID, count int64) (ItemUseResult, error) {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return ItemUseResult{}, repo.ErrNotOnline
	}
	if m.itemEngine == nil {
		return ItemUseResult{}, fmt.Errorf("item system disabled")
	}
	if count <= 0 {
		count = 1
	}
	def, ok := m.itemEngine.Def(itemID)
	if !ok {
		return ItemUseResult{}, ErrItemUnknown
	}
	if !def.Usable {
		return ItemUseResult{}, ErrItemNotUsable
	}
	effect, ok := m.itemEngine.Effect(def.EffectType)
	if !ok {
		return ItemUseResult{}, fmt.Errorf("item %d effect %q unavailable", itemID, def.EffectType)
	}

	role := ou.User.OnlineRole
	prevItems, prevCurrencies := cloneInventory(role)
	if err := applyGoods(role, model.GoodsItem, itemID, -count); err != nil {
		return ItemUseResult{}, err
	}
	if err := m.repo.UpdateRoleInventory(ctx, role); err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		return ItemUseResult{}, err
	}

	res, err := effect.Apply(ctx, uid, def.EffectValue, count)
	if err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		if rerr := m.repo.UpdateRoleInventory(ctx, role); rerr != nil {
			log.Errorf("rollback item %d uid=%d: %v", itemID, uid, rerr)
		}
		return ItemUseResult{}, err
	}

	return ItemUseResult{
		ItemID:    itemID,
		Remaining: itemCount(role, itemID),
		GainedExp: res.GainedExp,
		NewLevel:  res.NewLevel,
	}, nil
}

// GrantGoods 给在线角色批量发放道具/货币（如邮件附件），一次持久化，失败整体回滚
func (m *UserManager) GrantGoods(ctx context.Context, uid int64, rewards []model.TaskReward) error {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return repo.ErrNotOnline
	}
	return m.grantGoodsToRole(ctx, ou.User.OnlineRole, rewards)
}

// GrantTaskReward 实现 TaskRewardGranter：按奖励列表批量入库（一次持久化）
func (m *UserManager) GrantTaskReward(ctx context.Context, uid int64, role *model.Role,
	_ TaskDef, rewards []model.TaskReward) error {
	return m.grantGoodsToRole(ctx, role, rewards)
}

func (m *UserManager) grantGoodsToRole(ctx context.Context, role *model.Role, rewards []model.TaskReward) error {
	if len(rewards) == 0 {
		return nil
	}
	prevItems, prevCurrencies := cloneInventory(role)
	for _, r := range rewards {
		switch r.Type {
		case model.RewardTypeItem:
			if m.itemEngine == nil || !m.itemEngine.Has(r.ID) {
				role.Items, role.Currencies = prevItems, prevCurrencies
				return fmt.Errorf("reward item %d not found", r.ID)
			}
			if r.Count <= 0 {
				role.Items, role.Currencies = prevItems, prevCurrencies
				return fmt.Errorf("reward item %d count must be > 0", r.ID)
			}
			if err := applyGoods(role, model.GoodsItem, r.ID, r.Count); err != nil {
				role.Items, role.Currencies = prevItems, prevCurrencies
				return err
			}
		case model.RewardTypeCurrency:
			if r.Count <= 0 {
				role.Items, role.Currencies = prevItems, prevCurrencies
				return fmt.Errorf("reward currency %d count must be > 0", r.ID)
			}
			if err := applyGoods(role, model.GoodsCurrency, r.ID, r.Count); err != nil {
				role.Items, role.Currencies = prevItems, prevCurrencies
				return err
			}
		default:
			role.Items, role.Currencies = prevItems, prevCurrencies
			return ErrGoodsKind
		}
	}
	if err := m.repo.UpdateRoleInventory(ctx, role); err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		return err
	}
	return nil
}

// applyGoods 在角色库存上增减（delta 可正可负），不做持久化
func applyGoods(role *model.Role, kind model.GoodsKind, id, delta int64) error {
	switch kind {
	case model.GoodsItem:
		return applyRoleItem(role, id, delta)
	case model.GoodsCurrency:
		return applyRoleCurrency(role, id, delta)
	default:
		return ErrGoodsKind
	}
}

func applyRoleItem(role *model.Role, id, delta int64) error {
	for i := range role.Items {
		if role.Items[i].ItemID != id {
			continue
		}
		next := role.Items[i].Count + delta
		if delta > 0 && role.Items[i].Count > math.MaxInt64-delta {
			return fmt.Errorf("item %d count overflow", id)
		}
		if next < 0 {
			return ErrGoodsNotEnough
		}
		if next == 0 {
			role.Items = append(role.Items[:i], role.Items[i+1:]...)
			return nil
		}
		role.Items[i].Count = next
		return nil
	}
	if delta < 0 {
		return ErrGoodsNotEnough
	}
	if delta == 0 {
		return fmt.Errorf("goods count must not be 0")
	}
	role.Items = append(role.Items, model.RoleItem{ItemID: id, Count: delta})
	return nil
}

func applyRoleCurrency(role *model.Role, id, delta int64) error {
	for i := range role.Currencies {
		if role.Currencies[i].CurrencyID != id {
			continue
		}
		next := role.Currencies[i].Count + delta
		if delta > 0 && role.Currencies[i].Count > math.MaxInt64-delta {
			return fmt.Errorf("currency %d count overflow", id)
		}
		if next < 0 {
			return ErrGoodsNotEnough
		}
		if next == 0 {
			role.Currencies = append(role.Currencies[:i], role.Currencies[i+1:]...)
			return nil
		}
		role.Currencies[i].Count = next
		return nil
	}
	if delta < 0 {
		return ErrGoodsNotEnough
	}
	if delta == 0 {
		return fmt.Errorf("goods count must not be 0")
	}
	role.Currencies = append(role.Currencies, model.RoleCurrency{CurrencyID: id, Count: delta})
	return nil
}

func cloneInventory(role *model.Role) ([]model.RoleItem, []model.RoleCurrency) {
	items := make([]model.RoleItem, len(role.Items))
	copy(items, role.Items)
	currencies := make([]model.RoleCurrency, len(role.Currencies))
	copy(currencies, role.Currencies)
	return items, currencies
}

func itemCount(role *model.Role, itemID int64) int64 {
	for _, it := range role.Items {
		if it.ItemID == itemID {
			return it.Count
		}
	}
	return 0
}

// GrantPayRewards 支付订单发货：按订单号幂等，奖励与 pay_orders 一次持久化。
// 返回 already=true 表示该订单此前已发货。
func (m *UserManager) GrantPayRewards(ctx context.Context, uid, roleID, orderID int64, rewards []model.TaskReward) (bool, error) {
	ou, ok := m.users[uid]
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
	if err := m.grantGoodsToRole(ctx, role, rewards); err != nil {
		role.PayOrders = before
		return false, err
	}
	return false, nil
}
