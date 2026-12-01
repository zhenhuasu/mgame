package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/game/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerMailHandlers 注册邮件最终协议（列表/详情/已读转发，领取特殊处理）
func registerMailHandlers(h *Handler) {
	h.registerAuthed(&pb.MailListReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardMail(ev, rc, errAckMailList)
	})
	h.registerAuthed(&pb.MailDetailReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardMail(ev, rc, errAckMailDetail)
	})
	h.registerAuthed(&pb.MailReadReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardMail(ev, rc, errAckMailRead)
	})
	h.registerAuthed(&pb.ClaimMailReq{}, h.onClaimMail)
}

// forwardMail 校验在线角色后把列表/详情/已读请求封成 Transmit 发往 mail
func (h *Handler) forwardMail(ev cellnet.Event, rc svcproc.TransmitContext, errAck func(string) interface{}) {
	role, ok := h.requireRole(ev.Session(), rc, errAck)
	if !ok {
		return
	}
	data, meta, err := codec.EncodeMessage(ev.Message(), nil)
	if err != nil {
		log.Errorf("encode mail req uid=%d %T: %v", rc.UID, ev.Message(), err)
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
	if h.mail == nil || !h.mail.SendMail(t) {
		log.Warnf("mail unavailable uid=%d role=%d %T", rc.UID, role.ID, ev.Message())
		h.replyForwardS2C(ev.Session(), rc.UID, errAck("mail unavailable"))
	}
}

// onClaimMail 领取附件：mail 原子返回附件 → game 入包 → 失败 unclaim
func (h *Handler) onClaimMail(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ClaimMailReq)
	role, ok := h.requireRole(ev.Session(), rc, errAckClaimMail)
	if !ok {
		return
	}
	if h.mail == nil {
		h.replyForwardS2C(ev.Session(), rc.UID, errAckClaimMail("mail unavailable"))
		return
	}
	uid, roleID := rc.UID, role.ID
	if !h.mail.Claim(roleID, req.MailId, 3*time.Second, func(ack *pb.MailClaimAttachmentAck, err error) {
		h.finishMailClaim(uid, roleID, req.MailId, ack, err)
	}) {
		log.Warnf("mail unavailable uid=%d role=%d claim", uid, roleID)
		h.replyForwardS2C(ev.Session(), uid, errAckClaimMail("mail unavailable"))
	}
}

func (h *Handler) finishMailClaim(uid, roleID, mailID int64, ack *pb.MailClaimAttachmentAck, err error) {
	if err != nil {
		log.Warnf("mail claim uid=%d role=%d mail=%d: %v", uid, roleID, mailID, err)
		h.replyMail(uid, &pb.ClaimMailAck{Code: 1, Reason: err.Error()})
		return
	}
	if ack == nil || ack.Code != 0 {
		reason := "claim failed"
		if ack != nil {
			reason = ack.Reason
			if ack.AlreadyClaimed {
				reason = "mail already claimed"
			}
		}
		h.replyMail(uid, &pb.ClaimMailAck{Code: 1, Reason: reason})
		return
	}

	rewards := make([]model.TaskReward, 0, len(ack.Attachments))
	for _, a := range ack.Attachments {
		switch a.Type {
		case pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_ITEM:
			rewards = append(rewards, model.TaskReward{Type: model.GoodsItem, ID: a.Id, Count: a.Count})
		case pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_CURRENCY:
			rewards = append(rewards, model.TaskReward{Type: model.GoodsCurrency, ID: a.Id, Count: a.Count})
		default:
			h.unclaimMail(roleID, mailID, ack.ClaimToken)
			h.replyMail(uid, &pb.ClaimMailAck{Code: 1, Reason: "invalid attachment"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err = h.mgr.GrantGoods(ctx, uid, rewards)
	cancel()
	if err != nil {
		log.Warnf("mail grant uid=%d role=%d mail=%d: %v", uid, roleID, mailID, err)
		h.unclaimMail(roleID, mailID, ack.ClaimToken)
		h.replyMail(uid, &pb.ClaimMailAck{Code: 1, Reason: err.Error()})
		return
	}
	log.Infof("mail claimed uid=%d role=%d mail=%d attachments=%d", uid, roleID, mailID, len(rewards))
	h.replyMail(uid, &pb.ClaimMailAck{
		Code: 0, Attachments: ack.Attachments, Unread: ack.Unread, Mail: ack.Mail,
	})
}

func (h *Handler) unclaimMail(roleID, mailID int64, token string) {
	if h.mail == nil || token == "" {
		return
	}
	if !h.mail.Unclaim(roleID, mailID, token, 3*time.Second, func(ack *pb.MailUnclaimAck, err error) {
		if err != nil || ack == nil || ack.Code != 0 {
			log.Errorf("mail unclaim role=%d mail=%d: err=%v ack=%+v", roleID, mailID, err, ack)
		}
	}) {
		log.Errorf("mail unclaim unavailable role=%d mail=%d", roleID, mailID)
	}
}

func (h *Handler) replyMail(uid int64, msg interface{}) {
	ou, ok := h.mgr.Get(uid)
	if !ok || ou.Session == nil {
		log.Warnf("mail reply drop uid=%d %T: client offline", uid, msg)
		return
	}
	h.replyForwardS2C(ou.Session, uid, msg)
}

func errAckMailList(reason string) interface{} {
	return &pb.MailListAck{Code: 1, Reason: reason}
}

func errAckMailDetail(reason string) interface{} {
	return &pb.MailDetailAck{Code: 1, Reason: reason}
}

func errAckMailRead(reason string) interface{} {
	return &pb.MailReadAck{Code: 1, Reason: reason}
}

func errAckClaimMail(reason string) interface{} {
	return &pb.ClaimMailAck{Code: 1, Reason: reason}
}

// ForwardMailS2C 实现 game/client/mail.Forwarder：邮件回包经 ForwardS2C 返回客户端
func (h *Handler) ForwardMailS2C(uid int64, msgID uint32, payload []byte) {
	ou, ok := h.mgr.Get(uid)
	if !ok || ou.Session == nil {
		log.Warnf("mail s2c drop uid=%d msgid=%d: client offline", uid, msgID)
		return
	}
	ou.Session.Send(&pb.ForwardS2C{Uid: uid, MsgId: msgID, Payload: payload})
}

// PushMail 实现 game/client/mail.Forwarder：按在线角色下发 MailNotify
func (h *Handler) PushMail(roleIDs []int64, mail *pb.MailInfo) {
	if mail == nil {
		return
	}
	ntf := &pb.MailNotify{Mail: mail}
	for _, roleID := range roleIDs {
		if roleID <= 0 {
			continue
		}
		uid, ok := h.mgr.FindOnlineByRole(roleID)
		if !ok {
			continue
		}
		ou, ok := h.mgr.Get(uid)
		if !ok || ou.Session == nil {
			continue
		}
		sendForwardS2C(ou.Session, uid, ntf)
	}
}
