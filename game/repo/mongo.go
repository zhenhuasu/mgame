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

// EnsureIndexes 唯一索引：users.account / roles.role_id / roles.name（角色名全局唯一）
func (r *mongoRepo) EnsureIndexes(ctx context.Context) error {
	// 清理旧的同账号唯一索引（不存在时忽略）
	if err := dbmongo.DropIfExists(ctx, r.roles, "roles_account_name_uq"); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.users, mongo.IndexModel{
		Keys:    bson.D{{Key: "account", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("users_account_uq"),
	}); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.roles, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "role_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("roles_role_id_uq"),
		},
		{
			Keys:    bson.D{{Key: "name", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("roles_name_uq"),
		},
	}...)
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

// LoadRoles 读取账号下角色基本信息（登录回包用）
func (r *mongoRepo) LoadRoles(ctx context.Context, account string) ([]model.Role, error) {
	docs, err := dbmongo.Find[roleDoc](ctx, r.roles, bson.M{"account": account},
		options.Find().SetSort(bson.D{{Key: "role_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]model.Role, 0, len(docs))
	for _, rd := range docs {
		out = append(out, model.Role{
			ID: rd.RoleID, Account: rd.Account, Name: rd.Name, Level: rd.Level,
			Avatar: rd.Avatar, Exp: rd.Exp, Power: rd.Power,
		})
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
		Avatar: doc.Avatar, Exp: doc.Exp, Power: doc.Power, GuildID: doc.GuildID,
		Tasks:      toRoleTasks(doc.Tasks),
		Items:      toRoleItems(doc.Items),
		Currencies: toRoleCurrencies(doc.Currencies),
		Activities: toRoleActivities(doc.Activities),
	}, true, nil
}

// toRoleItems 文档 → 领域模型（nil 保持 nil）
func toRoleItems(docs []roleItemDoc) []model.RoleItem {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleItem, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleItem{ItemID: d.ItemID, Count: d.Count})
	}
	return out
}

// toRoleCurrencies 文档 → 领域模型（nil 保持 nil）
func toRoleCurrencies(docs []roleCurrencyDoc) []model.RoleCurrency {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleCurrency, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleCurrency{CurrencyID: d.CurrencyID, Count: d.Count})
	}
	return out
}

// toRoleActivities 文档 → 领域模型（nil 保持 nil）
func toRoleActivities(docs []roleActivityDoc) []model.RoleActivity {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleActivity, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleActivity{
			ActivityID: d.ActivityID, RoundStart: d.RoundStart, Progress: d.Progress,
			Claimed: d.Claimed, LastLoginDate: d.LastLoginDate,
		})
	}
	return out
}

// toRoleTasks 文档 → 领域模型（nil 保持 nil）
func toRoleTasks(docs []roleTaskDoc) []model.RoleTask {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleTask, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleTask{
			TaskID: d.TaskID, Progress: d.Progress, Status: model.TaskStatus(d.Status),
		})
	}
	return out
}

// LoadRoleByName 按角色名（全局唯一）读取角色
func (r *mongoRepo) LoadRoleByName(ctx context.Context, name string) (*model.Role, bool, error) {
	doc, ok, err := dbmongo.Get[roleDoc](ctx, r.roles, bson.M{"name": name})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &model.Role{
		ID: doc.RoleID, Account: doc.Account, Name: doc.Name, Level: doc.Level,
		Avatar: doc.Avatar, Exp: doc.Exp, Power: doc.Power,
	}, true, nil
}

// CreateRole 插入角色（不写 users，角色归属由 roles.account 表达）；
// 唯一索引冲突映射为 ErrRoleNameExists
func (r *mongoRepo) CreateRole(ctx context.Context, role *model.Role) error {
	err := dbmongo.Insert(ctx, r.roles, roleDoc{
		RoleID:    role.ID,
		Account:   role.Account,
		Name:      role.Name,
		Level:     role.Level,
		Avatar:    role.Avatar,
		Exp:       role.Exp,
		Power:     role.Power,
		GuildID:   role.GuildID,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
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

// UpdateRoleGuild 仅更新 guild_id（按 role_id，不要求角色在线/加载）
func (r *mongoRepo) UpdateRoleGuild(ctx context.Context, roleID, guildID int64) error {
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": roleID},
		bson.M{"$set": bson.M{"guild_id": guildID, "updated_at": time.Now()}},
	)
	if err != nil {
		return fmt.Errorf("update role guild %d: %w", roleID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", roleID)
	}
	return nil
}

// UpdateRoleInventory 仅更新内嵌道具与货币（不触碰成长/任务字段）
func (r *mongoRepo) UpdateRoleInventory(ctx context.Context, role *model.Role) error {
	items := make([]roleItemDoc, 0, len(role.Items))
	for _, it := range role.Items {
		items = append(items, roleItemDoc{ItemID: it.ItemID, Count: it.Count})
	}
	currencies := make([]roleCurrencyDoc, 0, len(role.Currencies))
	for _, c := range role.Currencies {
		currencies = append(currencies, roleCurrencyDoc{CurrencyID: c.CurrencyID, Count: c.Count})
	}
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{
			"items":      items,
			"currencies": currencies,
			"updated_at": time.Now(),
		}},
	)
	if err != nil {
		return fmt.Errorf("update role inventory %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}

// UpdateRoleActivities 仅更新内嵌活动进度（不触碰成长/任务/库存字段）
func (r *mongoRepo) UpdateRoleActivities(ctx context.Context, role *model.Role) error {
	activities := make([]roleActivityDoc, 0, len(role.Activities))
	for _, a := range role.Activities {
		activities = append(activities, roleActivityDoc{
			ActivityID: a.ActivityID, RoundStart: a.RoundStart, Progress: a.Progress,
			Claimed: a.Claimed, LastLoginDate: a.LastLoginDate,
		})
	}
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{"activities": activities, "updated_at": time.Now()}},
	)
	if err != nil {
		return fmt.Errorf("update role activities %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}

// UpdateRoleTasks 仅更新内嵌任务进度（不触碰成长字段）
func (r *mongoRepo) UpdateRoleTasks(ctx context.Context, role *model.Role) error {
	tasks := make([]roleTaskDoc, 0, len(role.Tasks))
	for _, t := range role.Tasks {
		tasks = append(tasks, roleTaskDoc{
			TaskID: t.TaskID, Progress: t.Progress, Status: int32(t.Status),
		})
	}
	res, err := dbmongo.UpdateOne(ctx, r.roles,
		bson.M{"role_id": role.ID, "account": role.Account},
		bson.M{"$set": bson.M{"tasks": tasks, "updated_at": time.Now()}},
	)
	if err != nil {
		return fmt.Errorf("update role tasks %q#%d: %w", role.Account, role.ID, err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("role %d not found", role.ID)
	}
	return nil
}
