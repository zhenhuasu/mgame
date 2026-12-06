package model

import "time"

// HotUpdate 按平台/渠道维护的客户端热更资源。
type HotUpdate struct {
	ID          string    `bson:"_id" json:"id"`
	Platform    string    `bson:"platform" json:"platform"`
	Channel     string    `bson:"channel" json:"channel"`
	Version     string    `bson:"version" json:"version"`
	MinVersion  string    `bson:"min_version" json:"min_version"`
	URL         string    `bson:"url" json:"url"`
	MD5         string    `bson:"md5" json:"md5"`
	Size        int64     `bson:"size" json:"size"`
	ForceUpdate bool      `bson:"force_update" json:"force_update"`
	Notes       string    `bson:"notes" json:"notes"`
	Enabled     bool      `bson:"enabled" json:"enabled"`
	UpdatedBy   string    `bson:"updated_by,omitempty" json:"updated_by,omitempty"`
	CreatedAt   time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt   time.Time `bson:"updated_at" json:"updated_at"`
}
