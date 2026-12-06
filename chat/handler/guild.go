package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

// onGuildSync 公会房间同步（game 内部直发，无回包）
func (h *Handler) onGuildSync(ev cellnet.Event) {
	ses := ev.Session()
	if !h.authed[ses.ID()] {
		log.Warnf("drop guild sync from unauthenticated session=%d", ses.ID())
		return
	}
	msg := ev.Message().(*pb.ChatGuildSync)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mgr.SyncGuild(ctx, msg.RoleId, msg.OldGuildId, msg.NewGuildId); err != nil {
		chatGuildSyncs.WithLabelValues("failed").Inc()
		log.Warnf("chat guild sync role=%d old=%d new=%d: %v",
			msg.RoleId, msg.OldGuildId, msg.NewGuildId, err)
		return
	}
	chatGuildSyncs.WithLabelValues("ok").Inc()
}
