package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

// onSync 返回角色主城；首次请求会创建主城。
func (h *Handler) onSync(ev cellnet.Event, rc svcproc.TransmitContext) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	info, city, err := h.mgr.Sync(ctx, rc.RoleID, rc.RoleName)
	if err != nil {
		worldSyncs.WithLabelValues("failed").Inc()
		log.Warnf("world sync uid=%d role=%d: %v", rc.UID, rc.RoleID, err)
		h.reply(ev.Session(), rc.UID, &pb.WorldSyncAck{Code: 1, Reason: err.Error()})
		return
	}
	worldSyncs.WithLabelValues("ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.WorldSyncAck{
		Code: 0, World: info, City: city, ServerTimeMs: info.GetServerTimeMs(),
		Marches: h.mgr.Marches(rc.RoleID), Battles: h.mgr.Battles(rc.RoleID),
	})
}

// onViewport 返回以角色主城或指定坐标为中心的 chunk 视口。
func (h *Handler) onViewport(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.WorldViewportReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	info, chunks, err := h.mgr.Viewport(ctx, rc.RoleID, req.CenterX, req.CenterZ, req.ChunkRadius)
	if err != nil {
		worldViewports.WithLabelValues("failed").Inc()
		log.Warnf("world viewport uid=%d role=%d center=(%d,%d) radius=%d: %v",
			rc.UID, rc.RoleID, req.CenterX, req.CenterZ, req.ChunkRadius, err)
		h.reply(ev.Session(), rc.UID, &pb.WorldViewportAck{Code: 1, Reason: err.Error()})
		return
	}
	worldViewports.WithLabelValues("ok").Inc()
	worldChunksServed.Add(float64(len(chunks)))
	h.reply(ev.Session(), rc.UID, &pb.WorldViewportAck{Code: 0, World: info, Chunks: chunks, ServerTimeMs: info.GetServerTimeMs()})
}

// onTileDetail 返回单个地块的静态地形与动态状态。
func (h *Handler) onTileDetail(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.TileDetailReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	tile, city, err := h.mgr.TileDetail(ctx, req.TileId)
	if err != nil {
		worldTileDetails.WithLabelValues("failed").Inc()
		log.Warnf("world tile detail uid=%d role=%d tile=%d: %v", rc.UID, rc.RoleID, req.TileId, err)
		h.reply(ev.Session(), rc.UID, &pb.TileDetailAck{Code: 1, Reason: err.Error()})
		return
	}
	worldTileDetails.WithLabelValues("ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.TileDetailAck{Code: 0, Tile: tile, City: city})
}

// reply 编码回包并经 WorldS2C 返回给来源 game。
func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode world reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(&pb.WorldS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data})
}
