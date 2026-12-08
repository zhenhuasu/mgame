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
	RoleID     int64             `bson:"role_id"`
	Account    string            `bson:"account"`
	Name       string            `bson:"name"`
	Level      int32             `bson:"level"`
	Avatar     string            `bson:"avatar"`
	Exp        int64             `bson:"exp"`
	Power      int64             `bson:"power"`
	GuildID    int64             `bson:"guild_id"`
	Tasks      []roleTaskDoc     `bson:"tasks,omitempty"`
	Items      []roleItemDoc     `bson:"items,omitempty"`
	Currencies []roleCurrencyDoc `bson:"currencies,omitempty"`
	Activities []roleActivityDoc `bson:"activities,omitempty"`
	PayOrders  []string          `bson:"pay_orders,omitempty"`
	CreatedAt  time.Time         `bson:"created_at"`
	UpdatedAt  time.Time         `bson:"updated_at"`
}

// roleTaskDoc 角色任务进度（内嵌 roles.tasks）
type roleTaskDoc struct {
	TaskID   string `bson:"task_id"`
	Progress int64  `bson:"progress"`
	Status   int32  `bson:"status"`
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
	ActivityID    string `bson:"activity_id"`
	RoundStart    int64  `bson:"round_start,omitempty"`
	Progress      int64  `bson:"progress"`
	Claimed       bool   `bson:"claimed"`
	LastLoginDate string `bson:"last_login_date,omitempty"`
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

// Login 幂等 upsert 账号文档并刷新登录信息，再回读（RoleIDs 由 roles 派生）
func (r *mongoRepo) Login(ctx context.Context, account string, uid int64, ip, version string) (*model.User, error) {
	now := time.Now()
	set := bson.M{"uid": uid, "updated_at": now}
	// 最近登录信息：非空才覆盖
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
		return nil, fmt.Errorf("upsert user %q: %w", account, err)
	}
	// 读自己（mongo 实现的 Load，不经缓存装饰器）
	u, ok, err := r.Load(ctx, account)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("user %q missing after upsert", account)
	}
	return u, nil
}

// Load 读 user 文档，并按 account 查 roles 派生 RoleIDs（升序）
func (r *mongoRepo) Load(ctx context.Context, account string) (*model.User, bool, error) {
	doc, ok, err := dbmongo.Get[userDoc](ctx, r.users, bson.M{"account": account})
	if err != nil || !ok {
		return nil, ok, err
	}

	ids, err := dbmongo.Find[roleIDDoc](ctx, r.roles, bson.M{"account": account},
		options.Find().
			SetProjection(bson.M{"role_id": 1}).
			SetSort(bson.D{{Key: "role_id", Value: 1}}))
	if err != nil {
		return nil, false, err
	}

	u := &model.User{
		Account: doc.Account,
		UID:     doc.UID,
		IP:      doc.IP,
		Version: doc.Version,
		RoleIDs: make([]int64, 0, len(ids)),
	}
	for _, id := range ids {
		u.RoleIDs = append(u.RoleIDs, id.RoleID)
	}
	return u, true, nil
}
