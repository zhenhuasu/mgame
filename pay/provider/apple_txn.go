package provider

import (
	"fmt"
	"strconv"
	"time"
)

// selectAppleTxn 选择本次入账的 Apple 交易。
// 规则：
//  1. 指定 transactionID 时只精确匹配 transaction_id，绝不能用
//     original_transaction_id 冒充某次入账交易（订阅续期会共用原交易号）。
//  2. 未指定时按商品过滤：存在订阅交易则只考虑未过期的，并取 purchase_date_ms 最新；
//     否则一次性交易取 purchase_date_ms 最新。
//  3. 日期字段存在但无法解析时返回错误，避免把异常收据当成功。
func selectAppleTxn(resp *appleVerifyResponse, productID, txnID string, now time.Time) (*appleTxn, error) {
	candidates := make([]appleTxn, 0, len(resp.LatestReceiptInfo))
	if resp.Receipt != nil {
		candidates = append(candidates, resp.Receipt.InApp...)
	}
	candidates = append(candidates, resp.LatestReceiptInfo...)

	if txnID != "" {
		for i := range candidates {
			t := &candidates[i]
			if t.TransactionID != txnID {
				continue
			}
			if productID != "" && t.ProductID != "" && t.ProductID != productID {
				continue
			}
			if _, err := parseAppleMS(t.ExpiresDateMS); err != nil {
				return nil, err
			}
			if _, err := parseAppleMS(t.PurchaseDateMS); err != nil {
				return nil, err
			}
			return t, nil
		}
		return nil, nil
	}

	var (
		bestSub   *appleTxn
		bestOnce  *appleTxn
		bestSubT  int64
		bestOnceT int64
	)
	for i := range candidates {
		t := &candidates[i]
		if productID != "" && t.ProductID != "" && t.ProductID != productID {
			continue
		}
		purchase, err := parseAppleMS(t.PurchaseDateMS)
		if err != nil {
			return nil, err
		}
		expires, err := parseAppleMS(t.ExpiresDateMS)
		if err != nil {
			return nil, err
		}
		pm := purchase.UnixMilli()
		if t.ExpiresDateMS != "" {
			if !expires.After(now) {
				continue
			}
			if bestSub == nil || pm > bestSubT {
				bestSub = t
				bestSubT = pm
			}
			continue
		}
		if bestOnce == nil || pm > bestOnceT {
			bestOnce = t
			bestOnceT = pm
		}
	}
	if bestSub != nil {
		return bestSub, nil
	}
	return bestOnce, nil
}

func parseAppleMS(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: apple date %q", ErrInvalidReceipt, raw)
	}
	return time.UnixMilli(ms), nil
}
