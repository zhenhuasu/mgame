package service

import (
	"sort"
	"sync/atomic"

	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
	"github.com/zhenhuasu/mgame/pay/model"
)

// catalogSnapshot 是不可变商品快照。
// 热更时整体替换指针，读路径无需加锁，也不会与 Mongo/锁竞争。
type catalogSnapshot struct {
	byID       map[int64]*datapb.PaymentProduct
	byPlatform map[string][]*datapb.PaymentProduct
}

// Catalog 支付商品目录。
type Catalog struct {
	current atomic.Pointer[catalogSnapshot]
}

// NewCatalog 校验并创建商品目录。
func NewCatalog(products []*datapb.PaymentProduct) (*Catalog, error) {
	c := &Catalog{}
	if err := c.Replace(products); err != nil {
		return nil, err
	}
	return c, nil
}

// Replace 原子替换商品快照。
// 校验失败时保留旧快照，保证热更失败不影响在线发货和下单。
func (c *Catalog) Replace(products []*datapb.PaymentProduct) error {
	if err := gamedata.ValidatePayments(&datapb.PaymentProductTable{Products: products}); err != nil {
		return err
	}
	snap := &catalogSnapshot{
		byID:       make(map[int64]*datapb.PaymentProduct, len(products)),
		byPlatform: make(map[string][]*datapb.PaymentProduct, 2),
	}
	for _, p := range products {
		snap.byID[p.Id] = p
		for _, platform := range []string{model.PlatformApple, model.PlatformGoogle} {
			if !p.Enabled || model.StoreProductID(p, platform) == "" {
				continue
			}
			snap.byPlatform[platform] = append(snap.byPlatform[platform], p)
		}
	}
	for platform := range snap.byPlatform {
		sort.Slice(snap.byPlatform[platform], func(i, j int) bool {
			return snap.byPlatform[platform][i].Id < snap.byPlatform[platform][j].Id
		})
	}
	c.current.Store(snap)
	return nil
}

// Products 返回指定平台可售商品。
func (c *Catalog) Products(platform string) []*datapb.PaymentProduct {
	if platform == "" {
		platform = model.PlatformApple
	}
	snap := c.current.Load()
	if snap == nil {
		return nil
	}
	return append([]*datapb.PaymentProduct(nil), snap.byPlatform[platform]...)
}

// Get 读取商品。
func (c *Catalog) Get(productID int64) (*datapb.PaymentProduct, bool) {
	snap := c.current.Load()
	if snap == nil {
		return nil, false
	}
	p, ok := snap.byID[productID]
	return p, ok
}
