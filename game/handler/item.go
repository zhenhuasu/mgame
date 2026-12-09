package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerItemHandlers 注册道具最终协议（须已握手且已进入游戏）
func registerItemHandlers(h *Handler) {
	h.registerAuthed(&pb.ItemListReq{}, h.onItemList)
	h.registerAuthed(&pb.UseItemReq{}, h.onUseItem)
}

// onItemList 返回角色道具与货币
func (h *Handler) onItemList(ev cellnet.Event, rc svcproc.TransmitContext) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	items, currencies, err := h.mgr.ListItems(ctx, rc.UID)
	if err != nil {
		log.Warnf("list items uid=%d: %v", rc.UID, err)
		h.replyForwardS2C(ev.Session(), rc.UID, &pb.ItemListAck{Code: 1, Reason: err.Error()})
		return
	}
	ack := &pb.ItemListAck{Code: 0}
	for _, v := range items {
		ack.Items = append(ack.Items, &pb.ItemInfo{
			ItemId: v.Def.ID,
			Name:   v.Def.Name,
			Desc:   v.Def.Desc,
			Type:   string(v.Def.Type),
			Count:  v.Count,
			Usable: v.Def.Usable,
		})
	}
	for _, c := range currencies {
		ack.Currencies = append(ack.Currencies, &pb.CurrencyInfo{
			CurrencyId: c.CurrencyID,
			Count:      c.Count,
		})
	}
	h.replyForwardS2C(ev.Session(), rc.UID, ack)
}

// onUseItem 使用道具（扣减库存并执行效果）
func (h *Handler) onUseItem(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.UseItemReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := h.mgr.UseItem(ctx, rc.UID, req.ItemId, req.Count)
	if err != nil {
		gameItemUses.WithLabelValues("failed").Inc()
		log.Warnf("use item uid=%d item=%d count=%d: %v", rc.UID, req.ItemId, req.Count, err)
		h.replyForwardS2C(ev.Session(), rc.UID, &pb.UseItemAck{Code: 1, Reason: err.Error(), ItemId: req.ItemId})
		return
	}
	gameItemUses.WithLabelValues("ok").Inc()
	log.Infof("use item uid=%d item=%d remaining=%d exp=%d level=%d",
		rc.UID, res.ItemID, res.Remaining, res.GainedExp, res.NewLevel)
	h.replyForwardS2C(ev.Session(), rc.UID, &pb.UseItemAck{
		Code:      0,
		ItemId:    res.ItemID,
		Remaining: res.Remaining,
		GainedExp: res.GainedExp,
		NewLevel:  res.NewLevel,
	})
}
