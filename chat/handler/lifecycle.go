package handler

import (
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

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
