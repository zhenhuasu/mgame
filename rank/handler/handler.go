package handler

import (
	"sync"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/rank/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("rank.handler")

// RankService rank 异步调度接口；由 service.Dispatcher 实现。
type RankService interface {
	SubmitUpdate(board model.Board, profile model.Profile, mode model.UpdateMode, value int64, done func(model.UpdateResult, error)) bool
	SubmitList(board model.Board, offset, limit int, roleID int64, done func(model.ListResult, error)) bool
}

// Handler 排行榜消息处理单元。
type Handler struct {
	svc      RankService
	secret   string
	serverID string

	mu       sync.RWMutex
	kinds    map[int64]string
	sessions map[int64]cellnet.Session
}

// New 创建处理单元。
func New(svc RankService, rankSecret, serverID string) *Handler {
	return &Handler{
		svc:      svc,
		secret:   rankSecret,
		serverID: serverID,
		kinds:    make(map[int64]string),
		sessions: make(map[int64]cellnet.Session),
	}
}

// Register 注册全部对内处理函数。
func (h *Handler) Register() {
	net.Register("SessionAccepted", h.onAccepted)
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterRank{}, h.onRegisterRank)
	net.Register(&pb.RankUpdate{}, h.onRankUpdate)
	net.Register(&pb.RankListReq{}, h.onRankList)
}
