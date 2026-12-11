package provider

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	androidpublisher "google.golang.org/api/androidpublisher/v3"
	"google.golang.org/api/option"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/pay/model"
)

// Google Play 校验器（一次性商品 + 订阅）。
type Google struct {
	cfg config.PayGoogle
	mu  sync.Mutex
	svc *androidpublisher.Service
}

func NewGoogle(cfg config.PayGoogle) *Google { return &Google{cfg: cfg} }

func (g *Google) Platform() string { return model.PlatformGoogle }

func (g *Google) service(ctx context.Context) (*androidpublisher.Service, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.svc != nil {
		return g.svc, nil
	}
	opts := []option.ClientOption{}
	if g.cfg.ServiceAccountFile != "" {
		opts = append(opts, option.WithCredentialsFile(g.cfg.ServiceAccountFile))
	}
	svc, err := androidpublisher.NewService(ctx, opts...)
	if err != nil {
		return nil, unavailable("google publisher service", 0, err)
	}
	g.svc = svc
	return svc, nil
}

func (g *Google) Verify(ctx context.Context, in *model.VerifyInput) (*model.Verification, error) {
	if in.PurchaseToken == "" {
		return nil, fmt.Errorf("%w: empty purchase token", ErrInvalidReceipt)
	}
	svc, err := g.service(ctx)
	if err != nil {
		return nil, err
	}
	if in.Order.ProductType == model.ProductTypeSubscription {
		return g.verifySubscription(ctx, svc, in)
	}
	return g.verifyProduct(ctx, svc, in)
}

func (g *Google) verifyProduct(ctx context.Context, svc *androidpublisher.Service, in *model.VerifyInput) (*model.Verification, error) {
	productID := in.ProductID
	if productID == "" {
		productID = in.Order.StoreProductID
	}
	p, err := svc.Purchases.Products.Get(g.cfg.PackageName, productID, in.PurchaseToken).Context(ctx).Do()
	if err != nil {
		return nil, googleErr("google product get", err)
	}
	if p.PurchaseState != 0 {
		return nil, fmt.Errorf("%w: google purchase state %d", ErrInvalidReceipt, p.PurchaseState)
	}
	if p.ProductId != "" && productID != "" && p.ProductId != productID {
		return nil, fmt.Errorf("%w: product %q", ErrProductMismatch, p.ProductId)
	}
	txn := p.OrderId
	if txn == "" {
		txn = in.PurchaseToken
	}
	return &model.Verification{
		TransactionID: txn,
		PurchaseToken: in.PurchaseToken,
		ProductID:     productID,
		Environment:   "google",
		Price:         in.Order.Price,
		Currency:      in.Order.Currency,
	}, nil
}

func (g *Google) verifySubscription(ctx context.Context, svc *androidpublisher.Service, in *model.VerifyInput) (*model.Verification, error) {
	productID := in.ProductID
	if productID == "" {
		productID = in.Order.StoreProductID
	}
	sub, err := svc.Purchases.Subscriptionsv2.Get(g.cfg.PackageName, in.PurchaseToken).Context(ctx).Do()
	if err != nil {
		return nil, googleErr("google subscription get", err)
	}
	switch sub.SubscriptionState {
	case "SUBSCRIPTION_STATE_ACTIVE", "SUBSCRIPTION_STATE_IN_GRACE_PERIOD", "SUBSCRIPTION_STATE_CANCELED":
	default:
		return nil, fmt.Errorf("%w: google subscription state %s", ErrInvalidReceipt, sub.SubscriptionState)
	}
	var line *androidpublisher.SubscriptionPurchaseLineItem
	for _, item := range sub.LineItems {
		if item == nil {
			continue
		}
		if productID == "" || item.ProductId == productID {
			line = item
			break
		}
	}
	if line == nil {
		return nil, fmt.Errorf("%w: subscription product not found", ErrProductMismatch)
	}
	v := &model.Verification{
		PurchaseToken: in.PurchaseToken,
		ProductID:     line.ProductId,
		Environment:   "google",
		Price:         in.Order.Price,
		Currency:      in.Order.Currency,
		TransactionID: line.LatestSuccessfulOrderId,
	}
	if v.ProductID == "" {
		v.ProductID = productID
	}
	if v.TransactionID == "" {
		v.TransactionID = in.PurchaseToken
	}
	if line.ExpiryTime != "" {
		t, err := time.Parse(time.RFC3339, line.ExpiryTime)
		if err != nil {
			return nil, fmt.Errorf("google expiry: %w", err)
		}
		if t.Before(time.Now()) {
			return nil, fmt.Errorf("%w: subscription expired", ErrInvalidReceipt)
		}
		v.ExpiresAt = t
	}
	return v, nil
}

// Finalize 消费/确认购买。失败不阻断发货，由调用方记录日志。
func (g *Google) Finalize(ctx context.Context, order *model.Order, v *model.Verification) error {
	svc, err := g.service(ctx)
	if err != nil {
		return err
	}
	token := v.PurchaseToken
	if token == "" {
		token = order.PurchaseToken
	}
	productID := v.ProductID
	if productID == "" {
		productID = order.StoreProductID
	}
	if order.ProductType == model.ProductTypeSubscription {
		err := svc.Purchases.Subscriptions.Acknowledge(g.cfg.PackageName, productID, token,
			&androidpublisher.SubscriptionPurchasesAcknowledgeRequest{}).Context(ctx).Do()
		return ignoreAlready(err)
	}
	if order.ProductType == model.ProductTypeConsumable {
		err := svc.Purchases.Products.Consume(g.cfg.PackageName, productID, token).Context(ctx).Do()
		return ignoreAlready(err)
	}
	err = svc.Purchases.Products.Acknowledge(g.cfg.PackageName, productID, token,
		&androidpublisher.ProductPurchasesAcknowledgeRequest{}).Context(ctx).Do()
	return ignoreAlready(err)
}

func ignoreAlready(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "already") {
		return nil
	}
	return err
}

// googleErr 最小化区分瞬态网络/5xx 与确定性拒绝。
// 完整结构化 googleapi.Error 分类可后续扩展。
func googleErr(op string, err error) error {
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "timeout") || strings.Contains(msg, "temporar") || strings.Contains(msg, "unavailable") {
		return unavailable(op, 0, err)
	}
	return rejected(op, 0, err)
}
