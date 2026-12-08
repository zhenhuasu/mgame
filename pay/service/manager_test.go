package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/pay/model"
	"github.com/zhenhuasu/mgame/pay/repo"
)

type fakeRepo struct {
	mu     sync.Mutex
	nextID int64
	orders map[int64]*model.Order
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{orders: make(map[int64]*model.Order)}
}

func (f *fakeRepo) EnsureIndexes(context.Context) error { return nil }
func (f *fakeRepo) NextOrderID(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	return f.nextID, nil
}
func (f *fakeRepo) Create(_ context.Context, o *model.Order) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, old := range f.orders {
		if o.ClientOrderID != "" && old.UID == o.UID && old.ProductID == o.ProductID && old.ClientOrderID == o.ClientOrderID {
			return repo.ErrOrderState
		}
	}
	cp := *o
	f.orders[o.OrderID] = &cp
	return nil
}
func (f *fakeRepo) Get(_ context.Context, id int64) (*model.Order, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[id]
	if !ok {
		return nil, false, nil
	}
	cp := *o
	return &cp, true, nil
}
func (f *fakeRepo) GetByTransaction(context.Context, string, string) (*model.Order, bool, error) {
	return nil, false, nil
}
func (f *fakeRepo) GetByClientOrder(_ context.Context, uid int64, productID, clientOrderID string) (*model.Order, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.orders {
		if o.UID == uid && o.ProductID == productID && o.ClientOrderID == clientOrderID {
			cp := *o
			return &cp, true, nil
		}
	}
	return nil, false, nil
}
func (f *fakeRepo) MarkPaid(_ context.Context, id int64, txn, original, token, env string, now time.Time) (*model.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[id]
	if !ok {
		return nil, repo.ErrOrderNotFound
	}
	o.Status = model.StatusPaid
	o.ProviderTransactionID = txn
	o.OriginalTransactionID = original
	o.PurchaseToken = token
	o.Environment = env
	o.PaidAt = &now
	o.UpdatedAt = now
	cp := *o
	return &cp, nil
}
func (f *fakeRepo) MarkDelivering(_ context.Context, id int64, now time.Time) (*model.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[id]
	if !ok {
		return nil, repo.ErrOrderNotFound
	}
	if o.Status != model.StatusPaid {
		return nil, repo.ErrOrderState
	}
	o.Status = model.StatusDelivering
	o.UpdatedAt = now
	cp := *o
	return &cp, nil
}
func (f *fakeRepo) MarkDelivered(_ context.Context, id int64, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[id]
	if !ok {
		return repo.ErrOrderNotFound
	}
	o.Status = model.StatusDelivered
	o.DeliveredAt = &now
	return nil
}
func (f *fakeRepo) MarkDeliveryFailure(_ context.Context, id int64, reason string, next, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[id]
	if !ok {
		return repo.ErrOrderNotFound
	}
	o.Status = model.StatusPaid
	o.LastError = reason
	o.NextRetryAt = &next
	o.DeliverAttempts++
	return nil
}
func (f *fakeRepo) MarkRefunded(context.Context, int64, bool, time.Time) error { return nil }
func (f *fakeRepo) ExpirePending(context.Context, time.Time) (int64, error)    { return 0, nil }
func (f *fakeRepo) ListRetry(context.Context, time.Time, int) ([]model.Order, error) {
	return nil, nil
}

type fakeDeliverer struct {
	online  int
	offline bool
	sent    bool
}

func (f *fakeDeliverer) SendOnline(context.Context, *model.Order) (int, error) {
	return f.online, nil
}
func (f *fakeDeliverer) SendOffline(context.Context, *model.Order) (bool, error) {
	f.sent = true
	return f.offline, nil
}

func testManager(t *testing.T, r repo.OrderRepo) *Manager {
	t.Helper()
	cfg := config.Pay{}
	cfg.Order.ApplyDefaults()
	cfg.Order.DeliverTimeoutMs = 20
	products := []model.Product{{
		ID:             "diamond_60",
		Name:           "60钻石",
		Type:           model.ProductTypeConsumable,
		AppleProductID: "com.game.diamond60",
		Price:          6,
		Currency:       "CNY",
		Enabled:        true,
		Rewards:        []model.Reward{{Type: 2, ID: 2, Count: 60}},
	}}
	m, err := New(cfg, r, nil, nil, products)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCreateOrderIdempotentByClientOrder(t *testing.T) {
	r := newFakeRepo()
	m := testManager(t, r)
	a, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "client-1")
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "client-1")
	if err != nil {
		t.Fatal(err)
	}
	if a.OrderID != b.OrderID {
		t.Fatalf("expected same order, got %d and %d", a.OrderID, b.OrderID)
	}
	if a.StoreProductID != "com.game.diamond60" {
		t.Fatalf("unexpected store product id %q", a.StoreProductID)
	}
}

func TestDeliverWaitsForOfflineMailAck(t *testing.T) {
	r := newFakeRepo()
	m := testManager(t, r)
	d := &fakeDeliverer{online: 0, offline: true}
	m.SetDeliverer(d)
	o, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "")
	if err != nil {
		t.Fatal(err)
	}
	paid, err := r.MarkPaid(context.Background(), o.OrderID, "txn-1", "", "", "sandbox", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Deliver(context.Background(), paid); err != nil {
		t.Fatal(err)
	}
	if !d.sent {
		t.Fatal("expected offline mail delivery")
	}
	got, _, _ := r.Get(context.Background(), o.OrderID)
	if got.Status != model.StatusDelivering {
		t.Fatalf("expected delivering before ack, got %s", got.Status)
	}
	m.OnDeliverAck(o.OrderID, false, 0, "")
	got, _, _ = r.Get(context.Background(), o.OrderID)
	if got.Status != model.StatusDelivered {
		t.Fatalf("expected delivered after ack, got %s", got.Status)
	}
}

func TestDeliverMarksDeliveredOnOnlineAck(t *testing.T) {
	r := newFakeRepo()
	m := testManager(t, r)
	d := &fakeDeliverer{online: 1, offline: true}
	m.SetDeliverer(d)
	o, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "")
	if err != nil {
		t.Fatal(err)
	}
	paid, err := r.MarkPaid(context.Background(), o.OrderID, "txn-1", "", "", "sandbox", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Deliver(context.Background(), paid); err != nil {
		t.Fatal(err)
	}
	if d.sent {
		t.Fatal("unexpected offline mail before online ack")
	}
	m.OnDeliverAck(o.OrderID, true, 0, "")
	got, _, _ := r.Get(context.Background(), o.OrderID)
	if got.Status != model.StatusDelivered {
		t.Fatalf("expected delivered after online ack, got %s", got.Status)
	}
}
