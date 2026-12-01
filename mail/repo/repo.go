// Package repo 邮件持久化：Mongo 存邮箱/分发任务，Redis 存全局 ID、未读数与列表缓存。
package repo

import (
	"context"
	"errors"
	"time"

	"github.com/zhenhuasu/mgame/mail/model"
)

// 仓储错误
var (
	ErrMailNotFound = errors.New("mail not found")
	ErrMailClaimed  = errors.New("mail already claimed")
)

// MailRepo 邮件仓储
type MailRepo interface {
	EnsureIndexes(ctx context.Context) error
	// NextMailID 全局邮件 ID（Redis INCR）
	NextMailID(ctx context.Context) (int64, error)
	// InsertMails 批量写入收件箱，重复 (role_id,mail_id) 幂等忽略；返回实际新增数
	InsertMails(ctx context.Context, mails []model.Mail) (int, error)
	// List 收件箱分页（含总数与未读数）
	List(ctx context.Context, roleID int64, in model.ListInput, now time.Time) (*model.ListResult, error)
	// Get 读取邮件（不修改已读状态）；不存在/已过期返回 ErrMailNotFound
	Get(ctx context.Context, roleID, mailID int64, now time.Time) (*model.Mail, error)
	// MarkRead 标记已读并返回最新邮件
	MarkRead(ctx context.Context, roleID, mailID int64, now time.Time) (*model.Mail, error)
	// Claim 原子标记领取并返回 claim_token；已领取返回 ErrMailClaimed
	Claim(ctx context.Context, roleID, mailID int64, token string, now time.Time) (*model.Mail, error)
	// Unclaim 按 token 恢复未领取；token 不匹配返回 false
	Unclaim(ctx context.Context, roleID, mailID int64, token string, now time.Time) (bool, error)
	// UnreadCount 未读数（缓存）
	UnreadCount(ctx context.Context, roleID int64, now time.Time) (int64, error)
	// EnumerateRoles 全服收件人：按 role_id > afterRoleID 升序读取共享 roles 集合
	EnumerateRoles(ctx context.Context, afterRoleID int64, limit int) ([]int64, error)
	// CreateJob 创建全服分发任务
	CreateJob(ctx context.Context, job *model.Job) error
	// PendingJobs 未完成任务（含失败重试）
	PendingJobs(ctx context.Context) ([]model.Job, error)
	// UpdateJobProgress 更新游标与已写入数量
	UpdateJobProgress(ctx context.Context, jobID string, lastRoleID, recipients int64) error
	// FinishJob 标记任务完成
	FinishJob(ctx context.Context, jobID string) error
	// FailJob 标记任务失败（下次启动/轮询重试）
	FailJob(ctx context.Context, jobID, reason string) error
}
