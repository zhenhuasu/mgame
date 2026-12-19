package main

import (
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

func runItem(conn cellnet.Session, op string, itemID, count int64,
	waitFor func(string, time.Duration) (interface{}, bool), exit func(int)) {
	switch op {
	case "list.md":
		conn.Send(&pb.ItemListReq{})
		raw, ok := waitFor("itemlistack", 3*time.Second)
		if !ok {
			log.Errorf("item list.md ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ItemListAck)
		if ack.Code != 0 {
			log.Errorf("item list.md failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("item list.md count=%d currencies=%d", len(ack.Items), len(ack.Currencies))
		for _, it := range ack.Items {
			log.Infof("  %d %q count=%d usable=%v type=%q desc=%q",
				it.ItemId, it.Name, it.Count, it.Usable, it.Type, it.Desc)
		}
		for _, c := range ack.Currencies {
			log.Infof("  currency %d count=%d", c.CurrencyId, c.Count)
		}

	case "use":
		if itemID <= 0 {
			log.Errorf("-item use requires -item-id")
			exit(1)
		}
		conn.Send(&pb.UseItemReq{ItemId: itemID, Count: count})
		raw, ok := waitFor("useitemack", 3*time.Second)
		if !ok {
			log.Errorf("use item ack timeout")
			exit(1)
		}
		ack := raw.(*pb.UseItemAck)
		if ack.Code != 0 {
			log.Errorf("use item failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("use item ok item=%d remaining=%d exp=%d level=%d",
			ack.ItemId, ack.Remaining, ack.GainedExp, ack.NewLevel)

	default:
		log.Errorf("unknown -item %q (list.md|use)", op)
		exit(1)
	}
}
