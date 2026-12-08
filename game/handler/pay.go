package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/game/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func registerPayHandlers(h *Handler) {
	h.registerAuthed(&pb.PayProductListReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardPay(ev, rc, errAckPayProducts)
	})
	h.registerAuthed(&pb.PayCreateOrderReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardPay(ev, rc, errAckPayCreateOrder)
	})
	h.registerAuthed(&pb.PaySubmitReceiptReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardPay(ev, rc, errAckPaySubmitReceipt)
	})
	h.registerAuthed(&pb.PayOrderQueryReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardPay(ev, rc, errAckPayQueryOrder)
	})
}

func (h *Handler) forwardPay(ev cellnet.Event, rc svcproc.TransmitContext, errAck func(string) interface{}) {
	role, ok := h.requireRole(ev.Session(), rc, errAck)
	if !ok {
		return
	}
	data, meta, err := codec.EncodeMessage(ev.Message(), nil)
	if err != nil {
		log.Errorf("encode pay req uid=%d %T: %v", rc.UID, ev.Message(), err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAck("encode failed"))
		return
	}
	t := &pb.Transmit{
		Uid:       rc.UID,
		RoleId:    role.ID,
		RoleName:  role.Name,
		RoleLevel: role.Level,
		MsgId:     uint32(meta.ID),
		Payload:   data,
	}
	if h.pay == nil || !h.pay.Send(t) {
		log.Warnf("pay unavailable uid=%d role=%d %T", rc.UID, role.ID, ev.Message())
		h.replyForwardS2C(ev.Session(), rc.UID, errAck("pay unavailable"))
	}
}

// ForwardPayS2C 实现 game/client/pay.Forwarder：支付回包经 ForwardS2C 返回客户端。
func (h *Handler) ForwardPayS2C(uid int64, msgID uint32, payload []byte) {
	ou, ok := h.mgr.Get(uid)
	if !ok || ou.Session == nil {
		log.Warnf("pay s2c drop uid=%d msgid=%d: client offline", uid, msgID)
		return
	}
	ou.Session.Send(&pb.ForwardS2C{Uid: uid, MsgId: msgID, Payload: payload})
}

// HandlePayDeliver 实现 game/client/pay.Forwarder：在线直发或离线邮件。
func (h *Handler) HandlePayDeliver(req *pb.PayDeliverReq, reply func(online bool, code int32, reason string)) {
	if req == nil {
		reply(false, 1, "empty deliver request")
		return
	}
	uid, online := h.mgr.FindOnlineByRole(req.RoleId)
	if !online {
		if req.OnlineOnly {
			reply(false, 0, "")
			return
		}
		h.sendPayMail(req, reply)
		return
	}
	if !req.OnlineOnly {
		h.sendPayMail(req, reply)
		return
	}
	rewards, err := payRewards(req.Rewards)
	if err != nil {
		reply(true, 1, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	already, err := h.mgr.GrantPayRewards(ctx, uid, req.RoleId, req.OrderId, rewards)
	if err != nil {
		log.Warnf("pay deliver uid=%d role=%d order=%d: %v", uid, req.RoleId, req.OrderId, err)
		reply(true, 1, err.Error())
		return
	}
	h.notifyPayOrder(uid, req)
	log.Infof("pay delivered uid=%d role=%d order=%d already=%v", uid, req.RoleId, req.OrderId, already)
	reply(true, 0, "")
}

func (h *Handler) sendPayMail(req *pb.PayDeliverReq, reply func(online bool, code int32, reason string)) {
	if h.mail == nil {
		reply(false, 1, "mail unavailable")
		return
	}
	atts := make([]*pb.MailAttachment, 0, len(req.Rewards))
	for _, r := range req.Rewards {
		switch pb.TaskRewardType(r.Type) {
		case pb.TaskRewardType_TASK_REWARD_TYPE_ITEM:
			atts = append(atts, &pb.MailAttachment{Type: pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_ITEM, Id: r.Id, Count: r.Count})
		case pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY:
			atts = append(atts, &pb.MailAttachment{Type: pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_CURRENCY, Id: r.Id, Count: r.Count})
		default:
			reply(false, 1, "invalid pay reward type")
			return
		}
	}
	title := req.MailTitle
	if title == "" {
		title = "支付到账通知"
	}
	content := req.MailContent
	if content == "" {
		content = "您的购买已到账，请查收附件。"
	}
	ok := h.mail.Send(&pb.MailSendReq{
		Type:           pb.MailType_MAIL_TYPE_SYSTEM,
		Title:          title,
		Content:        content,
		SenderName:     "系统",
		Attachments:    atts,
		RoleIds:        []int64{req.RoleId},
		IdempotencyKey: fmt.Sprintf("pay:%d", req.OrderId),
	}, 5*time.Second, func(ack *pb.MailSendAck, err error) {
		if err != nil {
			log.Warnf("pay offline mail role=%d order=%d: %v", req.RoleId, req.OrderId, err)
			reply(false, 1, err.Error())
			return
		}
		if ack.Code != 0 {
			reply(false, ack.Code, ack.Reason)
			return
		}
		log.Infof("pay offline mail role=%d order=%d attachments=%d", req.RoleId, req.OrderId, len(atts))
		reply(false, 0, "")
	})
	if !ok {
		reply(false, 1, "mail unavailable")
	}
}

func (h *Handler) notifyPayOrder(uid int64, req *pb.PayDeliverReq) {
	ou, ok := h.mgr.Get(uid)
	if !ok || ou.Session == nil {
		return
	}
	sendForwardS2C(ou.Session, uid, &pb.PayOrderNotify{OrderId: req.OrderId, Status: 3, Rewards: req.Rewards})
}

func payRewards(in []*pb.TaskReward) ([]model.TaskReward, error) {
	out := make([]model.TaskReward, 0, len(in))
	for _, r := range in {
		if r.Count <= 0 {
			return nil, fmt.Errorf("invalid reward count")
		}
		switch pb.TaskRewardType(r.Type) {
		case pb.TaskRewardType_TASK_REWARD_TYPE_ITEM:
			out = append(out, model.TaskReward{Type: model.GoodsItem, ID: r.Id, Count: r.Count})
		case pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY:
			out = append(out, model.TaskReward{Type: model.GoodsCurrency, ID: r.Id, Count: r.Count})
		default:
			return nil, fmt.Errorf("invalid reward type")
		}
	}
	return out, nil
}

func errAckPayProducts(reason string) interface{} {
	return &pb.PayProductListAck{Code: 1, Reason: reason}
}

func errAckPayCreateOrder(reason string) interface{} {
	return &pb.PayCreateOrderAck{Code: 1, Reason: reason}
}

func errAckPaySubmitReceipt(reason string) interface{} {
	return &pb.PaySubmitReceiptAck{Code: 1, Reason: reason}
}

func errAckPayQueryOrder(reason string) interface{} {
	return &pb.PayOrderQueryAck{Code: 1, Reason: reason}
}
