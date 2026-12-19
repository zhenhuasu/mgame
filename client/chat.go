package main

import (
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

type chatOpts struct {
	op        string
	content   string
	to        int64
	channel   string
	after     int64
	limit     int32
	seq       int64
	requestID string
}

func runChat(conn cellnet.Session, o chatOpts,
	waitFor func(string, time.Duration) (interface{}, bool), exit func(int)) {
	switch o.op {
	case "world", "guild", "private":
		ch, ok := parseChatChannel(o.op)
		if !ok {
			log.Errorf("bad -chat %q", o.op)
			exit(1)
		}
		if o.op == "private" && o.to <= 0 {
			log.Errorf("-chat private requires -chat-to")
			exit(1)
		}
		conn.Send(&pb.ChatSendReq{Channel: ch, ToRoleId: o.to, Content: o.content, RequestId: o.requestID})
		raw, ok := waitFor("chatsendack", 3*time.Second)
		if !ok {
			log.Errorf("chat send ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ChatSendAck)
		if ack.Code != 0 {
			log.Errorf("chat send failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		if ack.Message != nil {
			log.Infof("chat sent seq=%d channel=%d from=%d(%q) guild=%d to=%d content=%q",
				ack.Message.Seq, ack.Message.Channel, ack.Message.FromRoleId, ack.Message.FromName,
				ack.Message.GuildId, ack.Message.ToRoleId, ack.Message.Content)
		}

	case "history":
		ch, ok := parseChatChannel(o.channel)
		if !ok {
			log.Errorf("bad -chat-channel %q (world|guild|private)", o.channel)
			exit(1)
		}
		conn.Send(&pb.ChatHistoryReq{Channel: ch, PeerRoleId: o.to, AfterSeq: o.after, Limit: o.limit})
		raw, ok := waitFor("chathistoryack", 3*time.Second)
		if !ok {
			log.Errorf("chat history ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ChatHistoryAck)
		if ack.Code != 0 {
			log.Errorf("chat history failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("chat history count=%d read_seq=%d", len(ack.Messages), ack.ReadSeq)
		for _, m := range ack.Messages {
			log.Infof("  seq=%d channel=%d guild=%d from=%d(%q) to=%d content=%q",
				m.Seq, m.Channel, m.GuildId, m.FromRoleId, m.FromName, m.ToRoleId, m.Content)
		}

	case "read":
		ch, ok := parseChatChannel(o.channel)
		if !ok {
			log.Errorf("bad -chat-channel %q (world|guild|private)", o.channel)
			exit(1)
		}
		conn.Send(&pb.ChatReadReq{Channel: ch, PeerRoleId: o.to, Seq: o.seq})
		raw, ok := waitFor("chatreadack", 3*time.Second)
		if !ok {
			log.Errorf("chat read ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ChatReadAck)
		if ack.Code != 0 {
			log.Errorf("chat read failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("chat read_seq=%d", ack.ReadSeq)

	default:
		log.Errorf("unknown -chat %q (world|guild|private|history|read)", o.op)
		exit(1)
	}
}

func parseChatChannel(s string) (pb.ChatChannel, bool) {
	switch s {
	case "", "world":
		return pb.ChatChannel_CHAT_CHANNEL_WORLD, true
	case "guild":
		return pb.ChatChannel_CHAT_CHANNEL_GUILD, true
	case "private":
		return pb.ChatChannel_CHAT_CHANNEL_PRIVATE, true
	}
	return pb.ChatChannel_CHAT_CHANNEL_WORLD, false
}
