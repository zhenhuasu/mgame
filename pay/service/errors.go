package service

import "errors"

var (
	ErrProductNotFound        = errors.New("pay product not found")
	ErrProductDisabled        = errors.New("pay product disabled")
	ErrPlatform               = errors.New("unsupported pay platform")
	ErrOrderOwner             = errors.New("pay order owner mismatch")
	ErrOrderStatus            = errors.New("pay order status invalid")
	ErrReceiptMissing         = errors.New("payment receipt required")
	ErrRequestInvalid         = errors.New("invalid pay request")
	ErrTransactionUsed        = errors.New("transaction already used")
	ErrProviderNotConfigured  = errors.New("payment provider not configured")
	ErrDelivererNotConfigured = errors.New("pay deliverer not configured")
)
