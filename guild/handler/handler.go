// Package handler guild 服务消息处理：game 握手、公会请求分发、GuildS2C 回包与推送广播。
package handler

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/auth"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/guild/model"
	"github.com/zhenhuasu/mgame/guild/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("guild.handler")

const (
	reqTimeout = 3 * time.Second
	minWorkers = 4
	maxWorkers = 64
	jobBuffer  = 1024
)

// Handler 消息处理单元：事件队列只做解包与鉴权，业务请求提交有界 worker 池并发执行。
type Handler struct {
	mgr      *service.GuildManager
	secret   string // game↔guild 共享密钥，空 = 不校验
	serverID string

	authed   map[int64]bool            // 仅事件队列读写
	sessions map[int64]cellnet.Session // 已握手 game 会话（推送广播用，允许多 worker 快照读取）
	sessMu   sync.RWMutex

	lifeMu sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	jobs   chan func()
	wg     sync.WaitGroup
}

// New 创建处理单元（jobs 缓冲有界，Start 后由固定 worker 消费）
func New(mgr *service.GuildManager, guildSecret, serverID string) *Handler {
	return &Handler{
		mgr:      mgr,
		secret:   guildSecret,
		serverID: serverID,
		authed:   make(map[int64]bool),
		sessions: make(map[int64]cellnet.Session),
		jobs:     make(chan func(), jobBuffer),
	}
}

// Start 启动固定数量 worker；worker 数量随 GOMAXPROCS 调整并有上下界，避免无界 goroutine 与全局串行。
func (h *Handler) Start(ctx context.Context) {
	h.lifeMu.Lock()
	defer h.lifeMu.Unlock()
	if h.cancel != nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	h.ctx, h.cancel = context.WithCancel(ctx)
	n := runtime.GOMAXPROCS(0) * 4
	if n < minWorkers {
		n = minWorkers
	}
	if n > maxWorkers {
		n = maxWorkers
	}
	for i := 0; i < n; i++ {
		h.wg.Add(1)
		go h.worker(h.ctx)
	}
	log.Infof("guild handler workers=%d buffer=%d", n, jobBuffer)
}

// Stop 取消 worker 上下文并等待退出（不关闭 jobs，避免并发投递触发 panic）。
func (h *Handler) Stop() {
	h.lifeMu.Lock()
	cancel := h.cancel
	h.lifeMu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	h.wg.Wait()
}

func (h *Handler) baseContext() context.Context {
	h.lifeMu.Lock()
	defer h.lifeMu.Unlock()
	return h.ctx
}

// submit 将请求任务投递到有界 worker 池；队列满时对事件队列形成背压，停机时直接丢弃。
func (h *Handler) submit(job func()) {
	ctx := h.baseContext()
	if ctx == nil {
		log.Warnf("drop guild job: handler not started")
		return
	}
	select {
	case <-ctx.Done():
		return
	default:
	}
	select {
	case h.jobs <- job:
	case <-ctx.Done():
	}
}

func (h *Handler) worker(ctx context.Context) {
	defer h.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-h.jobs:
			if job == nil {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			job()
		}
	}
}

// Register 注册全部对内处理函数，须在事件循环起动前调用
func (h *Handler) Register() {
	net.Register("SessionAccepted", h.onAccepted)
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterGame{}, h.onRegisterGame)
	registerRequests(h)
}

func (h *Handler) onAccepted(ev cellnet.Event) {
	log.Infof("game connected id=%d", ev.Session().ID())
}

func (h *Handler) onClosed(ev cellnet.Event) {
	msg := ev.Message().(*cellnet.SessionClosed)
	ses := ev.Session()
	sid := ses.ID()
	delete(h.authed, sid)
	h.sessMu.Lock()
	delete(h.sessions, sid)
	h.sessMu.Unlock()
	log.Infof("game disconnected id=%d reason=%v", sid, msg.Reason)
}

// onRegisterGame game 注册：校验 HMAC 后才认可该会话（先发 Ack 再暴露会话，避免推送先于握手回包）
func (h *Handler) onRegisterGame(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterGame)
	ses := ev.Session()

	if err := auth.VerifyPeer(h.secret, msg.GameId, msg.Ts, msg.Nonce, msg.Hmac, time.Now()); err != nil {
		log.Warnf("register game rejected id=%q session=%d: %v", msg.GameId, ses.ID(), err)
		ses.Send(&pb.RegisterAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerId != h.serverID {
		log.Warnf("register game rejected id=%q session=%d server=%q want=%q", msg.GameId, ses.ID(), msg.ServerId, h.serverID)
		ses.Send(&pb.RegisterAck{Code: 1})
		ses.Close()
		return
	}

	ses.Send(&pb.RegisterAck{Code: 0})
	h.authed[ses.ID()] = true
	h.sessMu.Lock()
	h.sessions[ses.ID()] = ses
	h.sessMu.Unlock()
	log.Infof("register game id=%q session=%d", msg.GameId, ses.ID())
}

// snapshotSessions 复制已握手会话快照，锁外执行网络发送
func (h *Handler) snapshotSessions() []cellnet.Session {
	h.sessMu.RLock()
	out := make([]cellnet.Session, 0, len(h.sessions))
	for _, ses := range h.sessions {
		out = append(out, ses)
	}
	h.sessMu.RUnlock()
	return out
}

// reply 编码回包并经 GuildS2C 返回给来源 game
func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode guild reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(&pb.GuildS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data})
}

// Invite 实现 service.Notifier：邀请到达推送
func (h *Handler) Invite(roleID int64, guildID, invitedBy int64, guildName, invitedByName string) {
	h.notify(roleID, &pb.GuildInviteNtf{
		GuildId:       guildID,
		GuildName:     guildName,
		InvitedBy:     invitedBy,
		InvitedByName: invitedByName,
	})
}

// Event 实现 service.Notifier：关键事件推送
func (h *Handler) Event(roleID int64, kind int32, guildID int64, guildName string, position int32, operatorRoleID int64) {
	h.notify(roleID, &pb.GuildEventNtf{
		Kind:           pb.GuildEventKind(kind),
		GuildId:        guildID,
		GuildName:      guildName,
		Position:       pb.GuildPosition(position),
		OperatorRoleId: operatorRoleID,
	})
}

// Membership 实现 service.Notifier：成员关系变化广播给全部已握手 game
func (h *Handler) Membership(roleID, oldGuildID, newGuildID int64, event, remaining int32) {
	msg := &pb.GuildMembershipNotify{
		RoleId:     roleID,
		OldGuildId: oldGuildID,
		NewGuildId: newGuildID,
		Event:      event,
		Remaining:  remaining,
	}
	for _, ses := range h.snapshotSessions() {
		ses.Send(msg)
	}
}

// notify 编码为 GuildNotify 广播给全部已握手 game（由 game 按在线角色命中转发）
func (h *Handler) notify(roleID int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode guild notify role=%d %T: %v", roleID, msg, err)
		return
	}
	for _, ses := range h.snapshotSessions() {
		ses.Send(&pb.GuildNotify{RoleId: roleID, MsgId: uint32(meta.ID), Payload: data})
	}
}

func codeOf(err error) int32 {
	if err != nil {
		return 1
	}
	return 0
}

func reasonOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func toGuildInfo(g *model.Guild) *pb.GuildInfo {
	if g == nil {
		return nil
	}
	return &pb.GuildInfo{
		GuildId:      g.ID,
		Name:         g.Name,
		LeaderRoleId: g.LeaderRoleID,
		Notice:       g.Notice,
		Level:        g.Level,
		MemberCount:  g.MemberCount,
		JoinMode:     pb.GuildJoinMode(g.JoinMode),
	}
}

func toMemberInfo(m model.GuildMember) *pb.GuildMemberInfo {
	return &pb.GuildMemberInfo{
		RoleId:   m.RoleID,
		Name:     m.RoleName,
		Level:    m.RoleLevel,
		Position: pb.GuildPosition(m.Position),
		JoinedAt: m.JoinedAt.Unix(),
	}
}
