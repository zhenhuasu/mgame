package wproc

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/msglog"
	logx "github.com/zhenhuasu/mgame/core/log"
)

var log = logx.New("gateproc")

// MsgHooker 收发事件拦截。骨架：复制 cellnet gorillaws 的收发日志。
// TODO: 自定义统计 / 过滤 / 鉴权
type MsgHooker struct {
}

func (MsgHooker) OnInboundEvent(inputEvent cellnet.Event) (outputEvent cellnet.Event) {
	writeMsgLogger("recv", inputEvent.Session(), inputEvent.Message())
	return inputEvent
}

func (MsgHooker) OnOutboundEvent(inputEvent cellnet.Event) (outputEvent cellnet.Event) {
	writeMsgLogger("send", inputEvent.Session(), inputEvent.Message())
	return inputEvent
}

func writeMsgLogger(direction string, ses cellnet.Session, msg interface{}) {
	if !log.DebugEnabled() {
		return
	}
	if peeker, ok := msg.(msglog.PacketMessagePeeker); ok {
		msg = peeker.Message()
	}
	if !msglog.IsMsgLogValid(cellnet.MessageToID(msg)) {
		return
	}
	peer, ok := ses.Peer().(cellnet.PeerProperty)
	if !ok {
		return
	}
	log.Debugf("#ws.%s(%s)@%d len: %d %s | %s",
		direction, peer.Name(), ses.ID(), cellnet.MessageSize(msg), cellnet.MessageToName(msg), cellnet.MessageToString(msg))
}
