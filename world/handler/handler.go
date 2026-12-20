// Package handler world 服务消息处理：game 握手、主城同步、视口查询与推送。
package handler

import (
	"sync"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/world/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("world.handler")

// Handler 是 world 消息处理单元（事件单队列串行，map 无需额外加锁）。
type Handler struct {
	mgr      *service.Manager
	secret   string // game↔world 共享密钥，空 = 不校验
	serverID string

	mu       sync.RWMutex
	authed   map[int64]bool
	sessions map[int64]cellnet.Session // 已握手 game 会话（推送广播用）
}

// New 创建消息处理单元。
func New(mgr *service.Manager, worldSecret, serverID string) *Handler {
	return &Handler{
		mgr:      mgr,
		secret:   worldSecret,
		serverID: serverID,
		authed:   make(map[int64]bool),
		sessions: make(map[int64]cellnet.Session),
	}
}

// Register 注册全部对内处理函数，须在事件循环启动前调用。
func (h *Handler) Register() {
	net.Register("SessionAccepted", h.onAccepted)
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterWorld{}, h.onRegisterWorld)
	h.registerAuthed(&pb.WorldSyncReq{}, h.onSync)
	h.registerAuthed(&pb.WorldViewportReq{}, h.onViewport)
	h.registerAuthed(&pb.TileDetailReq{}, h.onTileDetail)
	h.registerAuthed(&pb.WorldGuildSync{}, h.onGuildSync)
	h.registerAuthed(&pb.MarchCreateReq{}, h.onMarchCreate)
	h.registerAuthed(&pb.MarchCancelReq{}, h.onMarchCancel)
	h.registerAuthed(&pb.MarchListReq{}, h.onMarchList)
	h.registerAuthed(&pb.BattleCastReq{}, h.onBattleCast)
	h.registerAuthed(&pb.BattleActionReq{}, h.onBattleAction)
	h.registerAuthed(&pb.BattleSnapshotReq{}, h.onBattleSnapshot)
	h.registerAuthed(&pb.BattleReplayReq{}, h.onBattleReplay)
	h.registerAuthed(&pb.BattleSpectateReq{}, h.onBattleSpectate)
	h.registerAuthed(&pb.RallyCreateReq{}, h.onRallyCreate)
	h.registerAuthed(&pb.RallyJoinReq{}, h.onRallyJoin)
	h.registerAuthed(&pb.RallyLeaveReq{}, h.onRallyLeave)
	h.registerAuthed(&pb.RallyLaunchReq{}, h.onRallyLaunch)
	h.registerAuthed(&pb.RallyCancelReq{}, h.onRallyCancel)
	h.registerAuthed(&pb.RallyListReq{}, h.onRallyList)
	net.Register(&pb.WorldEventAck{}, h.onWorldEventAck)
}

// registerAuthed 注册经 Transmit 解包后的客户端请求：校验 game 握手与角色上下文。
func (h *Handler) registerAuthed(msg interface{}, fn func(cellnet.Event, svcproc.TransmitContext)) {
	net.Register(msg, func(ev cellnet.Event) {
		h.mu.RLock()
		authed := h.authed[ev.Session().ID()]
		h.mu.RUnlock()
		if !authed {
			log.Warnf("drop %T from unauthenticated session=%d", ev.Message(), ev.Session().ID())
			return
		}
		rc, ok := svcproc.ContextOf(ev)
		if !ok {
			log.Warnf("drop %T: missing transmit context session=%d", ev.Message(), ev.Session().ID())
			return
		}
		if rc.RoleID <= 0 {
			log.Warnf("drop %T: missing role id uid=%d", ev.Message(), rc.UID)
			return
		}
		fn(ev, rc)
	})
}
