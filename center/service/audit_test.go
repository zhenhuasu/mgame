package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
)

type fakeAuditRepo struct {
	repo.Repo
	created *model.OperationLog
	query   model.OperationLogQuery
	page    model.OperationLogPage
	err     error
}

func (f *fakeAuditRepo) CreateOperationLog(_ context.Context, l *model.OperationLog) error {
	f.created = l
	return f.err
}

func (f *fakeAuditRepo) ListOperationLogs(_ context.Context, q model.OperationLogQuery) (model.OperationLogPage, error) {
	f.query = q
	return f.page, f.err
}

func TestAuditorRecord(t *testing.T) {
	fr := &fakeAuditRepo{}
	a := NewAuditor(fr)
	err := a.Record(context.Background(), OperationInput{
		Username: " admin ",
		Action:   " gift.create ",
		Method:   "POST",
		Path:     "/api/v1/admin/gifts",
		Success:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fr.created == nil {
		t.Fatal("log not written")
	}
	if fr.created.Action != "gift.create" || fr.created.Username != "admin" {
		t.Fatalf("unexpected log: %+v", fr.created)
	}
	if fr.created.CreatedAt.IsZero() {
		t.Fatal("created_at not set")
	}
}

func TestAuditorRecordSkipsEmptyAction(t *testing.T) {
	fr := &fakeAuditRepo{}
	if err := NewAuditor(fr).Record(context.Background(), OperationInput{Action: "  "}); err != nil {
		t.Fatal(err)
	}
	if fr.created != nil {
		t.Fatal("empty action must not be written")
	}
}

func TestAuditorListNormalizesQuery(t *testing.T) {
	fr := &fakeAuditRepo{page: model.OperationLogPage{Total: 3}}
	out, err := NewAuditor(fr).List(context.Background(), model.OperationLogQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if fr.query.Page != 1 || fr.query.PageSize != operationLogDefaultPage {
		t.Fatalf("unexpected query: %+v", fr.query)
	}
	if out.Total != 3 {
		t.Fatalf("unexpected page: %+v", out)
	}

	if _, err := NewAuditor(fr).List(context.Background(), model.OperationLogQuery{PageSize: 1000}); err != nil {
		t.Fatal(err)
	}
	if fr.query.PageSize != operationLogMaxPage {
		t.Fatalf("page size not clamped: %d", fr.query.PageSize)
	}
}

func TestAuditorListRejectsInvertedRange(t *testing.T) {
	fr := &fakeAuditRepo{}
	now := time.Now().UTC()
	_, err := NewAuditor(fr).List(context.Background(), model.OperationLogQuery{
		From: &now,
		To:   ptrTime(now.Add(-time.Second)),
	})
	if !errors.Is(err, ErrBadRequest) {
		t.Fatalf("want ErrBadRequest, got %v", err)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
