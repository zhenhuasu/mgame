package handler

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

var worldClientSeq atomic.Int64

// registerWorldHandlers 注册大地图客户端协议。
func registerWorldHandlers(h *Handler) {
	h.registerAuthed(&pb.WorldSyncReq{}, h.onWorldSync)
	h.registerAuthed(&pb.WorldViewportReq{}, h.onWorldViewport)
	h.registerAuthed(&pb.TileDetailReq{}, h.onTileDetail)
	h.registerAuthed(&pb.MarchCreateReq{}, h.onMarchCreate)
	h.registerAuthed(&pb.MarchCancelReq{}, h.onMarchCancel)
	h.registerAuthed(&pb.MarchListReq{}, h.onMarchList)
	h.registerAuthed(&pb.BattleCastReq{}, h.onBattleCast)
	h.registerAuthed(&pb.BattleActionReq{}, h.onBattleAction)
	h.registerAuthed(&pb.BattleSnapshotReq{}, h.onBattleSnapshot)
	h.registerAuthed(&pb.BattleReplayReq{}, h.onBattleReplay)
	h.registerAuthed(&pb.BattleSpectateReq{}, h.onBattleSpectate)
	h.registerAuthed(&pb.WorldUnitListReq{}, h.onWorldUnitList)
	h.registerAuthed(&pb.RallyCreateReq{}, h.onRallyCreate)
	h.registerAuthed(&pb.RallyJoinReq{}, h.onRallyJoin)
	h.registerAuthed(&pb.RallyLeaveReq{}, h.onRallyLeave)
	h.registerAuthed(&pb.RallyLaunchReq{}, h.onRallyLaunch)
	h.registerAuthed(&pb.RallyCancelReq{}, h.onRallyCancel)
	h.registerAuthed(&pb.RallyListReq{}, h.onRallyList)
}

// onWorldUnitList 本地返回角色世界部队（不依赖 world 在线）。
func (h *Handler) onWorldUnitList(ev cellnet.Event, rc svcproc.TransmitContext) {
	role, ok := h.requireRole(ev.Session(), rc, errAckWorldUnitList)
	if !ok {
		return
	}
	units, err := h.mgr.WorldUnits(role.ID)
	if err != nil {
		h.replyForwardS2C(ev.Session(), rc.UID, errAckWorldUnitList(err.Error()))
		return
	}
	out := make([]*pb.WorldUnitInfo, 0, len(units))
	for _, u := range units {
		out = append(out, &pb.WorldUnitInfo{UnitId: u.UnitID, Count: u.Count, Locked: u.Locked})
	}
	h.replyForwardS2C(ev.Session(), rc.UID, &pb.WorldUnitListAck{Units: out})
}

// onMarchCreate 校验并锁定出征单位后转发 world；发送失败立即解锁。
func (h *Handler) onMarchCreate(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.MarchCreateReq)
	role, ok := h.requireRole(ev.Session(), rc, errAckMarchCreate)
	if !ok {
		return
	}
	if len(req.Units) == 0 {
		h.replyForwardS2C(ev.Session(), rc.UID, errAckMarchCreate("units required"))
		return
	}
	if req.ClientSeq == 0 {
		req.ClientSeq = nextWorldClientSeq()
	}
	if req.LockId == "" {
		// 稳定 LockID 同时承担旧 client_seq 结算的兜底键；显式传入的由客户端/上层幂等复用。
		req.LockId = fmt.Sprintf("march:%d:%d", role.ID, req.ClientSeq)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err := h.mgr.LockWorldUnitsWithID(ctx, rc.UID, role.ID, req.ClientSeq, req.LockId, 0, req.Units)
	cancel()
	if err != nil {
		log.Warnf("lock world units uid=%d role=%d seq=%d: %v", rc.UID, role.ID, req.ClientSeq, err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckMarchCreate(err.Error()))
		return
	}
	data, meta, err := codec.EncodeMessage(req, nil)
	if err != nil || h.world == nil {
		h.unlockWorldUnits(rc.UID, role.ID, req.ClientSeq)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckMarchCreate("world unavailable"))
		return
	}
	if !h.world.Send(&pb.Transmit{
		Uid: rc.UID, RoleId: role.ID, RoleName: role.Name, RoleLevel: role.Level,
		MsgId: uint32(meta.ID), Payload: data,
	}) {
		h.unlockWorldUnits(rc.UID, role.ID, req.ClientSeq)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckMarchCreate("world unavailable"))
	}
}

func (h *Handler) unlockWorldUnits(uid, roleID, clientSeq int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mgr.UnlockWorldUnits(ctx, uid, roleID, clientSeq); err != nil {
		log.Warnf("unlock world units uid=%d role=%d seq=%d: %v", uid, roleID, clientSeq, err)
	}
}

// onRallyCreate 锁定队长部队并转发创建集结；发送失败立即释放锁。
func (h *Handler) onRallyCreate(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyCreateReq)
	role, ok := h.requireRole(ev.Session(), rc, errAckRallyCreate)
	if !ok {
		return
	}
	if len(req.Units) == 0 {
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyCreate("units required"))
		return
	}
	if req.ClientSeq == 0 {
		req.ClientSeq = nextWorldClientSeq()
	}
	if req.LockId == "" {
		req.LockId = fmt.Sprintf("rally:%d:%d", role.ID, req.ClientSeq)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err := h.mgr.LockWorldUnitsWithID(ctx, rc.UID, role.ID, req.ClientSeq, req.LockId, 0, req.Units)
	cancel()
	if err != nil {
		log.Warnf("lock rally create units uid=%d role=%d seq=%d: %v", rc.UID, role.ID, req.ClientSeq, err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyCreate(err.Error()))
		return
	}
	data, meta, err := codec.EncodeMessage(req, nil)
	if err != nil || h.world == nil {
		h.unlockWorldUnits(rc.UID, role.ID, req.ClientSeq)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyCreate("world unavailable"))
		return
	}
	if !h.world.Send(&pb.Transmit{
		Uid: rc.UID, RoleId: role.ID, RoleName: role.Name, RoleLevel: role.Level,
		MsgId: uint32(meta.ID), Payload: data,
	}) {
		h.unlockWorldUnits(rc.UID, role.ID, req.ClientSeq)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyCreate("world unavailable"))
	}
}

// onRallyJoin 锁定成员部队并转发加入集结；失败立即解锁，成功由 world 事件结算解锁。
func (h *Handler) onRallyJoin(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyJoinReq)
	role, ok := h.requireRole(ev.Session(), rc, errAckRallyJoin)
	if !ok {
		return
	}
	if len(req.Units) == 0 {
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyJoin("units required"))
		return
	}
	if req.ClientSeq == 0 {
		req.ClientSeq = nextWorldClientSeq()
	}
	if req.LockId == "" {
		req.LockId = fmt.Sprintf("rally:%d:%d:%d", req.RallyId, role.ID, req.ClientSeq)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err := h.mgr.LockWorldUnitsWithID(ctx, rc.UID, role.ID, req.ClientSeq, req.LockId, req.RallyId, req.Units)
	cancel()
	if err != nil {
		log.Warnf("lock rally join units uid=%d role=%d rally=%d seq=%d: %v", rc.UID, role.ID, req.RallyId, req.ClientSeq, err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyJoin(err.Error()))
		return
	}
	data, meta, err := codec.EncodeMessage(req, nil)
	if err != nil || h.world == nil {
		h.unlockWorldUnits(rc.UID, role.ID, req.ClientSeq)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyJoin("world unavailable"))
		return
	}
	if !h.world.Send(&pb.Transmit{
		Uid: rc.UID, RoleId: role.ID, RoleName: role.Name, RoleLevel: role.Level,
		MsgId: uint32(meta.ID), Payload: data,
	}) {
		h.unlockWorldUnits(rc.UID, role.ID, req.ClientSeq)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckRallyJoin("world unavailable"))
	}
}

// onRallyLeave 离开招募中的集结；部队锁由 world RALLY_LEFT 事件释放。
func (h *Handler) onRallyLeave(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyLeaveReq)
	h.forwardRoleMessage(ev.Session(), rc, req, errAckRallyLeave, h.worldSender(), "world unavailable")
}

// onRallyLaunch 发起集结，队伍由已锁定的成员汇总生成队长 March。
func (h *Handler) onRallyLaunch(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyLaunchReq)
	h.forwardRoleMessage(ev.Session(), rc, req, errAckRallyLaunch, h.worldSender(), "world unavailable")
}

// onRallyCancel 取消集结；已发起的由 world 逐成员返程事件解锁。
func (h *Handler) onRallyCancel(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyCancelReq)
	h.forwardRoleMessage(ev.Session(), rc, req, errAckRallyCancel, h.worldSender(), "world unavailable")
}

// onRallyList 返回活跃集结列表。
func (h *Handler) onRallyList(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyListReq)
	h.forwardRoleMessage(ev.Session(), rc, req, errAckRallyList, h.worldSender(), "world unavailable")
}

func nextWorldClientSeq() int64 {
	n := worldClientSeq.Add(1) & 0xfffff
	return time.Now().UnixMilli()<<20 | n
}

func (h *Handler) onMarchCancel(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAckMarchCancel, h.worldSender(), "world unavailable")
}

func (h *Handler) onMarchList(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAckMarchList, h.worldSender(), "world unavailable")
}

func (h *Handler) onBattleCast(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAckBattleCast, h.worldSender(), "world unavailable")
}

func (h *Handler) onBattleAction(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAckBattleAction, h.worldSender(), "world unavailable")
}

func (h *Handler) onBattleSnapshot(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAckBattleSnapshot, h.worldSender(), "world unavailable")
}

func (h *Handler) onBattleReplay(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAckBattleReplay, h.worldSender(), "world unavailable")
}

func (h *Handler) onBattleSpectate(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.forwardRoleMessage(ev.Session(), rc, ev.Message(), errAckBattleSpectate, h.worldSender(), "world unavailable")
}

// ApplyWorldEvent 结算 world 可靠事件；返回 0 表示已落库。
func (h *Handler) ApplyWorldEvent(ev *pb.WorldEvent) int32 {
	if ev == nil {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.mgr.ApplyWorldEvent(ctx, ev.RoleId, ev); err != nil {
		log.Warnf("apply world event id=%d role=%d type=%s: %v", ev.EventId, ev.RoleId, ev.Type, err)
		return 1
	}
	if ev.Type == pb.WorldEventType_WORLD_EVENT_BATTLE && ev.Battle != nil {
		if _, online := h.mgr.FindOnlineByRole(ev.RoleId); !online {
			h.sendBattleReportMail(ev)
		}
	}
	return 0
}

// sendBattleReportMail 为离线参战角色补发战报邮件；幂等键由世界事件 ID 保证重试不重复。
func (h *Handler) sendBattleReportMail(ev *pb.WorldEvent) {
	if h.mail == nil {
		log.Warnf("battle report mail skipped event=%d role=%d: mail unavailable", ev.EventId, ev.RoleId)
		return
	}
	res := ev.Battle
	result := "平局"
	switch res.Winner {
	case 1:
		result = "进攻方胜利"
	case 2:
		result = "防守方胜利"
	}
	content := fmt.Sprintf("战斗结果：%s\n剩余部队：%d\n损失部队：%d\n本次击杀：%d",
		result, sumUnitStacks(res.Survivors), sumUnitStacks(res.Losses), res.RoleKills)
	ok := h.mail.Send(&pb.MailSendReq{
		Type:           pb.MailType_MAIL_TYPE_SYSTEM,
		Title:          "大地图战报",
		Content:        content,
		SenderName:     "系统",
		RoleIds:        []int64{ev.RoleId},
		IdempotencyKey: fmt.Sprintf("world:battle:%d", ev.EventId),
	}, mailRPCTimeout, func(ack *pb.MailSendAck, err error) {
		if err != nil {
			log.Warnf("battle report mail event=%d role=%d: %v", ev.EventId, ev.RoleId, err)
			return
		}
		if ack != nil && ack.Code != 0 {
			log.Warnf("battle report mail event=%d role=%d code=%d reason=%s", ev.EventId, ev.RoleId, ack.Code, ack.Reason)
			return
		}
		log.Infof("battle report mail sent event=%d role=%d mail=%d", ev.EventId, ev.RoleId, ack.GetMailId())
	})
	if !ok {
		log.Warnf("battle report mail skipped event=%d role=%d: no ready mail connection", ev.EventId, ev.RoleId)
	}
}

func sumUnitStacks(stacks []*pb.UnitStack) int64 {
	var total int64
	for _, s := range stacks {
		if s != nil {
			total += s.Count
		}
	}
	return total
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

func errAckRallyCreate(reason string) interface{} {
	return &pb.RallyCreateAck{Code: 1, Reason: reason}
}

func errAckRallyJoin(reason string) interface{} {
	return &pb.RallyJoinAck{Code: 1, Reason: reason}
}

func errAckRallyLeave(reason string) interface{} {
	return &pb.RallyLeaveAck{Code: 1, Reason: reason}
}

func errAckRallyLaunch(reason string) interface{} {
	return &pb.RallyLaunchAck{Code: 1, Reason: reason}
}

func errAckRallyCancel(reason string) interface{} {
	return &pb.RallyCancelAck{Code: 1, Reason: reason}
}

func errAckRallyList(reason string) interface{} {
	return &pb.RallyListAck{Code: 1, Reason: reason}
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

func errAckMarchCreate(reason string) interface{} {
	return &pb.MarchCreateAck{Code: 1, Reason: reason}
}

func errAckMarchCancel(reason string) interface{} {
	return &pb.MarchCancelAck{Code: 1, Reason: reason}
}

func errAckMarchList(reason string) interface{} {
	return &pb.MarchListAck{Code: 1, Reason: reason}
}

func errAckBattleCast(reason string) interface{} {
	return &pb.BattleCastAck{Code: 1, Reason: reason}
}

func errAckBattleAction(reason string) interface{} {
	return &pb.BattleActionAck{Code: 1, Reason: reason}
}

func errAckBattleSnapshot(reason string) interface{} {
	return &pb.BattleSnapshotAck{Code: 1, Reason: reason}
}

func errAckBattleReplay(reason string) interface{} {
	return &pb.BattleReplayAck{Code: 1, Reason: reason}
}

func errAckBattleSpectate(reason string) interface{} {
	return &pb.BattleSpectateAck{Code: 1, Reason: reason}
}

func errAckWorldUnitList(reason string) interface{} {
	return &pb.WorldUnitListAck{Code: 1, Reason: reason}
}
