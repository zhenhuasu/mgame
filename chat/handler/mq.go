package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/core/mq"
	"github.com/zhenhuasu/mgame/core/svcproc"
	pb "github.com/zhenhuasu/mgame/proto"
)

// MQConsumerOptions chat 公会同步消费参数；零值用默认。
type MQConsumerOptions struct {
	Batch         int
	MaxAckPending int
}

// StartMQ 启动 chat 的 MQ 入口：创建 Push/Guild 两个 stream、提供 RPC 服务并 Pull 订阅公会同步。
// 任何一步失败都返回错误，由 main fail-fast，避免半启动后静默丢消息。
func (h *Handler) StartMQ(ctx context.Context, conn mq.Client, topo link.Topology, opts ...MQConsumerOptions) error {
	if conn == nil {
		return fmt.Errorf("chat mq client required")
	}
	for _, cfg := range topo.StreamConfigs() {
		if err := conn.EnsureStream(ctx, cfg); err != nil {
			return fmt.Errorf("ensure chat stream %s: %w", cfg.Name, err)
		}
	}
	// 先注入发布器，RPC 处理中产生的推送可直接走 JetStream。
	h.mq = conn
	h.topo = topo
	h.startPushWorker(ctx)

	if _, err := conn.ServeRequests(ctx, topo.RPCSubject(), h.onMQRPC); err != nil {
		return fmt.Errorf("serve chat rpc: %w", err)
	}
	consumer := MQConsumerOptions{Batch: 32, MaxAckPending: 256}
	if len(opts) > 0 {
		if opts[0].Batch > 0 {
			consumer.Batch = opts[0].Batch
		}
		if opts[0].MaxAckPending > 0 {
			consumer.MaxAckPending = opts[0].MaxAckPending
		}
	}
	if _, err := conn.Subscribe(ctx, mq.SubscribeOptions{
		Subject:           topo.GuildSyncWildcard(),
		Durable:           topo.GuildSyncDurable(),
		Stream:            topo.GuildStream(),
		Pull:              true,
		Batch:             consumer.Batch,
		MaxAckPending:     consumer.MaxAckPending,
		DeadLetterSubject: topo.GuildDLQSubject(),
		Handler:           h.onMQGuildSync,
	}); err != nil {
		return fmt.Errorf("subscribe chat guild sync: %w", err)
	}
	log.Infof("chat mq ready rpc=%s push=%s push_stream=%s guild_stream=%s",
		topo.RPCSubject(), topo.PushSubject(), topo.PushStream(), topo.GuildStream())
	return nil
}

// onMQRPC 解包 Transmit 后复用 TCP 业务函数，并把最终 Ack 包进 ChatS2C 返回。
// 校验/解码失败不回复，请求方按超时回错误 Ack，避免把非法请求当成功。
func (h *Handler) onMQRPC(ctx context.Context, msg mq.Message) (mq.Message, error) {
	if err := h.topo.VerifyHeaders(msg.Header, time.Now()); err != nil {
		return mq.Message{}, fmt.Errorf("verify chat rpc: %w", err)
	}
	transmit, err := link.DecodeTransmit(msg.Payload)
	if err != nil {
		return mq.Message{}, fmt.Errorf("decode chat transmit: %w", err)
	}
	if transmit.RoleId <= 0 {
		return mq.Message{}, fmt.Errorf("chat rpc role_id required")
	}
	req, _, err := codec.DecodeMessage(int(transmit.MsgId), transmit.Payload)
	if err != nil {
		return mq.Message{}, fmt.Errorf("decode chat request msgid=%d: %w", transmit.MsgId, err)
	}
	rc := svcproc.TransmitContext{
		UID:       transmit.Uid,
		RoleID:    transmit.RoleId,
		RoleName:  transmit.RoleName,
		RoleLevel: transmit.RoleLevel,
	}

	var ack interface{}
	switch req := req.(type) {
	case *pb.ChatSendReq:
		ack = h.handleSend(ctx, rc, req)
	case *pb.ChatHistoryReq:
		ack = h.handleHistory(ctx, rc, req)
	case *pb.ChatReadReq:
		ack = h.handleRead(ctx, rc, req)
	default:
		return mq.Message{}, fmt.Errorf("unsupported chat request %T", req)
	}

	s2c, err := encodeReply(transmit.Uid, ack)
	if err != nil {
		return mq.Message{}, fmt.Errorf("encode chat reply: %w", err)
	}
	data, err := link.EncodeChatS2C(s2c)
	if err != nil {
		return mq.Message{}, fmt.Errorf("encode chat s2c: %w", err)
	}
	return mq.Message{Payload: data}, nil
}

// onMQGuildSync 消费 JetStream 公会同步；成功 ACK，失败 NAK 重试。
func (h *Handler) onMQGuildSync(ctx context.Context, msg mq.Message) error {
	if err := h.topo.VerifyHeaders(msg.Header, time.Now()); err != nil {
		log.Warnf("drop mq chat guild sync subject=%s: %v", msg.Subject, err)
		return nil // 签名错误属永久错误，ACK 丢弃避免无限重投
	}
	req, err := link.DecodeGuildSync(msg.Payload)
	if err != nil {
		log.Warnf("drop mq chat guild sync subject=%s: decode: %v", msg.Subject, err)
		return nil
	}
	if req.RoleId <= 0 || msg.Subject != h.topo.GuildSyncSubject(req.RoleId) {
		log.Warnf("drop mq chat guild sync subject=%s role=%d: subject mismatch", msg.Subject, req.RoleId)
		return nil
	}
	return h.handleGuildSync(ctx, req)
}

// mqMessage 统一构造 mq.Message，避免业务文件重复 import 细节。
func mqMessage(subject string, header map[string]string, payload []byte) mq.Message {
	return mq.Message{Subject: subject, Header: header, Payload: payload}
}
