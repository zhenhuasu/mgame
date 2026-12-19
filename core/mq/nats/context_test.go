package nats

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/mq"
)

func TestRequestContextUsesEarlierDeadline(t *testing.T) {
	c := &Connector{cfg: config.MQ{RequestTimeoutMs: 3000}}
	clientDeadline := time.Now().Add(80 * time.Millisecond)
	ctx, cancel := c.requestContext(context.Background(), mq.Message{
		Header: map[string]string{mq.HeaderDeadline: strconv.FormatInt(clientDeadline.UnixMilli(), 10)},
	})
	defer cancel()
	got, ok := ctx.Deadline()
	if !ok {
		t.Fatal("missing deadline")
	}
	if got.After(clientDeadline.Add(10 * time.Millisecond)) {
		t.Fatalf("deadline=%v want <= client %v", got, clientDeadline)
	}
	<-ctx.Done()
	if ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("err=%v want deadline exceeded", ctx.Err())
	}

	// 客户端 deadline 晚于服务端上限时保留服务端上限。
	ctx2, cancel2 := c.requestContext(context.Background(), mq.Message{
		Header: map[string]string{mq.HeaderDeadline: strconv.FormatInt(time.Now().Add(time.Minute).UnixMilli(), 10)},
	})
	defer cancel2()
	got2, ok := ctx2.Deadline()
	if !ok || time.Until(got2) > 3*time.Second+100*time.Millisecond {
		t.Fatalf("server deadline=%v ok=%v", got2, ok)
	}
}
