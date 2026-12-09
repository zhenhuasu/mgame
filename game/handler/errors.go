package handler

import (
	"errors"
	"time"

	"github.com/zhenhuasu/mgame/game/repo"
	"github.com/zhenhuasu/mgame/game/service"
)

const (
	opTimeout      = 3 * time.Second
	payTimeout     = 5 * time.Second
	mailRPCTimeout = 3 * time.Second
)

func clientReason(err error) string {
	switch {
	case errors.Is(err, repo.ErrNotOnline):
		return "not online"
	case errors.Is(err, repo.ErrRoleNameExists):
		return "role name already exists"
	case errors.Is(err, service.ErrItemUnknown):
		return "item not found"
	case errors.Is(err, service.ErrItemNotUsable):
		return "item not usable"
	case errors.Is(err, service.ErrGoodsNotEnough):
		return "goods not enough"
	case errors.Is(err, service.ErrGoodsKind):
		return "invalid goods kind"
	case errors.Is(err, service.ErrActivityUnknown):
		return "activity not found"
	case errors.Is(err, service.ErrActivityNotRunning):
		return "activity not running"
	case errors.Is(err, service.ErrActivityNotReached):
		return "activity target not reached"
	case errors.Is(err, service.ErrActivityClaimed):
		return "activity already claimed"
	case errors.Is(err, service.ErrActivityDisabled):
		return "activity system disabled"
	default:
		return "internal error"
	}
}
