package handler

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/game/client/mail"
	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

type captureMailBackend struct {
	req *pb.MailSendReq
	ack *pb.MailSendAck
	err error
}

func (m *captureMailBackend) Start(context.Context)       {}
func (m *captureMailBackend) SetForwarder(mail.Forwarder) {}
func (m *captureMailBackend) SendMail(*pb.Transmit) bool  { return true }
func (m *captureMailBackend) Claim(int64, int64, time.Duration, func(*pb.MailClaimAttachmentAck, error)) bool {
	return false
}
func (m *captureMailBackend) Unclaim(int64, int64, string, time.Duration, func(*pb.MailUnclaimAck, error)) bool {
	return false
}
func (m *captureMailBackend) Send(req *pb.MailSendReq, _ time.Duration, cb func(*pb.MailSendAck, error)) bool {
	m.req = req
	if cb != nil {
		cb(m.ack, m.err)
	}
	return true
}

func TestOfflineBattleEventSendsIdempotentReportMail(t *testing.T) {
	r := &testRepo{role: &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}}
	mgr := service.NewUserManager(service.NewRepos(r), nil, false, service.RoleRules{})
	mailSvc := &captureMailBackend{ack: &pb.MailSendAck{MailId: 88}}
	h := New(Deps{Manager: mgr, Backends: BackendDeps{Mail: mailSvc}})
	ev := &pb.WorldEvent{
		EventId: 42,
		RoleId:  7,
		Type:    pb.WorldEventType_WORLD_EVENT_BATTLE,
		Battle: &pb.WorldBattleResult{
			Winner:    1,
			Survivors: []*pb.UnitStack{{UnitId: 1, Count: 3}},
			Losses:    []*pb.UnitStack{{UnitId: 1, Count: 2}},
			RoleKills: 9,
		},
	}
	if code := h.ApplyWorldEvent(ev); code != 0 {
		t.Fatalf("ApplyWorldEvent code=%d", code)
	}
	req := mailSvc.req
	if req == nil {
		t.Fatal("battle report mail was not sent")
	}
	if req.IdempotencyKey != "world:battle:42" || len(req.RoleIds) != 1 || req.RoleIds[0] != 7 {
		t.Fatalf("bad mail request: %+v", req)
	}
	if req.Type != pb.MailType_MAIL_TYPE_SYSTEM || !strings.Contains(req.Title, "战报") || !strings.Contains(req.Content, "进攻方胜利") {
		t.Fatalf("bad mail content: title=%q content=%q", req.Title, req.Content)
	}
}
