package service

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	gameOnlineUsers = metrics.NewGauge(
		"mgame_game_online_users",
		"Current number of online users in this game instance.",
	)
	gameExpGained = metrics.NewCounter(
		"mgame_game_exp_gained_total",
		"Total experience gained by characters.",
	)
	gameLevelUps = metrics.NewCounter(
		"mgame_game_level_ups_total",
		"Total character level ups.",
	)
)

func setOnlineUsers(n int) {
	gameOnlineUsers.Set(float64(n))
}
