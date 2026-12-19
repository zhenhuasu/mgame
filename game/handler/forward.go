package handler

import (
	"context"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerForwardHandlers 注册客户端最终协议处理函数（svcproc 已解包 Transmit）
func registerForwardHandlers(h *Handler) {
	h.registerAuthed(&pb.HelloReq{}, h.onHello)
	h.registerAuthed(&pb.CreateRoleReq{}, h.onCreateRole)
	h.registerAuthed(&pb.EnterGameReq{}, h.onEnterGame)
	registerTaskHandlers(h)
	registerItemHandlers(h)
	registerGuildHandlers(h)
	registerChatHandlers(h)
	registerMailHandlers(h)
	registerActivityHandlers(h)
	registerPayHandlers(h)
	registerWorldHandlers(h)
}

// onHello 演示消息
func (h *Handler) onHello(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.HelloReq)
	h.replyForwardS2C(ev.Session(), rc.UID, &pb.HelloAck{Content: req.Content})
	log.Infof("hello uid=%d content=%q", rc.UID, req.Content)
}

// onCreateRole 创建角色（须已登录进本实例）
func (h *Handler) onCreateRole(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.CreateRoleReq)
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	role, err := h.mgr.CreateRole(ctx, rc.UID, req.Name)
	if err != nil {
		gameRoleCreates.WithLabelValues("failed").Inc()
		log.Warnf("create role uid=%d name=%q: %v", rc.UID, req.Name, err)
		h.replyForwardS2C(ev.Session(), rc.UID, &pb.CreateRoleAck{Code: 1, Reason: clientReason(err)})
		return
	}
	gameRoleCreates.WithLabelValues("ok").Inc()
	log.Infof("create role uid=%d account-role=%d name=%q", rc.UID, role.ID, role.Name)
	h.replyForwardS2C(ev.Session(), rc.UID, &pb.CreateRoleAck{Code: 0, Role: toRoleInfo1(role)})
}

// onEnterGame 进入游戏：选择/自动创建角色并置为在线角色
func (h *Handler) onEnterGame(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.EnterGameReq)
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	role, err := h.mgr.EnterGame(ctx, rc.UID, req.RoleId)
	if err != nil {
		gameEnters.WithLabelValues("failed").Inc()
		log.Warnf("enter game uid=%d role_id=%d: %v", rc.UID, req.RoleId, err)
		h.replyForwardS2C(ev.Session(), rc.UID, &pb.EnterGameAck{Code: 1, Reason: clientReason(err)})
		return
	}
	gameEnters.WithLabelValues("ok").Inc()
	log.Infof("enter game uid=%d role_id=%d name=%q", rc.UID, role.ID, role.Name)
	h.replyForwardS2C(ev.Session(), rc.UID, &pb.EnterGameAck{Code: 0, Role: toRoleInfo1(role)})
	if h.chat != nil && !h.chat.SyncGuild(role.ID, 0, role.GuildID, role.GuildVersion) {
		log.Warnf("chat guild sync on enter role=%d guild=%d version=%d: chat unavailable", role.ID, role.GuildID, role.GuildVersion)
	}
	if h.world != nil && !h.world.SyncRole(rc.UID, role) {
		log.Warnf("world sync on enter role=%d: world unavailable", role.ID)
	}
}
