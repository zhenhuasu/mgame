package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/pay/model"
)

const (
	appleProdURL    = "https://buy.itunes.apple.com/verifyReceipt"
	appleSandboxURL = "https://sandbox.itunes.apple.com/verifyReceipt"
)

type appleTxn struct {
	TransactionID         string `json:"transaction_id"`
	OriginalTransactionID string `json:"original_transaction_id"`
	ProductID             string `json:"product_id"`
	PurchaseDateMS        string `json:"purchase_date_ms"`
	ExpiresDateMS         string `json:"expires_date_ms"`
	Quantity              string `json:"quantity"`
}

type appleVerifyResponse struct {
	Status            int        `json:"status"`
	Environment       string     `json:"environment"`
	LatestReceiptInfo []appleTxn `json:"latest_receipt_info"`
	Receipt           *struct {
		BundleID string     `json:"bundle_id"`
		InApp    []appleTxn `json:"in_app"`
	} `json:"receipt"`
}

// Apple verifyReceipt 校验器。
type Apple struct {
	cfg    config.PayApple
	client *http.Client
}

func NewApple(cfg config.PayApple) *Apple {
	return &Apple{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}}
}

func (a *Apple) Platform() string { return model.PlatformApple }

func (a *Apple) Verify(ctx context.Context, in *model.VerifyInput) (*model.Verification, error) {
	if strings.TrimSpace(in.Receipt) == "" {
		return nil, fmt.Errorf("%w: empty receipt", ErrInvalidReceipt)
	}
	url := appleProdURL
	if a.cfg.Environment == "sandbox" {
		url = appleSandboxURL
	}
	resp, err := a.post(ctx, url, in.Receipt)
	if err != nil {
		return nil, err
	}
	switch resp.Status {
	case 0:
	case 21007:
		if !a.cfg.AllowSandbox && a.cfg.Environment != "sandbox" {
			return nil, fmt.Errorf("%w: sandbox receipt not allowed", ErrInvalidReceipt)
		}
		if url != appleSandboxURL {
			resp, err = a.post(ctx, appleSandboxURL, in.Receipt)
			if err != nil {
				return nil, err
			}
		}
	case 21008:
		if url != appleProdURL {
			resp, err = a.post(ctx, appleProdURL, in.Receipt)
			if err != nil {
				return nil, err
			}
		}
	}
	if resp.Status != 0 {
		return nil, fmt.Errorf("%w: apple status %d", ErrInvalidReceipt, resp.Status)
	}
	if resp.Receipt != nil && resp.Receipt.BundleID != "" && a.cfg.BundleID != "" && resp.Receipt.BundleID != a.cfg.BundleID {
		return nil, fmt.Errorf("%w: bundle %q", ErrInvalidReceipt, resp.Receipt.BundleID)
	}
	if resp.Environment == "Sandbox" && !a.cfg.AllowSandbox && a.cfg.Environment != "sandbox" {
		return nil, fmt.Errorf("%w: sandbox environment", ErrInvalidReceipt)
	}

	productID := in.ProductID
	if productID == "" {
		productID = in.Order.StoreProductID
	}
	txn := findAppleTxn(resp, productID, in.TransactionID)
	if txn == nil {
		return nil, fmt.Errorf("%w: transaction/product not found", ErrProductMismatch)
	}
	if txn.ProductID != "" && productID != "" && txn.ProductID != productID {
		return nil, fmt.Errorf("%w: product %q", ErrProductMismatch, txn.ProductID)
	}
	v := &model.Verification{
		TransactionID:         txn.TransactionID,
		OriginalTransactionID: txn.OriginalTransactionID,
		ProductID:             txn.ProductID,
		Environment:           strings.ToLower(resp.Environment),
		Price:                 in.Order.Price,
		Currency:              in.Order.Currency,
	}
	if v.TransactionID == "" {
		v.TransactionID = txn.OriginalTransactionID
	}
	if txn.ExpiresDateMS != "" {
		ms, err := strconv.ParseInt(txn.ExpiresDateMS, 10, 64)
		if err == nil {
			v.ExpiresAt = time.UnixMilli(ms)
			if v.ExpiresAt.Before(time.Now()) {
				return nil, fmt.Errorf("%w: subscription expired", ErrInvalidReceipt)
			}
		}
	}
	return v, nil
}

func (a *Apple) Finalize(context.Context, *model.Order, *model.Verification) error { return nil }

func (a *Apple) post(ctx context.Context, url, receipt string) (*appleVerifyResponse, error) {
	body := map[string]any{"receipt-data": receipt, "exclude-old-transactions": true}
	if a.cfg.SharedSecret != "" {
		body["password"] = a.cfg.SharedSecret
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apple verifyReceipt: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apple verifyReceipt http %d: %s", res.StatusCode, string(raw))
	}
	var out appleVerifyResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("apple verifyReceipt decode: %w", err)
	}
	return &out, nil
}

func findAppleTxn(resp *appleVerifyResponse, productID, txnID string) *appleTxn {
	var candidates []appleTxn
	if resp.Receipt != nil {
		candidates = append(candidates, resp.Receipt.InApp...)
	}
	candidates = append(candidates, resp.LatestReceiptInfo...)
	for i := range candidates {
		t := &candidates[i]
		if txnID != "" && t.TransactionID != txnID && t.OriginalTransactionID != txnID {
			continue
		}
		if productID != "" && t.ProductID != "" && t.ProductID != productID {
			continue
		}
		return t
	}
	return nil
}
