package handler

import (
	"github.com/davyxu/cellnet/codec"

	pb "github.com/zhenhuasu/mgame/proto"
)

// PushChunks 向指定在线角色推送世界变化（P1 预留给后续占点/攻城）。
// roleIDs 为空表示广播给所有已握手 game。
func (h *Handler) PushChunks(roleIDs []int64, ntf *pb.WorldChunkNotify) {
	data, meta, err := codec.EncodeMessage(ntf, nil)
	if err != nil {
		log.Errorf("encode world push %T: %v", ntf, err)
		return
	}
	out := &pb.WorldPush{RoleIds: roleIDs, MsgId: uint32(meta.ID), Payload: data}
	for _, ses := range h.sessions {
		ses.Send(out)
	}
}
