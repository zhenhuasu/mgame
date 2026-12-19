package main

import (
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

type mailOpts struct {
	op         string
	mailID     int64
	offset     int32
	limit      int32
	onlyUnread bool
}

func runMail(conn cellnet.Session, o mailOpts,
	waitFor func(string, time.Duration) (interface{}, bool), exit func(int)) {

	switch o.op {
	case "list.md":
		conn.Send(&pb.MailListReq{Offset: o.offset, Limit: o.limit, OnlyUnread: o.onlyUnread})
		raw, ok := waitFor("maillistack", 3*time.Second)
		if !ok {
			log.Errorf("mail list.md ack timeout")
			exit(1)
		}
		ack := raw.(*pb.MailListAck)
		if ack.Code != 0 {
			log.Errorf("mail list.md failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("MailListAck unread=%d total=%d mails=%d", ack.Unread, ack.Total, len(ack.Mails))
		for _, m := range ack.Mails {
			log.Infof("  mail id=%d type=%d title=%q read=%v claimed=%v attachments=%d created=%d expire=%d",
				m.MailId, m.Type, m.Title, m.Read, m.Claimed, len(m.Attachments), m.CreatedAt, m.ExpireAt)
		}

	case "detail":
		conn.Send(&pb.MailDetailReq{MailId: o.mailID})
		raw, ok := waitFor("maildetailack", 3*time.Second)
		if !ok {
			log.Errorf("mail detail ack timeout")
			exit(1)
		}
		ack := raw.(*pb.MailDetailAck)
		if ack.Code != 0 {
			log.Errorf("mail detail failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		printMail(ack.Mail, ack.Unread)

	case "read":
		conn.Send(&pb.MailReadReq{MailId: o.mailID})
		raw, ok := waitFor("mailreadack", 3*time.Second)
		if !ok {
			log.Errorf("mail read ack timeout")
			exit(1)
		}
		ack := raw.(*pb.MailReadAck)
		if ack.Code != 0 {
			log.Errorf("mail read failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("MailReadAck unread=%d", ack.Unread)

	case "claim":
		conn.Send(&pb.ClaimMailReq{MailId: o.mailID})
		raw, ok := waitFor("claimmailack", 3*time.Second)
		if !ok {
			log.Errorf("claim mail ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ClaimMailAck)
		if ack.Code != 0 {
			log.Errorf("claim mail failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("ClaimMailAck unread=%d attachments=%d", ack.Unread, len(ack.Attachments))
		for _, a := range ack.Attachments {
			log.Infof("  attachment type=%d id=%d count=%d", a.Type, a.Id, a.Count)
		}
		if ack.Mail != nil {
			log.Infof("  mail id=%d title=%q claimed=%v", ack.Mail.MailId, ack.Mail.Title, ack.Mail.Claimed)
		}

	default:
		log.Errorf("unknown mail op %q (want list.md|detail|read|claim)", o.op)
		exit(1)
	}
}

func printMail(m *pb.MailInfo, unread int64) {
	if m == nil {
		log.Infof("MailDetailAck unread=%d mail=<nil>", unread)
		return
	}
	log.Infof("MailDetailAck unread=%d id=%d type=%d title=%q content=%q sender=%q read=%v claimed=%v created=%d expire=%d",
		unread, m.MailId, m.Type, m.Title, m.Content, m.SenderName, m.Read, m.Claimed, m.CreatedAt, m.ExpireAt)
	for _, a := range m.Attachments {
		log.Infof("  attachment type=%d id=%d count=%d", a.Type, a.Id, a.Count)
	}
}
