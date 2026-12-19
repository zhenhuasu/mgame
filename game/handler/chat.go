package handler

import (
	"context"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	pb "github.com/zhenhuasu/mgame/proto"
)

// ChatSender game→chat 发送接口（TCP Pool / MQPool 实现；nil = 无聊天服务）
type ChatSender interface {
	// SendChat 发送聊天请求；onFail 由异步后端在超时/不可用时回调（TCP 忽略）。
	SendChat(t *pb.Transmit, onFail func()) bool
	SyncGuild(roleID, oldGuildID, newGuildID int64, version uint64) bool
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

// forwardChat 校验在线角色后把请求封成 Transmit 发往 chat（角色信息以 game 为准）。
// MQ 后端异步等待响应；超时/不可用时经 onFail 在事件队列内回错误 Ack。
func (h *Handler) forwardChat(ev cellnet.Event, rc svcproc.TransmitContext, errAck func(string) interface{}) {
	role, ok := h.requireRole(ev.Session(), rc, errAck)
	if !ok {
		return
	}
	t, err := toTransmit(rc, role, ev.Message())
	if err != nil {
		log.Errorf("encode chat request uid=%d %T: %v", rc.UID, ev.Message(), err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAck("encode failed"))
		return
	}
	fail := func() {
		h.replyForwardS2C(ev.Session(), rc.UID, errAck("chat unavailable"))
	}
	if h.chat == nil || !h.chat.SendChat(t, fail) {
		log.Warnf("chat unavailable uid=%d role=%d %T", rc.UID, role.ID, ev.Message())
		fail()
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

// ForwardChatS2C 实现 chat 回包经 ForwardS2C 返回客户端
func (h *Handler) ForwardChatS2C(uid int64, msgID uint32, payload []byte) {
	if !h.sendEncodedToUID(uid, msgID, payload) {
		log.Warnf("chat s2c drop uid=%d msgid=%d: client offline", uid, msgID)
	}
}

// PushChat 实现 game/client/chat.Forwarder：按目标下发 ChatNotify。
// 公会频道额外按角色当前 GuildID 过滤，避免成员变更后旧房间成员仍收到消息。
func (h *Handler) PushChat(all bool, roleIDs []int64, excludeRoleID int64, msg *pb.ChatMessage) {
	packet, err := encodeForwardPacket(0, &pb.ChatNotify{Message: msg})
	if err != nil {
		log.Errorf("encode chat notify: %v", err)
		return
	}
	if msg != nil && msg.Channel == pb.ChatChannel_CHAT_CHANNEL_GUILD {
		h.sendEncodedToGuild(packet, msg.GuildId, all, roleIDs, excludeRoleID)
		return
	}
	if all {
		h.broadcastEncoded(packet, excludeRoleID)
		return
	}
	h.sendEncodedToRoles(packet, roleIDs, excludeRoleID)
}

// sendEncodedToGuild 仅向当前仍属于 guildID 的在线角色下发公会聊天。
func (h *Handler) sendEncodedToGuild(packet *pb.ForwardS2C, guildID int64, all bool, roleIDs []int64, excludeRoleID int64) {
	if guildID <= 0 {
		return
	}
	var allowed map[int64]struct{}
	if !all {
		allowed = make(map[int64]struct{}, len(roleIDs))
		for _, id := range roleIDs {
			if id > 0 && id != excludeRoleID {
				allowed[id] = struct{}{}
			}
		}
	}
	for _, ou := range h.mgr.OnlineUsers() {
		if ou.Session == nil || ou.User == nil || ou.User.OnlineRole == nil {
			continue
		}
		role := ou.User.OnlineRole
		if role.GuildID != guildID || role.ID == excludeRoleID {
			continue
		}
		if allowed != nil {
			if _, ok := allowed[role.ID]; !ok {
				continue
			}
		}
		h.sendForwardPacketToUID(ou.UID, packet)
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
		if !h.chat.SyncGuild(role.ID, 0, role.GuildID, role.GuildVersion) {
			log.Warnf("chat resync guild role=%d guild=%d: chat unavailable", role.ID, role.GuildID)
		}
	}
}

// GuildMembershipChanged 实现 game/client/guild.Forwarder：公会成员变化 → 持久化角色 guild_id → 同步 chat 房间
func (h *Handler) GuildMembershipChanged(roleID, oldGuildID, newGuildID int64, event, remaining int32) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	online, version, err := h.mgr.UpdateRoleGuild(ctx, roleID, newGuildID)
	cancel()
	if err != nil {
		version = 0 // 持久化失败版本未知：chat 已有版本时跳过，未初始化时保持旧语义
		log.Warnf("update role guild role=%d old=%d new=%d: %v", roleID, oldGuildID, newGuildID, err)
	}
	if h.chat != nil && !h.chat.SyncGuild(roleID, oldGuildID, newGuildID, version) {
		log.Warnf("chat guild sync role=%d old=%d new=%d version=%d: chat unavailable", roleID, oldGuildID, newGuildID, version)
	}
	// 公会可能是解散清理，即使角色在线也必须通知 world；失败仅告警，由后续成员/请求补偿。
	if h.world != nil && !h.world.SyncGuild(roleID, oldGuildID, newGuildID, event, remaining) {
		log.Warnf("world guild sync role=%d old=%d new=%d event=%d remaining=%d: world unavailable", roleID, oldGuildID, newGuildID, event, remaining)
	}
	log.Infof("guild membership role=%d old=%d new=%d event=%d remaining=%d online=%v", roleID, oldGuildID, newGuildID, event, remaining, online)
}
