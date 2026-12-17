package service

import (
	"context"
	"time"

	"github.com/zhenhuasu/mgame/world/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// flushOutbox 重试未确认事件；由 StartTicker 独立定时器驱动。
func (m *Manager) flushOutbox(ctx context.Context) {
	if m.notifier == nil {
		return
	}
	events, err := m.repo.ListOutbox(ctx, m.opts.WorldID, m.outboxLimit())
	if err != nil {
		log.Warnf("world list outbox: %v", err)
		return
	}
	outboxPending.Set(float64(len(events)))
	for _, rec := range events {
		if rec.Attempts >= int32(m.outboxMaxAttempts()) {
			if err := m.repo.MarkOutboxDead(ctx, rec.EventID, "max attempts exceeded"); err != nil {
				log.Warnf("world mark outbox dead event=%d: %v", rec.EventID, err)
			} else {
				outboxDeadTotal.Inc()
			}
			continue
		}
		ev := &pb.WorldEvent{}
		if err := ev.Unmarshal(rec.Payload); err != nil {
			log.Warnf("world decode outbox event=%d: %v", rec.EventID, err)
			if rec.Attempts+1 >= int32(m.outboxMaxAttempts()) {
				if err := m.repo.MarkOutboxDead(ctx, rec.EventID, "decode failed: "+err.Error()); err == nil {
					outboxDeadTotal.Inc()
				}
			} else {
				_ = m.repo.MarkOutboxAttempt(ctx, rec.EventID, rec.Attempts+1, time.Now().Add(m.opts.Outbox.Retry).UnixMilli())
			}
			continue
		}
		m.notifier.WorldEvent(ev.RoleId, ev)
		_ = m.repo.MarkOutboxAttempt(ctx, rec.EventID, rec.Attempts+1, time.Now().Add(m.opts.Outbox.Retry).UnixMilli())
	}
}

// AckOutbox 标记 game 已确认的事件。
func (m *Manager) AckOutbox(ctx context.Context, eventID int64) error {
	if eventID <= 0 {
		return nil
	}
	return m.repo.AckOutbox(ctx, eventID)
}

func (m *Manager) outboxLimit() int {
	if m.opts.Outbox.Batch > 0 {
		return m.opts.Outbox.Batch
	}
	return 100
}

func (m *Manager) outboxMaxAttempts() int {
	if m.opts.Outbox.MaxAttempts > 0 {
		return int(m.opts.Outbox.MaxAttempts)
	}
	return 8
}

func (m *Manager) saveOutbox(ev *pb.WorldEvent, now int64) {
	if ev == nil || m.repo == nil {
		return
	}
	payload, err := ev.Marshal()
	if err != nil {
		log.Warnf("world encode outbox event=%d: %v", ev.EventId, err)
		return
	}
	rec := &model.OutboxEvent{
		EventID:       ev.EventId,
		WorldID:       m.opts.WorldID,
		RoleID:        ev.RoleId,
		Type:          int32(ev.Type),
		Payload:       payload,
		State:         model.OutboxPending,
		NextRetryAtMS: now + m.opts.Outbox.Retry.Milliseconds(),
		CreatedAtMS:   now,
		UpdatedAtMS:   now,
	}
	if err := m.repo.SaveOutbox(context.Background(), rec); err != nil {
		log.Warnf("world save outbox event=%d: %v", ev.EventId, err)
	}
}
