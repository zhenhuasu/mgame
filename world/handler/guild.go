package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onGuildSync(ev cellnet.Event, rc svcproc.TransmitContext) {
	msg := ev.Message().(*pb.WorldGuildSync)
	if msg.RoleId != rc.RoleID {
		log.Warnf("drop world guild sync: role mismatch rc=%d msg=%d", rc.RoleID, msg.RoleId)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mgr.SyncGuild(ctx, msg.RoleId, msg.OldGuildId, msg.NewGuildId, msg.Event, msg.Remaining); err != nil {
		log.Warnf("world guild sync role=%d old=%d new=%d event=%d remaining=%d: %v",
			msg.RoleId, msg.OldGuildId, msg.NewGuildId, msg.Event, msg.Remaining, err)
	}
}
