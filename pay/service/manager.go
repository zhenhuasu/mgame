// Package service 支付订单与发货编排。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/config"
	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
	"github.com/zhenhuasu/mgame/pay/model"
	"github.com/zhenhuasu/mgame/pay/provider"
	"github.com/zhenhuasu/mgame/pay/repo"
)

// Deliverer 由 handler 实现：向在线 game 广播或指定 game 发邮件。
type Deliverer interface {
	SendOnline(ctx context.Context, o *model.Order) (int, error)
	SendOffline(ctx context.Context, o *model.Order) (bool, error)
}

// SubmitInput 提交收据。
type SubmitInput struct {
	UID           int64
	RoleID        int64
	OrderID       int64
	Platform      string
	ProductID     int64
	ClientOrderID string
	TransactionID string
	PurchaseToken string
	Receipt       string
}

// Manager 支付服务门面。
// 商品目录与发货状态机各自管理并发；Manager 自身不再持有大锁或执行 I/O 状态。
type Manager struct {
	cfg       config.Pay
	catalog   *Catalog
	providers map[string]provider.Provider
	apple     *provider.Apple

	repo     repo.OrderRepo
	delivery *deliveryEngine
}

// New 创建支付管理器。
func New(cfg config.Pay, r repo.OrderRepo, apple *provider.Apple, google *provider.Google, products []*datapb.PaymentProduct) (*Manager, error) {
	catalog, err := NewCatalog(products)
	if err != nil {
		return nil, err
	}
	m := &Manager{
		cfg:       cfg,
		catalog:   catalog,
		providers: make(map[string]provider.Provider, 2),
		apple:     apple,
		repo:      r,
	}
	if apple != nil {
		m.providers[model.PlatformApple] = apple
	}
	if google != nil {
		m.providers[model.PlatformGoogle] = google
	}
	m.delivery = newDeliveryEngine(cfg, r)
	return m, nil
}

// SetDeliverer 注入发货通道。
func (m *Manager) SetDeliverer(d Deliverer) { m.delivery.SetDeliverer(d) }

// ReplaceProducts 热更商品表；校验失败保留旧快照。
func (m *Manager) ReplaceProducts(products []*datapb.PaymentProduct) error {
	return m.catalog.Replace(products)
}

// Products 返回指定平台可售商品。
func (m *Manager) Products(platform string) []*datapb.PaymentProduct {
	return m.catalog.Products(platform)
}

// GetProduct 读取商品。
func (m *Manager) GetProduct(productID int64) (*datapb.PaymentProduct, bool) {
	return m.catalog.Get(productID)
}

// CreateOrder 创建待支付订单。
func (m *Manager) CreateOrder(ctx context.Context, uid, roleID, productID int64, platform, clientOrderID string) (*model.Order, error) {
	if uid <= 0 || roleID <= 0 {
		return nil, fmt.Errorf("%w: uid/role_id required", ErrRequestInvalid)
	}
	if platform != model.PlatformApple && platform != model.PlatformGoogle {
		return nil, ErrPlatform
	}
	p, ok := m.GetProduct(productID)
	if !ok {
		return nil, ErrProductNotFound
	}
	if !p.Enabled {
		return nil, ErrProductDisabled
	}
	storeID := model.StoreProductID(p, platform)
	if storeID == "" {
		return nil, fmt.Errorf("%w: product %d has no %s id", ErrProductNotFound, productID, platform)
	}
	if clientOrderID != "" {
		if old, ok, err := m.repo.GetByClientOrder(ctx, uid, productID, clientOrderID); err != nil {
			return nil, err
		} else if ok {
			return old, nil
		}
	}
	orderID, err := m.repo.NextOrderID(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	o := &model.Order{
		OrderID:        orderID,
		UID:            uid,
		RoleID:         roleID,
		ProductID:      p.Id,
		Platform:       platform,
		StoreProductID: storeID,
		ProductType:    gamedata.PaymentProductType(p.Type),
		Price:          p.Price,
		Currency:       p.Currency,
		Rewards:        rewardsFromPB(p.Rewards),
		Status:         model.StatusPending,
		ClientOrderID:  clientOrderID,
		CreatedAt:      now,
		UpdatedAt:      now,
		ExpireAt:       now.Add(m.cfg.Order.ExpireDuration()),
	}
	if err := m.repo.Create(ctx, o); err != nil {
		if clientOrderID != "" && dbmongo.IsDuplicate(err) {
			if old, ok, e := m.repo.GetByClientOrder(ctx, uid, productID, clientOrderID); e == nil && ok {
				return old, nil
			}
		}
		return nil, fmt.Errorf("create pay order: %w", err)
	}
	return o, nil
}

// SubmitReceipt 校验收据并触发发货。
func (m *Manager) SubmitReceipt(ctx context.Context, in SubmitInput) (*model.Order, error) {
	var (
		o   *model.Order
		err error
	)
	if in.OrderID > 0 {
		o, err = m.orderFor(ctx, in.UID, in.OrderID)
		if err != nil {
			return nil, err
		}
	} else {
		if in.ProductID <= 0 || in.Platform == "" {
			return nil, fmt.Errorf("%w: order_id or product_id+platform required", ErrRequestInvalid)
		}
		o, err = m.CreateOrder(ctx, in.UID, in.RoleID, in.ProductID, in.Platform, in.ClientOrderID)
		if err != nil {
			return nil, err
		}
		in.OrderID = o.OrderID
	}
	if o.UID != in.UID {
		return nil, ErrOrderOwner
	}
	if o.Status == model.StatusRefunded || o.Status == model.StatusRevoked || o.Status == model.StatusDeliveryFailed {
		return nil, ErrOrderStatus
	}
	if o.Status == model.StatusDelivered {
		return o, nil
	}
	if in.OrderID > 0 && in.Platform != "" && in.Platform != o.Platform {
		return nil, fmt.Errorf("%w: order platform %s", ErrPlatform, o.Platform)
	}
	if in.ProductID != 0 && in.ProductID != o.ProductID {
		return nil, fmt.Errorf("%w: order product %d", ErrProductNotFound, o.ProductID)
	}
	if o.Platform == model.PlatformApple && in.Receipt == "" {
		return nil, ErrReceiptMissing
	}
	if o.Platform == model.PlatformGoogle && in.PurchaseToken == "" {
		return nil, ErrReceiptMissing
	}
	p, ok := m.providers[o.Platform]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrProviderNotConfigured, o.Platform)
	}
	verifyStart := time.Now()
	v, err := p.Verify(ctx, &model.VerifyInput{
		Order:         o,
		ProductID:     o.StoreProductID,
		TransactionID: in.TransactionID,
		PurchaseToken: in.PurchaseToken,
		Receipt:       in.Receipt,
	})
	if err != nil {
		observeProviderVerify(o.Platform, provider.Result(err), verifyStart)
		return nil, err
	}
	observeProviderVerify(o.Platform, "ok", verifyStart)
	if v.ProductID != "" && o.StoreProductID != "" && v.ProductID != o.StoreProductID {
		return nil, fmt.Errorf("%w: receipt product %q", provider.ErrProductMismatch, v.ProductID)
	}
	paid, err := m.repo.MarkPaid(ctx, o.OrderID, v.TransactionID, v.OriginalTransactionID, v.PurchaseToken, v.Environment, time.Now())
	if err != nil {
		if dbmongo.IsDuplicate(err) {
			return nil, fmt.Errorf("%w: transaction", ErrTransactionUsed)
		}
		return nil, err
	}
	go m.finalize(o, v)
	if paid.Status != model.StatusDelivered {
		if err := m.delivery.Deliver(context.Background(), paid); err != nil {
			deliverLog.Warnf("pay deliver order=%d: %v", paid.OrderID, err)
		}
	}
	return paid, nil
}

func (m *Manager) finalize(o *model.Order, v *model.Verification) {
	p := m.providers[o.Platform]
	if p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := p.Finalize(ctx, o, v); err != nil {
		// 发货已完成，确认失败不回滚；记录后可通过渠道后台补偿。
		deliverLog.Warnf("pay finalize order=%d platform=%s: %v", o.OrderID, o.Platform, err)
	}
}

func (m *Manager) orderFor(ctx context.Context, uid, orderID int64) (*model.Order, error) {
	o, ok, err := m.repo.Get(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, repo.ErrOrderNotFound
	}
	if o.UID != uid {
		return nil, ErrOrderOwner
	}
	return o, nil
}

// QueryOrder 客户端查询自己的订单。
func (m *Manager) QueryOrder(ctx context.Context, uid, orderID int64) (*model.Order, error) {
	return m.orderFor(ctx, uid, orderID)
}

// HandleAppleNotification 处理退款/撤销通知。
// transactionId 存在时只按入账交易号精确查询；只有缺失时才回退原交易号最新订单。
func (m *Manager) HandleAppleNotification(ctx context.Context, signedPayload string) (*model.Order, error) {
	if m.apple == nil {
		return nil, fmt.Errorf("%w: apple", ErrProviderNotConfigured)
	}
	n, err := m.apple.VerifyNotification(signedPayload)
	if err != nil {
		payAppleNotifications.WithLabelValues("unknown", provider.Result(err)).Inc()
		return nil, err
	}
	var (
		o  *model.Order
		ok bool
	)
	if n.TransactionID != "" {
		o, ok, err = m.repo.GetByProviderTransaction(ctx, model.PlatformApple, n.TransactionID)
		if err != nil {
			return nil, err
		}
		if !ok {
			payAppleNotifications.WithLabelValues(n.NotificationType, "not_found").Inc()
			return nil, repo.ErrOrderNotFound
		}
	} else {
		if n.OriginalID == "" {
			return nil, fmt.Errorf("%w: empty transaction id", ErrRequestInvalid)
		}
		o, ok, err = m.repo.GetByOriginalTransactionLatest(ctx, model.PlatformApple, n.OriginalID)
		if err != nil {
			return nil, err
		}
		if !ok {
			payAppleNotifications.WithLabelValues(n.NotificationType, "not_found").Inc()
			return nil, repo.ErrOrderNotFound
		}
		deliverLog.Warnf("apple notification without transaction id, fallback original=%s order=%d", n.OriginalID, o.OrderID)
	}
	switch n.NotificationType {
	case "REFUND", "REVOKE":
		revoked := n.NotificationType == "REVOKE"
		if err := m.repo.MarkRefunded(ctx, o.OrderID, revoked, time.Now()); err != nil {
			payAppleNotifications.WithLabelValues(n.NotificationType, "error").Inc()
			return nil, err
		}
		o.Status = model.StatusRefunded
		if revoked {
			o.Status = model.StatusRevoked
		}
	}
	payAppleNotifications.WithLabelValues(n.NotificationType, "ok").Inc()
	return o, nil
}

// Deliver 触发一次发货，主要供内部和测试调用。
func (m *Manager) Deliver(ctx context.Context, o *model.Order) error {
	return m.delivery.Deliver(ctx, o)
}

// OnDeliverAck 处理 game 发货回执。
func (m *Manager) OnDeliverAck(orderID int64, online bool, code int32, reason string) {
	m.delivery.OnDeliverAck(orderID, online, code, reason)
}

// RunJobs 启动后台对账。
func (m *Manager) RunJobs(ctx context.Context) {
	m.delivery.RunJobs(ctx)
}

func rewardsFromPB(in []*datapb.Reward) []model.Reward {
	out := make([]model.Reward, 0, len(in))
	for _, r := range in {
		out = append(out, model.Reward{Type: gamedata.RewardType(r.Type), ID: r.Id, Count: r.Count})
	}
	return out
}
