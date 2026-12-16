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
	h.mu.Lock()
	delete(h.authed, sid)
	delete(h.sessions, sid)
	h.mu.Unlock()
	log.Infof("game disconnected id=%d reason=%v", sid, msg.Reason)
}

// onRegisterWorld 校验 HMAC 与 serverId 后才认可该 game 会话。
func (h *Handler) onRegisterWorld(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterWorld)
	ses := ev.Session()

	if err := auth.VerifyPeer(h.secret, msg.GameId, msg.Ts, msg.Nonce, msg.Hmac, time.Now()); err != nil {
		worldRegisters.WithLabelValues("failed").Inc()
		log.Warnf("register world rejected id=%q session=%d: %v", msg.GameId, ses.ID(), err)
		ses.Send(&pb.RegisterWorldAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerId != h.serverID {
		worldRegisters.WithLabelValues("failed").Inc()
		log.Warnf("register world rejected id=%q session=%d server=%q want=%q", msg.GameId, ses.ID(), msg.ServerId, h.serverID)
		ses.Send(&pb.RegisterWorldAck{Code: 1})
		ses.Close()
		return
	}
	worldRegisters.WithLabelValues("ok").Inc()
	h.mu.Lock()
	h.authed[ses.ID()] = true
	h.sessions[ses.ID()] = ses
	h.mu.Unlock()
	log.Infof("register world game=%q session=%d", msg.GameId, ses.ID())
	ses.Send(&pb.RegisterWorldAck{Code: 0})
}
