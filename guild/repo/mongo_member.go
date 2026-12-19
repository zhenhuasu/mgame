package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/guild/model"
)

// Join 直接加入（仅 open 模式）：单文档条件更新同时校验模式、容量与唯一归属。
func (r *mongoRepo) Join(ctx context.Context, guildID int64, member model.GuildMember, maxMembers int) (*model.Guild, error) {
	return r.addMember(ctx, guildID, member, maxMembers, true)
}

// AcceptInvite 接受邀请入会：不校验 join_mode，其余原子条件与 Join 一致。
func (r *mongoRepo) AcceptInvite(ctx context.Context, guildID int64, member model.GuildMember, maxMembers int) (*model.Guild, error) {
	return r.addMember(ctx, guildID, member, maxMembers, false)
}

func (r *mongoRepo) addMember(ctx context.Context, guildID int64, member model.GuildMember, maxMembers int, requireOpen bool) (*model.Guild, error) {
	now := time.Now()
	member.GuildID = guildID
	member.Position = model.PositionMember
	member.JoinedAt = now
	filter := bson.M{
		"guild_id":        guildID,
		"member_count":    bson.M{"$lt": maxMembers},
		"members.role_id": bson.M{"$ne": member.RoleID},
	}
	if requireOpen {
		filter["join_mode"] = model.JoinOpen
	}
	update := bson.M{
		"$push": bson.M{"members": toMemberDoc(member)},
		"$inc":  bson.M{"member_count": 1},
		"$set":  bson.M{"updated_at": now},
	}
	doc, ok, err := r.updateGuildReturning(ctx, filter, update)
	if err != nil {
		if dbmongo.IsDuplicate(err) {
			return nil, ErrAlreadyInGuild
		}
		return nil, err
	}
	if ok {
		g := toGuild(*doc)
		return &g, nil
	}
	return nil, r.diagnoseAddMember(ctx, guildID, member.RoleID, maxMembers, requireOpen)
}

// diagnoseAddMember 加入未命中时按旧语义区分错误：模式关闭 → 已入会 → 已满。
func (r *mongoRepo) diagnoseAddMember(ctx context.Context, guildID, roleID int64, maxMembers int, requireOpen bool) error {
	g, ok, err := r.Get(ctx, guildID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrGuildNotFound
	}
	if requireOpen && g.JoinMode != model.JoinOpen {
		return ErrJoinClosed
	}
	if _, ok := findMember(g, roleID); ok {
		return ErrAlreadyInGuild
	}
	if int(g.MemberCount) >= maxMembers {
		return ErrGuildFull
	}
	return fmt.Errorf("%w: join condition not matched", ErrInvalidArgument)
}

// Leave 退出公会：单文档 $pull + $inc，过滤条件排除会长。
func (r *mongoRepo) Leave(ctx context.Context, guildID, roleID int64) (*model.Guild, error) {
	now := time.Now()
	filter := bson.M{
		"guild_id":     guildID,
		"member_count": bson.M{"$gt": 0},
		"members": bson.M{"$elemMatch": bson.M{
			"role_id":  roleID,
			"position": bson.M{"$ne": model.PositionLeader},
		}},
	}
	update := bson.M{
		"$pull": bson.M{"members": bson.M{"role_id": roleID}},
		"$inc":  bson.M{"member_count": -1},
		"$set":  bson.M{"updated_at": now},
	}
	doc, ok, err := r.updateGuildReturning(ctx, filter, update)
	if err != nil {
		return nil, err
	}
	if ok {
		g := toGuild(*doc)
		return &g, nil
	}
	g, exists, err := r.Get(ctx, guildID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotInGuild
	}
	mb, ok := findMember(g, roleID)
	if !ok {
		return nil, ErrNotInGuild
	}
	if mb.Position == model.PositionLeader {
		return nil, ErrLeaderCannotLeave
	}
	return nil, fmt.Errorf("%w: leave condition not matched", ErrInvalidArgument)
}

// Kick 踢人：操作者职位、目标存在/非会长、副会长仅能踢普通成员与删除在同一过滤器原子校验。
func (r *mongoRepo) Kick(ctx context.Context, guildID, actorRoleID, targetRoleID int64) (*model.Guild, error) {
	now := time.Now()
	filter := bson.M{
		"guild_id":     guildID,
		"member_count": bson.M{"$gt": 0},
		"$and": []bson.M{
			{"members": bson.M{"$elemMatch": bson.M{
				"role_id":  actorRoleID,
				"position": bson.M{"$in": []int32{model.PositionLeader, model.PositionVice}},
			}}},
			{"members": bson.M{"$elemMatch": bson.M{
				"role_id":  targetRoleID,
				"position": bson.M{"$ne": model.PositionLeader},
			}}},
			{"$or": []bson.M{
				{"members": bson.M{"$elemMatch": bson.M{
					"role_id":  actorRoleID,
					"position": model.PositionLeader,
				}}},
				{"members": bson.M{"$elemMatch": bson.M{
					"role_id":  targetRoleID,
					"position": model.PositionMember,
				}}},
			}},
		},
	}
	update := bson.M{
		"$pull": bson.M{"members": bson.M{"role_id": targetRoleID}},
		"$inc":  bson.M{"member_count": -1},
		"$set":  bson.M{"updated_at": now},
	}
	doc, ok, err := r.updateGuildReturning(ctx, filter, update)
	if err != nil {
		return nil, err
	}
	if ok {
		g := toGuild(*doc)
		return &g, nil
	}
	return nil, r.diagnoseKick(ctx, guildID, actorRoleID, targetRoleID)
}

func (r *mongoRepo) diagnoseKick(ctx context.Context, guildID, actorRoleID, targetRoleID int64) error {
	g, ok, err := r.Get(ctx, guildID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrGuildNotFound
	}
	op, ok := findMember(g, actorRoleID)
	if !ok {
		return ErrNotInGuild
	}
	if op.Position != model.PositionLeader && op.Position != model.PositionVice {
		return ErrNoPermission
	}
	tgt, ok := findMember(g, targetRoleID)
	if !ok {
		return ErrNotInGuild
	}
	if tgt.Position == model.PositionLeader {
		return ErrNoPermission
	}
	if op.Position == model.PositionVice && tgt.Position != model.PositionMember {
		return ErrNoPermission
	}
	if g.MemberCount <= 0 {
		return fmt.Errorf("%w: kick member_count invalid", ErrInvalidArgument)
	}
	return ErrNoPermission
}

// Transfer 转让会长：一次更新同时切换 leader_role_id 与双方职位，任意一方不满足都不生效。
func (r *mongoRepo) Transfer(ctx context.Context, guildID, fromRoleID, toRoleID int64) (*model.Guild, error) {
	if fromRoleID == toRoleID {
		return nil, fmt.Errorf("%w: cannot transfer to yourself", ErrInvalidArgument)
	}
	now := time.Now()
	filter := bson.M{
		"guild_id": guildID,
		"$and": []bson.M{
			{"members": bson.M{"$elemMatch": bson.M{
				"role_id":  fromRoleID,
				"position": model.PositionLeader,
			}}},
			{"members": bson.M{"$elemMatch": bson.M{
				"role_id": toRoleID,
			}}},
		},
	}
	update := bson.M{
		"$set": bson.M{
			"leader_role_id":          toRoleID,
			"members.$[old].position": model.PositionMember,
			"members.$[tgt].position": model.PositionLeader,
			"updated_at":              now,
		},
	}
	doc, ok, err := r.updateGuildReturning(ctx, filter, update,
		options.FindOneAndUpdate().
			SetReturnDocument(options.After).
			SetArrayFilters([]any{
				bson.M{"old.role_id": fromRoleID},
				bson.M{"tgt.role_id": toRoleID},
			}))
	if err != nil {
		return nil, err
	}
	if ok {
		g := toGuild(*doc)
		return &g, nil
	}
	return nil, r.diagnoseTransfer(ctx, guildID, fromRoleID, toRoleID)
}

func (r *mongoRepo) diagnoseTransfer(ctx context.Context, guildID, fromRoleID, toRoleID int64) error {
	g, ok, err := r.Get(ctx, guildID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrGuildNotFound
	}
	actor, ok := findMember(g, fromRoleID)
	if !ok {
		return ErrNotInGuild
	}
	if actor.Position != model.PositionLeader {
		return ErrNoPermission
	}
	if _, ok := findMember(g, toRoleID); !ok {
		return ErrNotInGuild
	}
	return fmt.Errorf("%w: transfer condition not matched", ErrInvalidArgument)
}

// Disband 原子删除公会聚合并返回删除前快照；内嵌成员随公会一起消失，不再有孤儿成员。
func (r *mongoRepo) Disband(ctx context.Context, guildID, actorRoleID int64) (*model.Guild, error) {
	filter := bson.M{
		"guild_id": guildID,
		"members": bson.M{"$elemMatch": bson.M{
			"role_id":  actorRoleID,
			"position": model.PositionLeader,
		}},
	}
	var doc guildDoc
	err := r.guilds.FindOneAndDelete(ctx, filter).Decode(&doc)
	if err == nil {
		g := toGuild(doc)
		return &g, nil
	}
	if err != mongodrv.ErrNoDocuments {
		return nil, fmt.Errorf("mongo %s: disband: %w", colGuilds, err)
	}
	g, ok, gerr := r.Get(ctx, guildID)
	if gerr != nil {
		return nil, gerr
	}
	if !ok {
		return nil, ErrGuildNotFound
	}
	mb, ok := findMember(g, actorRoleID)
	if !ok {
		return nil, ErrNotInGuild
	}
	if mb.Position != model.PositionLeader {
		return nil, ErrNoPermission
	}
	return nil, fmt.Errorf("%w: disband condition not matched", ErrInvalidArgument)
}

// SetPosition 会长任免副会长/成员；仅当目标职位确实变化时原子更新并返回 changed=true。
func (r *mongoRepo) SetPosition(ctx context.Context, guildID, actorRoleID, targetRoleID int64, position int32) (*model.Guild, bool, error) {
	now := time.Now()
	filter := bson.M{
		"guild_id": guildID,
		"$and": []bson.M{
			{"members": bson.M{"$elemMatch": bson.M{
				"role_id":  actorRoleID,
				"position": model.PositionLeader,
			}}},
			{"members": bson.M{"$elemMatch": bson.M{
				"role_id":  targetRoleID,
				"position": bson.M{"$nin": []int32{model.PositionLeader, position}},
			}}},
		},
	}
	update := bson.M{
		"$set": bson.M{
			"members.$[tgt].position": position,
			"updated_at":              now,
		},
	}
	doc, ok, err := r.updateGuildReturning(ctx, filter, update,
		options.FindOneAndUpdate().
			SetReturnDocument(options.After).
			SetArrayFilters([]any{bson.M{"tgt.role_id": targetRoleID}}))
	if err != nil {
		return nil, false, err
	}
	if ok {
		g := toGuild(*doc)
		return &g, true, nil
	}
	g, exists, gerr := r.Get(ctx, guildID)
	if gerr != nil {
		return nil, false, gerr
	}
	if !exists {
		return nil, false, ErrGuildNotFound
	}
	actor, ok := findMember(g, actorRoleID)
	if !ok {
		return nil, false, ErrNotInGuild
	}
	if actor.Position != model.PositionLeader {
		return nil, false, ErrNoPermission
	}
	tgt, ok := findMember(g, targetRoleID)
	if !ok {
		return nil, false, ErrNotInGuild
	}
	if tgt.Position == model.PositionLeader {
		return nil, false, fmt.Errorf("%w: cannot change leader position", ErrInvalidArgument)
	}
	if tgt.Position == position {
		return g, false, nil
	}
	return nil, false, fmt.Errorf("%w: position condition not matched", ErrInvalidArgument)
}

// updateGuildReturning 执行 FindOneAndUpdate 并返回更新后的聚合；未命中返回 (nil,false,nil)。
func (r *mongoRepo) updateGuildReturning(ctx context.Context, filter, update any, opts ...options.Lister[options.FindOneAndUpdateOptions]) (*guildDoc, bool, error) {
	if len(opts) == 0 {
		opts = []options.Lister[options.FindOneAndUpdateOptions]{
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		}
	}
	var doc guildDoc
	err := r.guilds.FindOneAndUpdate(ctx, filter, update, opts...).Decode(&doc)
	if err == nil {
		return &doc, true, nil
	}
	if err == mongodrv.ErrNoDocuments {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("mongo %s: update guild: %w", colGuilds, err)
}
