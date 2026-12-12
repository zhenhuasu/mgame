package model

import "time"

// OrderStatus 订单状态。
type OrderStatus int32

const (
	StatusPending    OrderStatus = 0 // 待支付
	StatusPaid       OrderStatus = 1 // 已支付，待发货
	StatusDelivering OrderStatus = 2 // 发货中
	StatusDelivered  OrderStatus = 3 // 已发货
	StatusExpired    OrderStatus = 4 // 已过期
	StatusRefunded   OrderStatus = 5 // 已退款
	StatusRevoked    OrderStatus = 6 // 已撤销
	// StatusDeliveryFailed 表示发货重试次数已耗尽，需要人工重放。
	// 该状态是终态，不参与普通重试扫描，避免耗尽订单长期占满扫描批次。
	StatusDeliveryFailed OrderStatus = 7
)

func (s OrderStatus) String() string {
	switch s {
	case StatusPending:
		return "pending"
	case StatusPaid:
		return "paid"
	case StatusDelivering:
		return "delivering"
	case StatusDelivered:
		return "delivered"
	case StatusExpired:
		return "expired"
	case StatusRefunded:
		return "refunded"
	case StatusRevoked:
		return "revoked"
	case StatusDeliveryFailed:
		return "delivery_failed"
	default:
		return "unknown"
	}
}

// Retryable 表示订单仍可被普通发货任务重新认领。
func (s OrderStatus) Retryable() bool { return s == StatusPaid }

// InFlight 表示订单已被某个发货 attempt 认领。
func (s OrderStatus) InFlight() bool { return s == StatusDelivering }

// Terminal 表示订单已进入不可自动推进的终态。
// 注意：已退款/撤销也不允许后续发货 ACK 把状态覆盖回 delivered。
func (s OrderStatus) Terminal() bool {
	switch s {
	case StatusDelivered, StatusExpired, StatusRefunded, StatusRevoked, StatusDeliveryFailed:
		return true
	default:
		return false
	}
}

// Order 支付订单（Mongo pay_orders）。
type Order struct {
	OrderID               int64       `bson:"order_id"`
	UID                   int64       `bson:"uid"`
	RoleID                int64       `bson:"role_id"`
	ProductID             int64       `bson:"product_id"`
	Platform              string      `bson:"platform"`
	StoreProductID        string      `bson:"store_product_id"`
	ProductType           ProductType `bson:"product_type"`
	Price                 int64       `bson:"price"`
	Currency              string      `bson:"currency"`
	Rewards               []Reward    `bson:"rewards"`
	Status                OrderStatus `bson:"status"`
	ClientOrderID         string      `bson:"client_order_id,omitempty"`
	ProviderTransactionID string      `bson:"provider_transaction_id,omitempty"`
	OriginalTransactionID string      `bson:"original_transaction_id,omitempty"`
	PurchaseToken         string      `bson:"purchase_token,omitempty"`
	ReceiptHash           string      `bson:"receipt_hash,omitempty"`
	Environment           string      `bson:"environment,omitempty"`
	CreatedAt             time.Time   `bson:"created_at"`
	UpdatedAt             time.Time   `bson:"updated_at"`
	PaidAt                *time.Time  `bson:"paid_at,omitempty"`
	DeliveredAt           *time.Time  `bson:"delivered_at,omitempty"`
	ExpireAt              time.Time   `bson:"expire_at"`
	NextRetryAt           *time.Time  `bson:"next_retry_at,omitempty"`
	// LeaseUntil 是本次 delivering 的租约截止时间。
	// 进程崩溃后，对账任务只回收 lease_until <= now 的订单，
	// 避免把仍在本进程正常等待 ACK 的订单误判为卡死。
	LeaseUntil      *time.Time `bson:"lease_until,omitempty"`
	DeliverAttempts int32      `bson:"deliver_attempts"`
	LastError       string     `bson:"last_error,omitempty"`
}

// Delivered 是否已发货。
func (o *Order) Delivered() bool { return o.Status == StatusDelivered }

// VerifyInput 校验收据输入。
type VerifyInput struct {
	Order         *Order
	ProductID     string // 商店商品 ID
	TransactionID string
	PurchaseToken string
	Receipt       string
}

// Verification 校验结果。
type Verification struct {
	TransactionID         string
	OriginalTransactionID string
	PurchaseToken         string
	ProductID             string
	Environment           string
	Price                 int64
	Currency              string
	ExpiresAt             time.Time
}

// AppleNotification Apple App Store Server Notification V2 解析结果。
type AppleNotification struct {
	NotificationType string
	Subtype          string
	Environment      string
	TransactionID    string
	OriginalID       string
	ProductID        string
}
