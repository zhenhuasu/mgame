package handler

import (
	"context"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/guild/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerRequests 逐个注册公会最终协议，每个协议绑定独立强类型处理函数
func registerRequests(h *Handler) {
	registerReq(h, &pb.CreateGuildReq{}, h.onCreateGuild)
	registerReq(h, &pb.JoinGuildReq{}, h.onJoinGuild)
	registerReq(h, &pb.LeaveGuildReq{}, h.onLeaveGuild)
	registerReq(h, &pb.KickGuildMemberReq{}, h.onKickMember)
	registerReq(h, &pb.TransferLeaderReq{}, h.onTransferLeader)
	registerReq(h, &pb.SetGuildNoticeReq{}, h.onSetNotice)
	registerReq(h, &pb.SetJoinModeReq{}, h.onSetJoinMode)
	registerReq(h, &pb.SetMemberPositionReq{}, h.onSetPosition)
	registerReq(h, &pb.DisbandGuildReq{}, h.onDisbandGuild)
	registerReq(h, &pb.GetGuildInfoReq{}, h.onGetGuildInfo)
	registerReq(h, &pb.ListGuildsReq{}, h.onListGuilds)
	registerReq(h, &pb.InviteMemberReq{}, h.onInviteMember)
	registerReq(h, &pb.ListInvitesReq{}, h.onListInvites)
	registerReq(h, &pb.RespondInviteReq{}, h.onRespondInvite)
}

// registerReq 将最终协议注册到强类型处理函数：事件队列内完成校验后提交 worker，
// worker 只捕获会话、传输上下文与消息值，不持有可复用的 cellnet.Event。
func registerReq[T any](h *Handler, proto *T,
	fn func(cellnet.Session, svcproc.TransmitContext, *T)) {
	net.Register(proto, func(ev cellnet.Event) {
		rc, ok := svcproc.ContextOf(ev)
		if !ok {
			log.Warnf("drop %T: missing transmit context session=%d", ev.Message(), ev.Session().ID())
			return
		}
		ses := ev.Session()
		if !h.authed[ses.ID()] {
			log.Warnf("drop %T from unauthenticated session=%d uid=%d", ev.Message(), ses.ID(), rc.UID)
			return
		}
		msg := ev.Message().(*T)
		h.submit(func() { fn(ses, rc, msg) })
	})
}

// reqContext 构造绑定 handler 生命周期的请求超时上下文与角色上下文
func (h *Handler) reqContext(rc svcproc.TransmitContext) (context.Context, context.CancelFunc, service.RoleCtx) {
	base := h.baseContext()
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, reqTimeout)
	return ctx, cancel, service.RoleCtx{RoleID: rc.RoleID, Name: rc.RoleName, Level: rc.RoleLevel}
}
