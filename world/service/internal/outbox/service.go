// Package outbox 负责世界可靠事件的序号分配、持久化、重试退避与死信标记。
// 实时推送通过 Sink 动态读取根包 Notifier，避免注入时机导致事件丢失。
package outbox

import (
	"context"
	"sync/atomic"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
	svcmetrics "github.com/zhenhuasu/mgame/world/service/internal/metrics"
)

var log = logx.New("world.service")

// Options 是可靠事件域不可变配置，由根包从 service.Options 转换后传入。
type Options struct {
	WorldID     int64
	Retry       time.Duration
	Batch       int
	MaxAttempts int32
}

// Repo 是可靠事件所需的最小持久化接口。
type Repo interface {
	NextID(ctx context.Context, worldID int64, kind string) (int64, error)
	SaveOutbox(ctx context.Context, ev *model.OutboxEvent) error
	ListOutbox(ctx context.Context, worldID int64, limit int) ([]model.OutboxEvent, error)
	AckOutbox(ctx context.Context, eventID int64) error
	MarkOutboxAttempt(ctx context.Context, eventID int64, attempts int32, nextRetryAtMS int64) error
	MarkOutboxDead(ctx context.Context, eventID int64, reason string) error
}

// Sink 是事件实时下发出口；Enabled 允许 Notifier 在运行期动态注入。
type Sink interface {
	Enabled() bool
	WorldEvent(roleID int64, ev *pb.WorldEvent)
}

// Service 持有可靠事件序号 fallback 与配置。
type Service struct {
	opts Options
	repo Repo
	sink Sink
	seq  int64
}

// New 构造可靠事件服务。
func New(opts Options, repo Repo, sink Sink) *Service {
	if opts.Retry <= 0 {
		opts.Retry = 2 * time.Second
	}
	if opts.Batch <= 0 {
		opts.Batch = 100
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 8
	}
	return &Service{opts: opts, repo: repo, sink: sink}
}

// NewEvent 分配事件序号并构造基础事件；业务字段由调用方继续填充。
func (s *Service) NewEvent(roleID int64, typ pb.WorldEventType, marchID, battleID, tileID, clientSeq int64, reason string) *pb.WorldEvent {
	if roleID <= 0 {
		return nil
	}
	seq, err := s.repo.NextID(context.Background(), s.opts.WorldID, "outbox")
	if err != nil {
		seq = atomic.AddInt64(&s.seq, 1)
	}
	return &pb.WorldEvent{
		EventId:      seq,
		WorldId:      s.opts.WorldID,
		RoleId:       roleID,
		Type:         typ,
		MarchId:      marchID,
		BattleId:     battleID,
		TileId:       tileID,
		ClientSeq:    clientSeq,
		OccurredAtMs: time.Now().UnixMilli(),
		Reason:       reason,
	}
}

// Dispatch 在业务字段填充完成后持久化并广播，保证 outbox 与实时推送内容一致。
func (s *Service) Dispatch(ev *pb.WorldEvent) {
	if ev == nil {
		return
	}
	if err := s.save(ev, time.Now().UnixMilli()); err != nil {
		return
	}
	if s.sink != nil && s.sink.Enabled() {
		s.sink.WorldEvent(ev.RoleId, ev)
	}
}

// Flush 重试未确认事件；由根包独立定时器驱动。
func (s *Service) Flush(ctx context.Context) {
	if s.sink == nil || !s.sink.Enabled() {
		return
	}
	events, err := s.repo.ListOutbox(ctx, s.opts.WorldID, s.opts.Batch)
	if err != nil {
		log.Warnf("world list.md outbox: %v", err)
		return
	}
	svcmetrics.OutboxPending.Set(float64(len(events)))
	for _, rec := range events {
		if rec.Attempts >= s.opts.MaxAttempts {
			if err := s.repo.MarkOutboxDead(ctx, rec.EventID, "max attempts exceeded"); err != nil {
				log.Warnf("world mark outbox dead event=%d: %v", rec.EventID, err)
			} else {
				svcmetrics.OutboxDeadTotal.Inc()
				log.Errorf("world outbox dead event=%d role=%d attempts=%d", rec.EventID, rec.RoleID, rec.Attempts)
			}
			continue
		}
		ev := &pb.WorldEvent{}
		if err := ev.Unmarshal(rec.Payload); err != nil {
			log.Warnf("world decode outbox event=%d: %v", rec.EventID, err)
			if rec.Attempts+1 >= s.opts.MaxAttempts {
				if err := s.repo.MarkOutboxDead(ctx, rec.EventID, "decode failed: "+err.Error()); err == nil {
					svcmetrics.OutboxDeadTotal.Inc()
					log.Errorf("world outbox dead event=%d decode failed: %v", rec.EventID, err)
				}
			} else if err := s.repo.MarkOutboxAttempt(ctx, rec.EventID, rec.Attempts+1, s.NextRetryMS(rec, time.Now().UnixMilli())); err != nil {
				log.Warnf("world outbox retry event=%d: %v", rec.EventID, err)
			}
			continue
		}
		s.sink.WorldEvent(ev.RoleId, ev)
		if err := s.repo.MarkOutboxAttempt(ctx, rec.EventID, rec.Attempts+1, s.NextRetryMS(rec, time.Now().UnixMilli())); err != nil {
			log.Warnf("world outbox mark attempt event=%d: %v", rec.EventID, err)
		}
	}
}

// NextRetryMS 按尝试次数指数退避并加基于事件 ID/时间的抖动，封顶 5 分钟。
func (s *Service) NextRetryMS(rec model.OutboxEvent, now int64) int64 {
	retry := s.opts.Retry.Milliseconds()
	if retry <= 0 {
		retry = 2000
	}
	attempt := rec.Attempts
	if attempt < 0 {
		attempt = 0
	}
	if attempt > 6 {
		attempt = 6
	}
	delay := retry << uint(attempt)
	if delay > int64((5 * time.Minute).Milliseconds()) {
		delay = int64((5 * time.Minute).Milliseconds())
	}
	jitter := (rec.EventID*1103515245 + now) % (delay/4 + 1)
	return now + delay + jitter
}

// Ack 标记 game 已确认的事件。
func (s *Service) Ack(ctx context.Context, eventID int64) error {
	if eventID <= 0 {
		return nil
	}
	return s.repo.AckOutbox(ctx, eventID)
}

func (s *Service) save(ev *pb.WorldEvent, now int64) error {
	if ev == nil || s.repo == nil {
		return nil
	}
	payload, err := ev.Marshal()
	if err != nil {
		log.Warnf("world encode outbox event=%d: %v", ev.EventId, err)
		return err
	}
	rec := &model.OutboxEvent{
		EventID:       ev.EventId,
		WorldID:       s.opts.WorldID,
		RoleID:        ev.RoleId,
		Type:          int32(ev.Type),
		Payload:       payload,
		State:         model.OutboxPending,
		NextRetryAtMS: now + s.opts.Retry.Milliseconds(),
		CreatedAtMS:   now,
		UpdatedAtMS:   now,
	}
	if err := s.repo.SaveOutbox(context.Background(), rec); err != nil {
		log.Warnf("world save outbox event=%d: %v", ev.EventId, err)
		return err
	}
	return nil
}
