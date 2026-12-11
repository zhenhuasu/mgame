// Package handler 支付服务内网协议处理与发货广播。
package handler

import (
	"context"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/pay/model"
	"github.com/zhenhuasu/mgame/pay/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("pay.handler")

// Handler 支付消息处理单元。
type Handler struct {
	mgr      *service.Manager
	secret   string
	serverID string
	cfg      PayConfig

	mu       sync.RWMutex
	authed   map[int64]bool
	sessions map[int64]cellnet.Session
}

// PayConfig 发货邮件文案等配置。
type PayConfig struct {
	MailTitle   string
	MailContent string
}

// New 创建处理单元。
func New(mgr *service.Manager, paySecret, serverID string, cfg PayConfig) *Handler {
	return &Handler{
		mgr: mgr, secret: paySecret, serverID: serverID, cfg: cfg,
		authed:   make(map[int64]bool),
		sessions: make(map[int64]cellnet.Session),
	}
}

// Register 注册全部对内处理函数。
func (h *Handler) Register() {
	net.Register("SessionAccepted", h.onAccepted)
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterPay{}, h.onRegisterPay)
	h.registerAuthed(&pb.PayProductListReq{}, h.onProductList)
	h.registerAuthed(&pb.PayCreateOrderReq{}, h.onCreateOrder)
	h.registerAuthed(&pb.PaySubmitReceiptReq{}, h.onSubmitReceipt)
	h.registerAuthed(&pb.PayOrderQueryReq{}, h.onQueryOrder)
	net.Register(&pb.PayDeliverAck{}, h.onDeliverAck)
}

func (h *Handler) registerAuthed(msg interface{}, fn func(cellnet.Event, svcproc.TransmitContext)) {
	net.Register(msg, func(ev cellnet.Event) {
		rc, ok := svcproc.ContextOf(ev)
		if !ok {
			log.Warnf("drop %T: missing transmit context session=%d", ev.Message(), ev.Session().ID())
			return
		}
		h.mu.RLock()
		authed := h.authed[ev.Session().ID()]
		h.mu.RUnlock()
		if !authed {
			log.Warnf("drop %T from unauthenticated session=%d uid=%d", ev.Message(), ev.Session().ID(), rc.UID)
			return
		}
		fn(ev, rc)
	})
}

func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode pay reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(&pb.PayS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data})
}

func (h *Handler) SendOnline(_ context.Context, o *model.Order) (int, error) {
	req := deliverReq(o, true, h.cfg)
	h.mu.RLock()
	sessions := make([]cellnet.Session, 0, len(h.sessions))
	for _, ses := range h.sessions {
		sessions = append(sessions, ses)
	}
	h.mu.RUnlock()
	for _, ses := range sessions {
		ses.Send(req)
	}
	return len(sessions), nil
}

func (h *Handler) SendOffline(_ context.Context, o *model.Order) (bool, error) {
	req := deliverReq(o, false, h.cfg)
	// 先在锁内快照，网络发送放到锁外，避免慢连接阻塞连接管理。
	h.mu.RLock()
	sessions := make([]cellnet.Session, 0, len(h.sessions))
	for _, ses := range h.sessions {
		sessions = append(sessions, ses)
	}
	h.mu.RUnlock()
	if len(sessions) == 0 {
		return false, nil
	}
	sessions[0].Send(req)
	return true, nil
}

func deliverReq(o *model.Order, onlineOnly bool, cfg PayConfig) *pb.PayDeliverReq {
	rewards := make([]*pb.TaskReward, 0, len(o.Rewards))
	for _, r := range o.Rewards {
		rewards = append(rewards, &pb.TaskReward{Type: pb.TaskRewardType(r.Type), Id: r.ID, Count: r.Count})
	}
	return &pb.PayDeliverReq{
		OrderId:     o.OrderID,
		Uid:         o.UID,
		RoleId:      o.RoleID,
		Rewards:     rewards,
		OnlineOnly:  onlineOnly,
		MailTitle:   cfg.MailTitle,
		MailContent: cfg.MailContent,
	}
}

func formatUnix(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.Unix()
}
