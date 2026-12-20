package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/game/model"
)

const (
	colUsers = "users"
	colRoles = "roles"
)

// userDoc users 集合文档：只存账号信息，不存角色（角色归属由 roles.account 反查）
type userDoc struct {
	Account   string    `bson:"account"`
	UID       int64     `bson:"uid"`
	IP        string    `bson:"ip"`
	Version   string    `bson:"version"`
	CreatedAt time.Time `bson:"created_at"`
	UpdatedAt time.Time `bson:"updated_at"`
}

// roleDoc roles 集合文档（role_id 全局唯一，name 全局唯一）
type roleDoc struct {
	RoleID       int64              `bson:"role_id"`
	Account      string             `bson:"account"`
	Name         string             `bson:"name"`
	Level        int32              `bson:"level"`
	Avatar       string             `bson:"avatar"`
	Exp          int64              `bson:"exp"`
	Power        int64              `bson:"power"`
	GuildID      int64              `bson:"guild_id"`
	GuildVersion uint64             `bson:"guild_version,omitempty"`
	Tasks        []roleTaskDoc      `bson:"tasks,omitempty"`
	Items        []roleItemDoc      `bson:"items,omitempty"`
	Currencies   []roleCurrencyDoc  `bson:"currencies,omitempty"`
	Activities   []roleActivityDoc  `bson:"activities,omitempty"`
	PayOrders    []string           `bson:"pay_orders,omitempty"`
	WorldUnits   []roleWorldUnitDoc `bson:"world_units,omitempty"`
	WorldLocks   []roleWorldLockDoc `bson:"world_locks,omitempty"`
	WorldEvents  []int64            `bson:"world_events,omitempty"`
	WorldKills   int64              `bson:"world_kills,omitempty"`
	CreatedAt    time.Time          `bson:"created_at"`
	UpdatedAt    time.Time          `bson:"updated_at"`
}

// roleTaskDoc 角色任务进度（内嵌 roles.tasks）
type roleTaskDoc struct {
	TaskID   int64 `bson:"task_id"`
	Progress int64 `bson:"progress"`
	Status   int32 `bson:"status"`
}

// roleItemDoc 角色道具（内嵌 roles.items）
type roleItemDoc struct {
	ItemID int64 `bson:"item_id"`
	Count  int64 `bson:"count"`
}

// roleCurrencyDoc 角色货币（内嵌 roles.currencies）
type roleCurrencyDoc struct {
	CurrencyID int64 `bson:"currency_id"`
	Count      int64 `bson:"count"`
}

// roleActivityDoc 角色活动进度（内嵌 roles.activities）
type roleActivityDoc struct {
	ActivityID    int64  `bson:"activity_id"`
	RoundStart    int64  `bson:"round_start,omitempty"`
	Progress      int64  `bson:"progress"`
	Claimed       bool   `bson:"claimed"`
	LastLoginDate string `bson:"last_login_date,omitempty"`
}

type roleWorldUnitDoc struct {
	UnitID int64 `bson:"unit_id"`
	Count  int64 `bson:"count"`
	Locked int64 `bson:"locked,omitempty"`
}

type roleWorldLockDoc struct {
	ClientSeq int64              `bson:"client_seq"`
	LockID    string             `bson:"lock_id,omitempty"`
	RallyID   int64              `bson:"rally_id,omitempty"`
	Units     []roleWorldUnitDoc `bson:"units,omitempty"`
}

// roleIDDoc 仅取角色 ID 的投影
type roleIDDoc struct {
	RoleID int64 `bson:"role_id"`
}

// mongoRepo Mongo 实现
type mongoRepo struct {
	users *mongo.Collection
	roles *mongo.Collection
}

// NewMongo 创建 Mongo 仓储；db 为业务数据库
func NewMongo(db *mongo.Database) UserRepo {
	return &mongoRepo{users: db.Collection(colUsers), roles: db.Collection(colRoles)}
}

// LoginWithRoles 幂等 upsert 账号文档，随后读取用户与角色基本信息。
func (r *mongoRepo) LoginWithRoles(ctx context.Context, account string, uid int64, ip, version string) (*model.User, []model.Role, error) {
	now := time.Now()
	set := bson.M{"uid": uid, "updated_at": now}
	if ip != "" {
		set["ip"] = ip
	}
	if version != "" {
		set["version"] = version
	}
	if _, err := dbmongo.Upsert(ctx, r.users,
		bson.M{"account": account},
		bson.M{"$set": set, "$setOnInsert": bson.M{"created_at": now}},
	); err != nil {
		return nil, nil, fmt.Errorf("upsert user %q: %w", account, err)
	}
	doc, ok, err := r.loadUserDoc(ctx, account)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, fmt.Errorf("user %q missing after upsert", account)
	}
	roles, err := r.LoadRoles(ctx, account)
	if err != nil {
		return nil, nil, err
	}
	return toUser(doc, roleIDs(roles)), roles, nil
}

// Load 读 user 文档，并按 account 查 roles 派生 RoleIDs（升序）
func (r *mongoRepo) Load(ctx context.Context, account string) (*model.User, bool, error) {
	doc, ok, err := r.loadUserDoc(ctx, account)
	if err != nil || !ok {
		return nil, ok, err
	}
	ids, err := r.loadRoleIDs(ctx, account)
	if err != nil {
		return nil, false, err
	}
	return toUser(doc, ids), true, nil
}

func (r *mongoRepo) loadUserDoc(ctx context.Context, account string) (userDoc, bool, error) {
	return dbmongo.Get[userDoc](ctx, r.users, bson.M{"account": account})
}

func (r *mongoRepo) loadRoleIDs(ctx context.Context, account string) ([]int64, error) {
	ids, err := dbmongo.Find[roleIDDoc](ctx, r.roles, bson.M{"account": account},
		options.Find().
			SetProjection(bson.M{"role_id": 1}).
			SetSort(bson.D{{Key: "role_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.RoleID)
	}
	return out, nil
}

func roleIDs(roles []model.Role) []int64 {
	out := make([]int64, 0, len(roles))
	for _, role := range roles {
		out = append(out, role.ID)
	}
	return out
}

func toUser(doc userDoc, ids []int64) *model.User {
	return &model.User{
		Account: doc.Account,
		UID:     doc.UID,
		IP:      doc.IP,
		Version: doc.Version,
		RoleIDs: ids,
	}
}
