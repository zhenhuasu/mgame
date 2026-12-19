package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/guild/model"
	"github.com/zhenhuasu/mgame/guild/repo"
)

type recordingNotifier struct {
	mu          sync.Mutex
	invites     int
	events      []recordedEvent
	memberships []recordedMembership
}

type recordedEvent struct {
	roleID   int64
	kind     int32
	guildID  int64
	position int32
	operator int64
}

type recordedMembership struct {
	roleID, oldGuildID, newGuildID int64
	event, remaining               int32
}

func (n *recordingNotifier) Invite(roleID int64, guildID, invitedBy int64, guildName, invitedByName string) {
	n.mu.Lock()
	n.invites++
	n.mu.Unlock()
}

func (n *recordingNotifier) Event(roleID int64, kind int32, guildID int64, guildName string, position int32, operatorRoleID int64) {
	n.mu.Lock()
	n.events = append(n.events, recordedEvent{roleID, kind, guildID, position, operatorRoleID})
	n.mu.Unlock()
}

func (n *recordingNotifier) Membership(roleID, oldGuildID, newGuildID int64, event, remaining int32) {
	n.mu.Lock()
	n.memberships = append(n.memberships, recordedMembership{roleID, oldGuildID, newGuildID, event, remaining})
	n.mu.Unlock()
}

type inviteListRepo struct {
	repo.GuildRepo
	invs          []model.GuildInvite
	guilds        []model.Guild
	batchCalls    int
	batchIDs      []int64
	staleCalls    int
	staleGuildIDs []int64
	staleRoleID   int64
	listCalls     int
	lastListLimit int64
}

func (r *inviteListRepo) ListInvites(_ context.Context, _ int64, limit int64) ([]model.GuildInvite, error) {
	r.listCalls++
	r.lastListLimit = limit
	return r.invs, nil
}

func (r *inviteListRepo) ListGuildsByIDs(_ context.Context, ids []int64) ([]model.Guild, error) {
	r.batchCalls++
	r.batchIDs = append([]int64(nil), ids...)
	return r.guilds, nil
}

func (r *inviteListRepo) DeleteInvitesByRoleGuilds(_ context.Context, roleID int64, ids []int64) (int64, error) {
	r.staleCalls++
	r.staleRoleID = roleID
	r.staleGuildIDs = append([]int64(nil), ids...)
	return int64(len(ids)), nil
}

func TestListInvitesBatchesAndCleansStale(t *testing.T) {
	r := &inviteListRepo{
		invs: []model.GuildInvite{
			{GuildID: 2, RoleID: 7, InvitedBy: 20, InvitedByName: "b"},
			{GuildID: 1, RoleID: 7, InvitedBy: 10, InvitedByName: "a"},
			{GuildID: 2, RoleID: 7, InvitedBy: 21, InvitedByName: "bb"},
			{GuildID: 9, RoleID: 7, InvitedBy: 30, InvitedByName: "c"},
		},
		guilds: []model.Guild{
			{ID: 2, Name: "g2"},
			{ID: 1, Name: "g1"},
		},
	}
	mgr := NewGuildManager(r, nil, nil, 50, 24, 200)
	views, err := mgr.ListInvites(context.Background(), 7)
	if err != nil {
		t.Fatalf("ListInvites: %v", err)
	}
	if r.listCalls != 1 || r.batchCalls != 1 {
		t.Fatalf("calls list=%d batch=%d want 1/1", r.listCalls, r.batchCalls)
	}
	if len(r.batchIDs) != 3 || r.batchIDs[0] != 2 || r.batchIDs[1] != 1 || r.batchIDs[2] != 9 {
		t.Fatalf("batch ids=%v want [2 1 9]", r.batchIDs)
	}
	if len(views) != 3 {
		t.Fatalf("views=%d want 3", len(views))
	}
	if views[0].GuildID != 2 || views[0].GuildName != "g2" || views[1].GuildID != 1 || views[2].GuildID != 2 {
		t.Fatalf("views order/content unexpected: %+v", views)
	}
	if r.staleCalls != 1 || r.staleRoleID != 7 || len(r.staleGuildIDs) != 1 || r.staleGuildIDs[0] != 9 {
		t.Fatalf("stale cleanup calls=%d role=%d guilds=%v", r.staleCalls, r.staleRoleID, r.staleGuildIDs)
	}

	empty := &inviteListRepo{}
	emptyMgr := NewGuildManager(empty, nil, nil, 50, 24, 200)
	emptyViews, err := emptyMgr.ListInvites(context.Background(), 7)
	if err != nil || len(emptyViews) != 0 || empty.batchCalls != 0 {
		t.Fatalf("empty invites views=%v err=%v batch=%d", emptyViews, err, empty.batchCalls)
	}
}

type respondRepo struct {
	repo.GuildRepo
	getInviteOK  bool
	acceptGuild  *model.Guild
	acceptErr    error
	acceptCalls  int
	acceptedCtx  context.Context
	acceptedArgs struct {
		guildID int64
		member  model.GuildMember
		max     int
	}
	deleteInviteCalls int
	deleteInviteRole  int64
	deleteRoleCalls   int
	deleteRolesRole   int64
}

func (r *respondRepo) GetInvite(_ context.Context, _, _ int64) (*model.GuildInvite, bool, error) {
	if !r.getInviteOK {
		return nil, false, nil
	}
	return &model.GuildInvite{GuildID: 5, RoleID: 7}, true, nil
}

func (r *respondRepo) AcceptInvite(ctx context.Context, guildID int64, member model.GuildMember, maxMembers int) (*model.Guild, error) {
	r.acceptCalls++
	r.acceptedCtx = ctx
	r.acceptedArgs.guildID = guildID
	r.acceptedArgs.member = member
	r.acceptedArgs.max = maxMembers
	return r.acceptGuild, r.acceptErr
}

func (r *respondRepo) DeleteInvite(_ context.Context, _, roleID int64) (bool, error) {
	r.deleteInviteCalls++
	r.deleteInviteRole = roleID
	return true, nil
}

func (r *respondRepo) DeleteInvitesByRole(_ context.Context, roleID int64) (int64, error) {
	r.deleteRoleCalls++
	r.deleteRolesRole = roleID
	return 1, nil
}

func TestRespondInviteAcceptUsesAuthoritativeCount(t *testing.T) {
	r := &respondRepo{
		getInviteOK: true,
		acceptGuild: &model.Guild{ID: 5, Name: "g5", MemberCount: 7},
	}
	n := &recordingNotifier{}
	mgr := NewGuildManager(r, nil, n, 10, 24, 200)
	g, err := mgr.RespondInvite(context.Background(), RoleCtx{RoleID: 7, Name: "seven", Level: 12}, 5, true)
	if err != nil {
		t.Fatalf("RespondInvite: %v", err)
	}
	if g == nil || g.MemberCount != 7 {
		t.Fatalf("guild=%+v want count 7", g)
	}
	if r.acceptCalls != 1 || r.acceptedArgs.guildID != 5 || r.acceptedArgs.max != 10 {
		t.Fatalf("accept args=%d %+v", r.acceptCalls, r.acceptedArgs)
	}
	if r.acceptedArgs.member.RoleID != 7 || r.acceptedArgs.member.RoleName != "seven" || r.acceptedArgs.member.RoleLevel != 12 {
		t.Fatalf("member args=%+v", r.acceptedArgs.member)
	}
	if r.deleteInviteCalls != 1 || r.deleteRoleCalls != 1 || r.deleteRolesRole != 7 {
		t.Fatalf("cleanup invite=%d role=%d roleID=%d", r.deleteInviteCalls, r.deleteRoleCalls, r.deleteRolesRole)
	}
	if len(n.memberships) != 1 {
		t.Fatalf("memberships=%d want 1", len(n.memberships))
	}
	m := n.memberships[0]
	if m.roleID != 7 || m.newGuildID != 5 || m.remaining != 7 || m.event != 0 {
		t.Fatalf("membership=%+v", m)
	}
}

func TestRespondInviteFailureCleanup(t *testing.T) {
	cases := []struct {
		name       string
		acceptErr  error
		wantDelete int
	}{
		{name: "already in guild", acceptErr: repo.ErrAlreadyInGuild, wantDelete: 1},
		{name: "guild not found", acceptErr: repo.ErrGuildNotFound, wantDelete: 1},
		{name: "guild full", acceptErr: repo.ErrGuildFull, wantDelete: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &respondRepo{getInviteOK: true, acceptErr: tc.acceptErr}
			n := &recordingNotifier{}
			mgr := NewGuildManager(r, nil, n, 10, 24, 200)
			g, err := mgr.RespondInvite(context.Background(), RoleCtx{RoleID: 7, Name: "seven"}, 5, true)
			if !errors.Is(err, tc.acceptErr) || g != nil {
				t.Fatalf("g=%v err=%v want %v", g, err, tc.acceptErr)
			}
			if r.deleteInviteCalls != tc.wantDelete {
				t.Fatalf("delete invite calls=%d want %d", r.deleteInviteCalls, tc.wantDelete)
			}
			if len(n.memberships) != 0 {
				t.Fatalf("unexpected notify: %+v", n.memberships)
			}
		})
	}
}

func TestRespondInviteRejectAndMissing(t *testing.T) {
	r := &respondRepo{getInviteOK: true}
	mgr := NewGuildManager(r, nil, nil, 10, 24, 200)
	g, err := mgr.RespondInvite(context.Background(), RoleCtx{RoleID: 7}, 5, false)
	if err != nil || g != nil {
		t.Fatalf("reject g=%v err=%v", g, err)
	}
	if r.acceptCalls != 0 || r.deleteInviteCalls != 1 {
		t.Fatalf("accept=%d delete=%d", r.acceptCalls, r.deleteInviteCalls)
	}

	missing := &respondRepo{}
	missingMgr := NewGuildManager(missing, nil, nil, 10, 24, 200)
	if _, err := missingMgr.RespondInvite(context.Background(), RoleCtx{RoleID: 7}, 5, true); !errors.Is(err, repo.ErrInviteNotFound) {
		t.Fatalf("missing err=%v want ErrInviteNotFound", err)
	}
	if missing.deleteInviteCalls != 0 || missing.acceptCalls != 0 {
		t.Fatalf("missing calls accept=%d delete=%d", missing.acceptCalls, missing.deleteInviteCalls)
	}
}

type joinBlockRepo struct {
	repo.GuildRepo
	mu        sync.Mutex
	active    int
	maxActive int
	entered   chan int64
	release   chan struct{}
	cleanups  int
}

func (r *joinBlockRepo) Join(_ context.Context, guildID int64, _ model.GuildMember, _ int) (*model.Guild, error) {
	r.mu.Lock()
	r.active++
	if r.active > r.maxActive {
		r.maxActive = r.active
	}
	r.mu.Unlock()
	r.entered <- guildID
	<-r.release
	r.mu.Lock()
	r.active--
	r.mu.Unlock()
	return &model.Guild{ID: guildID, MemberCount: 1}, nil
}

func (r *joinBlockRepo) DeleteInvitesByRole(_ context.Context, _ int64) (int64, error) {
	r.mu.Lock()
	r.cleanups++
	r.mu.Unlock()
	return 0, nil
}

func (r *joinBlockRepo) max() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.maxActive
}

func waitJoinEntered(t *testing.T, ch <-chan int64) int64 {
	t.Helper()
	select {
	case id := <-ch:
		return id
	case <-time.After(time.Second):
		t.Fatal("join did not enter repo")
		return 0
	}
}

func TestJoinSerializesSameGuildAcrossRoles(t *testing.T) {
	r := &joinBlockRepo{entered: make(chan int64, 2), release: make(chan struct{})}
	mgr := NewGuildManager(r, nil, nil, 50, 24, 200)
	done := make(chan error, 2)
	go func() {
		_, err := mgr.Join(context.Background(), RoleCtx{RoleID: 1, Name: "a"}, 10)
		done <- err
	}()
	if id := waitJoinEntered(t, r.entered); id != 10 {
		t.Fatalf("entered guild=%d", id)
	}
	go func() {
		_, err := mgr.Join(context.Background(), RoleCtx{RoleID: 2, Name: "b"}, 10)
		done <- err
	}()
	select {
	case id := <-r.entered:
		t.Fatalf("second join bypassed guild lock: %d", id)
	case <-time.After(50 * time.Millisecond):
	}
	r.release <- struct{}{}
	if id := waitJoinEntered(t, r.entered); id != 10 {
		t.Fatalf("second entered guild=%d", id)
	}
	r.release <- struct{}{}
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatalf("join err: %v", err)
		}
	}
	if r.max() != 1 {
		t.Fatalf("max active joins=%d want 1", r.max())
	}
}

func TestJoinSerializesSameRoleAcrossGuilds(t *testing.T) {
	r := &joinBlockRepo{entered: make(chan int64, 2), release: make(chan struct{})}
	mgr := NewGuildManager(r, nil, nil, 50, 24, 200)
	done := make(chan error, 2)
	go func() {
		_, err := mgr.Join(context.Background(), RoleCtx{RoleID: 9, Name: "same"}, 10)
		done <- err
	}()
	waitJoinEntered(t, r.entered)
	go func() {
		_, err := mgr.Join(context.Background(), RoleCtx{RoleID: 9, Name: "same"}, 20)
		done <- err
	}()
	select {
	case id := <-r.entered:
		t.Fatalf("second join bypassed role lock: %d", id)
	case <-time.After(50 * time.Millisecond):
	}
	r.release <- struct{}{}
	if id := waitJoinEntered(t, r.entered); id != 20 {
		t.Fatalf("second entered guild=%d want 20", id)
	}
	r.release <- struct{}{}
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatalf("join err: %v", err)
		}
	}
	if r.max() != 1 {
		t.Fatalf("max active joins=%d want 1", r.max())
	}
}

type inviteRepo struct {
	repo.GuildRepo
	actor         *model.Guild
	actorMB       model.GuildMember
	current       *model.Guild
	targetInGuild bool
	upsertErr     error
	upserted      *model.GuildInvite
}

func (r *inviteRepo) GetByRole(_ context.Context, roleID int64) (*model.Guild, bool, error) {
	if roleID == r.actorMB.RoleID {
		return r.actor, true, nil
	}
	if r.targetInGuild {
		return &model.Guild{ID: 999}, true, nil
	}
	return nil, false, nil
}

func (r *inviteRepo) Get(_ context.Context, _ int64) (*model.Guild, bool, error) {
	if r.current == nil {
		return nil, false, nil
	}
	return r.current, true, nil
}

func (r *inviteRepo) UpsertInvite(_ context.Context, inv *model.GuildInvite) error {
	if r.upsertErr != nil {
		return r.upsertErr
	}
	cp := *inv
	r.upserted = &cp
	return nil
}

func TestInviteUsesRefreshedGuildCapacityAndNotifiesAfterCommit(t *testing.T) {
	actor := &model.Guild{ID: 5, Name: "g5", MemberCount: 1, Members: []model.GuildMember{{RoleID: 10, Position: model.PositionLeader}}}
	r := &inviteRepo{
		actor:   actor,
		actorMB: actor.Members[0],
		current: &model.Guild{ID: 5, Name: "g5", MemberCount: 10},
	}
	mgr := NewGuildManager(r, nil, nil, 10, 24, 200)
	if err := mgr.Invite(context.Background(), RoleCtx{RoleID: 10, Name: "leader"}, 20); !errors.Is(err, repo.ErrGuildFull) {
		t.Fatalf("err=%v want ErrGuildFull", err)
	}
	if r.upserted != nil {
		t.Fatalf("invite upserted despite full: %+v", r.upserted)
	}

	r.current.MemberCount = 9
	n := &recordingNotifier{}
	mgr.SetNotifier(n)
	if err := mgr.Invite(context.Background(), RoleCtx{RoleID: 10, Name: "leader"}, 20); err != nil {
		t.Fatalf("Invite: %v", err)
	}
	if r.upserted == nil || r.upserted.GuildID != 5 || r.upserted.RoleID != 20 || r.upserted.InvitedBy != 10 || r.upserted.InvitedByName != "leader" {
		t.Fatalf("upserted=%+v", r.upserted)
	}
	if n.invites != 1 {
		t.Fatalf("invite notify=%d want 1", n.invites)
	}

	r.targetInGuild = true
	if err := mgr.Invite(context.Background(), RoleCtx{RoleID: 10, Name: "leader"}, 20); !errors.Is(err, repo.ErrAlreadyInGuild) {
		t.Fatalf("err=%v want ErrAlreadyInGuild", err)
	}
}

type setPosRepo struct {
	repo.GuildRepo
	g       *model.Guild
	actor   model.GuildMember
	changed bool
}

func (r *setPosRepo) GetByRole(_ context.Context, _ int64) (*model.Guild, bool, error) {
	return r.g, true, nil
}

func (r *setPosRepo) SetPosition(_ context.Context, _, _, _ int64, _ int32) (*model.Guild, bool, error) {
	return r.g, r.changed, nil
}

func TestSetPositionNotifiesOnlyWhenChanged(t *testing.T) {
	actor := model.GuildMember{RoleID: 1, Position: model.PositionLeader}
	g := &model.Guild{ID: 3, Name: "g3", Members: []model.GuildMember{actor, {RoleID: 2, Position: model.PositionMember}}}
	r := &setPosRepo{g: g, actor: actor, changed: false}
	n := &recordingNotifier{}
	mgr := NewGuildManager(r, nil, n, 50, 24, 200)
	if err := mgr.SetPosition(context.Background(), RoleCtx{RoleID: 1}, 2, model.PositionVice); err != nil {
		t.Fatalf("SetPosition: %v", err)
	}
	if len(n.events) != 0 {
		t.Fatalf("unexpected events: %+v", n.events)
	}
	r.changed = true
	if err := mgr.SetPosition(context.Background(), RoleCtx{RoleID: 1}, 2, model.PositionVice); err != nil {
		t.Fatalf("SetPosition changed: %v", err)
	}
	if len(n.events) != 1 {
		t.Fatalf("events=%d want 1", len(n.events))
	}
	e := n.events[0]
	if e.roleID != 2 || e.kind != model.EventPosition || e.position != model.PositionVice || e.operator != 1 {
		t.Fatalf("event=%+v", e)
	}
}
