package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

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

// GetByProviderTransaction 按渠道真实交易号精确读取。
// 该查询只命中 provider_transaction_id，不做原交易号回退，避免订阅续期串单。
func (r *Repo) GetByProviderTransaction(ctx context.Context, platform, transactionID string) (*model.Order, bool, error) {
	if transactionID == "" {
		return nil, false, nil
	}
	o, ok, err := dbmongo.Get[model.Order](ctx, r.orders, bson.M{
		"platform": platform, "provider_transaction_id": transactionID,
	})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &o, true, nil
}

// GetByOriginalTransactionLatest 按原交易号读取最新一笔订单。
// 订阅续期会产生多条订单，因此该查询按 created_at 倒序取最新；
// 仅用于缺失 transactionId 的旧通知兜底，调用方必须记录告警。
func (r *Repo) GetByOriginalTransactionLatest(ctx context.Context, platform, originalID string) (*model.Order, bool, error) {
	if originalID == "" {
		return nil, false, nil
	}
	o, ok, err := dbmongo.Get[model.Order](ctx, r.orders, bson.M{
		"platform": platform, "original_transaction_id": originalID,
	}, options.FindOne().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil || !ok {
		return nil, ok, err
	}
	return &o, true, nil
}

// BackfillDeliveryLeases 为升级前已处于 delivering 但缺少租约的订单补租约。
// 这些订单在进程重启后本来就会丢失内存 attempt，补当前时间后由首轮对账回收。
func (r *Repo) BackfillDeliveryLeases(ctx context.Context, now time.Time) (int64, error) {
	res, err := dbmongo.UpdateMany(ctx, r.orders,
		bson.M{
			"status": model.StatusDelivering,
			"$or": []bson.M{
				{"lease_until": bson.M{"$exists": false}},
				{"lease_until": nil},
			},
		},
		bson.M{"$set": bson.M{"lease_until": now, "updated_at": now}},
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// GetByClientOrder 按客户端幂等号读取。
func (r *Repo) GetByClientOrder(ctx context.Context, uid, productID int64, clientOrderID string) (*model.Order, bool, error) {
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

// MarkDelivering 原子认领发货，并写入租约与尝试次数。
// 使用 FindOneAndUpdate 一次返回更新后的订单，避免锁内或高并发下的二次读取。
func (r *Repo) MarkDelivering(ctx context.Context, orderID int64, now, leaseUntil time.Time) (*model.Order, error) {
	var doc model.Order
	err := r.orders.FindOneAndUpdate(ctx,
		bson.M{"order_id": orderID, "status": model.StatusPaid},
		bson.M{
			"$set": bson.M{
				"status":      model.StatusDelivering,
				"lease_until": leaseUntil,
				"updated_at":  now,
			},
			"$unset": bson.M{"next_retry_at": ""},
			"$inc":   bson.M{"deliver_attempts": 1},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&doc)
	if err == nil {
		return &doc, nil
	}
	if err != mongodrv.ErrNoDocuments {
		return nil, fmt.Errorf("mongo %s: mark delivering %d: %w", r.orders.Name(), orderID, err)
	}
	o, ok, gerr := r.Get(ctx, orderID)
	if gerr != nil {
		return nil, gerr
	}
	if !ok {
		return nil, ErrOrderNotFound
	}
	return o, ErrOrderState
}

// MarkDelivered 标记已发货。
// 允许 paid -> delivered：租约回收后迟到 ACK 仍可能代表 game 已完成发货。
// 已退款/撤销/耗尽等状态不会被覆盖，未命中返回 ErrOrderState。
func (r *Repo) MarkDelivered(ctx context.Context, orderID int64, now time.Time) error {
	res, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": bson.M{"$in": []model.OrderStatus{model.StatusPaid, model.StatusDelivering}}},
		bson.M{
			"$set": bson.M{
				"status":       model.StatusDelivered,
				"delivered_at": now,
				"updated_at":   now,
				"last_error":   "",
			},
			"$unset": bson.M{"lease_until": "", "next_retry_at": ""},
		},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrOrderState
	}
	return nil
}

// MarkDeliveryFailure 发货失败回到 paid，等待重试；清空租约避免被对账重复处理。
// 未命中表示订单已被其它路径推进（如迟到 ACK、退款），调用方应按已处理对待。
func (r *Repo) MarkDeliveryFailure(ctx context.Context, orderID int64, reason string, nextRetry time.Time, now time.Time) error {
	res, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": model.StatusDelivering},
		bson.M{
			"$set": bson.M{
				"status":        model.StatusPaid,
				"last_error":    reason,
				"next_retry_at": nextRetry,
				"updated_at":    now,
			},
			"$unset": bson.M{"lease_until": ""},
		},
	)
	if err != nil {
		return fmt.Errorf("mark delivery failure %d: %w", orderID, err)
	}
	if res.MatchedCount == 0 {
		return ErrOrderState
	}
	return nil
}

// MarkExhausted 把达到最大尝试次数的 paid 订单迁移到 delivery_failed 终态。
// 迁移后订单不再进入 ListRetry，避免长期占用扫描批次并触发人工告警。
func (r *Repo) MarkExhausted(ctx context.Context, maxAttempts int, now time.Time) (int64, error) {
	if maxAttempts <= 0 {
		maxAttempts = 1
	}
	res, err := dbmongo.UpdateMany(ctx, r.orders,
		bson.M{
			"status":           model.StatusPaid,
			"deliver_attempts": bson.M{"$gte": maxAttempts},
		},
		bson.M{
			"$set": bson.M{
				"status":     model.StatusDeliveryFailed,
				"last_error": "delivery attempts exhausted",
				"updated_at": now,
			},
			"$unset": bson.M{"lease_until": "", "next_retry_at": ""},
		},
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// MarkRefunded 标记退款/撤销。
func (r *Repo) MarkRefunded(ctx context.Context, orderID int64, revoked bool, now time.Time) error {
	status := model.StatusRefunded
	if revoked {
		status = model.StatusRevoked
	}
	_, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{"order_id": orderID, "status": bson.M{"$nin": []model.OrderStatus{model.StatusRefunded, model.StatusRevoked}}},
		bson.M{
			"$set":   bson.M{"status": status, "updated_at": now},
			"$unset": bson.M{"lease_until": "", "next_retry_at": ""},
		},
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

// ListStaleDelivering 取租约过期的 delivering 订单，按租约时间升序。
func (r *Repo) ListStaleDelivering(ctx context.Context, now time.Time, limit int) ([]model.Order, error) {
	if limit <= 0 {
		limit = 100
	}
	return dbmongo.Find[model.Order](ctx, r.orders,
		bson.M{
			"status":      model.StatusDelivering,
			"lease_until": bson.M{"$lte": now},
		},
		options.Find().SetSort(bson.D{{Key: "lease_until", Value: 1}}).SetLimit(int64(limit)),
	)
}

// RecoverStaleDelivery 条件回收单笔过期 delivering 到 paid。
// 返回 true 表示本调用完成了回收；false 表示状态已被其它路径推进。
func (r *Repo) RecoverStaleDelivery(ctx context.Context, orderID int64, now time.Time) (bool, error) {
	res, err := dbmongo.UpdateOne(ctx, r.orders,
		bson.M{
			"order_id":    orderID,
			"status":      model.StatusDelivering,
			"lease_until": bson.M{"$lte": now},
		},
		bson.M{
			"$set": bson.M{
				"status":        model.StatusPaid,
				"last_error":    "delivery lease expired",
				"next_retry_at": now,
				"updated_at":    now,
			},
			"$unset": bson.M{"lease_until": ""},
		},
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// ListRetry 取待重试发货订单。
// 过滤耗尽订单并按 next_retry_at 升序，避免旧失败订单长期占满批次。
func (r *Repo) ListRetry(ctx context.Context, now time.Time, maxAttempts, limit int) ([]model.Order, error) {
	if limit <= 0 {
		limit = 100
	}
	if maxAttempts <= 0 {
		maxAttempts = 1
	}
	return dbmongo.Find[model.Order](ctx, r.orders,
		bson.M{
			"status":        model.StatusPaid,
			"next_retry_at": bson.M{"$lte": now},
			"$or": []bson.M{
				{"deliver_attempts": bson.M{"$lt": maxAttempts}},
				{"deliver_attempts": bson.M{"$exists": false}},
			},
		},
		options.Find().SetSort(bson.D{{Key: "next_retry_at", Value: 1}}).SetLimit(int64(limit)),
	)
}
