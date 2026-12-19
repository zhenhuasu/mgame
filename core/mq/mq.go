// Package mq 定义各服务共用的消息队列抽象。
// 业务只依赖本包的 Message/Publisher/Subscriber，具体实现由 core/mq/nats 提供。
package mq

import (
	"context"
	"time"
)

// HeaderDeadline 请求截止时间（Unix 毫秒）；客户端写入，服务端用于裁剪处理超时。
const HeaderDeadline = "Mgame-Deadline"

// Message 通用 MQ 消息。
type Message struct {
	// ID 全局唯一事件 ID，写入 Nats-Msg-Id 用于 JetStream 去重
	ID string
	// Subject NATS subject
	Subject string
	// Key 业务分区/幂等键，写入 X-Mgame-Key
	Key string
	// Header 自定义头
	Header map[string]string
	// Payload 业务负载
	Payload []byte
	// Delivered 当前投递次数（JetStream 元数据；0 表示未知）
	Delivered uint64
	// StreamSeq stream 内序号（JetStream 元数据；0 表示未知）
	StreamSeq uint64
}

// Handler 订阅回调；返回 nil 表示 ACK，返回错误表示 NAK 重试。
type Handler func(ctx context.Context, msg Message) error

// RequestHandler 核心 NATS Request/Reply 回调；返回的 Message 作为响应负载。
type RequestHandler func(ctx context.Context, msg Message) (Message, error)

// Publisher 发布消息。
type Publisher interface {
	Publish(ctx context.Context, msg Message) error
}

// SubscribeOptions 订阅参数。
type SubscribeOptions struct {
	// Subject 订阅 subject
	Subject string
	// Durable 持久消费者名
	Durable string
	// Stream 绑定的 JetStream stream；空 = 由 subject 匹配
	Stream string
	// Handler 消息回调
	Handler Handler
	// MaxDeliver 最大投递次数；<=0 使用连接默认值
	MaxDeliver int
	// AckWait ACK 等待时间；<=0 使用连接默认值
	AckWait time.Duration
	// Ephemeral 创建临时消费者：不设置 durable，取消订阅或连接断开后清理
	Ephemeral bool
	// DeliverNew 仅消费订阅之后发布的新消息；默认投递 stream 中已有消息
	DeliverNew bool
	// Pull 使用 JetStream Pull 消费者（需 Durable + Stream），适合多实例共享消费
	Pull bool
	// Batch Pull 单次拉取条数；<=0 使用连接默认值
	Batch int
	// MaxAckPending 最大未 ACK 数；<=0 使用服务端默认值
	MaxAckPending int
	// DeadLetterSubject 达到 MaxDeliver 仍失败时的死信 subject；空 = 不发送死信
	DeadLetterSubject string
}

// Subscription 可取消的订阅。
type Subscription interface {
	Unsubscribe() error
}

// Subscriber 订阅消息。
type Subscriber interface {
	Subscribe(ctx context.Context, opt SubscribeOptions) (Subscription, error)
}

// Requester 同步 Request/Reply。
type Requester interface {
	Request(ctx context.Context, msg Message) (Message, error)
}

// RequestServer 在核心 NATS subject 上提供 Request/Reply 服务。
type RequestServer interface {
	ServeRequests(ctx context.Context, subject string, handler RequestHandler) (Subscription, error)
}

// Client MQ 客户端。
type Client interface {
	Publisher
	Subscriber
	Requester
	RequestServer
	EnsureStream(ctx context.Context, cfg StreamConfig) error
	Health(ctx context.Context) error
	Close() error
}

// ReconnectNotifier 可选扩展：连接恢复后通知业务重建消费/补偿同步。
type ReconnectNotifier interface {
	OnReconnect(fn func())
}
