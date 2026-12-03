package redislock

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeEntry struct {
	token string
	ttl   time.Duration
}

type fakeStore struct {
	mu   sync.Mutex
	data map[string]fakeEntry
}

func newFakeStore() *fakeStore {
	return &fakeStore{data: make(map[string]fakeEntry)}
}

func (f *fakeStore) SetNX(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.data[key]; ok {
		return false, nil
	}
	f.data[key] = fakeEntry{token: value, ttl: ttl}
	return true, nil
}

func (f *fakeStore) Release(_ context.Context, key, token string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.data[key]
	if !ok || e.token != token {
		return false, nil
	}
	delete(f.data, key)
	return true, nil
}

func (f *fakeStore) Refresh(_ context.Context, key, token string, ttl time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.data[key]
	if !ok || e.token != token {
		return false, nil
	}
	e.ttl = ttl
	f.data[key] = e
	return true, nil
}

func (f *fakeStore) entry(key string) (fakeEntry, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.data[key]
	return e, ok
}

func (f *fakeStore) setToken(key, token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.data[key]
	e.token = token
	f.data[key] = e
}

func TestTryLockUnlock(t *testing.T) {
	ctx := context.Background()
	st := newFakeStore()
	l := newLocker(st)

	lock, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok || lock == nil {
		t.Fatalf("TryLock = %v, %v, %v", lock, ok, err)
	}
	if lock.Key() != "mgame:lock:job" {
		t.Fatalf("Key = %q", lock.Key())
	}
	if lock.Token() == "" || lock.TTL() != time.Second {
		t.Fatalf("unexpected lock: token=%q ttl=%v", lock.Token(), lock.TTL())
	}

	second, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || ok || second != nil {
		t.Fatalf("second TryLock = %v, %v, %v", second, ok, err)
	}

	if err := lock.Unlock(ctx); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if _, exists := st.entry("mgame:lock:job"); exists {
		t.Fatal("lock key not removed")
	}

	third, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok {
		t.Fatalf("third TryLock = %v, %v", ok, err)
	}
	_ = third.Unlock(ctx)
}

func TestUnlockWrongToken(t *testing.T) {
	ctx := context.Background()
	st := newFakeStore()
	l := newLocker(st)

	lock, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}
	st.setToken(lock.Key(), "other")

	if err := lock.Unlock(ctx); !errors.Is(err, ErrNotHeld) {
		t.Fatalf("Unlock err = %v, want ErrNotHeld", err)
	}
	e, exists := st.entry(lock.Key())
	if !exists || e.token != "other" {
		t.Fatalf("wrong holder's lock changed: exists=%v token=%q", exists, e.token)
	}
}

func TestRefresh(t *testing.T) {
	ctx := context.Background()
	st := newFakeStore()
	l := newLocker(st)

	lock, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}
	if err := lock.Refresh(ctx); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if e, _ := st.entry(lock.Key()); e.ttl != time.Second {
		t.Fatalf("ttl = %v", e.ttl)
	}

	st.setToken(lock.Key(), "other")
	if err := lock.Refresh(ctx); !errors.Is(err, ErrNotHeld) {
		t.Fatalf("Refresh err = %v, want ErrNotHeld", err)
	}
}

func TestLockWaitsForRelease(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	st := newFakeStore()
	l := newLocker(st, WithRetryInterval(5*time.Millisecond))

	first, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}

	acquired := make(chan *Lock, 1)
	errCh := make(chan error, 1)
	go func() {
		lock, err := l.Lock(ctx, "job", time.Second)
		if err != nil {
			errCh <- err
			return
		}
		acquired <- lock
	}()

	select {
	case lock := <-acquired:
		_ = lock.Unlock(ctx)
		t.Fatal("acquired lock while held")
	case err := <-errCh:
		t.Fatalf("Lock: %v", err)
	case <-time.After(30 * time.Millisecond):
	}

	if err := first.Unlock(ctx); err != nil {
		t.Fatalf("Unlock first: %v", err)
	}

	select {
	case lock := <-acquired:
		if err := lock.Unlock(ctx); err != nil {
			t.Fatalf("Unlock second: %v", err)
		}
	case err := <-errCh:
		t.Fatalf("Lock: %v", err)
	case <-ctx.Done():
		t.Fatalf("wait for lock: %v", ctx.Err())
	}
}

func TestLockContextCanceled(t *testing.T) {
	st := newFakeStore()
	l := newLocker(st, WithRetryInterval(5*time.Millisecond))

	held, ok, err := l.TryLock(context.Background(), "job", time.Minute)
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}
	defer held.Unlock(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := l.Lock(ctx, "job", time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Lock err = %v", err)
	}
}

func TestWithLock(t *testing.T) {
	ctx := context.Background()
	st := newFakeStore()
	l := newLocker(st)

	err := l.WithLock(ctx, "job", time.Second, func(ctx context.Context) error {
		if _, ok, _ := l.TryLock(ctx, "job", time.Second); ok {
			t.Fatal("lock should be held inside WithLock")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithLock: %v", err)
	}
	lock, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok {
		t.Fatalf("TryLock after WithLock = %v, %v", ok, err)
	}
	_ = lock.Unlock(ctx)
}

func TestWithLockErrorStillUnlocks(t *testing.T) {
	ctx := context.Background()
	st := newFakeStore()
	l := newLocker(st)

	want := errors.New("boom")
	err := l.WithLock(ctx, "job", time.Second, func(context.Context) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("WithLock err = %v", err)
	}
	lock, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok {
		t.Fatalf("TryLock after WithLock = %v, %v", ok, err)
	}
	_ = lock.Unlock(ctx)
}

func TestOptionsAndValidation(t *testing.T) {
	ctx := context.Background()
	st := newFakeStore()
	l := newLocker(st, WithPrefix("custom:"))

	lock, ok, err := l.TryLock(ctx, "job", time.Second)
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}
	if lock.Key() != "custom:job" {
		t.Fatalf("Key = %q", lock.Key())
	}
	_ = lock.Unlock(ctx)

	if _, _, err := l.TryLock(ctx, "", time.Second); !errors.Is(err, ErrEmptyKey) {
		t.Fatalf("empty key err = %v", err)
	}
	if _, _, err := l.TryLock(ctx, "job", 0); !errors.Is(err, ErrInvalidTTL) {
		t.Fatalf("zero ttl err = %v", err)
	}
	if err := l.WithLock(ctx, "job", time.Second, nil); err == nil {
		t.Fatal("WithLock nil fn should fail")
	}
}

func TestNewNilClient(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("New(nil) should fail")
	}
}
