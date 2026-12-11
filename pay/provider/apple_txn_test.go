package provider

import (
	"strconv"
	"testing"
	"time"
)

func TestSelectAppleTxnUsesExactTransactionOnly(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	expired := now.Add(-time.Hour).UnixMilli()
	resp := &appleVerifyResponse{
		LatestReceiptInfo: []appleTxn{
			{TransactionID: "old", OriginalTransactionID: "origin", ProductID: "sub", PurchaseDateMS: "1000", ExpiresDateMS: strconv.FormatInt(expired, 10)},
			{TransactionID: "new", OriginalTransactionID: "origin", ProductID: "sub", PurchaseDateMS: "2000", ExpiresDateMS: strconv.FormatInt(now.Add(time.Hour).UnixMilli(), 10)},
		},
	}
	got, err := selectAppleTxn(resp, "sub", "old", now)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.TransactionID != "old" {
		t.Fatalf("expected exact old transaction, got %+v", got)
	}

	// original_transaction_id 不能被当作入账交易号。
	got, err = selectAppleTxn(resp, "sub", "origin", now)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("original transaction id must not match, got %+v", got)
	}
}

func TestSelectAppleTxnPrefersLatestActiveSubscription(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	resp := &appleVerifyResponse{
		LatestReceiptInfo: []appleTxn{
			{TransactionID: "a", ProductID: "sub", PurchaseDateMS: "1000", ExpiresDateMS: strconv.FormatInt(now.Add(-time.Hour).UnixMilli(), 10)},
			{TransactionID: "b", ProductID: "sub", PurchaseDateMS: "2000", ExpiresDateMS: strconv.FormatInt(now.Add(time.Hour).UnixMilli(), 10)},
			{TransactionID: "c", ProductID: "sub", PurchaseDateMS: "3000", ExpiresDateMS: strconv.FormatInt(now.Add(2*time.Hour).UnixMilli(), 10)},
		},
	}
	got, err := selectAppleTxn(resp, "sub", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.TransactionID != "c" {
		t.Fatalf("expected latest active subscription, got %+v", got)
	}
}

func TestSelectAppleTxnRejectsBadDate(t *testing.T) {
	if _, err := selectAppleTxn(&appleVerifyResponse{LatestReceiptInfo: []appleTxn{{TransactionID: "a", PurchaseDateMS: "bad"}}}, "", "", time.Now()); err == nil {
		t.Fatal("expected date parse error")
	}
}
