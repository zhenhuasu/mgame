package nats

import (
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/zhenhuasu/mgame/core/mq"
)

var reqSubSeq atomic.Uint64

// requestQueue 让同一 subject 的多个 responder 组成 NATS queue group：
// 多 chat 实例时只由一个实例处理请求，避免重复落库/重复回包。
const requestQueue = "mq.request"

// ServeRequests 在核心 NATS subject 上提供 Request/Reply 服务。
// 处理器返回错误或 panic 时不回复，由请求方按超时处理，避免误把失败当成功。
func (c *Connector) ServeRequests(ctx context.Context, subject string, handler mq.RequestHandler) (mq.Subscription, error) {
	if subject == "" {
		return nil, fmt.Errorf("mq/nats: request subject required")
	}
	if handler == nil {
		return nil, fmt.Errorf("mq/nats: request handler required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	c.mu.Lock()
	nc := c.nc
	closed := c.closed
	c.mu.Unlock()
	if closed || nc == nil || nc.IsClosed() {
		return nil, mq.ErrUnavailable
	}

	workers := c.cfg.RPCWorkers
	if workers <= 0 {
		workers = 8
	}
	sem := make(chan struct{}, workers)
	cb := func(nm *nats.Msg) {
		msg := messageOf(nm)
		select {
		case <-ctx.Done():
			return
		case sem <- struct{}{}:
		}
		go func() {
			defer func() { <-sem }()
			reqCtx, cancel := c.requestContext(ctx, msg)
			defer cancel()
			if reqCtx.Err() != nil {
				c.log.Warnf("nats request expired before handling subject=%s: %v", msg.Subject, reqCtx.Err())
				return
			}
			c.serveRequest(reqCtx, nc, nm, msg, handler)
		}()
	}
	sub, err := nc.QueueSubscribe(subject, requestQueue, cb)
	if err != nil {
		return nil, fmt.Errorf("mq/nats: serve requests %s: %w", subject, err)
	}
	if err := nc.FlushTimeout(time.Second); err != nil {
		_ = sub.Unsubscribe()
		return nil, fmt.Errorf("mq/nats: flush request subscription %s: %w", subject, err)
	}

	key := "request|" + subject
	s := &subscription{connector: c, key: key, sub: sub}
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
		return nil, fmt.Errorf("mq/nats: duplicate request server %s", subject)
	}
	c.subs[key] = s
	c.mu.Unlock()
	return s, nil
}

// requestContext 按服务端最大处理时间与客户端 deadline header 取更早者，避免客户端已超时仍继续处理。
func (c *Connector) requestContext(base context.Context, msg mq.Message) (context.Context, context.CancelFunc) {
	maxWait := time.Duration(c.cfg.RequestTimeoutMs) * time.Millisecond
	if maxWait <= 0 {
		maxWait = 3 * time.Second
	}
	deadline := time.Now().Add(maxWait)
	if raw := msg.Header[mq.HeaderDeadline]; raw != "" {
		if deadlineMs, err := strconv.ParseInt(raw, 10, 64); err == nil && deadlineMs > 0 {
			if clientDeadline := time.UnixMilli(deadlineMs); clientDeadline.Before(deadline) {
				deadline = clientDeadline
			}
		}
	}
	return context.WithDeadline(base, deadline)
}

func (c *Connector) serveRequest(ctx context.Context, nc *nats.Conn, nm *nats.Msg, msg mq.Message, handler mq.RequestHandler) {
	if nm.Reply == "" {
		c.log.Warnf("nats request missing reply subject=%s", msg.Subject)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			c.log.Errorf("nats request handler panic subject=%s: %v", msg.Subject, r)
		}
	}()

	resp, err := handler(ctx, msg)
	if err != nil {
		c.log.Warnf("nats request handler failed subject=%s: %v", msg.Subject, err)
		return
	}
	out := nats.NewMsg(nm.Reply)
	out.Data = resp.Payload
	for k, v := range resp.Header {
		out.Header.Set(k, v)
	}
	if err := nc.PublishMsg(out); err != nil {
		c.log.Warnf("nats request reply failed subject=%s: %v", msg.Subject, err)
	}
	_ = nc.FlushTimeout(time.Second)
}
