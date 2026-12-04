// Package wproc gate 客户端 ws 侧自定义 proc（骨架）：
// 注册名 "gate.ws"，传输层仍为 gorillaws.Acceptor，仅替换 Transmitter/Hooker。
// 当前逻辑复制自 cellnet proc/gorillaws（wire 兼容），后续按 TODO 替换。
package wproc

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/proc"
)

func init() {
	proc.RegisterProcessor("gate.ws", func(bundle proc.ProcessorBundle, userCallback cellnet.EventCallback) {
		bundle.SetTransmitter(new(WSTransmitter))
		bundle.SetHooker(new(MsgHooker))
		// 保留 queued callback：peer queue 为 nil 时它走 SessionQueuedCall，
		// 直接在连接 recvLoop 执行，仍保证单连接消息串行。
		bundle.SetCallback(proc.NewQueuedEventCallback(userCallback))
	})
}
