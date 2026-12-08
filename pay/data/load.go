// Package data 加载 Excel 生成的支付商品表。
package data

import (
	"fmt"

	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
	"github.com/zhenhuasu/mgame/pay/model"
)

// Load 读取 payments.pb 并转换为支付商品定义。
func Load(path string) ([]model.Product, error) {
	table, err := gamedata.LoadPayments(path)
	if err != nil {
		return nil, err
	}
	if err := gamedata.ValidatePayments(table); err != nil {
		return nil, err
	}
	products := make([]model.Product, 0, len(table.Products))
	for _, p := range table.Products {
		products = append(products, convert(p))
	}
	return products, nil
}

func convert(p *datapb.PaymentProduct) model.Product {
	rewards := make([]model.Reward, 0, len(p.Rewards))
	for _, r := range p.Rewards {
		rewards = append(rewards, model.Reward{Type: r.Type, ID: r.Id, Count: r.Count})
	}
	return model.Product{
		ID:              p.Id,
		Name:            p.Name,
		Desc:            p.Desc,
		Type:            p.Type,
		AppleProductID:  p.AppleProductId,
		GoogleProductID: p.GoogleProductId,
		Price:           p.Price,
		Currency:        p.Currency,
		Rewards:         rewards,
		Enabled:         p.Enabled,
	}
}

// Validate 兜底校验（生成器已校验，运行时防止手改 pb）。
func Validate(products []model.Product) error {
	seen := make(map[string]bool, len(products))
	for _, p := range products {
		if p.ID == "" || p.Name == "" {
			return fmt.Errorf("payment product id/name required")
		}
		if seen[p.ID] {
			return fmt.Errorf("duplicate payment product %q", p.ID)
		}
		seen[p.ID] = true
		switch p.Type {
		case model.ProductTypeConsumable, model.ProductTypeNonConsumable, model.ProductTypeSubscription:
		default:
			return fmt.Errorf("payment product %q invalid type %q", p.ID, p.Type)
		}
		if p.AppleProductID == "" && p.GoogleProductID == "" {
			return fmt.Errorf("payment product %q has no store product id", p.ID)
		}
		if p.Price <= 0 {
			return fmt.Errorf("payment product %q price must be >0", p.ID)
		}
		if len(p.Rewards) == 0 {
			return fmt.Errorf("payment product %q rewards required", p.ID)
		}
		for _, r := range p.Rewards {
			if r.Type != 1 && r.Type != 2 {
				return fmt.Errorf("payment product %q invalid reward type %d", p.ID, r.Type)
			}
			if r.ID <= 0 || r.Count <= 0 {
				return fmt.Errorf("payment product %q invalid reward id/count", p.ID)
			}
		}
	}
	return nil
}
