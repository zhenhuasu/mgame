package repo

import (
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"

	coreredis "github.com/zhenhuasu/mgame/core/redis"
)

const (
	mailboxCollection = "mailboxes"
	jobCollection     = "mail_jobs"

	seqKey        = "mgame:mail:seq"
	unreadKeyFmt  = "mgame:mail:unread:%d"
	versionKeyFmt = "mgame:mail:ver:%d"
	listKeyFmt    = "mgame:mail:list.md:%d:%d:%d:%d:%t"
)

type roleIDDoc struct {
	RoleID int64 `bson:"role_id"`
}

// Repo Mongo + Redis 实现
type Repo struct {
	db              *mongodrv.Database
	boxes           *mongodrv.Collection
	jobs            *mongodrv.Collection
	roles           *mongodrv.Collection
	kv              *coreredis.Client
	cacheTTLSeconds int
}

// NewMongo 创建仓储
func NewMongo(db *mongodrv.Database, kv *coreredis.Client, cacheTTLSeconds int, rolesCollection string) *Repo {
	if rolesCollection == "" {
		rolesCollection = "roles"
	}
	return &Repo{
		db:              db,
		boxes:           db.Collection(mailboxCollection),
		jobs:            db.Collection(jobCollection),
		roles:           db.Collection(rolesCollection),
		kv:              kv,
		cacheTTLSeconds: cacheTTLSeconds,
	}
}

var _ MailRepo = (*Repo)(nil)
