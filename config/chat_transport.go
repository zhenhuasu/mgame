package config

import "strings"

const (
	// ChatTransportMQ game↔chat 走 NATS：RPC 用核心 NATS，推送/公会同步用 JetStream。
	ChatTransportMQ = "mq"
	// ChatTransportTCP 保留原有 cellnet TCP 连接池，作为 MQ 不可用时的降级路径。
	ChatTransportTCP = "tcp"
)

// NormalizeChatTransport 归一化并校验 game↔chat 传输模式；空值默认 mq。
func NormalizeChatTransport(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return ChatTransportMQ, nil
	}
	switch v {
	case ChatTransportMQ, ChatTransportTCP:
		return v, nil
	default:
		return "", errf("chatTransport must be mq|tcp, got %q", v)
	}
}
