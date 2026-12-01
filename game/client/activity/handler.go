package activity

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

func registerHandlers(g *Pool) {
	net.Register(&pb.RegisterActivityAck{}, g.onRegisterAck)
	net.Register(&pb.ActivitySync{}, g.onSync)
}

func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterActivityAck)
	addr := client.PeerAddr(ev)
	if msg.Code != 0 {
		log.Warnf("activity register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	g.SetAuthed(addr, true)
	log.Infof("activity registered addr=%s", addr)
}

func (g *Pool) onSync(ev cellnet.Event) {
	msg := ev.Message().(*pb.ActivitySync)
	fwd := g.forwarder()
	if fwd == nil {
		return
	}
	fwd.SyncActivities(msg.Activities)
}
