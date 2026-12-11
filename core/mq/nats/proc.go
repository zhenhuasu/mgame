package nats

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/proc"
)

func init() {
	proc.RegisterProcessor(ProcName, func(bundle proc.ProcessorBundle, userCallback cellnet.EventCallback) {
		bundle.SetCallback(userCallback)
	})
}

func bindProcessor(c *Connector) {
	proc.BindProcessorHandler(c, ProcName, c.onEvent)
	c.SetTransmitter(c.ses)
}
