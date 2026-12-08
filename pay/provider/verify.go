// Package provider 支付渠道校验与确认。
package provider

import (
	"context"
	"errors"

	"github.com/zhenhuasu/mgame/pay/model"
)

var (
	ErrInvalidReceipt  = errors.New("invalid receipt")
	ErrProductMismatch = errors.New("receipt product mismatch")
)

// Provider 支付渠道校验器。
type Provider interface {
	Platform() string
	Verify(ctx context.Context, in *model.VerifyInput) (*model.Verification, error)
	Finalize(ctx context.Context, order *model.Order, v *model.Verification) error
}
