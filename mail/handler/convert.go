package handler

import (
	"github.com/zhenhuasu/mgame/mail/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func toMailType(t pb.MailType) model.MailType {
	switch t {
	case pb.MailType_MAIL_TYPE_ACTIVITY:
		return model.MailTypeActivity
	case pb.MailType_MAIL_TYPE_GM:
		return model.MailTypeGM
	case pb.MailType_MAIL_TYPE_PLAYER:
		return model.MailTypePlayer
	default:
		return model.MailTypeSystem
	}
}

func toPBMailType(t model.MailType) pb.MailType {
	switch t {
	case model.MailTypeActivity:
		return pb.MailType_MAIL_TYPE_ACTIVITY
	case model.MailTypeGM:
		return pb.MailType_MAIL_TYPE_GM
	case model.MailTypePlayer:
		return pb.MailType_MAIL_TYPE_PLAYER
	default:
		return pb.MailType_MAIL_TYPE_SYSTEM
	}
}

func toAttachment(a *pb.MailAttachment) (model.Attachment, bool) {
	if a == nil {
		return model.Attachment{}, false
	}
	switch a.Type {
	case pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_ITEM:
		return model.Attachment{Type: model.AttachmentItem, ID: a.Id, Count: a.Count}, true
	case pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_CURRENCY:
		return model.Attachment{Type: model.AttachmentCurrency, ID: a.Id, Count: a.Count}, true
	default:
		return model.Attachment{}, false
	}
}

func toPBAttachment(a model.Attachment) *pb.MailAttachment {
	t := pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_NONE
	if a.Type == model.AttachmentItem {
		t = pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_ITEM
	} else if a.Type == model.AttachmentCurrency {
		t = pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_CURRENCY
	}
	return &pb.MailAttachment{Type: t, Id: a.ID, Count: a.Count}
}

func toPBMail(m *model.Mail) *pb.MailInfo {
	if m == nil {
		return nil
	}
	out := &pb.MailInfo{
		MailId: m.MailID, Type: toPBMailType(m.Type), Title: m.Title,
		Content: m.Content, SenderName: m.SenderName,
		CreatedAt: m.CreatedAt.Unix(), Read: m.Read, Claimed: m.Claimed,
	}
	if m.ExpireAt != nil {
		out.ExpireAt = m.ExpireAt.Unix()
	}
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, toPBAttachment(a))
	}
	return out
}
