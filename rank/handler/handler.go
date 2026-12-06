package handler

import (
	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/rank/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("rank.handler")

// Handler 排行榜消息处理单元。
type Handler struct {
	mgr      *service.RankManager
	secret   string
	serverID string

	kinds    map[int64]string
	sessions map[int64]cellnet.Session
}

// New 创建处理单元。
func New(mgr *service.RankManager, rankSecret, serverID string) *Handler {
	return &Handler{
		mgr:      mgr,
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
