package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
)

func (m *UserManager) GainExp(ctx context.Context, uid int64, amount int64) (*model.Role, int, error) {
	if amount <= 0 {
		return nil, 0, fmt.Errorf("exp amount must be > 0")
	}
	ou, ok := m.online.Get(uid)
	if !ok || ou.User.OnlineRole == nil {
		return nil, 0, repo.ErrNotOnline
	}
	role := ou.User.OnlineRole
	if role.Exp > (1<<63-1)-amount {
		return nil, 0, fmt.Errorf("exp overflow")
	}

	exp := role.Exp + amount
	level := role.Level
	power := role.Power
	levelUps := 0
	for level < m.rules.MaxLevel {
		need := m.rules.ExpBase * int64(level)
		if need <= 0 || exp < need {
			break
		}
		exp -= need
		level++
		power += m.rules.PowerPerLevel
		levelUps++
	}
	if level >= m.rules.MaxLevel {
		exp = 0
	}

	updated := *role
	updated.Exp = exp
	updated.Level = level
	updated.Power = power
	if err := m.repos.RoleUpdater.UpdateRole(ctx, &updated); err != nil {
		return nil, 0, err
	}
	*role = updated
	gameExpGained.Add(float64(amount))
	if levelUps > 0 {
		gameLevelUps.Add(float64(levelUps))
		m.notifyProgress(uid, role, levelUps)
		if err := m.applyTaskEvent(ctx, uid, role, TaskEvent{Kind: TaskEventLevel, Value: int64(role.Level)}, true); err != nil {
			log.Warnf("apply task level event uid=%d role=%d: %v", uid, role.ID, err)
		}
		if err := m.syncActivities(ctx, uid, role, false); err != nil {
			log.Warnf("sync activities uid=%d role=%d: %v", uid, role.ID, err)
		}
	}
	return role, levelUps, nil
}

func (m *UserManager) SetAvatar(ctx context.Context, uid int64, avatar string) (*model.Role, error) {
	ou, ok := m.online.Get(uid)
	if !ok || ou.User.OnlineRole == nil {
		return nil, repo.ErrNotOnline
	}
	role := ou.User.OnlineRole
	updated := *role
	updated.Avatar = avatar
	if err := m.repos.RoleUpdater.UpdateRole(ctx, &updated); err != nil {
		return nil, err
	}
	*role = updated
	m.notifyProgress(uid, role, 0)
	return role, nil
}
