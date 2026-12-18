package handler

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/game/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func encodeForwardPacket(uid int64, msg interface{}) (*pb.ForwardS2C, error) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		return nil, err
	}
	return &pb.ForwardS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data}, nil
}

func (h *Handler) replyForwardS2C(ses cellnet.Session, uid int64, msg interface{}) {
	packet, err := encodeForwardPacket(uid, msg)
	if err != nil {
		log.Errorf("encode forward reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(packet)
}

func (h *Handler) sendForwardPacketToUID(uid int64, packet *pb.ForwardS2C) bool {
	ou, ok := h.mgr.Get(uid)
	if !ok || ou.Session == nil {
		return false
	}
	// 广播/按角色投递时复用同一模板包，但 gate 按 uid 路由到客户端会话，
	// 因此发给不同在线用户前必须填入各自的 uid。
	if packet.GetUid() != uid {
		cp := *packet
		cp.Uid = uid
		packet = &cp
	}
	ou.Session.Send(packet)
	return true
}

func (h *Handler) sendForwardToUID(uid int64, msg interface{}) bool {
	packet, err := encodeForwardPacket(uid, msg)
	if err != nil {
		log.Errorf("encode forward uid=%d %T: %v", uid, msg, err)
		return false
	}
	return h.sendForwardPacketToUID(uid, packet)
}

func (h *Handler) sendEncodedToUID(uid int64, msgID uint32, payload []byte) bool {
	return h.sendForwardPacketToUID(uid, &pb.ForwardS2C{Uid: uid, MsgId: msgID, Payload: payload})
}

func (h *Handler) sendEncodedToRole(roleID int64, msgID uint32, payload []byte) bool {
	uid, ok := h.mgr.FindOnlineByRole(roleID)
	if !ok {
		return false
	}
	return h.sendEncodedToUID(uid, msgID, payload)
}

func (h *Handler) broadcastEncoded(packet *pb.ForwardS2C, excludeRoleID int64) {
	for _, ou := range h.mgr.OnlineUsers() {
		if ou.Session == nil || ou.User == nil || ou.User.OnlineRole == nil {
			continue
		}
		if excludeRoleID != 0 && ou.User.OnlineRole.ID == excludeRoleID {
			continue
		}
		h.sendForwardPacketToUID(ou.UID, packet)
	}
}

func (h *Handler) sendEncodedToRoles(packet *pb.ForwardS2C, roleIDs []int64, excludeRoleID int64) {
	for _, roleID := range roleIDs {
		if roleID <= 0 || roleID == excludeRoleID {
			continue
		}
		h.sendForwardPacketToRole(packet, roleID)
	}
}

func (h *Handler) sendForwardPacketToRole(packet *pb.ForwardS2C, roleID int64) bool {
	uid, ok := h.mgr.FindOnlineByRole(roleID)
	if !ok {
		return false
	}
	return h.sendForwardPacketToUID(uid, packet)
}

func (h *Handler) forwardRoleMessage(ses cellnet.Session, rc svcproc.TransmitContext, req interface{},
	errAck func(string) interface{}, sender func(*pb.Transmit) bool, unavailable string) {
	role, ok := h.requireRole(ses, rc, errAck)
	if !ok {
		return
	}
	data, meta, err := codec.EncodeMessage(req, nil)
	if err != nil {
		log.Errorf("encode request uid=%d %T: %v", rc.UID, req, err)
		h.replyForwardS2C(ses, rc.UID, errAck("encode failed"))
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
	if sender == nil || !sender(t) {
		log.Warnf("service unavailable uid=%d role=%d %T", rc.UID, role.ID, req)
		h.replyForwardS2C(ses, rc.UID, errAck(unavailable))
	}
}

func toTransmit(rc svcproc.TransmitContext, role *model.Role, msg interface{}) (*pb.Transmit, error) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		return nil, err
	}
	return &pb.Transmit{
		Uid:       rc.UID,
		RoleId:    role.ID,
		RoleName:  role.Name,
		RoleLevel: role.Level,
		MsgId:     uint32(meta.ID),
		Payload:   data,
	}, nil
}
