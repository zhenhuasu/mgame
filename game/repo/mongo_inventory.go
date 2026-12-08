package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/game/model"
)

// UpdateRoleInventory 仅更新内嵌道具与货币（不触碰成长/任务字段）
func (r *mongoRepo) UpdateRoleInventory(ctx context.Context, role *model.Role) error {
	items := make([]roleItemDoc, 0, len(role.Items))
	for _, it := range role.Items {
		items = append(items, roleItemDoc{ItemID: it.ItemID, Count: it.Count})
	}
	currencies := make([]roleCurrencyDoc, 0, len(role.Currencies))
	for _, c := range role.Currencies {
		currencies = append(currencies, roleCurrencyDoc{CurrencyID: c.CurrencyID, Count: c.Count})
	}
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{
			"items":      items,
			"currencies": currencies,
			"pay_orders": role.PayOrders,
			"updated_at": time.Now(),
		}},
	)
	if err != nil {
		return fmt.Errorf("update role inventory %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}
