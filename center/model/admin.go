// Package model 中心服领域结构（Mongo 持久化与 HTTP JSON 共用）。
package model

import "time"

// 管理员角色（V1 仅区分超级管理员，预留扩展）。
const (
	AdminRoleSuper = "super"
	AdminRoleAdmin = "admin"
)

// Admin 后台管理员账号。
type Admin struct {
	ID           string     `bson:"_id" json:"id"`
	Username     string     `bson:"username" json:"username"`
	PasswordHash string     `bson:"password_hash" json:"-"`
	Role         string     `bson:"role" json:"role"`
	Enabled      bool       `bson:"enabled" json:"enabled"`
	LastLoginAt  *time.Time `bson:"last_login_at,omitempty" json:"last_login_at,omitempty"`
	CreatedAt    time.Time  `bson:"created_at" json:"created_at"`
	UpdatedAt    time.Time  `bson:"updated_at" json:"updated_at"`
}
