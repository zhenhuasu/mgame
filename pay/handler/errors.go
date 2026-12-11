package handler

import (
	"errors"

	"github.com/zhenhuasu/mgame/pay/provider"
	"github.com/zhenhuasu/mgame/pay/repo"
	"github.com/zhenhuasu/mgame/pay/service"
)

// publicPayError 只返回稳定、安全的文案，禁止把底层 err.Error() 透传给客户端。
func publicPayError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, repo.ErrOrderNotFound), errors.Is(err, service.ErrOrderOwner):
		return "order not found"
	case errors.Is(err, service.ErrProductNotFound):
		return "product not found"
	case errors.Is(err, service.ErrProductDisabled):
		return "product unavailable"
	case errors.Is(err, service.ErrPlatform):
		return "unsupported platform"
	case errors.Is(err, service.ErrOrderStatus):
		return "order status invalid"
	case errors.Is(err, service.ErrReceiptMissing):
		return "receipt required"
	case errors.Is(err, service.ErrTransactionUsed):
		return "transaction already used"
	case errors.Is(err, service.ErrProviderNotConfigured):
		return "payment unavailable"
	case errors.Is(err, provider.ErrProviderUnavailable):
		return "payment temporarily unavailable"
	case errors.Is(err, provider.ErrInvalidReceipt), errors.Is(err, provider.ErrProductMismatch),
		errors.Is(err, provider.ErrProviderRejected):
		return "receipt invalid"
	case errors.Is(err, service.ErrRequestInvalid):
		return "invalid request"
	default:
		return "payment failed"
	}
}
