package handler

import (
	"github.com/zhenhuasu/mgame/chat/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func toChannel(c pb.ChatChannel) model.Channel {
	switch c {
	case pb.ChatChannel_CHAT_CHANNEL_GUILD:
		return model.ChannelGuild
	case pb.ChatChannel_CHAT_CHANNEL_PRIVATE:
		return model.ChannelPrivate
	default:
		return model.ChannelWorld
	}
}

func toPBChannel(c model.Channel) pb.ChatChannel {
	switch c {
	case model.ChannelGuild:
		return pb.ChatChannel_CHAT_CHANNEL_GUILD
	case model.ChannelPrivate:
		return pb.ChatChannel_CHAT_CHANNEL_PRIVATE
	default:
		return pb.ChatChannel_CHAT_CHANNEL_WORLD
	}
}

func toPBMessage(m *model.Message) *pb.ChatMessage {
	if m == nil {
		return nil
	}
	return &pb.ChatMessage{
		Seq:        m.Seq,
		Channel:    toPBChannel(m.Channel),
		GuildId:    m.GuildID,
		FromRoleId: m.FromRoleID,
		FromName:   m.FromName,
		FromLevel:  m.FromLevel,
		ToRoleId:   m.ToRoleID,
		Content:    m.Content,
		CreatedAt:  m.CreatedAt.Unix(),
	}
}
