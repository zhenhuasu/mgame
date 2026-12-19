package handler

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"
	"github.com/nats-io/nats-server/v2/server"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/chat/model"
	"github.com/zhenhuasu/mgame/chat/service"
	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/mq"
	mqnats "github.com/zhenhuasu/mgame/core/mq/nats"
	pb "github.com/zhenhuasu/mgame/proto"
)

type mqTestRepo struct {
	mu        sync.Mutex
	seq       int64
	synced    []guildSyncCall
	syncErr   error
	lastMsg   model.Message
	appendCnt int
}

type guildSyncCall struct {
	roleID, oldGuild, newGuild int64
	version                    uint64
}

func (r *mqTestRepo) EnsureIndexes(context.Context) error { return nil }
func (r *mqTestRepo) NextSeq(context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	return r.seq, nil
}
func (r *mqTestRepo) Append(_ context.Context, msg *model.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastMsg = *msg
	r.appendCnt++
	return nil
}
func (r *mqTestRepo) FindByRequestID(context.Context, int64, string) (*model.Message, bool, error) {
	return nil, false, nil
}
func (r *mqTestRepo) History(context.Context, model.Channel, int64, string, int64, int) ([]model.Message, error) {
	return nil, nil
}
func (r *mqTestRepo) ReadSeq(context.Context, int64, model.Channel, int64) (int64, error) {
	return 0, nil
}
func (r *mqTestRepo) AdvanceRead(context.Context, int64, model.Channel, int64, int64) error {
	return nil
}
func (r *mqTestRepo) SyncGuild(_ context.Context, roleID, oldGuildID, newGuildID int64, version uint64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.synced = append(r.synced, guildSyncCall{roleID: roleID, oldGuild: oldGuildID, newGuild: newGuildID, version: version})
	return r.syncErr == nil, r.syncErr
}
func (r *mqTestRepo) GuildOf(context.Context, int64) (int64, error) { return 0, nil }
func (r *mqTestRepo) RoomMembers(context.Context, int64) ([]int64, error) {
	return nil, nil
}
func (r *mqTestRepo) syncCalls() []guildSyncCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]guildSyncCall(nil), r.synced...)
}

func startChatMQTestNATS(t *testing.T) string {
	t.Helper()
	srv, err := server.NewServer(&server.Options{
		JetStream: true,
		StoreDir:  t.TempDir(),
		Port:      -1,
		NoLog:     true,
		NoSigs:    true,
	})
	if err != nil {
		t.Fatalf("new nats server: %v", err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(10 * time.Second) {
		srv.Shutdown()
		t.Fatal("nats server not ready")
	}
	t.Cleanup(srv.Shutdown)
	return strings.TrimPrefix(srv.ClientURL(), "nats://")
}

func openChatMQTestConn(t *testing.T, addr string) *mqnats.Connector {
	t.Helper()
	q := cellnet.NewEventQueue()
	q.StartLoop()
	t.Cleanup(func() { q.StopLoop() })
	c, err := mqnats.Open(context.Background(), mqnats.Options{
		Config: config.MQ{Enabled: true, Addrs: []string{addr}, Prefix: "mgame"},
		Queue:  q,
	})
	if err != nil {
		t.Fatalf("open nats connector: %v", err)
	}
	if c == nil {
		t.Fatal("nats connector is nil")
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestMQChatRPCAndPushAndGuildSync(t *testing.T) {
	addr := startChatMQTestNATS(t)
	chatConn := openChatMQTestConn(t, addr)
	gameConn := openChatMQTestConn(t, addr)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	repo := &mqTestRepo{}
	mgr := service.NewChatManager(repo, 500, 20, 100)
	h := New(mgr, "test-chat-secret", "1")
	mgr.SetNotifier(h)
	topo := link.New("mgame", "1", "test-chat-secret", 1)
	if err := h.StartMQ(ctx, chatConn, topo); err != nil {
		t.Fatalf("start chat mq: %v", err)
	}

	pushCh := make(chan mq.Message, 1)
	sub, err := gameConn.Subscribe(ctx, mq.SubscribeOptions{
		Subject:    topo.PushSubject(),
		Stream:     topo.PushStream(),
		Ephemeral:  true,
		DeliverNew: true,
		Handler: func(_ context.Context, msg mq.Message) error {
			pushCh <- msg
			return nil
		},
	})
	if err != nil {
		t.Fatalf("subscribe push: %v", err)
	}
	defer sub.Unsubscribe()

	payload, meta, err := codec.EncodeMessage(&pb.ChatSendReq{Content: "hello-mq"}, nil)
	if err != nil {
		t.Fatalf("encode send req: %v", err)
	}
	rpcReq, err := topo.RPCRequest(&pb.Transmit{
		Uid:       2001,
		RoleId:    45,
		RoleName:  "mqtest",
		RoleLevel: 1,
		MsgId:     uint32(meta.ID),
		Payload:   payload,
	})
	if err != nil {
		t.Fatalf("build rpc request: %v", err)
	}
	rpcCtx, rpcCancel := context.WithTimeout(ctx, 3*time.Second)
	resp, err := gameConn.Request(rpcCtx, rpcReq)
	rpcCancel()
	if err != nil {
		t.Fatalf("chat rpc request: %v", err)
	}
	s2c, err := link.DecodeChatS2C(resp.Payload)
	if err != nil {
		t.Fatalf("decode chat s2c: %v", err)
	}
	if s2c.Uid != 2001 {
		t.Fatalf("s2c uid=%d, want 2001", s2c.Uid)
	}
	ackMsg, _, err := codec.DecodeMessage(int(s2c.MsgId), s2c.Payload)
	if err != nil {
		t.Fatalf("decode chat ack: %v", err)
	}
	ack, ok := ackMsg.(*pb.ChatSendAck)
	if !ok {
		t.Fatalf("ack type=%T, want *pb.ChatSendAck", ackMsg)
	}
	if ack.Code != 0 || ack.Message == nil || ack.Message.Content != "hello-mq" {
		t.Fatalf("ack=%+v", ack)
	}

	select {
	case pushMsg := <-pushCh:
		out, err := link.DecodePush(pushMsg.Payload)
		if err != nil {
			t.Fatalf("decode push: %v", err)
		}
		if !out.All || out.ExcludeRoleId != 45 || out.Message == nil || out.Message.Content != "hello-mq" {
			t.Fatalf("push=%+v", out)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for chat push")
	}

	syncData, err := link.EncodeGuildSync(&pb.ChatGuildSync{RoleId: 45, OldGuildId: 0, NewGuildId: 9, Version: 3})
	if err != nil {
		t.Fatalf("encode guild sync: %v", err)
	}
	header, err := topo.SignHeaders(time.Now())
	if err != nil {
		t.Fatalf("sign guild sync: %v", err)
	}
	if err := gameConn.Publish(ctx, mq.Message{
		Subject: topo.GuildSyncSubject(45),
		Header:  header,
		Payload: syncData,
	}); err != nil {
		t.Fatalf("publish guild sync: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		calls := repo.syncCalls()
		if len(calls) == 1 {
			if calls[0] != (guildSyncCall{roleID: 45, oldGuild: 0, newGuild: 9, version: 3}) {
				t.Fatalf("guild sync call=%+v", calls[0])
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for guild sync")
}

func TestMQValidationDropsPermanentErrorsAndPropagatesRetryable(t *testing.T) {
	addr := startChatMQTestNATS(t)
	conn := openChatMQTestConn(t, addr)
	repo := &mqTestRepo{}
	h := New(service.NewChatManager(repo, 500, 20, 100), "test-chat-secret", "1")
	topo := link.New("mgame", "1", "test-chat-secret", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := h.StartMQ(ctx, conn, topo); err != nil {
		t.Fatalf("start chat mq: %v", err)
	}

	// 非法 RPC 签名不回复，由 game 侧 Request 超时回错误 Ack。
	if _, err := h.onMQRPC(ctx, mq.Message{Header: map[string]string{"Mgame-Server-Id": "1"}}); err == nil {
		t.Fatal("invalid rpc signature should return error")
	}

	data, err := link.EncodeGuildSync(&pb.ChatGuildSync{RoleId: 45, NewGuildId: 9})
	if err != nil {
		t.Fatalf("encode guild sync: %v", err)
	}
	// 签名非法/角色 subject 不匹配属于永久错误：返回 nil 让消费者 ACK 丢弃。
	if err := h.onMQGuildSync(ctx, mq.Message{
		Subject: topo.GuildSyncSubject(45),
		Header:  map[string]string{"Mgame-Server-Id": "1"},
		Payload: data,
	}); err != nil {
		t.Fatalf("invalid guild sync should ACK drop, got %v", err)
	}
	header, err := topo.SignHeaders(time.Now())
	if err != nil {
		t.Fatalf("sign guild sync: %v", err)
	}
	if err := h.onMQGuildSync(ctx, mq.Message{
		Subject: topo.GuildSyncSubject(46),
		Header:  header,
		Payload: data,
	}); err != nil {
		t.Fatalf("subject mismatch should ACK drop, got %v", err)
	}
	if len(repo.syncCalls()) != 0 {
		t.Fatalf("permanent errors must not call sync: %+v", repo.syncCalls())
	}

	// 下游 Redis 瞬态错误必须返回 error，由 JetStream NAK 重试。
	repo.syncErr = errors.New("redis down")
	err = h.onMQGuildSync(ctx, mq.Message{
		Subject: topo.GuildSyncSubject(45),
		Header:  header,
		Payload: data,
	})
	if err == nil {
		t.Fatal("transient guild sync error should propagate for NAK")
	}
}
