package handler

import (
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

// onCreateGuild 创建公会（会长）
func (h *Handler) onCreateGuild(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.CreateGuildReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	g, err := h.mgr.Create(ctx, role, r.Name)
	observeGuild("create", start, err)
	h.reply(ses, rc.UID, &pb.CreateGuildAck{Code: codeOf(err), Reason: reasonOf(err), Guild: toGuildInfo(g)})
}

// onJoinGuild 直接加入公会（受加入方式限制）
func (h *Handler) onJoinGuild(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.JoinGuildReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	g, err := h.mgr.Join(ctx, role, r.GuildId)
	observeGuild("join", start, err)
	h.reply(ses, rc.UID, &pb.JoinGuildAck{Code: codeOf(err), Reason: reasonOf(err), Guild: toGuildInfo(g)})
}

// onLeaveGuild 退出公会（会长不可退出）
func (h *Handler) onLeaveGuild(ses cellnet.Session, rc svcproc.TransmitContext, _ *pb.LeaveGuildReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.Leave(ctx, role)
	observeGuild("leave", start, err)
	h.reply(ses, rc.UID, &pb.LeaveGuildAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onKickMember 踢出成员
func (h *Handler) onKickMember(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.KickGuildMemberReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.Kick(ctx, role, r.RoleId)
	observeGuild("kick", start, err)
	h.reply(ses, rc.UID, &pb.KickGuildMemberAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onTransferLeader 转让会长
func (h *Handler) onTransferLeader(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.TransferLeaderReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.Transfer(ctx, role, r.RoleId)
	observeGuild("transfer", start, err)
	h.reply(ses, rc.UID, &pb.TransferLeaderAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onSetNotice 修改公会公告
func (h *Handler) onSetNotice(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.SetGuildNoticeReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.SetNotice(ctx, role, r.Notice)
	observeGuild("notice", start, err)
	h.reply(ses, rc.UID, &pb.SetGuildNoticeAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onSetJoinMode 修改加入方式
func (h *Handler) onSetJoinMode(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.SetJoinModeReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.SetJoinMode(ctx, role, int32(r.Mode))
	observeGuild("join_mode", start, err)
	h.reply(ses, rc.UID, &pb.SetJoinModeAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onSetPosition 任免副会长/降为成员
func (h *Handler) onSetPosition(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.SetMemberPositionReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.SetPosition(ctx, role, r.RoleId, int32(r.Position))
	observeGuild("position", start, err)
	h.reply(ses, rc.UID, &pb.SetMemberPositionAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onDisbandGuild 解散公会
func (h *Handler) onDisbandGuild(ses cellnet.Session, rc svcproc.TransmitContext, _ *pb.DisbandGuildReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.Disband(ctx, role)
	observeGuild("disband", start, err)
	h.reply(ses, rc.UID, &pb.DisbandGuildAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onGetGuildInfo 公会信息与成员列表
func (h *Handler) onGetGuildInfo(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.GetGuildInfoReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	g, members, err := h.mgr.Info(ctx, role.RoleID, r.GuildId)
	observeGuild("info", start, err)
	ack := &pb.GetGuildInfoAck{Code: codeOf(err), Reason: reasonOf(err), Guild: toGuildInfo(g)}
	for _, mb := range members {
		ack.Members = append(ack.Members, toMemberInfo(mb))
	}
	h.reply(ses, rc.UID, ack)
}

// onListGuilds 公会列表
func (h *Handler) onListGuilds(ses cellnet.Session, rc svcproc.TransmitContext, _ *pb.ListGuildsReq) {
	start := time.Now()
	ctx, cancel, _ := h.reqContext(rc)
	defer cancel()
	gs, err := h.mgr.List(ctx)
	observeGuild("list.md", start, err)
	ack := &pb.ListGuildsAck{Code: codeOf(err), Reason: reasonOf(err)}
	for _, g := range gs {
		ack.Guilds = append(ack.Guilds, toGuildInfo(&g))
	}
	h.reply(ses, rc.UID, ack)
}

// onInviteMember 邀请加入公会
func (h *Handler) onInviteMember(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.InviteMemberReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	err := h.mgr.Invite(ctx, role, r.RoleId)
	observeGuild("invite", start, err)
	h.reply(ses, rc.UID, &pb.InviteMemberAck{Code: codeOf(err), Reason: reasonOf(err)})
}

// onListInvites 查看我的邀请
func (h *Handler) onListInvites(ses cellnet.Session, rc svcproc.TransmitContext, _ *pb.ListInvitesReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	views, err := h.mgr.ListInvites(ctx, role.RoleID)
	observeGuild("invites", start, err)
	ack := &pb.ListInvitesAck{Code: codeOf(err), Reason: reasonOf(err)}
	for _, v := range views {
		ack.Invites = append(ack.Invites, &pb.GuildInviteInfo{
			GuildId:       v.GuildID,
			GuildName:     v.GuildName,
			InvitedBy:     v.InvitedBy,
			InvitedByName: v.InvitedByName,
			CreatedAt:     v.CreatedAt.Unix(),
		})
	}
	h.reply(ses, rc.UID, ack)
}

// onRespondInvite 接受/拒绝邀请
func (h *Handler) onRespondInvite(ses cellnet.Session, rc svcproc.TransmitContext, r *pb.RespondInviteReq) {
	start := time.Now()
	ctx, cancel, role := h.reqContext(rc)
	defer cancel()
	g, err := h.mgr.RespondInvite(ctx, role, r.GuildId, r.Accept)
	observeGuild("respond", start, err)
	h.reply(ses, rc.UID, &pb.RespondInviteAck{Code: codeOf(err), Reason: reasonOf(err), Guild: toGuildInfo(g)})
}
