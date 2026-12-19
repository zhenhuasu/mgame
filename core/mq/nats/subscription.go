package nats

import (
	"context"
	"errors"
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
	stop      func()
	once      sync.Once
}

func (s *subscription) Unsubscribe() error {
	var err error
	s.once.Do(func() {
		if s.stop != nil {
			s.stop()
		}
		err = s.sub.Unsubscribe()
		s.connector.removeSub(s.key, s)
	})
	return err
}

// Subscribe 创建 JetStream 订阅。
// 临时消费者使用 DeliversNew/ephemeral；durable 消费者显式创建并绑定，取消订阅只解除本地绑定，
// 不删除服务端消费者，避免进程重启或多实例切换时丢失消费位点。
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
	batch := opt.Batch
	if batch <= 0 {
		batch = c.cfg.Consumer.Batch
	}
	opt.MaxDeliver = maxDeliver
	opt.AckWait = ackWait
	opt.Batch = batch

	if opt.Pull {
		return c.pullSubscribe(ctx, js, opt, durable)
	}
	return c.pushSubscribe(ctx, js, opt, durable)
}

func (c *Connector) pushSubscribe(ctx context.Context, js nats.JetStreamContext, opt mq.SubscribeOptions, durable string) (mq.Subscription, error) {
	cb := func(nm *nats.Msg) {
		msg := messageOf(nm)
		cellnet.QueuedCall(c.Queue(), func() {
			c.consume(ctx, msg, opt, nm)
		})
	}

	var sub *nats.Subscription
	var err error
	if opt.Ephemeral {
		if opt.Durable != "" {
			return nil, fmt.Errorf("mq/nats: ephemeral subscription must not set durable")
		}
		subOpts := []nats.SubOpt{
			nats.ManualAck(),
			nats.AckExplicit(),
			nats.MaxDeliver(opt.MaxDeliver),
			nats.AckWait(opt.AckWait),
			nats.Context(ctx),
		}
		if opt.DeliverNew {
			subOpts = append(subOpts, nats.DeliverNew())
		}
		if opt.Stream != "" {
			subOpts = append(subOpts, nats.BindStream(opt.Stream))
		}
		sub, err = js.Subscribe(opt.Subject, cb, subOpts...)
	} else {
		if opt.Stream == "" {
			return nil, fmt.Errorf("mq/nats: durable subscription requires stream")
		}
		if err := c.ensurePushConsumer(ctx, js, opt, durable); err != nil {
			return nil, err
		}
		sub, err = js.Subscribe(opt.Subject, cb,
			nats.Bind(opt.Stream, durable),
			nats.ManualAck(),
			nats.Context(ctx),
		)
	}
	if err != nil {
		return nil, fmt.Errorf("mq/nats: subscribe %s: %w", opt.Subject, err)
	}

	key := opt.Subject + "|" + durable
	if opt.Ephemeral {
		key = fmt.Sprintf("%s|ephemeral-%d", opt.Subject, reqSubSeq.Add(1))
	}
	s := &subscription{connector: c, key: key, durable: durable, sub: sub}
	if ctx.Done() != nil {
		stop := context.AfterFunc(ctx, func() {
			_ = s.Unsubscribe()
		})
		s.stop = func() { stop() }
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

func (c *Connector) pullSubscribe(ctx context.Context, js nats.JetStreamContext, opt mq.SubscribeOptions, durable string) (mq.Subscription, error) {
	if durable == "" {
		return nil, fmt.Errorf("mq/nats: pull subscription requires durable")
	}
	if opt.Stream == "" {
		return nil, fmt.Errorf("mq/nats: pull subscription requires stream")
	}
	if err := c.ensurePullConsumer(ctx, js, opt, durable); err != nil {
		return nil, err
	}
	sub, err := js.PullSubscribe(opt.Subject, durable,
		nats.Bind(opt.Stream, durable),
		nats.Context(ctx),
	)
	if err != nil {
		return nil, fmt.Errorf("mq/nats: pull subscribe %s: %w", opt.Subject, err)
	}

	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.pullLoop(loopCtx, js, sub, opt)
	}()

	key := "pull|" + opt.Subject + "|" + durable
	s := &subscription{
		connector: c,
		key:       key,
		durable:   durable,
		sub:       sub,
		stop: func() {
			cancel()
			<-done
		},
	}
	if ctx.Done() != nil {
		stop := context.AfterFunc(ctx, func() {
			_ = s.Unsubscribe()
		})
		prevStop := s.stop
		s.stop = func() {
			stop()
			prevStop()
		}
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

func (c *Connector) ensurePushConsumer(ctx context.Context, js nats.JetStreamContext, opt mq.SubscribeOptions, durable string) error {
	if _, err := js.ConsumerInfo(opt.Stream, durable, nats.Context(ctx)); err == nil {
		return nil
	} else if !errors.Is(err, nats.ErrConsumerNotFound) {
		return fmt.Errorf("mq/nats: consumer %s info: %w", durable, err)
	}
	cfg := &nats.ConsumerConfig{
		Name:           durable,
		Durable:        durable,
		DeliverSubject: nats.NewInbox(),
		AckPolicy:      nats.AckExplicitPolicy,
		DeliverPolicy:  nats.DeliverAllPolicy,
		FilterSubject:  opt.Subject,
		AckWait:        opt.AckWait,
		MaxDeliver:     opt.MaxDeliver,
		MaxAckPending:  opt.MaxAckPending,
	}
	if opt.DeliverNew {
		cfg.DeliverPolicy = nats.DeliverNewPolicy
	}
	if _, err := js.AddConsumer(opt.Stream, cfg, nats.Context(ctx)); err != nil {
		if errors.Is(err, nats.ErrConsumerNameAlreadyInUse) {
			return nil
		}
		if _, ierr := js.ConsumerInfo(opt.Stream, durable, nats.Context(ctx)); ierr == nil {
			return nil
		}
		return fmt.Errorf("mq/nats: create push consumer %s: %w", durable, err)
	}
	return nil
}

func (c *Connector) ensurePullConsumer(ctx context.Context, js nats.JetStreamContext, opt mq.SubscribeOptions, durable string) error {
	if _, err := js.ConsumerInfo(opt.Stream, durable, nats.Context(ctx)); err == nil {
		return nil
	} else if !errors.Is(err, nats.ErrConsumerNotFound) {
		return fmt.Errorf("mq/nats: consumer %s info: %w", durable, err)
	}
	cfg := &nats.ConsumerConfig{
		Name:              durable,
		Durable:           durable,
		AckPolicy:         nats.AckExplicitPolicy,
		DeliverPolicy:     nats.DeliverAllPolicy,
		FilterSubject:     opt.Subject,
		AckWait:           opt.AckWait,
		MaxDeliver:        opt.MaxDeliver,
		MaxAckPending:     opt.MaxAckPending,
		MaxRequestBatch:   opt.Batch,
		MaxRequestExpires: 5 * time.Second,
	}
	if opt.DeliverNew {
		cfg.DeliverPolicy = nats.DeliverNewPolicy
	}
	if _, err := js.AddConsumer(opt.Stream, cfg, nats.Context(ctx)); err != nil {
		if errors.Is(err, nats.ErrConsumerNameAlreadyInUse) {
			return nil
		}
		if _, ierr := js.ConsumerInfo(opt.Stream, durable, nats.Context(ctx)); ierr == nil {
			return nil
		}
		return fmt.Errorf("mq/nats: create pull consumer %s: %w", durable, err)
	}
	return nil
}

func (c *Connector) pullLoop(ctx context.Context, _ nats.JetStreamContext, sub *nats.Subscription, opt mq.SubscribeOptions) {
	wait := time.Duration(c.cfg.Consumer.ClaimIdleMs) * time.Millisecond
	if wait <= 0 || wait > 5*time.Second {
		wait = 5 * time.Second
	}
	for {
		if ctx.Err() != nil {
			return
		}
		fetchCtx, cancel := context.WithTimeout(ctx, wait)
		msgs, err := sub.Fetch(opt.Batch, nats.Context(fetchCtx))
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, nats.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, nats.ErrConnectionClosed) || errors.Is(err, nats.ErrDisconnected) {
				continue
			}
			c.log.Warnf("nats pull fetch subject=%s: %v", opt.Subject, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		for _, nm := range msgs {
			msg := messageOf(nm)
			c.handleMessage(ctx, msg, opt, nm)
		}
	}
}

func (c *Connector) consume(ctx context.Context, msg mq.Message, opt mq.SubscribeOptions, nm *nats.Msg) {
	c.handleMessage(ctx, msg, opt, nm)
}

func (c *Connector) handleMessage(ctx context.Context, msg mq.Message, opt mq.SubscribeOptions, nm *nats.Msg) {
	var handlerErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				handlerErr = fmt.Errorf("panic: %v", r)
				c.log.Errorf("nats handler panic subject=%s: %v", msg.Subject, r)
			}
		}()
		if err := opt.Handler(ctx, msg); err != nil {
			handlerErr = err
			c.log.Warnf("nats consume failed subject=%s consumer=%s delivered=%d: %v", msg.Subject, opt.Durable, msg.Delivered, err)
		}
	}()
	if handlerErr == nil {
		observeConsume(msg.Subject, opt.Durable, nil)
		if ackErr := nm.Ack(); ackErr != nil {
			c.log.Warnf("nats ack failed subject=%s: %v", msg.Subject, ackErr)
		}
		return
	}
	observeConsume(msg.Subject, opt.Durable, handlerErr)
	// 返回值错误与 panic 都算一次投递失败；达到 MaxDeliver 同样转 DLQ，避免死信遗漏。
	if c.tryDeadLetter(ctx, msg, opt, handlerErr) {
		if ackErr := nm.Ack(); ackErr != nil {
			c.log.Warnf("nats dlq ack failed subject=%s: %v", msg.Subject, ackErr)
		}
		return
	}
	if nakErr := nm.NakWithDelay(500 * time.Millisecond); nakErr != nil {
		c.log.Warnf("nats nak failed subject=%s: %v", msg.Subject, nakErr)
	}
}

func (c *Connector) tryDeadLetter(ctx context.Context, msg mq.Message, opt mq.SubscribeOptions, cause error) bool {
	if opt.DeadLetterSubject == "" || opt.MaxDeliver <= 0 || int(msg.Delivered) < opt.MaxDeliver {
		return false
	}
	header := map[string]string{}
	for k, v := range msg.Header {
		header[k] = v
	}
	header["X-Mgame-Dead-Letter-Subject"] = msg.Subject
	header["X-Mgame-Dead-Letter-Error"] = cause.Error()
	// 使用独立 deadline，避免请求上下文已过期导致死信无法落盘。
	pctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := c.Publish(pctx, mq.Message{
		Subject: opt.DeadLetterSubject,
		Header:  header,
		Payload: msg.Payload,
	})
	if err != nil {
		c.log.Warnf("nats dead-letter publish failed subject=%s dlq=%s: %v", msg.Subject, opt.DeadLetterSubject, err)
		return false
	}
	observeDeadLetter(msg.Subject)
	return true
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
	msg := mq.Message{
		ID:      nm.Header.Get(nats.MsgIdHdr),
		Subject: nm.Subject,
		Key:     nm.Header.Get("X-Mgame-Key"),
		Header:  header,
		Payload: append([]byte(nil), nm.Data...),
	}
	if md, err := nm.Metadata(); err == nil {
		msg.Delivered = md.NumDelivered
		msg.StreamSeq = md.Sequence.Stream
	}
	return msg
}

func sanitizeDurable(subject string) string {
	r := strings.NewReplacer(".", "-", "*", "all", ">", "tail", " ", "-")
	return r.Replace(subject)
}
