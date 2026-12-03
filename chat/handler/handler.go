// Package handler 聊天服务消息处理：game 握手、消息收发、历史/已读与公会房间同步。
package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/chat/model"
	"github.com/zhenhuasu/mgame/chat/service"
	"github.com/zhenhuasu/mgame/core/auth"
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
	sessions map[int64]cellnet.Session // 已握手 game 会话（推送广播用）
}

// New 创建处理单元
func New(mgr *service.ChatManager, chatSecret, serverID string) *Handler {
	return &Handler{
		mgr:      mgr,
		secret:   chatSecret,
		serverID: serverID,
		authed:   make(map[int64]bool),
		sessions: make(map[int64]cellnet.Session),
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

func (h *Handler) onAccepted(ev cellnet.Event) {
	log.Infof("game connected id=%d", ev.Session().ID())
}

func (h *Handler) onClosed(ev cellnet.Event) {
	msg := ev.Message().(*cellnet.SessionClosed)
	sid := ev.Session().ID()
	delete(h.authed, sid)
	delete(h.sessions, sid)
	log.Infof("game disconnected id=%d reason=%v", sid, msg.Reason)
}

// onRegisterChat game 注册：校验 HMAC 后才认可该会话
func (h *Handler) onRegisterChat(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterChat)
	ses := ev.Session()

	if err := auth.VerifyPeer(h.secret, msg.GameId, msg.Ts, msg.Nonce, msg.Hmac, time.Now()); err != nil {
		log.Warnf("register chat rejected id=%q session=%d: %v", msg.GameId, ses.ID(), err)
		ses.Send(&pb.RegisterChatAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerId != h.serverID {
		log.Warnf("register chat rejected id=%q session=%d server=%q want=%q", msg.GameId, ses.ID(), msg.ServerId, h.serverID)
		ses.Send(&pb.RegisterChatAck{Code: 1})
		ses.Close()
		return
	}
	h.authed[ses.ID()] = true
	h.sessions[ses.ID()] = ses
	log.Infof("register chat id=%q session=%d", msg.GameId, ses.ID())
	ses.Send(&pb.RegisterChatAck{Code: 0})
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

func (h *Handler) onSend(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatSendReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	msg, err := h.mgr.Send(ctx, model.SendInput{
		Channel:    toChannel(req.Channel),
		ToRoleID:   req.ToRoleId,
		Content:    req.Content,
		FromRoleID: rc.RoleID,
		FromName:   rc.RoleName,
		FromLevel:  rc.RoleLevel,
	})
	if err != nil {
		chatMessages.WithLabelValues(chatChannelLabel(req.Channel), "failed").Inc()
		log.Warnf("chat send uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		h.reply(ev.Session(), rc.UID, &pb.ChatSendAck{Code: 1, Reason: err.Error()})
		return
	}
	chatMessages.WithLabelValues(chatChannelLabel(req.Channel), "ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.ChatSendAck{Code: 0, Message: toPBMessage(msg)})
}

func (h *Handler) onHistory(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatHistoryReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := h.mgr.History(ctx, rc.RoleID, model.HistoryInput{
		Channel:    toChannel(req.Channel),
		PeerRoleID: req.PeerRoleId,
		AfterSeq:   req.AfterSeq,
		Limit:      int(req.Limit),
	})
	if err != nil {
		chatHistory.WithLabelValues(chatChannelLabel(req.Channel), "failed").Inc()
		log.Warnf("chat history uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		h.reply(ev.Session(), rc.UID, &pb.ChatHistoryAck{Code: 1, Reason: err.Error()})
		return
	}
	chatHistory.WithLabelValues(chatChannelLabel(req.Channel), "ok").Inc()
	ack := &pb.ChatHistoryAck{Code: 0, ReadSeq: res.ReadSeq}
	for i := range res.Messages {
		ack.Messages = append(ack.Messages, toPBMessage(&res.Messages[i]))
	}
	h.reply(ev.Session(), rc.UID, ack)
}

func (h *Handler) onRead(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatReadReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	read, err := h.mgr.Read(ctx, rc.RoleID, toChannel(req.Channel), req.PeerRoleId, req.Seq)
	if err != nil {
		chatReads.WithLabelValues("failed").Inc()
		log.Warnf("chat read uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		h.reply(ev.Session(), rc.UID, &pb.ChatReadAck{Code: 1, Reason: err.Error()})
		return
	}
	chatReads.WithLabelValues("ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.ChatReadAck{Code: 0, ReadSeq: read})
}

// onGuildSync 公会房间同步（game 内部直发，无回包）
func (h *Handler) onGuildSync(ev cellnet.Event) {
	ses := ev.Session()
	if !h.authed[ses.ID()] {
		log.Warnf("drop guild sync from unauthenticated session=%d", ses.ID())
		return
	}
	msg := ev.Message().(*pb.ChatGuildSync)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mgr.SyncGuild(ctx, msg.RoleId, msg.OldGuildId, msg.NewGuildId); err != nil {
		chatGuildSyncs.WithLabelValues("failed").Inc()
		log.Warnf("chat guild sync role=%d old=%d new=%d: %v",
			msg.RoleId, msg.OldGuildId, msg.NewGuildId, err)
		return
	}
	chatGuildSyncs.WithLabelValues("ok").Inc()
}

// Push 实现 service.Notifier：广播 Shell 给全部已握手 game，由 game 按目标下发
func (h *Handler) Push(msg *model.Message, d model.Delivery) {
	scope := "targeted"
	if d.All {
		scope = "all"
	}
	chatPushes.WithLabelValues(scope).Inc()
	out := &pb.ChatPush{
		All:           d.All,
		RoleIds:       d.RoleIDs,
		ExcludeRoleId: d.Exclude,
		Message:       toPBMessage(msg),
	}
	for _, ses := range h.sessions {
		ses.Send(out)
	}
}

// reply 编码回包并经 ChatS2C 返回给来源 game
func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode chat reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(&pb.ChatS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data})
}

func toChannel(c pb.ChatChannel) model.Channel {
	switch c {
	case pb.ChatChannel_CHAT_CHANNEL_GUILD:
		return model.ChannelGuild
	case pb.ChatChannel_CHAT_CHANNEL_PRIVATE:
		return model.ChannelPrivate
	default:
		return model.ChannelWorld
	}
}

func toPBChannel(c model.Channel) pb.ChatChannel {
	switch c {
	case model.ChannelGuild:
		return pb.ChatChannel_CHAT_CHANNEL_GUILD
	case model.ChannelPrivate:
		return pb.ChatChannel_CHAT_CHANNEL_PRIVATE
	default:
		return pb.ChatChannel_CHAT_CHANNEL_WORLD
	}
}

func toPBMessage(m *model.Message) *pb.ChatMessage {
	if m == nil {
		return nil
	}
	return &pb.ChatMessage{
		Seq:        m.Seq,
		Channel:    toPBChannel(m.Channel),
		GuildId:    m.GuildID,
		FromRoleId: m.FromRoleID,
		FromName:   m.FromName,
		FromLevel:  m.FromLevel,
		ToRoleId:   m.ToRoleID,
		Content:    m.Content,
		CreatedAt:  m.CreatedAt.Unix(),
	}
}
