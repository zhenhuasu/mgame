package handler

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	pb "github.com/zhenhuasu/mgame/proto"
)

// PushWorld 向指定在线角色推送世界变化；roleIDs 为空表示广播给所有已握手 game。
func (h *Handler) PushWorld(roleIDs []int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode world push %T: %v", msg, err)
		return
	}
	out := &pb.WorldPush{RoleIds: roleIDs, MsgId: uint32(meta.ID), Payload: data}
	for _, ses := range h.sessionSnapshot() {
		ses.Send(out)
	}
}

// WorldEvent 把可靠结算事件发给所有已握手 game；由 game 按 role_id 命中在线角色。
func (h *Handler) WorldEvent(roleID int64, ev *pb.WorldEvent) {
	if ev == nil {
		return
	}
	for _, ses := range h.sessionSnapshot() {
		ses.Send(ev)
	}
}

// PushChunks 向指定在线角色推送世界变化。
func (h *Handler) PushChunks(roleIDs []int64, ntf *pb.WorldChunkNotify) {
	h.PushWorld(roleIDs, ntf)
}

func (h *Handler) sessionSnapshot() []cellnet.Session {
	h.mu.RLock()
	out := make([]cellnet.Session, 0, len(h.sessions))
	for _, ses := range h.sessions {
		out = append(out, ses)
	}
	h.mu.RUnlock()
	return out
}
