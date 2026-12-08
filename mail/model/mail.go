// Package model 邮件领域数据结构（Mongo 文档 + 进程内传递共用）。
package model

import "time"

// MailType 邮件来源
type MailType int32

const (
	MailTypeSystem   MailType = 0
	MailTypeActivity MailType = 1
	MailTypeGM       MailType = 2
	MailTypePlayer   MailType = 3
)

// AttachmentType 附件类别
type AttachmentType int32

const (
	AttachmentNone     AttachmentType = 0
	AttachmentItem     AttachmentType = 1
	AttachmentCurrency AttachmentType = 2
)

// Attachment 邮件附件（道具/货币）
type Attachment struct {
	Type  AttachmentType `bson:"type"`
	ID    int64          `bson:"id"`
	Count int64          `bson:"count"`
}

// Mail 收件人邮箱中的一封邮件（mailboxes 集合，role_id + mail_id 唯一）
type Mail struct {
	MailID       int64        `bson:"mail_id"`
	RoleID       int64        `bson:"role_id"`
	Type         MailType     `bson:"type"`
	Title        string       `bson:"title"`
	Content      string       `bson:"content"`
	SenderName   string       `bson:"sender_name"`
	SenderRoleID int64        `bson:"sender_role_id,omitempty"`
	Attachments  []Attachment `bson:"attachments,omitempty"`
	CreatedAt    time.Time    `bson:"created_at"`
	ExpireAt     *time.Time   `bson:"expire_at,omitempty"`
	Read         bool         `bson:"read"`
	Claimed      bool         `bson:"claimed"`
	ClaimedAt    *time.Time   `bson:"claimed_at,omitempty"`
	ClaimToken   string       `bson:"claim_token,omitempty"`
	// IdempotencyKey 定向发送幂等键（如 pay:<order_id>），(role_id,key) 唯一
	IdempotencyKey string `bson:"idempotency_key,omitempty"`
}

// Expired 是否已过期
func (m *Mail) Expired(now time.Time) bool {
	return m.ExpireAt != nil && !m.ExpireAt.After(now)
}

// SendInput 统一发送入口输入
type SendInput struct {
	Type           MailType
	Title          string
	Content        string
	SenderName     string
	SenderRoleID   int64
	Attachments    []Attachment
	ExpireAt       *time.Time
	RoleIDs        []int64
	All            bool
	IdempotencyKey string
}

// JobStatus 全服分发任务状态
type JobStatus int32

const (
	JobPending JobStatus = 0
	JobRunning JobStatus = 1
	JobDone    JobStatus = 2
	JobFailed  JobStatus = 3
)

// Job 全服邮件分发任务（可断点续传）
type Job struct {
	JobID          string       `bson:"_id"`
	MailID         int64        `bson:"mail_id"`
	Type           MailType     `bson:"type"`
	Title          string       `bson:"title"`
	Content        string       `bson:"content"`
	SenderName     string       `bson:"sender_name"`
	SenderRoleID   int64        `bson:"sender_role_id,omitempty"`
	Attachments    []Attachment `bson:"attachments,omitempty"`
	CreatedAt      time.Time    `bson:"created_at"`
	ExpireAt       *time.Time   `bson:"expire_at,omitempty"`
	Status         JobStatus    `bson:"status"`
	LastRoleID     int64        `bson:"last_role_id"`
	Recipients     int64        `bson:"recipients"`
	LastError      string       `bson:"last_error,omitempty"`
	UpdatedAt      time.Time    `bson:"updated_at"`
	IdempotencyKey string       `bson:"idempotency_key,omitempty"`
}

// ListInput 收件箱查询
type ListInput struct {
	Offset     int
	Limit      int
	OnlyUnread bool
}

// ListResult 收件箱结果
type ListResult struct {
	Mails  []Mail
	Total  int64
	Unread int64
}

// ClaimResult 领取结果
type ClaimResult struct {
	Mail  Mail
	Token string
}
