package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/game/model"
)

// LoadRoles 读取账号下角色基本信息（登录回包用）
func (r *mongoRepo) LoadRoles(ctx context.Context, account string) ([]model.Role, error) {
	docs, err := dbmongo.Find[roleDoc](ctx, r.roles, bson.M{"account": account},
		options.Find().
			SetProjection(roleBasicProjection()).
			SetSort(bson.D{{Key: "role_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]model.Role, 0, len(docs))
	for _, rd := range docs {
		out = append(out, toRoleBasic(rd))
	}
	return out, nil
}

// LoadRole 读取单个角色完整数据（按 account 限定归属）
func (r *mongoRepo) LoadRole(ctx context.Context, account string, roleID int64) (*model.Role, bool, error) {
	doc, ok, err := dbmongo.Get[roleDoc](ctx, r.roles, bson.M{"account": account, "role_id": roleID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &model.Role{
		ID: doc.RoleID, Account: doc.Account, Name: doc.Name, Level: doc.Level,
		Avatar: doc.Avatar, Exp: doc.Exp, Power: doc.Power, GuildID: doc.GuildID, GuildVersion: doc.GuildVersion,
		Tasks:       toRoleTasks(doc.Tasks),
		Items:       toRoleItems(doc.Items),
		Currencies:  toRoleCurrencies(doc.Currencies),
		Activities:  toRoleActivities(doc.Activities),
		PayOrders:   append([]string(nil), doc.PayOrders...),
		WorldUnits:  toRoleWorldUnits(doc.WorldUnits),
		WorldLocks:  toRoleWorldLocks(doc.WorldLocks),
		WorldEvents: append([]int64(nil), doc.WorldEvents...),
		WorldKills:  doc.WorldKills,
	}, true, nil
}

// LoadRoleByID 按全局 role_id 读取完整角色（跨账号，供 world 离线结算）。
func (r *mongoRepo) LoadRoleByID(ctx context.Context, roleID int64) (*model.Role, bool, error) {
	doc, ok, err := dbmongo.Get[roleDoc](ctx, r.roles, bson.M{"role_id": roleID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &model.Role{
		ID: doc.RoleID, Account: doc.Account, Name: doc.Name, Level: doc.Level,
		Avatar: doc.Avatar, Exp: doc.Exp, Power: doc.Power, GuildID: doc.GuildID, GuildVersion: doc.GuildVersion,
		Tasks:       toRoleTasks(doc.Tasks),
		Items:       toRoleItems(doc.Items),
		Currencies:  toRoleCurrencies(doc.Currencies),
		Activities:  toRoleActivities(doc.Activities),
		PayOrders:   append([]string(nil), doc.PayOrders...),
		WorldUnits:  toRoleWorldUnits(doc.WorldUnits),
		WorldLocks:  toRoleWorldLocks(doc.WorldLocks),
		WorldEvents: append([]int64(nil), doc.WorldEvents...),
		WorldKills:  doc.WorldKills,
	}, true, nil
}

// LoadRoleByName 按角色名（全局唯一）读取角色
func (r *mongoRepo) LoadRoleByName(ctx context.Context, name string) (*model.Role, bool, error) {
	doc, ok, err := dbmongo.Get[roleDoc](ctx, r.roles, bson.M{"name": name},
		options.FindOne().SetProjection(roleBasicProjection()))
	if err != nil || !ok {
		return nil, ok, err
	}
	role := toRoleBasic(doc)
	return &role, true, nil
}

// CreateRole 插入角色（不写 users，角色归属由 roles.account 表达）；
// 唯一索引冲突映射为 ErrRoleNameExists
func (r *mongoRepo) CreateRole(ctx context.Context, role *model.Role) error {
	err := dbmongo.Insert(ctx, r.roles, roleDoc{
		RoleID:       role.ID,
		Account:      role.Account,
		Name:         role.Name,
		Level:        role.Level,
		Avatar:       role.Avatar,
		Exp:          role.Exp,
		Power:        role.Power,
		GuildID:      role.GuildID,
		GuildVersion: role.GuildVersion,
		WorldUnits:   fromRoleWorldUnits(role.WorldUnits),
		WorldLocks:   fromRoleWorldLocks(role.WorldLocks),
		WorldEvents:  append([]int64(nil), role.WorldEvents...),
		WorldKills:   role.WorldKills,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	})
	if err == nil {
		return nil
	}
	if !dbmongo.IsDuplicate(err) {
		return fmt.Errorf("insert role %q#%d: %w", role.Account, role.ID, err)
	}
	// 区分 name 重名（全局）与 role_id 撞号（后者为内部 bug）
	n, cerr := dbmongo.Count(ctx, r.roles, bson.M{"name": role.Name})
	if cerr == nil && n > 0 {
		return ErrRoleNameExists
	}
	return fmt.Errorf("insert role %q#%d: duplicate key: %w", role.Account, role.ID, err)
}

func roleBasicProjection() bson.M {
	return bson.M{
		"_id":           0,
		"role_id":       1,
		"account":       1,
		"name":          1,
		"level":         1,
		"avatar":        1,
		"exp":           1,
		"power":         1,
		"guild_id":      1,
		"guild_version": 1,
	}
}

func toRoleBasic(rd roleDoc) model.Role {
	return model.Role{
		ID: rd.RoleID, Account: rd.Account, Name: rd.Name, Level: rd.Level,
		Avatar: rd.Avatar, Exp: rd.Exp, Power: rd.Power, GuildID: rd.GuildID, GuildVersion: rd.GuildVersion,
	}
}

func (r *mongoRepo) UpdateRole(ctx context.Context, role *model.Role) error {
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{
			"avatar":     role.Avatar,
			"exp":        role.Exp,
			"level":      role.Level,
			"power":      role.Power,
			"updated_at": time.Now(),
		}},
	)
	if err != nil {
		return fmt.Errorf("update role %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}

// UpdateRoleGuild 仅更新 guild_id 并递增成员版本（按 role_id，不要求角色在线/加载）。

// UpdateRoleWorld 仅更新世界部队与出征锁。
func (r *mongoRepo) UpdateRoleWorld(ctx context.Context, role *model.Role) error {
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{
			"world_units":  fromRoleWorldUnits(role.WorldUnits),
			"world_locks":  fromRoleWorldLocks(role.WorldLocks),
			"world_events": role.WorldEvents,
			"world_kills":  role.WorldKills,
			"updated_at":   time.Now(),
		}},
	)
	if err != nil {
		return fmt.Errorf("update role world %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}

func (r *mongoRepo) UpdateRoleGuild(ctx context.Context, roleID, guildID int64) (uint64, error) {
	var updated struct {
		GuildVersion uint64 `bson:"guild_version"`
	}
	err := r.roles.FindOneAndUpdate(ctx,
		bson.M{"role_id": roleID},
		bson.M{
			"$set": bson.M{"guild_id": guildID, "updated_at": time.Now()},
			"$inc": bson.M{"guild_version": 1},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if err != nil {
		if err == mongodrv.ErrNoDocuments {
			return 0, fmt.Errorf("role %d not found", roleID)
		}
		return 0, fmt.Errorf("update role guild %d: %w", roleID, err)
	}
	return updated.GuildVersion, nil
}
