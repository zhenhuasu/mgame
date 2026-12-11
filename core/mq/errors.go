package mq

import "errors"

var (
	// ErrClosed 客户端已关闭。
	ErrClosed = errors.New("mq: closed")
	// ErrUnavailable 连接不可用。
	ErrUnavailable = errors.New("mq: unavailable")
	// ErrUnsupportedMessage 不支持的消息类型。
	ErrUnsupportedMessage = errors.New("mq: unsupported message type")
)
