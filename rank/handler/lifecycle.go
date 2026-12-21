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
	delete(h.kinds, sid)
	delete(h.sessions, sid)
	h.mu.Unlock()
	log.Infof("peer disconnected id=%d reason=%v", sid, msg.Reason)
}

func (h *Handler) onRegisterRank(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterRank)
	ses := ev.Session()

	if msg.Kind != "game" && msg.Kind != "gate" {
		log.Warnf("register rank rejected kind=%q session=%d", msg.Kind, ses.ID())
		ses.Send(&pb.RegisterRankAck{Code: 1})
		ses.Close()
		return
	}
	if err := auth.VerifyPeer(h.secret, msg.ClientId, msg.Ts, msg.Nonce, msg.Hmac, time.Now()); err != nil {
		log.Warnf("register rank rejected id=%q kind=%q session=%d: %v", msg.ClientId, msg.Kind, ses.ID(), err)
		ses.Send(&pb.RegisterRankAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerId != h.serverID {
		log.Warnf("register rank rejected id=%q kind=%q session=%d server=%q want=%q", msg.ClientId, msg.Kind, ses.ID(), msg.ServerId, h.serverID)
		ses.Send(&pb.RegisterRankAck{Code: 1})
		ses.Close()
		return
	}

	h.mu.Lock()
	h.kinds[ses.ID()] = msg.Kind
	h.sessions[ses.ID()] = ses
	h.mu.Unlock()
	log.Infof("register rank id=%q kind=%q session=%d", msg.ClientId, msg.Kind, ses.ID())
	ses.Send(&pb.RegisterRankAck{Code: 0})
}
