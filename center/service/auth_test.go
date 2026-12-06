package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
	"github.com/zhenhuasu/mgame/config"
)

type fakeAuthRepo struct {
	repo.Repo
	admin *model.Admin
}

func (f *fakeAuthRepo) CountAdmins(context.Context) (int64, error) {
	if f.admin == nil {
		return 0, nil
	}
	return 1, nil
}

func (f *fakeAuthRepo) CreateAdmin(_ context.Context, a *model.Admin) error {
	if f.admin != nil {
		return repo.ErrConflict
	}
	a.ID = "admin-1"
	cp := *a
	f.admin = &cp
	return nil
}

func (f *fakeAuthRepo) AdminByUsername(_ context.Context, username string) (*model.Admin, bool, error) {
	if f.admin == nil || f.admin.Username != username {
		return nil, false, nil
	}
	return f.admin, true, nil
}

func (f *fakeAuthRepo) AdminByID(_ context.Context, id string) (*model.Admin, bool, error) {
	if f.admin == nil || f.admin.ID != id {
		return nil, false, nil
	}
	return f.admin, true, nil
}

func (f *fakeAuthRepo) TouchAdminLogin(_ context.Context, id string, at time.Time) error {
	if f.admin != nil && f.admin.ID == id {
		f.admin.LastLoginAt = &at
	}
	return nil
}

func TestAuthBootstrapLoginAuthenticate(t *testing.T) {
	ctx := context.Background()
	fr := &fakeAuthRepo{}
	cfg := config.CenterAdmin{
		JWTSecret:         "test-secret",
		TokenTTLSeconds:   60,
		BootstrapUsername: "admin",
		BootstrapPassword: "pass123",
	}
	auth := NewAuth(fr, cfg, nil, "test:")
	if err := auth.EnsureBootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	if fr.admin == nil || fr.admin.PasswordHash == "" || fr.admin.PasswordHash == "pass123" {
		t.Fatalf("bootstrap admin not hashed: %+v", fr.admin)
	}

	if _, err := auth.Login(ctx, "admin", "wrong", "127.0.0.1"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong password err = %v", err)
	}
	res, err := auth.Login(ctx, "admin", "pass123", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Token == "" || res.ExpiresAt.IsZero() {
		t.Fatalf("bad login result: %+v", res)
	}
	admin, err := auth.Authenticate(ctx, res.Token)
	if err != nil {
		t.Fatal(err)
	}
	if admin.ID != "admin-1" {
		t.Fatalf("authenticated admin = %+v", admin)
	}
	if _, err := auth.Authenticate(ctx, res.Token+"x"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("tampered token err = %v", err)
	}

	fr.admin.Enabled = false
	if _, err := auth.Authenticate(ctx, res.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("disabled admin err = %v", err)
	}
}
