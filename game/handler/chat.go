package handler

import (
	"context"

	"github.com/davyxu/cellnet"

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
	var sender func(*pb.Transmit) bool
	if h.chat != nil {
		sender = h.chat.SendChat
	}
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAck, sender, "chat unavailable")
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

// ForwardChatS2C 实现 chat 回包经 ForwardS2C 返回客户端
func (h *Handler) ForwardChatS2C(uid int64, msgID uint32, payload []byte) {
	if !h.sendEncodedToUID(uid, msgID, payload) {
		log.Warnf("chat s2c drop uid=%d msgid=%d: client offline", uid, msgID)
	}
}

// PushChat 实现 game/client/chat.Forwarder：按目标下发 ChatNotify
func (h *Handler) PushChat(all bool, roleIDs []int64, excludeRoleID int64, msg *pb.ChatMessage) {
	packet, err := encodeForwardPacket(0, &pb.ChatNotify{Message: msg})
	if err != nil {
		log.Errorf("encode chat notify: %v", err)
		return
	}
	if all {
		h.broadcastEncoded(packet, excludeRoleID)
		return
	}
	h.sendEncodedToRoles(packet, roleIDs, excludeRoleID)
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
func (h *Handler) GuildMembershipChanged(roleID, oldGuildID, newGuildID int64, event, remaining int32) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	online, err := h.mgr.UpdateRoleGuild(ctx, roleID, newGuildID)
	cancel()
	if err != nil {
		log.Warnf("update role guild role=%d old=%d new=%d: %v", roleID, oldGuildID, newGuildID, err)
	}
	if h.chat != nil && !h.chat.SyncGuild(roleID, oldGuildID, newGuildID) {
		log.Warnf("chat guild sync role=%d old=%d new=%d: chat unavailable", roleID, oldGuildID, newGuildID)
	}
	// 公会可能是解散清理，即使角色在线也必须通知 world；失败仅告警，由后续成员/请求补偿。
	if h.world != nil && !h.world.SyncGuild(roleID, oldGuildID, newGuildID, event, remaining) {
		log.Warnf("world guild sync role=%d old=%d new=%d event=%d remaining=%d: world unavailable", roleID, oldGuildID, newGuildID, event, remaining)
	}
	log.Infof("guild membership role=%d old=%d new=%d event=%d remaining=%d online=%v", roleID, oldGuildID, newGuildID, event, remaining, online)
}
