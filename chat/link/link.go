// Package link 定义 game↔chat 的 MQ 拓扑、消息编解码与内网签名。
// chat 与 game 共用本包，避免 subject/header/stream 命名在两端漂移。
package link

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gogo/protobuf/proto"

	"github.com/zhenhuasu/mgame/core/auth"
	"github.com/zhenhuasu/mgame/core/mq"
	pb "github.com/zhenhuasu/mgame/proto"
)

const (
	// HeaderServerID 发送方 serverId；接收方要求与自身 serverId 一致。
	HeaderServerID = "Mgame-Server-Id"
	// HeaderTS 消息签名时间戳（Unix 秒）。
	HeaderTS = "Mgame-Ts"
	// HeaderNonce 消息签名随机串。
	HeaderNonce = "Mgame-Nonce"
	// HeaderHMAC base64(HMAC-SHA256(secret, server_id|ts|nonce))。
	HeaderHMAC = "Mgame-Hmac"
)

// Topology game↔chat 的 NATS 拓扑参数。
type Topology struct {
	Prefix   string
	ServerID string
	Secret   string
	Replicas int
}

// New 创建拓扑；Prefix 空回退 mgame，Replicas <=0 回退 1。
func New(prefix, serverID, secret string, replicas int) Topology {
	if prefix == "" {
		prefix = "mgame"
	}
	if replicas <= 0 {
		replicas = 1
	}
	return Topology{Prefix: prefix, ServerID: serverID, Secret: secret, Replicas: replicas}
}

// Stream 返回 chat stream 名称（大写、仅保留 NATS 允许的字符）。
func (t Topology) Stream() string {
	return "MGAME_CHAT_" + sanitize(t.ServerID)
}

// RPCSubject 聊天请求/历史/已读的 Request/Reply subject（核心 NATS）。
func (t Topology) RPCSubject() string {
	return t.Prefix + ".chat." + t.ServerID + ".rpc"
}

// PushSubject 聊天推送 subject（JetStream）。
func (t Topology) PushSubject() string {
	return t.Prefix + ".chat." + t.ServerID + ".push"
}

// GuildSyncSubject 公会房间同步 subject；按 roleID 分 subject 保证单角色顺序。
func (t Topology) GuildSyncSubject(roleID int64) string {
	return t.Prefix + ".chat." + t.ServerID + ".guild." + strconv.FormatInt(roleID, 10)
}

// GuildSyncWildcard 公会房间同步订阅通配 subject。
func (t Topology) GuildSyncWildcard() string {
	return t.Prefix + ".chat." + t.ServerID + ".guild.>"
}

// GuildSyncDurable 公会同步共享 durable 名称；多 chat 实例竞争消费，单角色仍有序。
func (t Topology) GuildSyncDurable() string {
	return sanitize(t.ServerID) + "_chat_guild_sync"
}

// StreamConfig chat 使用的 JetStream stream：只保存推送与公会同步。
// RPC 走核心 NATS，不能纳入 stream，否则请求消息会被持久化并重复消费。
func (t Topology) StreamConfig() mq.StreamConfig {
	return mq.StreamConfig{
		Name:        t.Stream(),
		Subjects:    []string{t.PushSubject(), t.GuildSyncWildcard()},
		Retention:   mq.RetentionLimits,
		Storage:     mq.StorageFile,
		MaxAge:      24 * time.Hour,
		Replicas:    t.Replicas,
		Description: "mgame chat push and guild sync",
	}
}

// SignHeaders 生成内网签名 header；secret 空时保留 serverId/ts/nonce 但 hmac 为空。
func (t Topology) SignHeaders(now time.Time) (map[string]string, error) {
	ts := now.Unix()
	nonce, err := nonce()
	if err != nil {
		return nil, err
	}
	h := map[string]string{
		HeaderServerID: t.ServerID,
		HeaderTS:       strconv.FormatInt(ts, 10),
		HeaderNonce:    nonce,
	}
	if t.Secret != "" {
		h[HeaderHMAC] = auth.SignPeer(t.Secret, t.ServerID, ts, nonce)
	}
	return h, nil
}

// VerifyHeaders 校验发送方 serverId 与 HMAC；secret 空时跳过 HMAC（联调语义）。
func (t Topology) VerifyHeaders(header map[string]string, now time.Time) error {
	if header[HeaderServerID] != t.ServerID {
		return fmt.Errorf("server id mismatch: got %q want %q", header[HeaderServerID], t.ServerID)
	}
	if t.Secret == "" {
		return nil
	}
	ts, err := strconv.ParseInt(header[HeaderTS], 10, 64)
	if err != nil {
		return fmt.Errorf("invalid timestamp: %w", err)
	}
	if err := auth.VerifyPeer(t.Secret, header[HeaderServerID], ts, header[HeaderNonce], header[HeaderHMAC], now); err != nil {
		return err
	}
	return nil
}

// RPCRequest 把已封装的 Transmit 编码为聊天 RPC 请求消息。
func (t Topology) RPCRequest(transmit *pb.Transmit) (mq.Message, error) {
	if transmit == nil {
		return mq.Message{}, fmt.Errorf("transmit required")
	}
	data, err := proto.Marshal(transmit)
	if err != nil {
		return mq.Message{}, err
	}
	header, err := t.SignHeaders(time.Now())
	if err != nil {
		return mq.Message{}, err
	}
	return mq.Message{Subject: t.RPCSubject(), Header: header, Payload: data}, nil
}

// DecodeTransmit 解码 RPC 请求负载。
func DecodeTransmit(data []byte) (*pb.Transmit, error) {
	var out pb.Transmit
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EncodeChatS2C 编码聊天 RPC 响应（ChatS2C 内部再携带最终 Ack 负载）。
func EncodeChatS2C(msg *pb.ChatS2C) ([]byte, error) {
	return proto.Marshal(msg)
}

// DecodeChatS2C 解码聊天 RPC 响应。
func DecodeChatS2C(data []byte) (*pb.ChatS2C, error) {
	var out pb.ChatS2C
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EncodePush 编码聊天推送。
func EncodePush(msg *pb.ChatPush) ([]byte, error) {
	return proto.Marshal(msg)
}

// DecodePush 解码聊天推送。
func DecodePush(data []byte) (*pb.ChatPush, error) {
	var out pb.ChatPush
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EncodeGuildSync 编码公会房间同步。
func EncodeGuildSync(msg *pb.ChatGuildSync) ([]byte, error) {
	return proto.Marshal(msg)
}

// DecodeGuildSync 解码公会房间同步。
func DecodeGuildSync(data []byte) (*pb.ChatGuildSync, error) {
	var out pb.ChatGuildSync
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func nonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// sanitize 生成 stream/durable 可用的名称片段。
func sanitize(v string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(v) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "DEFAULT"
	}
	return b.String()
}
