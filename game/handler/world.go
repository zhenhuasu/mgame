package handler

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerWorldHandlers 注册大地图客户端协议。
func registerWorldHandlers(h *Handler) {
	h.registerAuthed(&pb.WorldSyncReq{}, h.onWorldSync)
	h.registerAuthed(&pb.WorldViewportReq{}, h.onWorldViewport)
	h.registerAuthed(&pb.TileDetailReq{}, h.onTileDetail)
}

// onWorldSync 请求角色主城。首次请求由 world 分配落点并持久化。
func (h *Handler) onWorldSync(ev cellnet.Event, rc svcproc.TransmitContext) {
	role, ok := h.requireRole(ev.Session(), rc, errAckWorldSync)
	if !ok {
		return
	}
	if h.world == nil || !h.world.SyncRole(rc.UID, role) {
		log.Warnf("world sync unavailable uid=%d role=%d", rc.UID, role.ID)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckWorldSync("world unavailable"))
	}
}

// onWorldViewport 请求以中心坐标为中心的 chunk 视口。
func (h *Handler) onWorldViewport(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.WorldViewportReq)
	h.forwardRoleMessage(ev.Session(), rc, req, errAckWorldViewport, h.worldSender(), "world unavailable")
}

// onTileDetail 请求单个地块详情。
func (h *Handler) onTileDetail(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.TileDetailReq)
	h.forwardRoleMessage(ev.Session(), rc, req, errAckTileDetail, h.worldSender(), "world unavailable")
}

// worldSender 避免在 h.world 为 nil 时取方法值导致 panic。
func (h *Handler) worldSender() func(*pb.Transmit) bool {
	if h.world == nil {
		return nil
	}
	return h.world.Send
}

// ForwardWorldS2C 实现 client/world.Forwarder：world 回包经 gate 回投客户端。
func (h *Handler) ForwardWorldS2C(uid int64, msgID uint32, payload []byte) {
	if !h.sendEncodedToUID(uid, msgID, payload) {
		log.Warnf("world s2c uid=%d msgid=%d: session gone", uid, msgID)
	}
}

// PushWorld 实现 client/world.Forwarder：role_ids 为空时广播给所有在线角色。
func (h *Handler) PushWorld(roleIDs []int64, msgID uint32, payload []byte) {
	packet := &pb.ForwardS2C{MsgId: msgID, Payload: payload}
	if len(roleIDs) == 0 {
		h.broadcastEncoded(packet, 0)
		return
	}
	h.sendEncodedToRoles(packet, roleIDs, 0)
}

// ResyncWorldCities world 重连后为当前进程所有在线角色补发主城同步。
func (h *Handler) ResyncWorldCities() {
	if h.world == nil {
		return
	}
	for _, ou := range h.mgr.OnlineUsers() {
		if ou.User == nil || ou.User.OnlineRole == nil {
			continue
		}
		if !h.world.SyncRole(ou.User.UID, ou.User.OnlineRole) {
			log.Warnf("resync world role=%d: world unavailable", ou.User.OnlineRole.ID)
			return
		}
	}
}

func errAckWorldSync(reason string) interface{} {
	return &pb.WorldSyncAck{Code: 1, Reason: reason}
}

func errAckWorldViewport(reason string) interface{} {
	return &pb.WorldViewportAck{Code: 1, Reason: reason}
}

func errAckTileDetail(reason string) interface{} {
	return &pb.TileDetailAck{Code: 1, Reason: reason}
}
