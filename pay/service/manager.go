// Package service 支付订单与发货编排。
package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/zhenhuasu/mgame/config"
	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/pay/data"
	"github.com/zhenhuasu/mgame/pay/model"
	"github.com/zhenhuasu/mgame/pay/provider"
	"github.com/zhenhuasu/mgame/pay/repo"
)

var (
	ErrProductNotFound = errors.New("pay product not found")
	ErrProductDisabled = errors.New("pay product disabled")
	ErrPlatform        = errors.New("unsupported pay platform")
	ErrOrderOwner      = errors.New("pay order owner mismatch")
	ErrOrderStatus     = errors.New("pay order status invalid")
	ErrReceiptMissing  = errors.New("payment receipt required")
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
	ProductID     string
	ClientOrderID string
	TransactionID string
	PurchaseToken string
	Receipt       string
}

// Manager 支付服务。
type Manager struct {
	cfg config.Pay

	mu        sync.RWMutex
	products  map[string]model.Product
	providers map[string]provider.Provider
	apple     *provider.Apple

	repo      repo.OrderRepo
	deliverer Deliverer
	attempts  map[int64]*attempt
}

// New 创建支付管理器。
func New(cfg config.Pay, r repo.OrderRepo, apple *provider.Apple, google *provider.Google, products []model.Product) (*Manager, error) {
	if err := data.Validate(products); err != nil {
		return nil, err
	}
	m := &Manager{
		cfg:       cfg,
		products:  make(map[string]model.Product, len(products)),
		providers: make(map[string]provider.Provider, 2),
		apple:     apple,
		repo:      r,
		attempts:  make(map[int64]*attempt),
	}
	for _, p := range products {
		m.products[p.ID] = p
	}
	if apple != nil {
		m.providers[model.PlatformApple] = apple
	}
	if google != nil {
		m.providers[model.PlatformGoogle] = google
	}
	return m, nil
}

// SetDeliverer 注入发货通道。
func (m *Manager) SetDeliverer(d Deliverer) { m.deliverer = d }

// ReplaceProducts 热更商品表。
func (m *Manager) ReplaceProducts(products []model.Product) error {
	if err := data.Validate(products); err != nil {
		return err
	}
	next := make(map[string]model.Product, len(products))
	for _, p := range products {
		next[p.ID] = p
	}
	m.mu.Lock()
	m.products = next
	m.mu.Unlock()
	return nil
}

// Products 返回指定平台可售商品。
func (m *Manager) Products(platform string) []model.Product {
	if platform == "" {
		platform = model.PlatformApple
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Product, 0, len(m.products))
	for _, p := range m.products {
		if !p.Enabled || p.StoreProductID(platform) == "" {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// GetProduct 读取商品。
func (m *Manager) GetProduct(productID string) (model.Product, bool) {
	m.mu.RLock()
	p, ok := m.products[productID]
	m.mu.RUnlock()
	return p, ok
}

// CreateOrder 创建待支付订单。
func (m *Manager) CreateOrder(ctx context.Context, uid, roleID int64, productID, platform, clientOrderID string) (*model.Order, error) {
	if uid <= 0 || roleID <= 0 {
		return nil, fmt.Errorf("uid/role_id required")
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
	storeID := p.StoreProductID(platform)
	if storeID == "" {
		return nil, fmt.Errorf("%w: product %q has no %s id", ErrProductNotFound, productID, platform)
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
		ProductID:      p.ID,
		Platform:       platform,
		StoreProductID: storeID,
		ProductType:    p.Type,
		Price:          p.Price,
		Currency:       p.Currency,
		Rewards:        append([]model.Reward(nil), p.Rewards...),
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
		if in.ProductID == "" || in.Platform == "" {
			return nil, fmt.Errorf("order_id or product_id+platform required")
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
	if o.Status == model.StatusRefunded || o.Status == model.StatusRevoked {
		return nil, ErrOrderStatus
	}
	if o.Status == model.StatusDelivered {
		return o, nil
	}
	if in.OrderID > 0 && in.Platform != "" && in.Platform != o.Platform {
		return nil, fmt.Errorf("%w: order platform %s", ErrPlatform, o.Platform)
	}
	if in.ProductID != "" && in.ProductID != o.ProductID && in.ProductID != o.StoreProductID {
		return nil, fmt.Errorf("%w: order product %s", ErrProductNotFound, o.ProductID)
	}
	if o.Platform == model.PlatformApple && in.Receipt == "" {
		return nil, ErrReceiptMissing
	}
	if o.Platform == model.PlatformGoogle && in.PurchaseToken == "" {
		return nil, ErrReceiptMissing
	}
	p, ok := m.providers[o.Platform]
	if !ok {
		return nil, fmt.Errorf("%w: %s provider not configured", ErrPlatform, o.Platform)
	}
	v, err := p.Verify(ctx, &model.VerifyInput{
		Order:         o,
		ProductID:     o.StoreProductID,
		TransactionID: in.TransactionID,
		PurchaseToken: in.PurchaseToken,
		Receipt:       in.Receipt,
	})
	if err != nil {
		return nil, err
	}
	if v.ProductID != "" && o.StoreProductID != "" && v.ProductID != o.StoreProductID {
		return nil, fmt.Errorf("%w: receipt product %q", provider.ErrProductMismatch, v.ProductID)
	}
	paid, err := m.repo.MarkPaid(ctx, o.OrderID, v.TransactionID, v.OriginalTransactionID, v.PurchaseToken, v.Environment, time.Now())
	if err != nil {
		if dbmongo.IsDuplicate(err) {
			return nil, fmt.Errorf("transaction already used")
		}
		return nil, err
	}
	go m.finalize(o, v)
	if paid.Status != model.StatusDelivered {
		m.Deliver(context.Background(), paid)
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
func (m *Manager) HandleAppleNotification(ctx context.Context, signedPayload string) (*model.Order, error) {
	if m.apple == nil {
		return nil, fmt.Errorf("apple provider not configured")
	}
	n, err := m.apple.VerifyNotification(signedPayload)
	if err != nil {
		return nil, err
	}
	txID := n.TransactionID
	if txID == "" {
		txID = n.OriginalID
	}
	o, ok, err := m.repo.GetByTransaction(ctx, model.PlatformApple, txID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, repo.ErrOrderNotFound
	}
	switch n.NotificationType {
	case "REFUND", "REVOKE":
		revoked := n.NotificationType == "REVOKE"
		if err := m.repo.MarkRefunded(ctx, o.OrderID, revoked, time.Now()); err != nil {
			return nil, err
		}
		o.Status = model.StatusRefunded
		if revoked {
			o.Status = model.StatusRevoked
		}
	}
	return o, nil
}
