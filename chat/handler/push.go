package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/chat/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// Push 实现 service.Notifier：广播 Shell 给全部已握手 game，由 game 按目标下发
func (h *Handler) Push(msg *model.Message, d model.Delivery) {
	scope := "targeted"
	if d.All {
		scope = "all"
	}
	chatPushes.WithLabelValues(scope).Inc()
	out := &pb.ChatPush{
		All:           d.All,
		RoleIds:       d.RoleIDs,
		ExcludeRoleId: d.Exclude,
		Message:       toPBMessage(msg),
	}
	if h.mq != nil {
		select {
		case h.pushCh <- out:
		default:
			chatPushes.WithLabelValues("queue_full").Inc()
			log.Warnf("drop mq chat push seq=%d: queue full", msg.Seq)
		}
		return
	}
	for _, ses := range h.sessions {
		ses.Send(out)
	}
}

// startPushWorker 启动 MQ 推送 worker：按序发布，失败重试且不阻塞 RPC 响应。
func (h *Handler) startPushWorker(ctx context.Context) {
	h.pushOnce.Do(func() {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case out := <-h.pushCh:
					h.publishPushWithRetry(ctx, out)
				}
			}
		}()
	})
}

// publishPushWithRetry 按序重试当前消息；耗尽后丢弃并记录，后续消息及历史接口可补偿。
func (h *Handler) publishPushWithRetry(ctx context.Context, out *pb.ChatPush) {
	var lastErr error
	for attempt := 1; attempt <= 5; attempt++ {
		if ctx.Err() != nil {
			return
		}
		if err := h.publishPush(ctx, out); err == nil {
			return
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
		}
	}
	log.Warnf("drop mq chat push seq=%d after retries: %v", out.GetMessage().GetSeq(), lastErr)
	chatPushes.WithLabelValues("failed").Inc()
}

// publishPush MQ 模式把推送写入 JetStream；每个 game 实例用临时消费者只接收新消息。
func (h *Handler) publishPush(ctx context.Context, out *pb.ChatPush) error {
	data, err := link.EncodePush(out)
	if err != nil {
		return fmt.Errorf("encode mq chat push: %w", err)
	}
	header, err := h.topo.SignHeaders(time.Now())
	if err != nil {
		return fmt.Errorf("sign mq chat push: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := h.mq.Publish(pctx, mqMessage(h.topo.PushSubject(), header, data)); err != nil {
		return fmt.Errorf("publish mq chat push: %w", err)
	}
	return nil
}

// reply 编码回包并经 ChatS2C 返回给来源 game
func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	out, err := encodeReply(uid, msg)
	if err != nil {
		log.Errorf("encode chat reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(out)
}

// encodeReply 把最终 Ack 包进 ChatS2C，TCP 直接发送，MQ 作为 RPC 响应负载。
func encodeReply(uid int64, msg interface{}) (*pb.ChatS2C, error) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		return nil, err
	}
	return &pb.ChatS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data}, nil
}
