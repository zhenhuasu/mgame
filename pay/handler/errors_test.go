package handler

import (
	"errors"
	"testing"

	"github.com/zhenhuasu/mgame/pay/provider"
	"github.com/zhenhuasu/mgame/pay/repo"
	"github.com/zhenhuasu/mgame/pay/service"
)

func TestPublicPayErrorDoesNotLeakInternal(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{repo.ErrOrderNotFound, "order not found"},
		{service.ErrOrderOwner, "order not found"},
		{service.ErrTransactionUsed, "transaction already used"},
		{provider.ErrProviderUnavailable, "payment temporarily unavailable"},
		{provider.ErrInvalidReceipt, "receipt invalid"},
		{errors.New("mongo: connection refused"), "payment failed"},
	}
	for _, tc := range cases {
		if got := publicPayError(tc.err); got != tc.want {
			t.Fatalf("%v: got %q want %q", tc.err, got, tc.want)
		}
	}
}
