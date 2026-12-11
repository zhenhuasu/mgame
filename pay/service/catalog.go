package service

import (
	"sort"
	"sync/atomic"

	"github.com/zhenhuasu/mgame/pay/data"
	"github.com/zhenhuasu/mgame/pay/model"
)

// catalogSnapshot 是不可变商品快照。
// 热更时整体替换指针，读路径无需加锁，也不会与 Mongo/锁竞争。
type catalogSnapshot struct {
	byID       map[string]model.Product
	byPlatform map[string][]model.Product
}

// Catalog 支付商品目录。
type Catalog struct {
	current atomic.Pointer[catalogSnapshot]
}

// NewCatalog 校验并创建商品目录。
func NewCatalog(products []model.Product) (*Catalog, error) {
	c := &Catalog{}
	if err := c.Replace(products); err != nil {
		return nil, err
	}
	return c, nil
}

// Replace 原子替换商品快照。
// 校验失败时保留旧快照，保证热更失败不影响在线发货和下单。
func (c *Catalog) Replace(products []model.Product) error {
	if err := data.Validate(products); err != nil {
		return err
	}
	snap := &catalogSnapshot{
		byID:       make(map[string]model.Product, len(products)),
		byPlatform: make(map[string][]model.Product, 2),
	}
	for _, raw := range products {
		p := cloneProduct(raw)
		snap.byID[p.ID] = p
		for _, platform := range []string{model.PlatformApple, model.PlatformGoogle} {
			if !p.Enabled || p.StoreProductID(platform) == "" {
				continue
			}
			snap.byPlatform[platform] = append(snap.byPlatform[platform], p)
		}
	}
	for platform := range snap.byPlatform {
		sort.Slice(snap.byPlatform[platform], func(i, j int) bool {
			return snap.byPlatform[platform][i].ID < snap.byPlatform[platform][j].ID
		})
	}
	c.current.Store(snap)
	return nil
}

// Products 返回指定平台可售商品。
// 返回新切片，调用方修改结果不会污染内部快照。
func (c *Catalog) Products(platform string) []model.Product {
	if platform == "" {
		platform = model.PlatformApple
	}
	snap := c.current.Load()
	if snap == nil {
		return nil
	}
	src := snap.byPlatform[platform]
	out := make([]model.Product, 0, len(src))
	for _, p := range src {
		out = append(out, cloneProduct(p))
	}
	return out
}

// Get 读取商品。
func (c *Catalog) Get(productID string) (model.Product, bool) {
	snap := c.current.Load()
	if snap == nil {
		return model.Product{}, false
	}
	p, ok := snap.byID[productID]
	if !ok {
		return model.Product{}, false
	}
	return cloneProduct(p), true
}

func cloneProduct(p model.Product) model.Product {
	p.Rewards = append([]model.Reward(nil), p.Rewards...)
	return p
}
