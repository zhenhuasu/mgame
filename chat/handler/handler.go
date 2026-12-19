// Package handler 聊天服务消息处理：game 握手、消息收发、历史/已读与公会房间同步。
package handler

import (
	"sync"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/chat/service"
	"github.com/zhenhuasu/mgame/core/mq"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("chat.handler")

// Handler 聊天消息处理单元（事件单队列串行，内部 map 无需加锁）
type Handler struct {
	mgr      *service.ChatManager
	secret   string // game↔chat 共享密钥，空 = 不校验
	serverID string

	authed   map[int64]bool
	sessions map[int64]cellnet.Session // 已握手 game 会话（TCP 推送广播用）

	// MQ 模式字段；nil/零值表示 TCP 模式
	mq   mq.Client
	topo link.Topology

	// MQ 推送异步队列：避免 Publish 网络抖动阻塞 RPC 确认
	pushCh   chan *pb.ChatPush
	pushOnce sync.Once
}

// New 创建处理单元
func New(mgr *service.ChatManager, chatSecret, serverID string) *Handler {
	return &Handler{
		mgr:      mgr,
		secret:   chatSecret,
		serverID: serverID,
		authed:   make(map[int64]bool),
		sessions: make(map[int64]cellnet.Session),
		pushCh:   make(chan *pb.ChatPush, 1024),
	}
}

// Register 注册全部对内处理函数，须在事件循环起动前调用
func (h *Handler) Register() {
	net.Register("SessionAccepted", h.onAccepted)
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterChat{}, h.onRegisterChat)
	net.Register(&pb.ChatGuildSync{}, h.onGuildSync)
	h.registerAuthed(&pb.ChatSendReq{}, h.onSend)
	h.registerAuthed(&pb.ChatHistoryReq{}, h.onHistory)
	h.registerAuthed(&pb.ChatReadReq{}, h.onRead)
}

// registerAuthed 注册经 Transmit 解包后的客户端请求：校验握手与上下文
func (h *Handler) registerAuthed(msg interface{}, fn func(cellnet.Event, svcproc.TransmitContext)) {
	net.Register(msg, func(ev cellnet.Event) {
		rc, ok := svcproc.ContextOf(ev)
		if !ok {
			log.Warnf("drop %T: missing transmit context session=%d", ev.Message(), ev.Session().ID())
			return
		}
		if !h.authed[ev.Session().ID()] {
			log.Warnf("drop %T from unauthenticated session=%d uid=%d", ev.Message(), ev.Session().ID(), rc.UID)
			return
		}
		fn(ev, rc)
	})
}
