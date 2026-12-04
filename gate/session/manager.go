// Package session 客户端登录态注册表：frontend 用它维护/广播，
// backend 用它按 uid 回投客户端消息（两侧共同依赖，避免循环 import）。
package session

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/davyxu/cellnet"
)

const uidLockShards = 256

// LoginInfo 登录态记录（不保存原始 token）
type LoginInfo struct {
	SessionID int64
	Account   string
	UID       int64
	LoginAt   time.Time

	// expireAtUnix 为 0 表示不过期；lastTouchUnix 用于按秒节流活跃刷新。
	// 两者用原子读写，避免每条业务消息都争抢 Manager 写锁。
	expireAtUnix  atomic.Int64
	lastTouchUnix atomic.Int64
}

// PendingLogin 一次等待 game 回包的登录尝试。
type PendingLogin struct {
	LoginID   int64
	UID       int64
	SessionID int64
	CreatedAt time.Time
}

// Manager 网关登录态注册表 + 广播。
// ws 事件在各自连接 goroutine 中处理，backend 回包仍在全局队列，二者通过内部锁共享状态。
type Manager struct {
	mu        sync.RWMutex
	byUID     map[int64]*LoginInfo // uid → 登录态
	bySession map[int64]int64      // sessionID → uid
	ttl       time.Duration        // 会话有效期，0 = 不过期

	uidLocks [uidLockShards]sync.Mutex // 按 uid 分片，串行化登录/退出/断线状态迁移

	loginSeq         int64
	pendingByID      map[int64]*PendingLogin
	pendingByUID     map[int64]map[int64]struct{}
	pendingBySession map[int64]map[int64]struct{}
}

// New 创建登录态注册表；ttl 为会话有效期（0 = 不过期），
// 由 gate 入口按 auth.tokenTTL 注入。
func New(ttl time.Duration) *Manager {
	return &Manager{
		byUID:            make(map[int64]*LoginInfo),
		bySession:        make(map[int64]int64),
		ttl:              ttl,
		pendingByID:      make(map[int64]*PendingLogin),
		pendingByUID:     make(map[int64]map[int64]struct{}),
		pendingBySession: make(map[int64]map[int64]struct{}),
	}
}

// LockUID 获取 uid 对应分片锁，返回解锁函数。
// 调用方须保证锁顺序：uid 锁 → Manager 内部锁 → backend/game.Pool 锁。
func (m *Manager) LockUID(uid int64) func() {
	idx := int(uint64(uid) % uidLockShards)
	lock := &m.uidLocks[idx]
	lock.Lock()
	return lock.Unlock
}

// NewLoginAttempt 登记一次登录尝试并返回 loginID。
func (m *Manager) NewLoginAttempt(uid, sessionID int64) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.loginSeq++
	p := &PendingLogin{
		LoginID:   m.loginSeq,
		UID:       uid,
		SessionID: sessionID,
		CreatedAt: time.Now(),
	}
	m.pendingByID[p.LoginID] = p
	addPendingIndex(m.pendingByUID, uid, p.LoginID)
	addPendingIndex(m.pendingBySession, sessionID, p.LoginID)
	return p.LoginID
}

// TakeLoginAttempt 取出并删除登录尝试；不存在返回 false。
func (m *Manager) TakeLoginAttempt(loginID int64) (*PendingLogin, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.pendingByID[loginID]
	if !ok {
		return nil, false
	}
	m.removePendingLocked(p)
	return p, true
}

// CancelLoginAttemptsByUID 取消该 uid 的所有等待回包登录。
func (m *Manager) CancelLoginAttemptsByUID(uid int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelPendingByUIDLocked(uid)
}

// CancelLoginAttemptsBySession 取消该会话的所有等待回包登录。
func (m *Manager) CancelLoginAttemptsBySession(sessionID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelPendingBySessionLocked(sessionID)
}

// SessionIDByUID 返回 uid 当前登录会话 ID。
func (m *Manager) SessionIDByUID(uid int64) (int64, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	info, ok := m.byUID[uid]
	if !ok {
		return 0, false
	}
	return info.SessionID, true
}

func addPendingIndex(index map[int64]map[int64]struct{}, key, loginID int64) {
	ids := index[key]
	if ids == nil {
		ids = make(map[int64]struct{})
		index[key] = ids
	}
	ids[loginID] = struct{}{}
}

func removePendingIndex(index map[int64]map[int64]struct{}, key, loginID int64) {
	ids := index[key]
	if ids == nil {
		return
	}
	delete(ids, loginID)
	if len(ids) == 0 {
		delete(index, key)
	}
}

func (m *Manager) removePendingLocked(p *PendingLogin) {
	delete(m.pendingByID, p.LoginID)
	removePendingIndex(m.pendingByUID, p.UID, p.LoginID)
	removePendingIndex(m.pendingBySession, p.SessionID, p.LoginID)
}

func (m *Manager) cancelPendingByUIDLocked(uid int64) {
	ids := m.pendingByUID[uid]
	if len(ids) == 0 {
		return
	}
	for loginID := range ids {
		p := m.pendingByID[loginID]
		if p == nil {
			continue
		}
		delete(m.pendingByID, loginID)
		removePendingIndex(m.pendingBySession, p.SessionID, loginID)
	}
	delete(m.pendingByUID, uid)
}

func (m *Manager) cancelPendingBySessionLocked(sessionID int64) {
	ids := m.pendingBySession[sessionID]
	if len(ids) == 0 {
		return
	}
	for loginID := range ids {
		p := m.pendingByID[loginID]
		if p == nil {
			continue
		}
		delete(m.pendingByID, loginID)
		removePendingIndex(m.pendingByUID, p.UID, loginID)
	}
	delete(m.pendingBySession, sessionID)
}

// Touch 刷新会话过期时间（业务消息活跃时调用）。
// 每条消息只做 RLock 查找，过期时间按秒节流后原子更新，避免写锁争抢。
func (m *Manager) Touch(sessionID int64) {
	if m.ttl <= 0 {
		return
	}

	m.mu.RLock()
	uid, ok := m.bySession[sessionID]
	if !ok {
		m.mu.RUnlock()
		return
	}
	info, ok := m.byUID[uid]
	if !ok || info.SessionID != sessionID {
		m.mu.RUnlock()
		return
	}

	now := time.Now()
	nowUnix := now.UnixNano()
	last := info.lastTouchUnix.Load()
	if nowUnix-last >= int64(time.Second) && info.lastTouchUnix.CompareAndSwap(last, nowUnix) {
		info.expireAtUnix.Store(now.Add(m.ttl).UnixNano())
	}
	m.mu.RUnlock()
}

// Expired 会话是否已过期（未登录/不过期返回 false）
func (m *Manager) Expired(sessionID int64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	uid, ok := m.bySession[sessionID]
	if !ok {
		return false
	}
	info, ok := m.byUID[uid]
	if !ok || info.SessionID != sessionID {
		return false
	}
	expireAt := info.expireAtUnix.Load()
	return expireAt > 0 && time.Now().UnixNano() > expireAt
}

// Login 登记登录态。顶号：同 uid 已在线时返回旧会话，
// 调用方负责向旧会话发 KickNtf 并 Close。返回 nil 表示无顶号。
func (m *Manager) Login(ses cellnet.Session, info *LoginInfo) cellnet.Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	var old cellnet.Session
	if prev, ok := m.byUID[info.UID]; ok {
		// 清旧映射；旧会话 Close 后的 SessionClosed 因 sessionID 已删而幂等跳过
		delete(m.bySession, prev.SessionID)
		delete(m.byUID, info.UID)
		if sessionLookup != nil {
			old = sessionLookup(prev.SessionID)
		}
	}
	// 新登录使该 uid/会话之前等待回包的登录全部失效。
	m.cancelPendingByUIDLocked(info.UID)
	m.cancelPendingBySessionLocked(ses.ID())

	info.SessionID = ses.ID()
	info.LoginAt = time.Now()
	info.lastTouchUnix.Store(info.LoginAt.UnixNano())
	if m.ttl > 0 {
		info.expireAtUnix.Store(info.LoginAt.Add(m.ttl).UnixNano())
	} else {
		info.expireAtUnix.Store(0)
	}
	m.byUID[info.UID] = info
	m.bySession[ses.ID()] = info.UID
	setOnlineGauge(len(m.byUID))

	return old
}

// Logout 清除登录态，返回被清除的记录（未登录返回 nil）
func (m *Manager) Logout(ses cellnet.Session) *LoginInfo {
	m.mu.Lock()
	defer m.mu.Unlock()

	uid, ok := m.bySession[ses.ID()]
	if !ok {
		return nil
	}
	delete(m.bySession, ses.ID())
	info := m.byUID[uid]
	delete(m.byUID, uid)
	m.cancelPendingBySessionLocked(ses.ID())
	setOnlineGauge(len(m.byUID))
	return info
}

// RemoveBySession 断线清理（SessionClosed 时调用，幂等）。
// 仅当记录仍指向该会话时删除，避免误删顶号后的新登录态。
func (m *Manager) RemoveBySession(sessionID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	uid, ok := m.bySession[sessionID]
	if !ok {
		m.cancelPendingBySessionLocked(sessionID)
		return
	}
	delete(m.bySession, sessionID)
	if info, ok := m.byUID[uid]; ok && info.SessionID == sessionID {
		delete(m.byUID, uid)
	}
	m.cancelPendingBySessionLocked(sessionID)
	setOnlineGauge(len(m.byUID))
}

// SessionByUID 查询 uid 当前的客户端会话（无登录态返回 nil）
func (m *Manager) SessionByUID(uid int64) cellnet.Session {
	m.mu.RLock()
	info, ok := m.byUID[uid]
	m.mu.RUnlock()
	if !ok || sessionLookup == nil {
		return nil
	}
	return sessionLookup(info.SessionID)
}

// UIDBySession 查询会话对应的 uid（未登录返回 false）
func (m *Manager) UIDBySession(sessionID int64) (int64, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	uid, ok := m.bySession[sessionID]
	return uid, ok
}

// IsOnline 查询登录态
func (m *Manager) IsOnline(uid int64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.byUID[uid]
	return ok
}

// OnlineCount 在线登录数
func (m *Manager) OnlineCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.byUID)
}

// onlineSessionIDs 返回已登录会话 ID 快照（调用方在锁外 Send）
func (m *Manager) onlineSessionIDs() []int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]int64, 0, len(m.bySession))
	for sid := range m.bySession {
		ids = append(ids, sid)
	}
	return ids
}

// onlineSessionIDsFor 指定 uid 的已登录会话 ID 快照
func (m *Manager) onlineSessionIDsFor(uids []int64) []int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]int64, 0, len(uids))
	for _, uid := range uids {
		if info, ok := m.byUID[uid]; ok {
			ids = append(ids, info.SessionID)
		}
	}
	return ids
}

// --- 由 frontend ws acceptor 注入的会话查找，避免 Manager 依赖 peer 细节 ---

var (
	// sessionLookup sessionID → Session（acceptor.SessionAccessor.GetSession）
	sessionLookup func(id int64) cellnet.Session
)

// SetLookup 注入 sessionID → Session 查找（frontend.Start 调用）
func SetLookup(fn func(id int64) cellnet.Session) {
	sessionLookup = fn
}

// --- 广播 ---
// 发送在锁外进行（先取快照再 Send），避免持锁调用网络 IO。

// Broadcast 全局广播：发给所有已登录会话
func (m *Manager) Broadcast(msg interface{}) int {
	return m.send(m.onlineSessionIDs(), msg)
}

// BroadcastToUids 按 uid 列表广播。
// uids 为空时退化为全局广播 —— 预留给 game 服务的统一入口：
// 收到转发消息后，uid 列表空=全部，非空=多播/单播。
func (m *Manager) BroadcastToUids(uids []int64, msg interface{}) int {
	if len(uids) == 0 {
		return m.Broadcast(msg)
	}
	return m.send(m.onlineSessionIDsFor(uids), msg)
}

func (m *Manager) send(sessionIDs []int64, msg interface{}) int {
	count := 0
	for _, sid := range sessionIDs {
		if sessionLookup == nil {
			break
		}
		ses := sessionLookup(sid)
		if ses == nil {
			continue
		}
		ses.Send(msg)
		count++
	}
	return count
}
