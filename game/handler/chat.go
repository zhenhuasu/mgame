package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/core/svcproc"
	pb "github.com/zhenhuasu/mgame/proto"
)

// ChatSender game→chat 发送接口（client/chat.Pool 实现；nil = 无聊天服务）
type ChatSender interface {
	SendChat(t *pb.Transmit) bool
	SyncGuild(roleID, oldGuildID, newGuildID int64) bool
}

// registerChatHandlers 注册聊天客户端协议（经 gate 默认转发到 game）
func registerChatHandlers(h *Handler) {
	h.registerAuthed(&pb.ChatSendReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardChat(ev, rc, errAckChatSend)
	})
	h.registerAuthed(&pb.ChatHistoryReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardChat(ev, rc, errAckChatHistory)
	})
	h.registerAuthed(&pb.ChatReadReq{}, func(ev cellnet.Event, rc svcproc.TransmitContext) {
		h.forwardChat(ev, rc, errAckChatRead)
	})
}

// forwardChat 校验在线角色后把请求封成 Transmit 发往 chat（角色信息以 game 为准）
func (h *Handler) forwardChat(ev cellnet.Event, rc svcproc.TransmitContext, errAck func(string) interface{}) {
	role, ok := h.requireRole(ev.Session(), rc, errAck)
	if !ok {
		return
	}
	data, meta, err := codec.EncodeMessage(ev.Message(), nil)
	if err != nil {
		log.Errorf("encode chat req uid=%d %T: %v", rc.UID, ev.Message(), err)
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
	if h.chat == nil || !h.chat.SendChat(t) {
		log.Warnf("chat unavailable uid=%d role=%d %T", rc.UID, role.ID, ev.Message())
		h.replyForwardS2C(ev.Session(), rc.UID, errAck("chat unavailable"))
	}
}

func errAckChatSend(reason string) interface{} {
	return &pb.ChatSendAck{Code: 1, Reason: reason}
}

func errAckChatHistory(reason string) interface{} {
	return &pb.ChatHistoryAck{Code: 1, Reason: reason}
}

func errAckChatRead(reason string) interface{} {
	return &pb.ChatReadAck{Code: 1, Reason: reason}
}

// ForwardChatS2C 实现 game/client/chat.Forwarder：聊天回包经 ForwardS2C 返回客户端
func (h *Handler) ForwardChatS2C(uid int64, msgID uint32, payload []byte) {
	ou, ok := h.mgr.Get(uid)
	if !ok || ou.Session == nil {
		log.Warnf("chat s2c drop uid=%d msgid=%d: client offline", uid, msgID)
		return
	}
	ou.Session.Send(&pb.ForwardS2C{Uid: uid, MsgId: msgID, Payload: payload})
}

// PushChat 实现 game/client/chat.Forwarder：按目标下发 ChatNotify
func (h *Handler) PushChat(all bool, roleIDs []int64, excludeRoleID int64, msg *pb.ChatMessage) {
	ntf := &pb.ChatNotify{Message: msg}
	if all {
		for _, ou := range h.mgr.OnlineUsers() {
			if ou.Session == nil || ou.User.OnlineRole == nil {
				continue
			}
			if excludeRoleID != 0 && ou.User.OnlineRole.ID == excludeRoleID {
				continue
			}
			sendForwardS2C(ou.Session, ou.UID, ntf)
		}
		return
	}
	for _, roleID := range roleIDs {
		if roleID == 0 || roleID == excludeRoleID {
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

// ResyncChatGuild chat 重连后补同步本进程在线角色的公会房间
func (h *Handler) ResyncChatGuild() {
	if h.chat == nil {
		return
	}
	for _, ou := range h.mgr.OnlineUsers() {
		role := ou.User.OnlineRole
		if role == nil {
			continue
		}
		if !h.chat.SyncGuild(role.ID, 0, role.GuildID) {
			log.Warnf("chat resync guild role=%d guild=%d: chat unavailable", role.ID, role.GuildID)
		}
	}
}

// GuildMembershipChanged 实现 game/client/guild.Forwarder：公会成员变化 → 持久化角色 guild_id → 同步 chat 房间
func (h *Handler) GuildMembershipChanged(roleID, oldGuildID, newGuildID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	online, err := h.mgr.UpdateRoleGuild(ctx, roleID, newGuildID)
	cancel()
	if err != nil {
		log.Warnf("update role guild role=%d old=%d new=%d: %v", roleID, oldGuildID, newGuildID, err)
	}
	if h.chat == nil {
		return
	}
	if !h.chat.SyncGuild(roleID, oldGuildID, newGuildID) {
		log.Warnf("chat guild sync role=%d old=%d new=%d: chat unavailable", roleID, oldGuildID, newGuildID)
	}
	log.Infof("guild membership role=%d old=%d new=%d online=%v", roleID, oldGuildID, newGuildID, online)
}
