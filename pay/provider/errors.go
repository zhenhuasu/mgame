package provider

import (
	"errors"
	"fmt"
)

// ErrorKind 渠道错误最小分类。
type ErrorKind uint8

const (
	KindUnavailable ErrorKind = iota + 1
	KindRejected
)

// ProviderError 统一表达渠道错误语义，供 handler/HTTP 映射稳定文案与状态码。
// 只保留最小字段：错误类别、操作、渠道码、是否可重试、底层原因。
type ProviderError struct {
	Kind      ErrorKind
	Retryable bool
	Op        string
	Code      int
	Cause     error
}

func (e *ProviderError) Error() string {
	if e.Code != 0 {
		return fmt.Sprintf("payment provider %s failed (code=%d): %v", e.Op, e.Code, e.Cause)
	}
	return fmt.Sprintf("payment provider %s failed: %v", e.Op, e.Cause)
}

func (e *ProviderError) Unwrap() error { return e.Cause }

func (e *ProviderError) Is(target error) bool {
	switch target {
	case ErrProviderUnavailable:
		return e.Kind == KindUnavailable
	case ErrProviderRejected:
		return e.Kind == KindRejected
	default:
		return false
	}
}

var (
	// ErrProviderUnavailable 表示网络/渠道 5xx/限流等瞬态错误，可重试。
	ErrProviderUnavailable = errors.New("payment provider unavailable")
	// ErrProviderRejected 表示收据/商品/环境等确定性拒绝，不可重试。
	ErrProviderRejected = errors.New("payment provider rejected")
)

func unavailable(op string, code int, err error) error {
	return &ProviderError{Kind: KindUnavailable, Retryable: true, Op: op, Code: code, Cause: err}
}

func rejected(op string, code int, err error) error {
	return &ProviderError{Kind: KindRejected, Retryable: false, Op: op, Code: code, Cause: err}
}

// Result 返回低基数指标结果。
func Result(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrProviderUnavailable):
		return "unavailable"
	case errors.Is(err, ErrProviderRejected), errors.Is(err, ErrInvalidReceipt), errors.Is(err, ErrProductMismatch):
		return "rejected"
	default:
		return "error"
	}
}
