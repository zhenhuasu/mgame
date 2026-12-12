package handler

import (
	"time"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/activity/service"
	"github.com/zhenhuasu/mgame/core/auth"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/gamedata"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("activity.handler")

type Handler struct {
	mgr      *service.Manager
	secret   string
	serverID string
	authed   map[int64]bool
	sessions map[int64]cellnet.Session
}

func New(mgr *service.Manager, secret, serverID string) *Handler {
	return &Handler{
		mgr:      mgr,
		secret:   secret,
		serverID: serverID,
		authed:   make(map[int64]bool),
		sessions: make(map[int64]cellnet.Session),
	}
}

func (h *Handler) Register() {
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterActivity{}, h.onRegister)
}

func (h *Handler) onClosed(ev cellnet.Event) {
	sid := ev.Session().ID()
	delete(h.authed, sid)
	delete(h.sessions, sid)
}

func (h *Handler) onRegister(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterActivity)
	ses := ev.Session()
	if err := auth.VerifyPeer(h.secret, msg.ClientId, msg.Ts, msg.Nonce, msg.Hmac, time.Now()); err != nil {
		activityRegisters.WithLabelValues("failed").Inc()
		log.Warnf("register activity rejected id=%q session=%d: %v", msg.ClientId, ses.ID(), err)
		ses.Send(&pb.RegisterActivityAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerId != h.serverID {
		activityRegisters.WithLabelValues("failed").Inc()
		log.Warnf("register activity rejected id=%q session=%d server=%q want=%q", msg.ClientId, ses.ID(), msg.ServerId, h.serverID)
		ses.Send(&pb.RegisterActivityAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerOpenAt <= 0 {
		if h.mgr.RequiresOpenAt() {
			activityRegisters.WithLabelValues("failed").Inc()
			log.Warnf("register activity rejected id=%q session=%d: serverOpenAt required", msg.ClientId, ses.ID())
			ses.Send(&pb.RegisterActivityAck{Code: 1})
			ses.Close()
			return
		}
	} else {
		loc := time.FixedZone("server", int(msg.ServerOpenAtOffset))
		h.mgr.SetServerOpenAt(time.Unix(msg.ServerOpenAt, 0).In(loc))
	}
	h.authed[ses.ID()] = true
	h.sessions[ses.ID()] = ses
	ses.Send(&pb.RegisterActivityAck{Code: 0})
	activityRegisters.WithLabelValues("ok").Inc()
	activitySyncs.WithLabelValues("register").Inc()
	h.sendTo(ses)
	log.Infof("register activity id=%q index=%d session=%d", msg.ClientId, msg.Index, ses.ID())
}

func (h *Handler) SyncActivities(defs []service.Definition) {
	activitySyncs.WithLabelValues("broadcast").Inc()
	for _, ses := range h.sessions {
		h.sendTo(ses, defs...)
	}
}

func (h *Handler) sendTo(ses cellnet.Session, defs ...service.Definition) {
	if len(defs) == 0 {
		defs = h.mgr.Definitions()
	}
	msg := &pb.ActivitySync{}
	for i := range defs {
		msg.Activities = append(msg.Activities, toPB(&defs[i]))
	}
	ses.Send(msg)
}

func toPB(d *service.Definition) *pb.ActivityDefinition {
	out := &pb.ActivityDefinition{
		ActivityId:    d.ID,
		Name:          d.Data.Name,
		Desc:          d.Data.Desc,
		State:         d.State,
		StartAt:       d.StartAt.Unix(),
		EndAt:         d.EndAt.Unix(),
		ConditionType: conditionType(gamedata.ActivityConditionType(d.Data.ConditionType)),
		Target:        d.Data.Target,
	}
	for _, r := range d.Data.Rewards {
		out.Rewards = append(out.Rewards, &pb.TaskReward{
			Type:  rewardType(gamedata.RewardType(r.Type)),
			Id:    r.Id,
			Count: r.Count,
		})
	}
	return out
}

func conditionType(t gamedata.ActivityConditionType) pb.ActivityConditionType {
	if t == gamedata.ActivityConditionTypeLogin {
		return pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN
	}
	return pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL
}

func rewardType(t gamedata.RewardType) pb.TaskRewardType {
	if t == gamedata.RewardTypeCurrency {
		return pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY
	}
	return pb.TaskRewardType_TASK_REWARD_TYPE_ITEM
}
