package nats

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/nats-io/nats.go"

	"github.com/zhenhuasu/mgame/core/mq"
)

type subscription struct {
	connector *Connector
	key       string
	durable   string
	sub       *nats.Subscription
	stopCtx   func() bool
	once      sync.Once
}

func (s *subscription) Unsubscribe() error {
	var err error
	s.once.Do(func() {
		if s.stopCtx != nil {
			s.stopCtx()
		}
		err = s.sub.Unsubscribe()
		s.connector.removeSub(s.key, s)
	})
	return err
}

// Subscribe 创建 JetStream 持久订阅。
// Handler 返回 nil 时 ACK；返回错误时 NAK 并按 500ms 延迟重投。
func (c *Connector) Subscribe(ctx context.Context, opt mq.SubscribeOptions) (mq.Subscription, error) {
	if opt.Subject == "" {
		return nil, fmt.Errorf("mq/nats: subscribe subject required")
	}
	if opt.Handler == nil {
		return nil, fmt.Errorf("mq/nats: subscribe handler required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	c.mu.Lock()
	js := c.js
	closed := c.closed
	c.mu.Unlock()
	if closed || js == nil {
		return nil, mq.ErrUnavailable
	}

	durable := opt.Durable
	if !opt.Ephemeral && durable == "" {
		durable = c.cfg.Prefix + "-" + sanitizeDurable(opt.Subject)
	}
	maxDeliver := opt.MaxDeliver
	if maxDeliver <= 0 {
		maxDeliver = c.cfg.Consumer.MaxDeliver
	}
	ackWait := opt.AckWait
	if ackWait <= 0 {
		ackWait = time.Duration(c.cfg.Consumer.AckWaitMs) * time.Millisecond
	}

	subOpts := []nats.SubOpt{
		nats.ManualAck(),
		nats.AckExplicit(),
		nats.MaxDeliver(maxDeliver),
		nats.AckWait(ackWait),
		nats.Context(ctx),
	}
	if opt.Ephemeral {
		if opt.Durable != "" {
			return nil, fmt.Errorf("mq/nats: ephemeral subscription must not set durable")
		}
	} else {
		subOpts = append(subOpts, nats.Durable(durable))
	}
	if opt.DeliverNew {
		subOpts = append(subOpts, nats.DeliverNew())
	}
	if opt.Stream != "" {
		subOpts = append(subOpts, nats.BindStream(opt.Stream))
	}

	cb := func(nm *nats.Msg) {
		msg := messageOf(nm)
		cellnet.QueuedCall(c.Queue(), func() {
			c.consume(ctx, msg, opt, nm)
		})
	}

	sub, err := js.Subscribe(opt.Subject, cb, subOpts...)
	if err != nil {
		return nil, fmt.Errorf("mq/nats: subscribe %s: %w", opt.Subject, err)
	}

	key := opt.Subject + "|" + durable
	if opt.Ephemeral {
		key = fmt.Sprintf("%s|ephemeral-%d", opt.Subject, reqSubSeq.Add(1))
	}
	s := &subscription{connector: c, key: key, sub: sub}
	if ctx.Done() != nil {
		s.stopCtx = context.AfterFunc(ctx, func() {
			_ = s.Unsubscribe()
		})
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = s.Unsubscribe()
		return nil, mq.ErrClosed
	}
	if _, exists := c.subs[key]; exists {
		c.mu.Unlock()
		_ = s.Unsubscribe()
		return nil, fmt.Errorf("mq/nats: duplicate subscription %s", key)
	}
	c.subs[key] = s
	c.mu.Unlock()

	return s, nil
}

func (c *Connector) consume(ctx context.Context, msg mq.Message, opt mq.SubscribeOptions, nm *nats.Msg) {
	durable := opt.Durable
	if durable == "" && !opt.Ephemeral {
		durable = c.cfg.Prefix + "-" + sanitizeDurable(opt.Subject)
	}
	defer func() {
		if r := recover(); r != nil {
			c.log.Errorf("nats handler panic subject=%s: %v", msg.Subject, r)
			observeConsume(msg.Subject, durable, fmt.Errorf("panic: %v", r))
			_ = nm.NakWithDelay(500 * time.Millisecond)
		}
	}()

	err := opt.Handler(ctx, msg)
	observeConsume(msg.Subject, durable, err)
	if err != nil {
		c.log.Warnf("nats consume failed subject=%s consumer=%s: %v", msg.Subject, durable, err)
		if nakErr := nm.NakWithDelay(500 * time.Millisecond); nakErr != nil {
			c.log.Warnf("nats nak failed subject=%s: %v", msg.Subject, nakErr)
		}
		return
	}
	if ackErr := nm.Ack(); ackErr != nil {
		c.log.Warnf("nats ack failed subject=%s: %v", msg.Subject, ackErr)
	}
}

func (c *Connector) removeSub(key string, target *subscription) {
	c.mu.Lock()
	if cur, ok := c.subs[key]; ok && cur == target {
		delete(c.subs, key)
	}
	c.mu.Unlock()
}

func messageOf(nm *nats.Msg) mq.Message {
	header := make(map[string]string, len(nm.Header))
	for k, v := range nm.Header {
		if len(v) > 0 {
			header[k] = v[0]
		}
	}
	return mq.Message{
		ID:      nm.Header.Get(nats.MsgIdHdr),
		Subject: nm.Subject,
		Key:     nm.Header.Get("X-Mgame-Key"),
		Header:  header,
		Payload: append([]byte(nil), nm.Data...),
	}
}

func sanitizeDurable(subject string) string {
	r := strings.NewReplacer(".", "-", "*", "all", ">", "tail", " ", "-")
	return r.Replace(subject)
}
