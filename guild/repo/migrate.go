package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/guild/model"
)

// MigrateLegacy 把旧 guild_members 集合幂等合并进 guilds.members：
// 先在内存中完成全部校验（角色全局唯一、公会存在、会长一致）再逐公会写回，
// 回读验证每个旧成员都归属正确后才删除旧集合；任一步失败保留旧数据可安全重试。
func (r *mongoRepo) MigrateLegacy(ctx context.Context) error {
	names, err := r.db.ListCollectionNames(ctx, bson.M{"name": colLegacyMembers})
	if err != nil {
		return fmt.Errorf("mongo %s: list collections: %w", colLegacyMembers, err)
	}
	if len(names) == 0 {
		return nil
	}

	existing, err := dbmongo.Find[guildDoc](ctx, r.guilds, bson.M{},
		options.Find().SetSort(bson.D{{Key: "guild_id", Value: 1}}))
	if err != nil {
		return fmt.Errorf("migrate legacy guild members: %w", err)
	}
	legacy, err := dbmongo.Find[legacyMemberDoc](ctx, r.legacy, bson.M{},
		options.Find().SetSort(bson.D{
			{Key: "guild_id", Value: 1},
			{Key: "role_id", Value: 1},
		}))
	if err != nil {
		return fmt.Errorf("migrate legacy guild members: %w", err)
	}

	affected, err := planLegacyMigration(existing, legacy)
	if err != nil {
		return fmt.Errorf("migrate legacy guild members: %w", err)
	}
	now := time.Now()
	affectedIDs := make(map[int64]bool, len(affected))
	for i := range affected {
		g := &affected[i]
		affectedIDs[g.GuildID] = true
		res, err := dbmongo.UpdateOne(ctx, r.guilds,
			bson.M{"guild_id": g.GuildID},
			bson.M{"$set": bson.M{
				"members":        g.Members,
				"member_count":   g.MemberCount,
				"leader_role_id": g.LeaderRoleID,
				"updated_at":     now,
			}})
		if err != nil {
			return fmt.Errorf("migrate legacy guild members guild=%d: %w", g.GuildID, err)
		}
		if res.MatchedCount == 0 {
			return fmt.Errorf("migrate legacy guild members: guild %d not found", g.GuildID)
		}
	}

	check, err := dbmongo.Find[guildDoc](ctx, r.guilds, bson.M{})
	if err != nil {
		return fmt.Errorf("verify legacy guild migration: %w", err)
	}
	if err := verifyLegacyMigration(check, legacy, affectedIDs); err != nil {
		return fmt.Errorf("verify legacy guild migration: %w", err)
	}
	if err := r.legacy.Drop(ctx); err != nil && !isDropNamespaceNotFound(err) {
		return fmt.Errorf("mongo %s: drop legacy collection: %w", colLegacyMembers, err)
	}
	return nil
}

// planLegacyMigration 计算迁移目标文档（纯函数便于测试）：
// 保留已有内嵌成员、追加旧集合成员（同一角色已在同公会则幂等跳过），重算人数并修复会长标记。
func planLegacyMigration(existing []guildDoc, legacy []legacyMemberDoc) ([]guildDoc, error) {
	byGuild := make(map[int64]guildDoc, len(existing))
	roleOwner := make(map[int64]int64)
	for _, g := range existing {
		if _, dup := byGuild[g.GuildID]; dup {
			return nil, fmt.Errorf("duplicate guild document guild=%d", g.GuildID)
		}
		seen := make(map[int64]bool, len(g.Members))
		for _, m := range g.Members {
			if seen[m.RoleID] {
				return nil, fmt.Errorf("guild=%d duplicate embedded member role=%d", g.GuildID, m.RoleID)
			}
			seen[m.RoleID] = true
			if owner, dup := roleOwner[m.RoleID]; dup {
				return nil, fmt.Errorf("role=%d belongs to multiple guilds (%d,%d)", m.RoleID, owner, g.GuildID)
			}
			roleOwner[m.RoleID] = g.GuildID
		}
		byGuild[g.GuildID] = g
	}

	legacyByGuild := make(map[int64][]memberDoc)
	legacyOwner := make(map[int64]int64)
	affectedIDs := make(map[int64]bool)
	for _, lm := range legacy {
		if _, dup := legacyOwner[lm.RoleID]; dup {
			return nil, fmt.Errorf("legacy role=%d appears more than once", lm.RoleID)
		}
		legacyOwner[lm.RoleID] = lm.GuildID
		if _, ok := byGuild[lm.GuildID]; !ok {
			return nil, fmt.Errorf("legacy member role=%d references missing guild=%d", lm.RoleID, lm.GuildID)
		}
		if owner, ok := roleOwner[lm.RoleID]; ok && owner != lm.GuildID {
			return nil, fmt.Errorf("role=%d owner conflict: embedded guild=%d legacy guild=%d", lm.RoleID, owner, lm.GuildID)
		}
		affectedIDs[lm.GuildID] = true
		legacyByGuild[lm.GuildID] = append(legacyByGuild[lm.GuildID], toMemberDoc(toLegacyMember(lm)))
	}

	affected := make([]guildDoc, 0, len(affectedIDs))
	for _, g := range existing {
		if !affectedIDs[g.GuildID] {
			continue
		}
		seen := make(map[int64]bool, len(g.Members))
		for _, m := range g.Members {
			seen[m.RoleID] = true
		}
		for _, m := range legacyByGuild[g.GuildID] {
			if seen[m.RoleID] {
				continue
			}
			seen[m.RoleID] = true
			g.Members = append(g.Members, m)
		}
		g.MemberCount = int32(len(g.Members))

		leaderIdx := -1
		for i := range g.Members {
			if g.Members[i].Position != model.PositionLeader {
				continue
			}
			if leaderIdx >= 0 {
				return nil, fmt.Errorf("guild=%d has multiple leader positions (%d,%d)",
					g.GuildID, g.Members[leaderIdx].RoleID, g.Members[i].RoleID)
			}
			leaderIdx = i
		}
		if leaderIdx >= 0 {
			g.LeaderRoleID = g.Members[leaderIdx].RoleID
		} else {
			for i := range g.Members {
				if g.Members[i].RoleID == g.LeaderRoleID {
					g.Members[i].Position = model.PositionLeader
					leaderIdx = i
					break
				}
			}
			if leaderIdx < 0 {
				return nil, fmt.Errorf("guild=%d leader=%d has no member", g.GuildID, g.LeaderRoleID)
			}
		}
		affected = append(affected, g)
	}
	return affected, nil
}

// verifyLegacyMigration 回读校验：角色全局唯一、所有旧成员已归属原公会、受影响公会人数/会长一致。
func verifyLegacyMigration(all []guildDoc, legacy []legacyMemberDoc, affectedIDs map[int64]bool) error {
	roleOwner := make(map[int64]int64)
	byGuild := make(map[int64]guildDoc, len(all))
	for _, g := range all {
		byGuild[g.GuildID] = g
		for _, m := range g.Members {
			if owner, dup := roleOwner[m.RoleID]; dup {
				return fmt.Errorf("role=%d belongs to multiple guilds (%d,%d)", m.RoleID, owner, g.GuildID)
			}
			roleOwner[m.RoleID] = g.GuildID
		}
		if affectedIDs[g.GuildID] {
			if int(g.MemberCount) != len(g.Members) {
				return fmt.Errorf("guild=%d member_count=%d members=%d", g.GuildID, g.MemberCount, len(g.Members))
			}
			if roleOwner[g.LeaderRoleID] != g.GuildID {
				return fmt.Errorf("guild=%d leader=%d is not its member", g.GuildID, g.LeaderRoleID)
			}
			leaderCount := 0
			for _, m := range g.Members {
				if m.Position == model.PositionLeader {
					leaderCount++
				}
			}
			if leaderCount != 1 {
				return fmt.Errorf("guild=%d leader position count=%d", g.GuildID, leaderCount)
			}
		}
	}
	for _, lm := range legacy {
		if _, ok := byGuild[lm.GuildID]; !ok {
			return fmt.Errorf("guild=%d missing after migration", lm.GuildID)
		}
		if roleOwner[lm.RoleID] != lm.GuildID {
			return fmt.Errorf("legacy role=%d expected guild=%d got=%d", lm.RoleID, lm.GuildID, roleOwner[lm.RoleID])
		}
	}
	return nil
}

// isDropNamespaceNotFound 旧集合在回读期间已不存在（并发迁移完成）视为成功
func isDropNamespaceNotFound(err error) bool {
	if err == nil {
		return false
	}
	var ce mongodrv.CommandError
	if errors.As(err, &ce) && ce.Code == 26 {
		return true
	}
	return strings.Contains(err.Error(), "ns not found")
}
