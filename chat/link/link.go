// Package link 定义 game↔chat 的 MQ 拓扑、消息编解码与内网签名。
// chat 与 game 共用本包，避免 subject/header/stream 命名在两端漂移。
package link

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"hash/crc32"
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

	// StreamMaxBytes 单个 stream 容量上限（字节）；<=0 使用 256MB。
	StreamMaxBytes int64
	// PushMaxAge Push stream 保留时间；<=0 使用 1h。
	PushMaxAge time.Duration
	// GuildMaxAge GuildSync stream 保留时间；<=0 使用 24h。
	GuildMaxAge time.Duration
}

// New 创建拓扑；Prefix 空回退 mgame，Replicas <=0 回退 1。
func New(prefix, serverID, secret string, replicas int) Topology {
	if prefix == "" {
		prefix = "mgame"
	}
	if replicas <= 0 {
		replicas = 1
	}
	return Topology{
		Prefix:         prefix,
		ServerID:       serverID,
		Secret:         secret,
		Replicas:       replicas,
		StreamMaxBytes: 256 << 20,
		PushMaxAge:     time.Hour,
		GuildMaxAge:    24 * time.Hour,
	}
}

// WithStreamLimits 注入 stream 容量/保留期配置；非正值保留默认。
func (t Topology) WithStreamLimits(maxBytes int64, pushAge, guildAge time.Duration) Topology {
	if maxBytes > 0 {
		t.StreamMaxBytes = maxBytes
	}
	if pushAge > 0 {
		t.PushMaxAge = pushAge
	}
	if guildAge > 0 {
		t.GuildMaxAge = guildAge
	}
	return t
}

// PushStream 返回 Push stream 名称（大写、仅保留 NATS 允许的字符）。
func (t Topology) PushStream() string {
	return "MGAME_CHAT_" + sanitize(t.ServerID) + "_PUSH"
}

// GuildStream 返回 GuildSync stream 名称；与 Push 拆分管理容量与保留策略。
func (t Topology) GuildStream() string {
	return "MGAME_CHAT_" + sanitize(t.ServerID) + "_GUILD"
}

// Stream 保留旧接口名，返回 Push stream。
func (t Topology) Stream() string {
	return t.PushStream()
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

// GuildDLQSubject 公会同步死信 subject（不落在 guild.> 通配下，避免被消费循环再次处理）。
func (t Topology) GuildDLQSubject() string {
	return t.Prefix + ".chat." + t.ServerID + ".guilddlq"
}

// GuildSyncDurable 公会同步共享 durable 名称；多 chat 实例共享 Pull 消费，单角色由版本保证有序。
func (t Topology) GuildSyncDurable() string {
	return sanitize(t.ServerID) + "_chat_guild_sync"
}

// PushStreamConfig Push stream：只保存实时推送，容量上限与较短保留期避免挤压 GuildSync。
func (t Topology) PushStreamConfig() mq.StreamConfig {
	return mq.StreamConfig{
		Name:        t.PushStream(),
		Subjects:    []string{t.PushSubject()},
		Retention:   mq.RetentionLimits,
		Storage:     mq.StorageFile,
		MaxAge:      t.PushMaxAge,
		MaxBytes:    t.StreamMaxBytes,
		Replicas:    t.Replicas,
		Description: "mgame chat realtime push",
	}
}

// GuildStreamConfig GuildSync stream：包含公会同步与死信 subject。
func (t Topology) GuildStreamConfig() mq.StreamConfig {
	return mq.StreamConfig{
		Name:        t.GuildStream(),
		Subjects:    []string{t.GuildSyncWildcard(), t.GuildDLQSubject()},
		Retention:   mq.RetentionLimits,
		Storage:     mq.StorageFile,
		MaxAge:      t.GuildMaxAge,
		MaxBytes:    t.StreamMaxBytes,
		Replicas:    t.Replicas,
		Description: "mgame chat guild sync and dead letters",
	}
}

// StreamConfigs 返回需要创建/校验的两个 stream。
func (t Topology) StreamConfigs() []mq.StreamConfig {
	return []mq.StreamConfig{t.PushStreamConfig(), t.GuildStreamConfig()}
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

// SetRPCDeadline 在请求头写入绝对截止时间（Unix 毫秒），服务端据此裁剪处理超时。
func SetRPCDeadline(msg *mq.Message, deadline time.Time) {
	if msg == nil || deadline.IsZero() {
		return
	}
	if msg.Header == nil {
		msg.Header = map[string]string{}
	}
	msg.Header[mq.HeaderDeadline] = strconv.FormatInt(deadline.UnixMilli(), 10)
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
// 发生字符替换时追加原始值哈希后缀，避免不同 serverId 归一后碰撞；纯合法值保持稳定短名。
func sanitize(v string) string {
	upper := strings.ToUpper(v)
	var b strings.Builder
	changed := false
	for _, r := range upper {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			changed = true
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "DEFAULT"
	}
	if !changed {
		return b.String()
	}
	return b.String() + "_" + fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(v)))
}
