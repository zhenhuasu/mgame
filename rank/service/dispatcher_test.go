package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/rank/model"
)

type recordingBroadcaster struct {
	mu      sync.Mutex
	batches [][]model.RankChange
}

func (r *recordingBroadcaster) BroadcastRankChanges(changes []model.RankChange) {
	r.mu.Lock()
	r.batches = append(r.batches, append([]model.RankChange(nil), changes...))
	r.mu.Unlock()
}

func (r *recordingBroadcaster) last() []model.RankChange {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.batches) == 0 {
		return nil
	}
	return r.batches[len(r.batches)-1]
}

type asyncFakeRepo struct {
	mu      sync.Mutex
	updates []model.UpdateMode
	update  model.UpdateResult
	list    model.ListResult
}

func (f *asyncFakeRepo) Update(_ context.Context, _ model.Board, _ model.Profile, mode model.UpdateMode, _ int64) (model.UpdateResult, error) {
	f.mu.Lock()
	f.updates = append(f.updates, mode)
	res := f.update
	f.mu.Unlock()
	return res, nil
}

func (f *asyncFakeRepo) List(context.Context, model.Board, int, int, int64) (model.ListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.list, nil
}

func (f *asyncFakeRepo) modes() []model.UpdateMode {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.UpdateMode(nil), f.updates...)
}

func TestChangeNotifierCoalescesByRoleAndBoard(t *testing.T) {
	n := newChangeNotifier(time.Second, 10)
	b := &recordingBroadcaster{}
	n.SetBroadcaster(b)

	n.Enqueue(model.RankChange{RoleID: 7, Board: model.BoardPower, OldRank: 5, NewRank: 3, Score: 10})
	n.Enqueue(model.RankChange{RoleID: 7, Board: model.BoardPower, OldRank: 3, NewRank: 1, Score: 20})
	n.Enqueue(model.RankChange{RoleID: 7, Board: model.BoardLevel, OldRank: 2, NewRank: 2, Score: 9})
	n.flush()

	changes := b.last()
	if len(changes) != 1 {
		t.Fatalf("changes=%d want 1", len(changes))
	}
	got := changes[0]
	if got.OldRank != 5 || got.NewRank != 1 || got.Score != 20 {
		t.Fatalf("coalesced change=%+v", got)
	}
}

func TestChangeNotifierDropsWhenPendingFull(t *testing.T) {
	n := newChangeNotifier(time.Second, 1)
	b := &recordingBroadcaster{}
	n.SetBroadcaster(b)

	n.Enqueue(model.RankChange{RoleID: 1, Board: model.BoardPower, OldRank: 2, NewRank: 1})
	n.Enqueue(model.RankChange{RoleID: 2, Board: model.BoardPower, OldRank: 2, NewRank: 1})
	n.flush()

	changes := b.last()
	if len(changes) != 1 || changes[0].RoleID != 1 {
		t.Fatalf("changes=%+v", changes)
	}
}

func TestUpdateShardCoalescesAdjacentOverwriteOnly(t *testing.T) {
	s := newUpdateShard(&Dispatcher{}, 10)
	role := model.Profile{RoleID: 7}

	if !s.enqueue(updateTask{board: model.BoardPower, profile: role, mode: model.UpdateOverwrite, value: 1}) {
		t.Fatal("enqueue overwrite 1")
	}
	if !s.enqueue(updateTask{board: model.BoardPower, profile: role, mode: model.UpdateOverwrite, value: 2}) {
		t.Fatal("enqueue overwrite 2")
	}
	if !s.enqueue(updateTask{board: model.BoardPower, profile: role, mode: model.UpdateDelta, value: 3}) {
		t.Fatal("enqueue delta 3")
	}
	if !s.enqueue(updateTask{board: model.BoardPower, profile: role, mode: model.UpdateOverwrite, value: 4}) {
		t.Fatal("enqueue overwrite 4")
	}

	ops, ok := s.pop()
	if !ok {
		t.Fatal("pop empty")
	}
	if len(ops) != 3 {
		t.Fatalf("ops=%d want 3", len(ops))
	}
	if ops[0].mode != model.UpdateOverwrite || ops[0].value != 2 {
		t.Fatalf("first op=%+v", ops[0])
	}
	if ops[1].mode != model.UpdateDelta || ops[1].value != 3 {
		t.Fatalf("second op=%+v", ops[1])
	}
	if ops[2].mode != model.UpdateOverwrite || ops[2].value != 4 {
		t.Fatalf("third op=%+v", ops[2])
	}
}

func TestUpdateShardRejectsWhenFull(t *testing.T) {
	s := newUpdateShard(&Dispatcher{}, 1)
	role := model.Profile{RoleID: 7}
	if !s.enqueue(updateTask{board: model.BoardPower, profile: role, mode: model.UpdateDelta, value: 1}) {
		t.Fatal("first enqueue")
	}
	if s.enqueue(updateTask{board: model.BoardLevel, profile: role, mode: model.UpdateDelta, value: 1}) {
		t.Fatal("second enqueue should be rejected")
	}
}

func TestDispatcherRunsUpdateAndCoalescesNotification(t *testing.T) {
	r := &asyncFakeRepo{update: model.UpdateResult{OldRank: 4, NewRank: 1, Score: 10}}
	m := NewRankManager(r, 20, 100)
	d := NewDispatcher(m, DispatcherOptions{
		Workers:          1,
		QueueSize:        10,
		QueryWorkers:     1,
		QueryQueueSize:   10,
		NotifyInterval:   10 * time.Millisecond,
		NotifyMaxPending: 10,
	})
	b := &recordingBroadcaster{}
	d.SetBroadcaster(b)
	m.SetNotifier(d)
	d.Start(context.Background())
	defer d.Close()

	done := make(chan struct{})
	if !d.SubmitUpdate(model.BoardPower, model.Profile{RoleID: 7}, model.UpdateOverwrite, 10, func(res model.UpdateResult, err error) {
		if err != nil {
			t.Errorf("update: %v", err)
		}
		if res.NewRank != 1 {
			t.Errorf("new rank=%d", res.NewRank)
		}
		close(done)
	}) {
		t.Fatal("submit update")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("update timeout")
	}

	deadline := time.Now().Add(time.Second)
	for {
		changes := b.last()
		if len(changes) == 1 && changes[0].RoleID == 7 && changes[0].NewRank == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("notification not received: %+v", changes)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestDispatcherRunsList(t *testing.T) {
	r := &asyncFakeRepo{list: model.ListResult{Total: 3, SelfRank: 2, SelfScore: 20}}
	m := NewRankManager(r, 20, 100)
	d := NewDispatcher(m, DispatcherOptions{Workers: 1, QueueSize: 10, QueryWorkers: 1, QueryQueueSize: 10})
	d.Start(context.Background())
	defer d.Close()

	done := make(chan struct{})
	if !d.SubmitList(model.BoardPower, 0, 10, 7, func(res model.ListResult, err error) {
		if err != nil {
			t.Errorf("list: %v", err)
		}
		if res.Total != 3 || res.SelfRank != 2 {
			t.Errorf("list result=%+v", res)
		}
		close(done)
	}) {
		t.Fatal("submit list")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("list timeout")
	}
}
