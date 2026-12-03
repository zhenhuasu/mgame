package handler

import (
	"github.com/zhenhuasu/mgame/core/metrics"

	pb "github.com/zhenhuasu/mgame/proto"
)

var (
	chatMessages = metrics.NewCounterVec(
		"mgame_chat_messages_total",
		"Total number of chat messages sent.",
		"channel", "result",
	)
	chatHistory = metrics.NewCounterVec(
		"mgame_chat_history_total",
		"Total number of chat history queries.",
		"channel", "result",
	)
	chatReads = metrics.NewCounterVec(
		"mgame_chat_read_total",
		"Total number of chat read updates.",
		"result",
	)
	chatGuildSyncs = metrics.NewCounterVec(
		"mgame_chat_guild_sync_total",
		"Total number of guild room sync operations.",
		"result",
	)
	chatPushes = metrics.NewCounterVec(
		"mgame_chat_pushes_total",
		"Total number of chat push events.",
		"scope",
	)
)

func chatChannelLabel(c pb.ChatChannel) string {
	switch c {
	case pb.ChatChannel_CHAT_CHANNEL_GUILD:
		return "guild"
	case pb.ChatChannel_CHAT_CHANNEL_PRIVATE:
		return "private"
	default:
		return "world"
	}
}
