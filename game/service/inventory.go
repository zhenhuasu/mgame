package service

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

type InventoryService struct {
	store  repo.InventoryStore
	engine *ItemEngine
}

func NewInventoryService(store repo.InventoryStore) *InventoryService {
	return &InventoryService{store: store}
}

func (s *InventoryService) SetEngine(e *ItemEngine) { s.engine = e }

func (s *InventoryService) List(role *model.Role) ([]ItemView, []CurrencyView) {
	items := make([]ItemView, 0, len(role.Items))
	for _, it := range role.Items {
		if it.Count <= 0 {
			continue
		}
		def := &datapb.Item{Id: it.ItemID}
		if s.engine != nil {
			if d, ok := s.engine.Def(it.ItemID); ok {
				def = d
			}
		}
		items = append(items, ItemView{Def: def, Count: it.Count})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Def.Id < items[j].Def.Id })

	currencies := make([]CurrencyView, 0, len(role.Currencies))
	for _, c := range role.Currencies {
		if c.Count > 0 {
			currencies = append(currencies, CurrencyView{CurrencyID: c.CurrencyID, Count: c.Count})
		}
	}
	sort.Slice(currencies, func(i, j int) bool { return currencies[i].CurrencyID < currencies[j].CurrencyID })
	return items, currencies
}

func (s *InventoryService) Add(ctx context.Context, role *model.Role, kind model.GoodsKind, id, count int64) error {
	if count <= 0 {
		return fmt.Errorf("goods count must be > 0")
	}
	return s.change(ctx, role, kind, id, count)
}

func (s *InventoryService) Remove(ctx context.Context, role *model.Role, kind model.GoodsKind, id, count int64) error {
	if count <= 0 {
		return fmt.Errorf("goods count must be > 0")
	}
	return s.change(ctx, role, kind, id, -count)
}

func (s *InventoryService) change(ctx context.Context, role *model.Role, kind model.GoodsKind, id, delta int64) error {
	if delta == 0 {
		return fmt.Errorf("goods count must not be 0")
	}
	prevItems, prevCurrencies := cloneInventory(role)
	if err := applyGoods(role, kind, id, delta); err != nil {
		return err
	}
	if err := s.store.UpdateRoleInventory(ctx, role); err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		return err
	}
	return nil
}

func (s *InventoryService) Use(ctx context.Context, uid int64, role *model.Role, itemID, count int64) (ItemUseResult, error) {
	if s.engine == nil {
		return ItemUseResult{}, fmt.Errorf("item system disabled")
	}
	if count <= 0 {
		count = 1
	}
	def, ok := s.engine.Def(itemID)
	if !ok {
		return ItemUseResult{}, ErrItemUnknown
	}
	if !def.Usable {
		return ItemUseResult{}, ErrItemNotUsable
	}
	effect, ok := s.engine.Effect(gamedata.ItemEffectType(def.EffectType))
	if !ok {
		return ItemUseResult{}, fmt.Errorf("item %d effect %q unavailable", itemID, def.EffectType)
	}

	prevItems, prevCurrencies := cloneInventory(role)
	if err := applyGoods(role, model.GoodsItem, itemID, -count); err != nil {
		return ItemUseResult{}, err
	}
	if err := s.store.UpdateRoleInventory(ctx, role); err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		return ItemUseResult{}, err
	}

	res, err := effect.Apply(ctx, uid, def.EffectValue, count)
	if err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		if rerr := s.store.UpdateRoleInventory(ctx, role); rerr != nil {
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

func (s *InventoryService) Grant(ctx context.Context, role *model.Role, rewards []model.TaskReward) error {
	if len(rewards) == 0 {
		return nil
	}
	prevItems, prevCurrencies := cloneInventory(role)
	for _, r := range rewards {
		switch r.Type {
		case model.RewardTypeItem:
			if s.engine == nil || !s.engine.Has(r.ID) {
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
	if err := s.store.UpdateRoleInventory(ctx, role); err != nil {
		role.Items, role.Currencies = prevItems, prevCurrencies
		return err
	}
	return nil
}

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
