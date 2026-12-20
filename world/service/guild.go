package service

import (
	"context"
	"fmt"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

// SyncGuild 同步角色公会归属；成员个体离开仅失效角色归属，
// 公会解散或最后成员离开时清理公会领地与驻军，不删除个人主城。
func (m *Manager) SyncGuild(ctx context.Context, roleID, oldGuildID, newGuildID int64, event, remaining int32) error {
	if roleID <= 0 || oldGuildID == newGuildID {
		return nil
	}
	if city := m.store.City(roleID); city != nil {
		if err := m.repo.UpdateCityGuild(ctx, m.opts.WorldID, roleID, newGuildID); err != nil {
			return err
		}
		city.GuildID = newGuildID
		m.store.PutCity(city)
	}
	if oldGuildID > 0 && newGuildID == 0 && (event == 2 || remaining == 0) {
		return m.cleanupGuild(ctx, oldGuildID)
	}
	return nil
}

// cleanupGuild 清理已解散/清空的公会领地：公会归属、驻军与地块状态中立化。
func (m *Manager) cleanupGuild(ctx context.Context, guildID int64) error {
	if guildID <= 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, march := range m.marches {
		if march.GuildID != guildID {
			continue
		}
		march.GuildID = 0
		march.Version++
		march.UpdatedAtMS = time.Now().UnixMilli()
		if err := m.repo.SaveMarch(ctx, march); err != nil {
			log.Warnf("neutralize guild march=%d guild=%d: %v", march.MarchID, guildID, err)
		}
	}
	for _, battle := range m.battles {
		changed := false
		if battle.AttackerGuildID == guildID {
			battle.AttackerGuildID = 0
			changed = true
		}
		if battle.DefenderGuildID == guildID {
			battle.DefenderGuildID = 0
			changed = true
		}
		if changed {
			battle.Version++
			m.saveBattleNow(ctx, battle)
		}
	}
	tiles := m.store.allTiles()
	now := time.Now().UnixMilli()
	for i := range tiles {
		tile := tiles[i]
		m.ensureTileGarrison(&tile)
		hasGuildGarrison := false
		for _, g := range tile.Garrisons {
			if g.GuildID == guildID {
				hasGuildGarrison = true
				break
			}
		}
		if tile.OwnerGuildID != guildID && !hasGuildGarrison {
			continue
		}
		isCity := m.store.CityRoleAt(tile.TileID) != 0
		if hasGuildGarrison {
			// 只移除解散公会的驻军账本项，保留 NPC 与个人驻军，避免误伤其他归属。
			kept := tile.Garrisons[:0]
			for _, g := range tile.Garrisons {
				if g.GuildID != guildID {
					kept = append(kept, g)
				}
			}
			tile.Garrisons = kept
			// 先同步旧字段再判断，避免 NormalizeGarrison 把刚清空的旧 Garrison 又迁移回来。
			tile.SyncLegacyGarrison()
			if len(tile.Garrisons) == 0 {
				tile.StateFlags &^= 1
			}
		}
		tile.OwnerGuildID = 0
		if !isCity {
			tile.OwnerRoleID = 0
			tile.OccupyRoleID = 0
			tile.ProtectUntilMS = 0
			tile.StateFlags = 0
		}
		tile.Version++
		tile.UpdatedAtMS = now
		m.saveTile(ctx, &tile)
		m.markChunkDirty(tile.ChunkID)
	}
	return nil
}

func (m *Manager) validateLoadedBattleCheckpoint(ctx context.Context, b *model.Battle) error {
	if b == nil || b.State != model.BattleRunning || b.LastCheckpointTick <= 0 {
		return nil
	}
	frames, err := m.repo.LoadBattleReplayFrames(ctx, b.BattleID, b.LastCheckpointTick, 1)
	if err != nil || len(frames) == 0 {
		return err
	}
	frame := frames[0]
	if frame.Tick != b.LastCheckpointTick {
		return nil
	}
	snapshot := &pb.BattleSnapshotNotify{}
	if err := snapshot.Unmarshal(frame.Snapshot); err != nil {
		return err
	}
	if snapshot.GetBattle() == nil || snapshot.GetBattle().GetBattleId() != b.BattleID ||
		snapshot.GetBattle().GetServerTick() != b.LastCheckpointTick {
		return fmt.Errorf("checkpoint snapshot mismatch battle=%d tick=%d", b.BattleID, frame.Tick)
	}
	return nil
}
