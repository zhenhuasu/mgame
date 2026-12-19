package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/mail/model"
	"github.com/zhenhuasu/mgame/mail/repo"
)

func testConfig() Config {
	return Config{
		MaxTitleLen: 20, MaxContentLen: 100, MaxAttachments: 3,
		DefaultPageSize: 20, MaxPageSize: 100, DefaultExpireDays: 7,
		BatchSize: 2, BatchInterval: 0,
	}
}

func TestSendListClaimUnclaim(t *testing.T) {
	fr := newFakeRepo([]int64{100, 200})
	m := NewMailManager(fr, testConfig())
	n := &fakeNotifier{}
	m.SetNotifier(n)
	ctx := context.Background()

	res, err := m.Send(ctx, model.SendInput{
		Title: "  title  ", Content: " body ",
		RoleIDs:     []int64{1, 1, 2, 0, -1},
		Attachments: []model.Attachment{{Type: model.AttachmentItem, ID: 1001, Count: 2}},
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if res.Recipients != 2 || res.MailID != 1 || res.Queued {
		t.Fatalf("send result = %+v", res)
	}
	if len(n.roles) != 2 || n.mail.Title != "title" || n.mail.Content != "body" {
		t.Fatalf("push = roles %v mail %+v", n.roles, n.mail)
	}

	list, err := m.List(ctx, 1, model.ListInput{})
	if err != nil {
		t.Fatalf("list.md: %v", err)
	}
	if list.Total != 1 || list.Unread != 1 || len(list.Mails) != 1 {
		t.Fatalf("list.md = %+v", list)
	}
	if list.Mails[0].ExpireAt == nil {
		t.Fatal("default expiry not applied")
	}

	mail, unread, err := m.Detail(ctx, 1, res.MailID)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if !mail.Read || unread != 0 {
		t.Fatalf("detail read=%v unread=%d", mail.Read, unread)
	}

	claim, unread, err := m.Claim(ctx, 1, res.MailID)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claim.Token == "" || !claim.Mail.Claimed || unread != 0 {
		t.Fatalf("claim = %+v unread=%d", claim, unread)
	}
	if _, _, err := m.Claim(ctx, 1, res.MailID); !errors.Is(err, repo.ErrMailClaimed) {
		t.Fatalf("second claim err = %v", err)
	}
	if err := m.Unclaim(ctx, 1, res.MailID, "wrong"); !errors.Is(err, ErrUnclaimToken) {
		t.Fatalf("wrong unclaim err = %v", err)
	}
	if err := m.Unclaim(ctx, 1, res.MailID, claim.Token); err != nil {
		t.Fatalf("unclaim: %v", err)
	}
	if _, _, err := m.Claim(ctx, 1, res.MailID); err != nil {
		t.Fatalf("claim after unclaim: %v", err)
	}
}

func TestSendValidation(t *testing.T) {
	m := NewMailManager(newFakeRepo(nil), testConfig())
	ctx := context.Background()
	cases := []struct {
		name string
		in   model.SendInput
		want error
	}{
		{"title", model.SendInput{RoleIDs: []int64{1}}, ErrTitleRequired},
		{"mixed", model.SendInput{Title: "x", All: true, RoleIDs: []int64{1}}, ErrMixedRecipients},
		{"recipients", model.SendInput{Title: "x"}, ErrNoRecipients},
		{"attachment", model.SendInput{Title: "x", RoleIDs: []int64{1},
			Attachments: []model.Attachment{{Type: model.AttachmentNone, ID: 1, Count: 1}}}, ErrBadAttachment},
	}
	for _, tc := range cases {
		if _, err := m.Send(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err=%v want=%v", tc.name, err, tc.want)
		}
	}
}

func TestDistributionJob(t *testing.T) {
	fr := newFakeRepo([]int64{30, 10, 20})
	m := NewMailManager(fr, testConfig())
	n := &fakeNotifier{}
	m.SetNotifier(n)
	ctx := context.Background()

	res, err := m.Send(ctx, model.SendInput{Title: "all", All: true})
	if err != nil {
		t.Fatalf("send all: %v", err)
	}
	if !res.Queued {
		t.Fatalf("send all result = %+v", res)
	}
	jobs, err := fr.PendingJobs(ctx)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("pending jobs = %d, %v", len(jobs), err)
	}
	if err := m.processJob(ctx, &jobs[0]); err != nil {
		t.Fatalf("process job: %v", err)
	}
	jobs, _ = fr.PendingJobs(ctx)
	if len(jobs) != 0 {
		t.Fatalf("job not finished: %+v", jobs)
	}
	for _, roleID := range []int64{10, 20, 30} {
		list, err := m.List(ctx, roleID, model.ListInput{})
		if err != nil || list.Total != 1 || list.Mails[0].MailID != res.MailID {
			t.Fatalf("role %d list.md=%+v err=%v", roleID, list, err)
		}
	}
	if len(n.roles) != 3 {
		t.Fatalf("push roles=%v", n.roles)
	}
}

type fakeNotifier struct {
	roles []int64
	mail  *model.Mail
}

func (n *fakeNotifier) Push(roleIDs []int64, mail *model.Mail) {
	n.roles = append(n.roles, roleIDs...)
	cp := *mail
	n.mail = &cp
}

type fakeRepo struct {
	mu      sync.Mutex
	next    int64
	mails   map[string]model.Mail
	jobs    map[string]*model.Job
	roles   []int64
	lastErr error
}

func newFakeRepo(roles []int64) *fakeRepo {
	sort.Slice(roles, func(i, j int) bool { return roles[i] < roles[j] })
	return &fakeRepo{mails: map[string]model.Mail{}, jobs: map[string]*model.Job{}, roles: roles}
}

func mailKey(roleID, mailID int64) string {
	return fmt.Sprintf("%d:%d", roleID, mailID)
}

func (f *fakeRepo) EnsureIndexes(context.Context) error { return f.lastErr }

func (f *fakeRepo) NextMailID(context.Context) (int64, error) {
	if f.lastErr != nil {
		return 0, f.lastErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	return f.next, nil
}

func (f *fakeRepo) InsertMails(_ context.Context, mails []model.Mail) (int, error) {
	if f.lastErr != nil {
		return 0, f.lastErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	inserted := 0
	for _, m := range mails {
		k := mailKey(m.RoleID, m.MailID)
		if _, ok := f.mails[k]; ok {
			continue
		}
		f.mails[k] = cloneMail(m)
		inserted++
	}
	return inserted, nil
}

func (f *fakeRepo) List(_ context.Context, roleID int64, in model.ListInput, now time.Time) (*model.ListResult, error) {
	if f.lastErr != nil {
		return nil, f.lastErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	res := &model.ListResult{}
	for _, m := range f.mails {
		if m.RoleID != roleID || m.Expired(now) || (in.OnlyUnread && m.Read) {
			continue
		}
		res.Mails = append(res.Mails, cloneMail(m))
	}
	sort.Slice(res.Mails, func(i, j int) bool { return res.Mails[i].MailID > res.Mails[j].MailID })
	res.Total = int64(len(res.Mails))
	for _, m := range f.mails {
		if m.RoleID == roleID && !m.Read && !m.Expired(now) {
			res.Unread++
		}
	}
	if in.Offset >= len(res.Mails) {
		res.Mails = nil
		return res, nil
	}
	res.Mails = res.Mails[in.Offset:]
	if len(res.Mails) > in.Limit {
		res.Mails = res.Mails[:in.Limit]
	}
	return res, nil
}

func (f *fakeRepo) Get(_ context.Context, roleID, mailID int64, now time.Time) (*model.Mail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.mails[mailKey(roleID, mailID)]
	if !ok || m.Expired(now) {
		return nil, repo.ErrMailNotFound
	}
	cp := cloneMail(m)
	return &cp, nil
}

func (f *fakeRepo) MarkRead(_ context.Context, roleID, mailID int64, now time.Time) (*model.Mail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := mailKey(roleID, mailID)
	m, ok := f.mails[k]
	if !ok || m.Expired(now) {
		return nil, repo.ErrMailNotFound
	}
	m.Read = true
	f.mails[k] = m
	cp := cloneMail(m)
	return &cp, nil
}

func (f *fakeRepo) Claim(_ context.Context, roleID, mailID int64, token string, now time.Time) (*model.Mail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := mailKey(roleID, mailID)
	m, ok := f.mails[k]
	if !ok || m.Expired(now) {
		return nil, repo.ErrMailNotFound
	}
	if m.Claimed {
		return nil, repo.ErrMailClaimed
	}
	m.Claimed, m.Read, m.ClaimToken = true, true, token
	t := now
	m.ClaimedAt = &t
	f.mails[k] = m
	cp := cloneMail(m)
	return &cp, nil
}

func (f *fakeRepo) Unclaim(_ context.Context, roleID, mailID int64, token string, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := mailKey(roleID, mailID)
	m, ok := f.mails[k]
	if !ok || !m.Claimed || m.ClaimToken != token {
		return false, nil
	}
	m.Claimed, m.ClaimToken, m.ClaimedAt = false, "", nil
	f.mails[k] = m
	return true, nil
}

func (f *fakeRepo) UnreadCount(_ context.Context, roleID int64, now time.Time) (int64, error) {
	if f.lastErr != nil {
		return 0, f.lastErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for _, m := range f.mails {
		if m.RoleID == roleID && !m.Read && !m.Expired(now) {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) EnumerateRoles(_ context.Context, after int64, limit int) ([]int64, error) {
	if f.lastErr != nil {
		return nil, f.lastErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]int64, 0, limit)
	for _, id := range f.roles {
		if id > after {
			out = append(out, id)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (f *fakeRepo) CreateJob(_ context.Context, job *model.Job) error {
	if f.lastErr != nil {
		return f.lastErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *job
	f.jobs[job.JobID] = &cp
	return nil
}

func (f *fakeRepo) PendingJobs(context.Context) ([]model.Job, error) {
	if f.lastErr != nil {
		return nil, f.lastErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]model.Job, 0, len(f.jobs))
	for _, j := range f.jobs {
		if j.Status != model.JobDone {
			out = append(out, *j)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JobID < out[j].JobID })
	return out, nil
}

func (f *fakeRepo) UpdateJobProgress(_ context.Context, jobID string, lastRoleID, recipients int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[jobID]
	if !ok {
		return errors.New("job not found")
	}
	j.LastRoleID, j.Recipients = lastRoleID, recipients
	return nil
}

func (f *fakeRepo) FinishJob(_ context.Context, jobID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[jobID]
	if !ok {
		return errors.New("job not found")
	}
	j.Status = model.JobDone
	return nil
}

func (f *fakeRepo) FailJob(_ context.Context, jobID, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[jobID]
	if !ok {
		return errors.New("job not found")
	}
	j.Status, j.LastError = model.JobFailed, reason
	return nil
}

func cloneMail(m model.Mail) model.Mail {
	cp := m
	cp.Attachments = append([]model.Attachment(nil), m.Attachments...)
	if m.ExpireAt != nil {
		t := *m.ExpireAt
		cp.ExpireAt = &t
	}
	if m.ClaimedAt != nil {
		t := *m.ClaimedAt
		cp.ClaimedAt = &t
	}
	return cp
}
