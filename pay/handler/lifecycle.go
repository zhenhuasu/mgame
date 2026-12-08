package handler

import (
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onAccepted(ev cellnet.Event) {
	log.Infof("peer connected id=%d", ev.Session().ID())
}

func (h *Handler) onClosed(ev cellnet.Event) {
	msg := ev.Message().(*cellnet.SessionClosed)
	sid := ev.Session().ID()
	h.mu.Lock()
	delete(h.authed, sid)
	delete(h.sessions, sid)
	h.mu.Unlock()
	log.Infof("peer disconnected id=%d reason=%v", sid, msg.Reason)
}

func (h *Handler) onRegisterPay(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterPay)
	ses := ev.Session()
	if err := auth.VerifyPeer(h.secret, msg.ClientId, msg.Ts, msg.Nonce, msg.Hmac, time.Now()); err != nil {
		log.Warnf("register pay rejected id=%q session=%d: %v", msg.ClientId, ses.ID(), err)
		ses.Send(&pb.RegisterPayAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerId != h.serverID {
		log.Warnf("register pay rejected id=%q session=%d server=%q want=%q", msg.ClientId, ses.ID(), msg.ServerId, h.serverID)
		ses.Send(&pb.RegisterPayAck{Code: 1})
		ses.Close()
		return
	}
	h.mu.Lock()
	h.authed[ses.ID()] = true
	h.sessions[ses.ID()] = ses
	h.mu.Unlock()
	log.Infof("register pay id=%q session=%d", msg.ClientId, ses.ID())
	ses.Send(&pb.RegisterPayAck{Code: 0})
}
