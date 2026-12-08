package pay

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

func registerHandlers(p *Pool) {
	net.Register(&pb.RegisterPayAck{}, p.onRegisterAck)
	net.Register(&pb.PayS2C{}, p.onPayS2C)
	net.Register(&pb.PayDeliverReq{}, p.onDeliver)
}

func (p *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterPayAck)
	addr := client.PeerAddr(ev)
	if msg.Code != 0 {
		log.Warnf("pay register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	p.SetAuthed(addr, true)
	log.Infof("pay registered addr=%s", addr)
}

func (p *Pool) onPayS2C(ev cellnet.Event) {
	msg := ev.Message().(*pb.PayS2C)
	fwd := p.forwarder()
	if fwd == nil {
		log.Warnf("pay s2c drop uid=%d msgid=%d: no forwarder", msg.Uid, msg.MsgId)
		return
	}
	fwd.ForwardPayS2C(msg.Uid, msg.MsgId, msg.Payload)
}

func (p *Pool) onDeliver(ev cellnet.Event) {
	msg := ev.Message().(*pb.PayDeliverReq)
	ses := ev.Session()
	reply := func(online bool, code int32, reason string) {
		ses.Send(&pb.PayDeliverAck{OrderId: msg.OrderId, Code: code, Reason: reason, Online: online})
	}
	fwd := p.forwarder()
	if fwd == nil {
		reply(false, 1, "no forwarder")
		return
	}
	fwd.HandlePayDeliver(msg, reply)
}
