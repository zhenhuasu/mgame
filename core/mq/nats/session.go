package nats

import (
	"context"
	"sync/atomic"

	"github.com/davyxu/cellnet"
	"github.com/nats-io/nats.go"

	"github.com/zhenhuasu/mgame/core/mq"
)

// session 将单个 NATS 连接映射为 cellnet Session。
type session struct {
	connector *Connector
	nc        *nats.Conn

	id     int64
	closed atomic.Bool
}

func newSession(c *Connector, nc *nats.Conn) *session {
	return &session{connector: c, nc: nc}
}

func (s *session) Raw() interface{} {
	return s.nc
}

func (s *session) Peer() cellnet.Peer {
	return s.connector
}

func (s *session) Send(msg interface{}) {
	if s.closed.Load() {
		return
	}
	var out *mq.Message
	switch m := msg.(type) {
	case *mq.Message:
		if m == nil {
			s.connector.log.Warnf("nats session send ignored: nil message")
			return
		}
		out = m
	case mq.Message:
		out = &m
	default:
		s.connector.log.Warnf("nats session send ignored: unsupported message %T", msg)
		return
	}
	select {
	case <-s.connector.stopCh:
		return
	case s.connector.sendCh <- out:
	default:
		s.connector.log.Warnf("nats send queue full, drop subject=%s", out.Subject)
	}
}

func (s *session) Close() {
	if s.closed.Swap(true) {
		return
	}
	s.connector.Stop()
}

func (s *session) ID() int64 {
	return s.id
}

func (s *session) SetID(id int64) {
	s.id = id
}

// OnRecvMessage 不使用 LTV 入站解码；入站消息由订阅回调处理。
func (s *session) OnRecvMessage(_ cellnet.Session) (interface{}, error) {
	return nil, mq.ErrUnsupportedMessage
}

// OnSendMessage 将 cellnet 出站消息转成 JetStream publish。
func (s *session) OnSendMessage(_ cellnet.Session, msg interface{}) error {
	m, ok := msg.(*mq.Message)
	if !ok {
		return mq.ErrUnsupportedMessage
	}
	return s.connector.Publish(context.Background(), *m)
}
