package service

import (
	"sync"
	"testing"
	"time"
)

func TestStripedLockerSameStripeSerializesAndDedupes(t *testing.T) {
	l := newStripedLocker()
	unlockFirst := l.lockRoles(1)
	started := make(chan struct{})
	acquired := make(chan struct{})
	go func() {
		close(started)
		unlock := l.lockRoles(1 + lockStripes) // 同一角色分片
		close(acquired)
		unlock()
	}()
	<-started
	select {
	case <-acquired:
		t.Fatal("same stripe acquired concurrently")
	case <-time.After(50 * time.Millisecond):
	}
	unlockFirst()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("same stripe not released")
	}

	// 同一调用内重复分片索引必须去重，否则自锁死
	done := make(chan struct{})
	go func() {
		unlock := l.lockRoles(7, 7+lockStripes, 7+2*lockStripes)
		close(done)
		unlock()
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("duplicate stripes deadlocked")
	}
}

func TestStripedLockerRoleOrderAvoidsDeadlock(t *testing.T) {
	l := newStripedLocker()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			unlock := l.lockRoles(int64(i), int64(i+17))
			unlock()
		}(i)
		go func(i int) {
			defer wg.Done()
			unlock := l.lockRoles(int64(i+17), int64(i))
			unlock()
		}(i)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reversed multi-role locking deadlocked")
	}
}

func TestStripedLockerGuildIndependentFromRole(t *testing.T) {
	l := newStripedLocker()
	unlockRole := l.lockRoles(7)
	defer unlockRole()
	done := make(chan struct{})
	go func() {
		unlock := l.lockGuild(7)
		close(done)
		unlock()
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("guild lock blocked by role lock with same id")
	}
}
