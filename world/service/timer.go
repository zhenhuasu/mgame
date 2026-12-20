package service

import (
	"github.com/zhenhuasu/mgame/world/model"
)

// scheduleMarchDue 把行军当前状态的到期时间登记到统一 timer。
func (m *Manager) scheduleMarchDue(march *model.March) {
	if m.due != nil {
		m.due.ScheduleMarch(march)
	}
}

// scheduleRallyDue 登记集结招募过期 timer。
func (m *Manager) scheduleRallyDue(rally *model.Rally) {
	if m.due != nil {
		m.due.ScheduleRally(rally)
	}
}

// scheduleMonsterDue 登记怪物刷新 timer，并携带地块版本用于陈旧条目校验。
func (m *Manager) scheduleMonsterDue(tile *model.Tile, version uint32) {
	if m.due != nil && tile != nil {
		m.due.ScheduleMonster(tile.TileID, tile.MonsterRespawnAtMS, version)
	}
}
