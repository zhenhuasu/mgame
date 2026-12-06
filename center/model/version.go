package model

import "time"

// ClientVersion 按平台/渠道维护的当前客户端版本配置。
type ClientVersion struct {
	ID          string    `bson:"_id" json:"id"`
	Platform    string    `bson:"platform" json:"platform"`
	Channel     string    `bson:"channel" json:"channel"`
	Version     string    `bson:"version" json:"version"`
	MinVersion  string    `bson:"min_version" json:"min_version"`
	ForceUpdate bool      `bson:"force_update" json:"force_update"`
	DownloadURL string    `bson:"download_url" json:"download_url"`
	Notes       string    `bson:"notes" json:"notes"`
	Enabled     bool      `bson:"enabled" json:"enabled"`
	PublishedAt time.Time `bson:"published_at" json:"published_at"`
	UpdatedBy   string    `bson:"updated_by,omitempty" json:"updated_by,omitempty"`
	CreatedAt   time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt   time.Time `bson:"updated_at" json:"updated_at"`
}
