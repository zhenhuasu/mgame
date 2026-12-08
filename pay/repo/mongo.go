package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	coreredis "github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/pay/model"
)

const (
	orderCollection = "pay_orders"
	seqKey          = "mgame:pay:order:id"
)

type Repo struct {
	db     *mongodrv.Database
	orders *mongodrv.Collection
	kv     *coreredis.Client
}

// NewMongo 创建仓储。
func NewMongo(db *mongodrv.Database, kv *coreredis.Client) *Repo {
	return &Repo{db: db, orders: db.Collection(orderCollection), kv: kv}
}

var _ OrderRepo = (*Repo)(nil)

// NextOrderID 全局订单号。
func (r *Repo) NextOrderID(ctx context.Context) (int64, error) {
	return r.kv.Incr(ctx, seqKey, 1)
}

// Create 插入订单。
func (r *Repo) Create(ctx context.Context, o *model.Order) error {
	if o.ReceiptHash != "" {
		// 保留字段，避免调用方误用明文收据。
		sum := sha256.Sum256([]byte(o.ReceiptHash))
		o.ReceiptHash = hex.EncodeToString(sum[:])
	}
	return dbmongo.Insert(ctx, r.orders, o)
}

// Get 按订单号读取。
func (r *Repo) Get(ctx context.Context, orderID int64) (*model.Order, bool, error) {
	o, ok, err := dbmongo.Get[model.Order](ctx, r.orders, bson.M{"order_id": orderID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &o, true, nil
}

// GetByTransaction 按平台交易号/原交易号读取。
func (r *Repo) GetByTransaction(ctx context.Context, platform, transactionID string) (*model.Order, bool, error) {
	filter := bson.M{
		"platform": platform,
		"$or": []bson.M{
			{"provider_transaction_id": transactionID},
			{"original_transaction_id": transactionID},
		},
	}
	o, ok, err := dbmongo.Get[model.Order](ctx, r.orders, filter)
	if err != nil || !ok {
		return nil, ok, err
	}
	return &o, true, nil
}

// GetByClientOrder 按客户端幂等号读取。
func (r *Repo) GetByClientOrder(ctx context.Context, uid int64, productID, clientOrderID string) (*model.Order, bool, error) {
	if clientOrderID == "" {
		return nil, false, nil
	}
	o, ok, err := dbmongo.Get[model.Order](ctx, r.orders, bson.M{
		"uid": uid, "product_id": productID, "client_order_id": clientOrderID,
	})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &o, true, nil
}

// MarkPaid 原子把 pending/expired 订单标为已支付；已支付时原样返回。
func (r *Repo) MarkPaid(ctx context.Context, orderID int64, txn, original, purchaseToken, environment string, now time.Time) (*model.Order, error) {
	res, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": bson.M{"$in": []model.OrderStatus{model.StatusPending, model.StatusExpired}}},
		bson.M{"$set": bson.M{
			"status":                  model.StatusPaid,
			"provider_transaction_id": txn,
			"original_transaction_id": original,
			"purchase_token":          purchaseToken,
			"environment":             environment,
			"paid_at":                 now,
			"updated_at":              now,
			"next_retry_at":           now,
			"last_error":              "",
		}},
	)
	if err != nil {
		return nil, err
	}
	o, ok, err := r.Get(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrOrderNotFound
	}
	if res.MatchedCount == 0 {
		if o.Status == model.StatusPaid || o.Status == model.StatusDelivering || o.Status == model.StatusDelivered {
			return o, nil
		}
		return o, ErrOrderState
	}
	return o, nil
}

// MarkDelivering 原子认领发货。
func (r *Repo) MarkDelivering(ctx context.Context, orderID int64, now time.Time) (*model.Order, error) {
	res, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": model.StatusPaid},
		bson.M{"$set": bson.M{"status": model.StatusDelivering, "updated_at": now, "next_retry_at": nil},
			"$inc": bson.M{"deliver_attempts": 1}},
	)
	if err != nil {
		return nil, err
	}
	o, ok, err := r.Get(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrOrderNotFound
	}
	if res.MatchedCount == 0 {
		return o, ErrOrderState
	}
	return o, nil
}

// MarkDelivered 标记已发货。
func (r *Repo) MarkDelivered(ctx context.Context, orderID int64, now time.Time) error {
	res, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": bson.M{"$in": []model.OrderStatus{model.StatusPaid, model.StatusDelivering}}},
		bson.M{"$set": bson.M{"status": model.StatusDelivered, "delivered_at": now, "updated_at": now, "next_retry_at": nil, "last_error": ""}},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrOrderState
	}
	return nil
}

// MarkDeliveryFailure 发货失败回到 paid，等待重试。
func (r *Repo) MarkDeliveryFailure(ctx context.Context, orderID int64, reason string, nextRetry time.Time, now time.Time) error {
	_, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": model.StatusDelivering},
		bson.M{"$set": bson.M{
			"status":        model.StatusPaid,
			"last_error":    reason,
			"next_retry_at": nextRetry,
			"updated_at":    now,
		}},
	)
	if err != nil {
		return fmt.Errorf("mark delivery failure %d: %w", orderID, err)
	}
	return nil
}

// MarkRefunded 标记退款/撤销。
func (r *Repo) MarkRefunded(ctx context.Context, orderID int64, revoked bool, now time.Time) error {
	status := model.StatusRefunded
	if revoked {
		status = model.StatusRevoked
	}
	_, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": bson.M{"$nin": []model.OrderStatus{model.StatusRefunded, model.StatusRevoked}}},
		bson.M{"$set": bson.M{"status": status, "updated_at": now}},
	)
	if err != nil {
		return fmt.Errorf("mark refunded %d: %w", orderID, err)
	}
	return nil
}

// ExpirePending 关闭过期未支付订单。
func (r *Repo) ExpirePending(ctx context.Context, now time.Time) (int64, error) {
	res, err := dbmongo.UpdateMany(ctx, r.orders,
		bson.M{"status": model.StatusPending, "expire_at": bson.M{"$lte": now}},
		bson.M{"$set": bson.M{"status": model.StatusExpired, "updated_at": now}},
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// ListRetry 取待重试发货订单。
func (r *Repo) ListRetry(ctx context.Context, now time.Time, limit int) ([]model.Order, error) {
	if limit <= 0 {
		limit = 100
	}
	return dbmongo.Find[model.Order](ctx, r.orders,
		bson.M{"status": model.StatusPaid, "next_retry_at": bson.M{"$lte": now}},
		bsonMongoFindLimit(limit),
	)
}
