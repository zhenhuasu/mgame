package handler

import (
	"context"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
	"github.com/zhenhuasu/mgame/pay/model"
	"github.com/zhenhuasu/mgame/pay/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onProductList(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.PayProductListReq)
	platform := platformName(req.Platform)
	if platform == "" {
		platform = model.PlatformApple
	}
	products := h.mgr.Products(platform)
	out := make([]*pb.PayProductInfo, 0, len(products))
	for _, p := range products {
		out = append(out, &pb.PayProductInfo{
			ProductId:      p.Id,
			Name:           p.Name,
			Desc:           p.Desc,
			Type:           productType(gamedata.PaymentProductType(p.Type)),
			StoreProductId: model.StoreProductID(p, platform),
			Price:          p.Price,
			Currency:       p.Currency,
			Rewards:        productRewards(p.Rewards),
		})
	}
	payRequests.WithLabelValues("products", "ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.PayProductListAck{Products: out})
}

func (h *Handler) onCreateOrder(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.PayCreateOrderReq)
	o, err := h.mgr.CreateOrder(context.Background(), rc.UID, rc.RoleID, req.ProductId, platformName(req.Platform), req.ClientOrderId)
	if err != nil {
		payRequests.WithLabelValues("create_order", "failed").Inc()
		h.reply(ev.Session(), rc.UID, &pb.PayCreateOrderAck{Code: 1, Reason: publicPayError(err)})
		return
	}
	payRequests.WithLabelValues("create_order", "ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.PayCreateOrderAck{
		OrderId:        o.OrderID,
		StoreProductId: o.StoreProductID,
		Type:           productType(o.ProductType),
		Price:          o.Price,
		Currency:       o.Currency,
		ExpireAt:       o.ExpireAt.Unix(),
		Status:         int32(o.Status),
	})
}

func (h *Handler) onSubmitReceipt(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.PaySubmitReceiptReq)
	o, err := h.mgr.SubmitReceipt(context.Background(), service.SubmitInput{
		UID:           rc.UID,
		RoleID:        rc.RoleID,
		OrderID:       req.OrderId,
		Platform:      platformName(req.Platform),
		ProductID:     req.ProductId,
		TransactionID: req.TransactionId,
		PurchaseToken: req.PurchaseToken,
		Receipt:       req.Receipt,
	})
	if err != nil {
		payRequests.WithLabelValues("submit_receipt", "failed").Inc()
		h.reply(ev.Session(), rc.UID, &pb.PaySubmitReceiptAck{Code: 1, Reason: publicPayError(err), OrderId: req.OrderId})
		return
	}
	payRequests.WithLabelValues("submit_receipt", "ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.PaySubmitReceiptAck{
		OrderId: o.OrderID,
		Status:  int32(o.Status),
		Rewards: rewards(o.Rewards),
	})
}

func (h *Handler) onQueryOrder(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.PayOrderQueryReq)
	o, err := h.mgr.QueryOrder(context.Background(), rc.UID, req.OrderId)
	if err != nil {
		payRequests.WithLabelValues("query_order", "failed").Inc()
		h.reply(ev.Session(), rc.UID, &pb.PayOrderQueryAck{Code: 1, Reason: publicPayError(err), OrderId: req.OrderId})
		return
	}
	payRequests.WithLabelValues("query_order", "ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.PayOrderQueryAck{
		OrderId:     o.OrderID,
		Status:      int32(o.Status),
		ProductId:   o.ProductID,
		Price:       o.Price,
		Currency:    o.Currency,
		Delivered:   o.Status == model.StatusDelivered,
		CreatedAt:   o.CreatedAt.Unix(),
		PaidAt:      formatUnix(o.PaidAt),
		DeliveredAt: formatUnix(o.DeliveredAt),
	})
}

func (h *Handler) onDeliverAck(ev cellnet.Event) {
	h.mu.RLock()
	authed := h.authed[ev.Session().ID()]
	h.mu.RUnlock()
	if !authed {
		return
	}
	msg := ev.Message().(*pb.PayDeliverAck)
	result := "failed"
	if msg.Code == 0 && msg.Online {
		result = "online"
	} else if msg.Code == 0 {
		result = "offline"
	}
	payDeliveries.WithLabelValues(result).Inc()
	h.mgr.OnDeliverAck(msg.OrderId, msg.Online, msg.Code, msg.Reason)
}

func platformName(p pb.PayPlatform) string {
	switch p {
	case pb.PayPlatform_PAY_PLATFORM_APPLE:
		return model.PlatformApple
	case pb.PayPlatform_PAY_PLATFORM_GOOGLE:
		return model.PlatformGoogle
	default:
		return ""
	}
}

func productType(t model.ProductType) pb.PayProductType {
	switch t {
	case model.ProductTypeConsumable:
		return pb.PayProductType_PAY_PRODUCT_TYPE_CONSUMABLE
	case model.ProductTypeNonConsumable:
		return pb.PayProductType_PAY_PRODUCT_TYPE_NON_CONSUMABLE
	case model.ProductTypeSubscription:
		return pb.PayProductType_PAY_PRODUCT_TYPE_SUBSCRIPTION
	default:
		return pb.PayProductType_PAY_PRODUCT_TYPE_UNSPECIFIED
	}
}

func productRewards(in []*datapb.Reward) []*pb.TaskReward {
	out := make([]*pb.TaskReward, 0, len(in))
	for _, r := range in {
		out = append(out, &pb.TaskReward{Type: pb.TaskRewardType(r.Type), Id: r.Id, Count: r.Count})
	}
	return out
}

func rewards(in []model.Reward) []*pb.TaskReward {
	out := make([]*pb.TaskReward, 0, len(in))
	for _, r := range in {
		out = append(out, &pb.TaskReward{Type: pb.TaskRewardType(r.Type), Id: r.ID, Count: r.Count})
	}
	return out
}
