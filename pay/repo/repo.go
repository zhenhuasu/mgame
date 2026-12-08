// Package repo 支付订单持久化：Mongo 为唯一持久层，Redis 生成全局订单号。
package repo

import (
	"context"
	"errors"
	"time"

	"github.com/zhenhuasu/mgame/pay/model"
)

var (
	ErrOrderNotFound = errors.New("pay order not found")
	ErrOrderState    = errors.New("pay order state changed")
)

// OrderRepo 支付订单仓储。
type OrderRepo interface {
	EnsureIndexes(ctx context.Context) error
	NextOrderID(ctx context.Context) (int64, error)
	Create(ctx context.Context, o *model.Order) error
	Get(ctx context.Context, orderID int64) (*model.Order, bool, error)
	GetByTransaction(ctx context.Context, platform, transactionID string) (*model.Order, bool, error)
	GetByClientOrder(ctx context.Context, uid int64, productID, clientOrderID string) (*model.Order, bool, error)
	MarkPaid(ctx context.Context, orderID int64, txn, original, purchaseToken, environment string, now time.Time) (*model.Order, error)
	MarkDelivering(ctx context.Context, orderID int64, now time.Time) (*model.Order, error)
	MarkDelivered(ctx context.Context, orderID int64, now time.Time) error
	MarkDeliveryFailure(ctx context.Context, orderID int64, reason string, nextRetry time.Time, now time.Time) error
	MarkRefunded(ctx context.Context, orderID int64, revoked bool, now time.Time) error
	ExpirePending(ctx context.Context, now time.Time) (int64, error)
	ListRetry(ctx context.Context, now time.Time, limit int) ([]model.Order, error)
}
