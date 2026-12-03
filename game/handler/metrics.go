package handler

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	gameLogins = metrics.NewCounterVec(
		"mgame_game_logins_total",
		"Total number of player login requests.",
		"result",
	)
	gameRoleCreates = metrics.NewCounterVec(
		"mgame_game_roles_created_total",
		"Total number of character creation attempts.",
		"result",
	)
	gameEnters = metrics.NewCounterVec(
		"mgame_game_enter_total",
		"Total number of enter-game attempts.",
		"result",
	)
	gameTaskClaims = metrics.NewCounterVec(
		"mgame_game_task_claims_total",
		"Total number of task reward claims.",
		"result",
	)
	gameItemUses = metrics.NewCounterVec(
		"mgame_game_item_use_total",
		"Total number of item use attempts.",
		"result",
	)
	gameActivityClaims = metrics.NewCounterVec(
		"mgame_game_activity_claims_total",
		"Total number of activity reward claims.",
		"result",
	)
)
