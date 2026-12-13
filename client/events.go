package main

import (
	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

// 事件流：handler → 主流程按类型等待
type evt struct {
	kind string // connected/loginack/logoutack/broadcastack/notify/kick/closed/pingack/connecterr/createroleack/entergameack
	raw  interface{}
}

func handleEvent(msg interface{}, events chan<- evt, done chan struct{}) {
	switch msg := msg.(type) {
	case *cellnet.SessionConnected:
		events <- evt{"connected", nil}

	case *pb.LoginAck:
		events <- evt{"loginack", msg}

	case *pb.LogoutAck:
		events <- evt{"logoutack", msg}

	case *pb.BroadcastAck:
		events <- evt{"broadcastack", msg}

	case *pb.NotifyNtf:
		log.Infof("NotifyNtf: %q", msg.Content)
		events <- evt{"notify", msg}

	case *pb.KickNtf:
		log.Warnf("KickNtf: %q", msg.Reason)
		events <- evt{"kick", msg}

	case *pb.PingAck:
		log.Infof("PingAck session_id=%d echo_ts=%d", msg.SessionId, msg.Timestamp)
		events <- evt{"pingack", msg}

	case *pb.HelloAck:
		log.Infof("HelloAck content=%q", msg.Content)
		events <- evt{"helloack", msg}

	case *pb.CreateRoleAck:
		events <- evt{"createroleack", msg}

	case *pb.EnterGameAck:
		events <- evt{"entergameack", msg}

	case *pb.CreateGuildAck:
		events <- evt{"createguildack", msg}
	case *pb.JoinGuildAck:
		events <- evt{"joinguildack", msg}
	case *pb.LeaveGuildAck:
		events <- evt{"leaveguildack", msg}
	case *pb.KickGuildMemberAck:
		events <- evt{"kickguildack", msg}
	case *pb.TransferLeaderAck:
		events <- evt{"transferguildack", msg}
	case *pb.SetGuildNoticeAck:
		events <- evt{"noticeguildack", msg}
	case *pb.SetJoinModeAck:
		events <- evt{"joinmodeguildack", msg}
	case *pb.SetMemberPositionAck:
		events <- evt{"positionguildack", msg}
	case *pb.DisbandGuildAck:
		events <- evt{"disbandguildack", msg}
	case *pb.GetGuildInfoAck:
		events <- evt{"infoguildack", msg}
	case *pb.ListGuildsAck:
		events <- evt{"listguildsack", msg}
	case *pb.InviteMemberAck:
		events <- evt{"inviteguildack", msg}
	case *pb.ListInvitesAck:
		events <- evt{"invitesguildack", msg}
	case *pb.RespondInviteAck:
		events <- evt{"respondguildack", msg}

	case *pb.RankListAck:
		events <- evt{"ranklistack", msg}

	case *pb.TaskListAck:
		events <- evt{"tasklistack", msg}
	case *pb.ClaimTaskRewardAck:
		events <- evt{"claimtaskack", msg}
	case *pb.TaskUpdateNtf:
		log.Infof("TaskUpdateNtf task=%d change=%d progress=%d/%d status=%s",
			msg.Task.TaskId, msg.Change, msg.Task.Progress, msg.Task.Target, taskStatusName(msg.Task.Status))
		events <- evt{"taskupdatentf", msg}

	case *pb.ItemListAck:
		events <- evt{"itemlistack", msg}
	case *pb.UseItemAck:
		events <- evt{"useitemack", msg}

	case *pb.ChatSendAck:
		events <- evt{"chatsendack", msg}
	case *pb.ChatHistoryAck:
		events <- evt{"chathistoryack", msg}
	case *pb.ChatReadAck:
		events <- evt{"chatreadack", msg}
	case *pb.ChatNotify:
		if m := msg.Message; m != nil {
			log.Infof("ChatNotify seq=%d channel=%d guild=%d from=%d(%q) to=%d content=%q",
				m.Seq, m.Channel, m.GuildId, m.FromRoleId, m.FromName, m.ToRoleId, m.Content)
		}
		events <- evt{"chatnotify", msg}

	case *pb.MailListAck:
		events <- evt{"maillistack", msg}
	case *pb.MailDetailAck:
		events <- evt{"maildetailack", msg}
	case *pb.MailReadAck:
		events <- evt{"mailreadack", msg}
	case *pb.ClaimMailAck:
		events <- evt{"claimmailack", msg}
	case *pb.MailNotify:
		if m := msg.Mail; m != nil {
			log.Infof("MailNotify id=%d type=%d title=%q attachments=%d",
				m.MailId, m.Type, m.Title, len(m.Attachments))
		}
		events <- evt{"mailnotify", msg}

	case *pb.PayProductListAck:
		events <- evt{"payproductlistack", msg}
	case *pb.PayCreateOrderAck:
		events <- evt{"paycreateorderack", msg}
	case *pb.PaySubmitReceiptAck:
		events <- evt{"paysubmitreceiptack", msg}
	case *pb.PayOrderQueryAck:
		events <- evt{"payorderqueryack", msg}
	case *pb.PayOrderNotify:
		log.Infof("PayOrderNotify order=%d status=%d rewards=[%s]", msg.OrderId, msg.Status, rewardText(msg.Rewards))
		events <- evt{"payordernotify", msg}

	case *pb.ActivityListAck:
		events <- evt{"activitylistack", msg}
	case *pb.ClaimActivityRewardAck:
		events <- evt{"claimactivityack", msg}
	case *pb.ActivityStateNotify:
		if d := msg.Activity; d != nil {
			log.Infof("ActivityStateNotify id=%d name=%q state=%s",
				d.ActivityId, d.Name, activityStateName(d.State))
		}
		events <- evt{"activitystatenotify", msg}

	case *pb.WorldSyncAck:
		events <- evt{"worldsyncack", msg}
	case *pb.WorldViewportAck:
		events <- evt{"worldviewportack", msg}
	case *pb.TileDetailAck:
		events <- evt{"worldtiledetailack", msg}
	case *pb.WorldChunkNotify:
		log.Infof("WorldChunkNotify chunks=%d", len(msg.Chunks))
		events <- evt{"worldchunknotify", msg}

	case *pb.GuildInviteNtf:
		log.Infof("GuildInviteNtf guild=%d %q by=%d(%q)", msg.GuildId, msg.GuildName, msg.InvitedBy, msg.InvitedByName)
		events <- evt{"guildinvitentf", msg}
	case *pb.GuildEventNtf:
		log.Infof("GuildEventNtf kind=%d guild=%d %q position=%d operator=%d", msg.Kind, msg.GuildId, msg.GuildName, msg.Position, msg.OperatorRoleId)
		events <- evt{"guildeventntf", msg}

	case *cellnet.SessionClosed:
		log.Infof("closed: %v", msg.Reason)
		events <- evt{"closed", msg}

	case *cellnet.SessionConnectError:
		log.Errorf("connect error")
		events <- evt{"connecterr", nil}
		close(done)
	}
}
