package svcproc

import (
	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"
)

// logger 名 svcproc；日志级别由 core/log 统一控制
var log = logx.New("svcproc")

// MsgHooker 入站解包 Transmit 为最终业务协议；出站原样透传。
type MsgHooker struct {
}

func (MsgHooker) OnInboundEvent(inputEvent cellnet.Event) cellnet.Event {
	return unwrapTransmit(inputEvent)
}

func (MsgHooker) OnOutboundEvent(inputEvent cellnet.Event) cellnet.Event {
	return inputEvent
}
