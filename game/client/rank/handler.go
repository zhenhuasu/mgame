package rank

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

func encode(msg interface{}) ([]byte, *cellnet.MessageMeta, error) {
	return codec.EncodeMessage(msg, nil)
}

// registerHandlers 注册 rank 协议处理函数，须在起循环前调用
func registerHandlers(g *Pool) {
	net.Register(&pb.RegisterRankAck{}, g.onRegisterAck)
	net.Register(&pb.RankChangeNotify{}, g.onRankChange)
}

// onRegisterAck rank 确认注册后该连接才可发送
func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterRankAck)
	addr := client.PeerAddr(ev)
	if msg.Code != 0 {
		log.Warnf("rank register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	g.SetUp(addr, true)
	log.Infof("rank registered addr=%s", addr)
}

func (g *Pool) onRankChange(ev cellnet.Event) {
	msg := ev.Message().(*pb.RankChangeNotify)
	fwd := g.forwarder()
	if fwd == nil {
		return
	}
	fwd.NotifyRankChange(msg.RoleId, msg.Board, msg.OldRank, msg.NewRank, msg.Score)
}
