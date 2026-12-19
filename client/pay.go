package main

import (
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

type payOpts struct {
	op          string
	product     int64
	platform    string
	order       int64
	clientOrder string
}

func runPay(conn cellnet.Session, o payOpts,
	waitFor func(string, time.Duration) (interface{}, bool), exit func(int)) {
	platform := payPlatform(o.platform)
	switch o.op {
	case "list.md":
		conn.Send(&pb.PayProductListReq{Platform: platform})
		raw, ok := waitFor("payproductlistack", 3*time.Second)
		if !ok {
			log.Errorf("pay product list.md ack timeout")
			exit(1)
		}
		ack := raw.(*pb.PayProductListAck)
		if ack.Code != 0 {
			log.Errorf("pay product list.md failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("pay products count=%d", len(ack.Products))
		for _, p := range ack.Products {
			log.Infof("  %d %q type=%d price=%d%s store=%q rewards=[%s]",
				p.ProductId, p.Name, p.Type, p.Price, p.Currency, p.StoreProductId, rewardText(p.Rewards))
		}

	case "create":
		if o.product <= 0 {
			log.Errorf("-pay create requires -pay-product")
			exit(1)
		}
		conn.Send(&pb.PayCreateOrderReq{ProductId: o.product, Platform: platform, ClientOrderId: o.clientOrder})
		raw, ok := waitFor("paycreateorderack", 3*time.Second)
		if !ok {
			log.Errorf("pay create order ack timeout")
			exit(1)
		}
		ack := raw.(*pb.PayCreateOrderAck)
		if ack.Code != 0 {
			log.Errorf("pay create order failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("pay order created id=%d store=%q type=%d price=%d%s status=%d expire_at=%d",
			ack.OrderId, ack.StoreProductId, ack.Type, ack.Price, ack.Currency, ack.Status, ack.ExpireAt)
		conn.Send(&pb.PayOrderQueryReq{OrderId: ack.OrderId})
		raw, ok = waitFor("payorderqueryack", 3*time.Second)
		if ok {
			q := raw.(*pb.PayOrderQueryAck)
			log.Infof("pay order query id=%d code=%d status=%d delivered=%v", q.OrderId, q.Code, q.Status, q.Delivered)
		}

	case "query":
		if o.order <= 0 {
			log.Errorf("-pay query requires -pay-order")
			exit(1)
		}
		conn.Send(&pb.PayOrderQueryReq{OrderId: o.order})
		raw, ok := waitFor("payorderqueryack", 3*time.Second)
		if !ok {
			log.Errorf("pay order query ack timeout")
			exit(1)
		}
		ack := raw.(*pb.PayOrderQueryAck)
		if ack.Code != 0 {
			log.Errorf("pay order query failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("pay order id=%d product=%d status=%d delivered=%v price=%d%s created=%d paid=%d delivered_at=%d",
			ack.OrderId, ack.ProductId, ack.Status, ack.Delivered, ack.Price, ack.Currency, ack.CreatedAt, ack.PaidAt, ack.DeliveredAt)

	default:
		log.Errorf("unknown -pay %q (list.md|create|query)", o.op)
		exit(1)
	}
}

func payPlatform(name string) pb.PayPlatform {
	switch name {
	case "google":
		return pb.PayPlatform_PAY_PLATFORM_GOOGLE
	default:
		return pb.PayPlatform_PAY_PLATFORM_APPLE
	}
}
