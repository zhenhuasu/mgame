package handler

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/chat/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// Push 实现 service.Notifier：广播 Shell 给全部已握手 game，由 game 按目标下发
func (h *Handler) Push(msg *model.Message, d model.Delivery) {
	scope := "targeted"
	if d.All {
		scope = "all"
	}
	chatPushes.WithLabelValues(scope).Inc()
	out := &pb.ChatPush{
		All:           d.All,
		RoleIds:       d.RoleIDs,
		ExcludeRoleId: d.Exclude,
		Message:       toPBMessage(msg),
	}
	for _, ses := range h.sessions {
		ses.Send(out)
	}
}

// reply 编码回包并经 ChatS2C 返回给来源 game
func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode chat reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(&pb.ChatS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data})
}
