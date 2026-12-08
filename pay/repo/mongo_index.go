package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
)

// EnsureIndexes 创建订单索引。
func (r *Repo) EnsureIndexes(ctx context.Context) error {
	return dbmongo.Ensure(ctx, r.orders, []mongodrv.IndexModel{
		{
			Keys:    bson.D{{Key: "order_id", Value: 1}},
			Options: options.Index().SetName("pay_order_id_uq").SetUnique(true),
		},
		{
			Keys: bson.D{{Key: "platform", Value: 1}, {Key: "provider_transaction_id", Value: 1}},
			Options: options.Index().SetName("pay_provider_txn_uq").SetUnique(true).
				SetPartialFilterExpression(bson.M{"provider_transaction_id": bson.M{"$gt": ""}}),
		},
		{
			Keys: bson.D{{Key: "platform", Value: 1}, {Key: "purchase_token", Value: 1}},
			Options: options.Index().SetName("pay_purchase_token_uq").SetUnique(true).
				SetPartialFilterExpression(bson.M{"purchase_token": bson.M{"$gt": ""}}),
		},
		{
			Keys: bson.D{{Key: "uid", Value: 1}, {Key: "product_id", Value: 1}, {Key: "client_order_id", Value: 1}},
			Options: options.Index().SetName("pay_client_order_uq").SetUnique(true).
				SetPartialFilterExpression(bson.M{"client_order_id": bson.M{"$gt": ""}}),
		},
		{
			Keys:    bson.D{{Key: "status", Value: 1}, {Key: "next_retry_at", Value: 1}},
			Options: options.Index().SetName("pay_delivery_retry"),
		},
		{
			Keys:    bson.D{{Key: "status", Value: 1}, {Key: "expire_at", Value: 1}},
			Options: options.Index().SetName("pay_pending_expire"),
		},
	}...)
}
