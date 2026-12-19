package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/zhenhuasu/mgame/chat/model"
)

type fakeRepo struct {
	seq    int64
	guilds map[int64]int64
	rooms  map[int64][]int64
	msgs   []model.Message
	reads  map[string]int64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		guilds: make(map[int64]int64),
		rooms:  make(map[int64][]int64),
		reads:  make(map[string]int64),
	}
}

func readKey(roleID int64, ch model.Channel, channelID int64) string {
	return fmt.Sprintf("%d:%d:%d", roleID, ch, channelID)
}

func (f *fakeRepo) EnsureIndexes(context.Context) error { return nil }

func (f *fakeRepo) NextSeq(context.Context) (int64, error) {
	f.seq++
	return f.seq, nil
}

func (f *fakeRepo) Append(_ context.Context, msg *model.Message) error {
	f.msgs = append(f.msgs, *msg)
	return nil
}

func (f *fakeRepo) FindByRequestID(_ context.Context, roleID int64, requestID string) (*model.Message, bool, error) {
	if roleID <= 0 || requestID == "" {
		return nil, false, nil
	}
	for i := range f.msgs {
		if f.msgs[i].FromRoleID == roleID && f.msgs[i].RequestID == requestID {
			cp := f.msgs[i]
			return &cp, true, nil
		}
	}
	return nil, false, nil
}

func (f *fakeRepo) History(_ context.Context, ch model.Channel, guildID int64, convID string, afterSeq int64, limit int) ([]model.Message, error) {
	var out []model.Message
	for _, m := range f.msgs {
		if m.Channel != ch {
			continue
		}
		if guildID != 0 && m.GuildID != guildID {
			continue
		}
		if convID != "" && m.ConvID != convID {
			continue
		}
		if afterSeq > 0 && m.Seq <= afterSeq {
			continue
		}
		out = append(out, m)
	}
	if afterSeq <= 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeRepo) ReadSeq(_ context.Context, roleID int64, ch model.Channel, channelID int64) (int64, error) {
	return f.reads[readKey(roleID, ch, channelID)], nil
}

func (f *fakeRepo) AdvanceRead(_ context.Context, roleID int64, ch model.Channel, channelID, seq int64) error {
	k := readKey(roleID, ch, channelID)
	if seq > f.reads[k] {
		f.reads[k] = seq
	}
	return nil
}

func (f *fakeRepo) SyncGuild(_ context.Context, roleID, oldGuildID, newGuildID int64, _ uint64) (bool, error) {
	if oldGuildID != 0 {
		f.rooms[oldGuildID] = removeID(f.rooms[oldGuildID], roleID)
	}
	if newGuildID != 0 {
		f.rooms[newGuildID] = appendID(f.rooms[newGuildID], roleID)
		f.guilds[roleID] = newGuildID
	} else {
		delete(f.guilds, roleID)
	}
	return true, nil
}

func (f *fakeRepo) GuildOf(_ context.Context, roleID int64) (int64, error) {
	return f.guilds[roleID], nil
}

func (f *fakeRepo) RoomMembers(_ context.Context, guildID int64) ([]int64, error) {
	return append([]int64(nil), f.rooms[guildID]...), nil
}

func removeID(ids []int64, id int64) []int64 {
	out := ids[:0]
	for _, v := range ids {
		if v != id {
			out = append(out, v)
		}
	}
	return out
}

func appendID(ids []int64, id int64) []int64 {
	for _, v := range ids {
		if v == id {
			return ids
		}
	}
	return append(ids, id)
}

type captureNotifier struct {
	msg *model.Message
	d   model.Delivery
}

func (c *captureNotifier) Push(msg *model.Message, d model.Delivery) {
	c.msg = msg
	c.d = d
}

func TestSendWorldAndPrivate(t *testing.T) {
	r := newFakeRepo()
	n := &captureNotifier{}
	m := NewChatManager(r, 10, 20, 100)
	m.SetNotifier(n)
	ctx := context.Background()

	msg, err := m.Send(ctx, model.SendInput{
		Channel: model.ChannelWorld, Content: "hi",
		FromRoleID: 1, FromName: "a", FromLevel: 2,
	})
	if err != nil {
		t.Fatalf("send world: %v", err)
	}
	if msg.Seq != 1 || !n.d.All || n.d.Exclude != 1 {
		t.Fatalf("world delivery = %+v seq=%d", n.d, msg.Seq)
	}

	msg, err = m.Send(ctx, model.SendInput{
		Channel: model.ChannelPrivate, ToRoleID: 9, Content: "yo",
		FromRoleID: 3, FromName: "c",
	})
	if err != nil {
		t.Fatalf("send private: %v", err)
	}
	if msg.ConvID != "3:9" || len(n.d.RoleIDs) != 1 || n.d.RoleIDs[0] != 9 || n.d.All {
		t.Fatalf("private conv=%q delivery=%+v", msg.ConvID, n.d)
	}
}

func TestSendGuildUsesRoomAndExcludesSender(t *testing.T) {
	r := newFakeRepo()
	r.guilds[1] = 7
	r.guilds[2] = 7
	r.rooms[7] = []int64{1, 2}
	n := &captureNotifier{}
	m := NewChatManager(r, 10, 20, 100)
	m.SetNotifier(n)

	msg, err := m.Send(context.Background(), model.SendInput{
		Channel: model.ChannelGuild, Content: "g", FromRoleID: 1, FromName: "a",
	})
	if err != nil {
		t.Fatalf("send guild: %v", err)
	}
	if msg.GuildID != 7 {
		t.Fatalf("guild id = %d", msg.GuildID)
	}
	if len(n.d.RoleIDs) != 1 || n.d.RoleIDs[0] != 2 || n.d.All {
		t.Fatalf("guild delivery = %+v", n.d)
	}
}

func TestSendIdempotentRequest(t *testing.T) {
	r := newFakeRepo()
	n := &captureNotifier{}
	m := NewChatManager(r, 10, 20, 100)
	m.SetNotifier(n)
	ctx := context.Background()
	in := model.SendInput{
		Channel: model.ChannelWorld, Content: "hi",
		FromRoleID: 1, FromName: "a", FromLevel: 2, RequestID: " req-1 ",
	}
	first, err := m.Send(ctx, in)
	if err != nil {
		t.Fatalf("first send: %v", err)
	}
	second, err := m.Send(ctx, in)
	if err != nil {
		t.Fatalf("second send: %v", err)
	}
	if first.Seq != second.Seq || first.RequestID != "req-1" {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	if len(r.msgs) != 1 {
		t.Fatalf("append count=%d, want 1", len(r.msgs))
	}
	if n.msg == nil || n.msg.Seq != first.Seq {
		t.Fatalf("notifier should receive original message: %+v", n.msg)
	}
}

func TestSendValidation(t *testing.T) {
	r := newFakeRepo()
	m := NewChatManager(r, 3, 20, 100)
	ctx := context.Background()

	cases := []struct {
		name string
		in   model.SendInput
		want error
	}{
		{"empty", model.SendInput{Channel: model.ChannelWorld, Content: "  ", FromRoleID: 1}, ErrContentEmpty},
		{"long", model.SendInput{Channel: model.ChannelWorld, Content: "abcd", FromRoleID: 1}, ErrContentTooLong},
		{"bad-channel", model.SendInput{Channel: model.Channel(9), Content: "a", FromRoleID: 1}, ErrInvalidChannel},
		{"guild-not-member", model.SendInput{Channel: model.ChannelGuild, Content: "a", FromRoleID: 1}, ErrNotInGuild},
		{"private-self", model.SendInput{Channel: model.ChannelPrivate, ToRoleID: 1, Content: "a", FromRoleID: 1}, ErrPrivateTarget},
	}
	for _, tc := range cases {
		if _, err := m.Send(ctx, tc.in); err != tc.want {
			t.Fatalf("%s: err=%v want=%v", tc.name, err, tc.want)
		}
	}
}

func TestHistoryAdvancesRead(t *testing.T) {
	r := newFakeRepo()
	m := NewChatManager(r, 10, 2, 100)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		if _, err := m.Send(ctx, model.SendInput{
			Channel: model.ChannelWorld, Content: fmt.Sprintf("m%d", i), FromRoleID: 1,
		}); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	res, err := m.History(ctx, 5, model.HistoryInput{Channel: model.ChannelWorld, Limit: 2})
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(res.Messages) != 2 || res.Messages[0].Seq != 3 || res.Messages[1].Seq != 4 {
		t.Fatalf("latest history = %+v", res.Messages)
	}
	if res.ReadSeq != 4 {
		t.Fatalf("read seq = %d", res.ReadSeq)
	}

	// 已读不回退
	read, err := m.Read(ctx, 5, model.ChannelWorld, 0, 2)
	if err != nil || read != 4 {
		t.Fatalf("read regress: read=%d err=%v", read, err)
	}
	read, err = m.Read(ctx, 5, model.ChannelWorld, 0, 6)
	if err != nil || read != 6 {
		t.Fatalf("read advance: read=%d err=%v", read, err)
	}
}

func TestSyncGuildRemovesStaleWhenOldUnknown(t *testing.T) {
	r := newFakeRepo()
	r.guilds[1] = 7
	r.rooms[7] = []int64{1}
	m := NewChatManager(r, 10, 20, 100)

	if applied, err := m.SyncGuild(context.Background(), 1, 0, 0, 1); err != nil || !applied {
		t.Fatalf("sync: applied=%v err=%v", applied, err)
	}
	if got, _ := r.GuildOf(context.Background(), 1); got != 0 {
		t.Fatalf("guild after leave = %d", got)
	}
	if len(r.rooms[7]) != 0 {
		t.Fatalf("stale room members = %v", r.rooms[7])
	}
}
