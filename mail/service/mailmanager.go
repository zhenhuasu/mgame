// Package service 邮件业务逻辑：发送校验、收件箱、已读、附件领取与全服分发。
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/mail/model"
	"github.com/zhenhuasu/mgame/mail/repo"
)

var log = logx.New("mail.service")

// 邮件业务错误
var (
	ErrTitleRequired   = errors.New("mail title required")
	ErrTitleTooLong    = errors.New("mail title too long")
	ErrContentTooLong  = errors.New("mail content too long")
	ErrTooManyAttach   = errors.New("too many mail attachments")
	ErrBadAttachment   = errors.New("invalid mail attachment")
	ErrNoRecipients    = errors.New("mail recipients required")
	ErrMixedRecipients = errors.New("mail all and role_ids are mutually exclusive")
	ErrExpired         = errors.New("mail expired")
	ErrUnclaimToken    = errors.New("mail claim token mismatch")
)

// Notifier 新邮件推送（handler 实现）
type Notifier interface {
	Push(roleIDs []int64, mail *model.Mail)
}

// Config 邮件业务参数
type Config struct {
	MaxTitleLen       int
	MaxContentLen     int
	MaxAttachments    int
	DefaultPageSize   int
	MaxPageSize       int
	DefaultExpireDays int
	BatchSize         int
	BatchInterval     time.Duration
}

// SendResult 发送结果
type SendResult struct {
	MailID     int64
	Queued     bool
	Recipients int
}

// MailManager 邮件管理器（事件串行 + 后台分发 worker）
type MailManager struct {
	repo     repo.MailRepo
	cfg      Config
	notifier Notifier
	wake     chan struct{}
}

// NewMailManager 创建邮件管理器
func NewMailManager(r repo.MailRepo, cfg Config) *MailManager {
	return &MailManager{repo: r, cfg: cfg, wake: make(chan struct{}, 1)}
}

// SetNotifier 注入新邮件推送器
func (m *MailManager) SetNotifier(n Notifier) { m.notifier = n }

// Send 统一发送入口：定向同步写入，全服创建异步任务
func (m *MailManager) Send(ctx context.Context, in model.SendInput) (*SendResult, error) {
	if err := m.validateSend(&in); err != nil {
		return nil, err
	}
	mailID, err := m.repo.NextMailID(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	expireAt := m.expireAt(in.ExpireAt, now)

	if in.All {
		job := &model.Job{
			JobID: fmt.Sprintf("mail-%d", mailID), MailID: mailID,
			Type: in.Type, Title: in.Title, Content: in.Content,
			SenderName: in.SenderName, SenderRoleID: in.SenderRoleID,
			Attachments: in.Attachments, CreatedAt: now, ExpireAt: expireAt,
			Status: model.JobPending, UpdatedAt: now,
		}
		if err := m.repo.CreateJob(ctx, job); err != nil {
			return nil, err
		}
		m.signal()
		log.Infof("mail queued all mail_id=%d title=%q", mailID, in.Title)
		return &SendResult{MailID: mailID, Queued: true}, nil
	}

	roles := dedupeRoles(in.RoleIDs)
	mails := make([]model.Mail, 0, len(roles))
	for _, roleID := range roles {
		mails = append(mails, newMail(roleID, mailID, in, now, expireAt))
	}
	inserted, err := m.repo.InsertMails(ctx, mails)
	if err != nil {
		return nil, err
	}
	if inserted > 0 {
		m.push(roles, &mails[0])
	}
	log.Infof("mail sent mail_id=%d recipients=%d title=%q", mailID, inserted, in.Title)
	return &SendResult{MailID: mailID, Recipients: inserted}, nil
}

// List 收件箱
func (m *MailManager) List(ctx context.Context, roleID int64, in model.ListInput) (*model.ListResult, error) {
	if roleID <= 0 {
		return nil, fmt.Errorf("role_id required")
	}
	if in.Limit <= 0 {
		in.Limit = m.cfg.DefaultPageSize
	}
	if in.Limit > m.cfg.MaxPageSize {
		in.Limit = m.cfg.MaxPageSize
	}
	return m.repo.List(ctx, roleID, in, time.Now())
}

// Detail 邮件详情（自动标记已读）
func (m *MailManager) Detail(ctx context.Context, roleID, mailID int64) (*model.Mail, int64, error) {
	if roleID <= 0 || mailID <= 0 {
		return nil, 0, repo.ErrMailNotFound
	}
	now := time.Now()
	mail, err := m.repo.MarkRead(ctx, roleID, mailID, now)
	if err != nil {
		return nil, 0, err
	}
	unread, err := m.repo.UnreadCount(ctx, roleID, now)
	if err != nil {
		return nil, 0, err
	}
	return mail, unread, nil
}

// Read 标记已读
func (m *MailManager) Read(ctx context.Context, roleID, mailID int64) (int64, error) {
	if roleID <= 0 || mailID <= 0 {
		return 0, repo.ErrMailNotFound
	}
	now := time.Now()
	if _, err := m.repo.MarkRead(ctx, roleID, mailID, now); err != nil {
		return 0, err
	}
	return m.repo.UnreadCount(ctx, roleID, now)
}

// Claim 原子领取附件
func (m *MailManager) Claim(ctx context.Context, roleID, mailID int64) (*model.ClaimResult, int64, error) {
	if roleID <= 0 || mailID <= 0 {
		return nil, 0, repo.ErrMailNotFound
	}
	token, err := newToken()
	if err != nil {
		return nil, 0, err
	}
	now := time.Now()
	mail, err := m.repo.Claim(ctx, roleID, mailID, token, now)
	if err != nil {
		return nil, 0, err
	}
	unread, err := m.repo.UnreadCount(ctx, roleID, now)
	if err != nil {
		return nil, 0, err
	}
	log.Infof("mail claimed role=%d mail=%d attachments=%d", roleID, mailID, len(mail.Attachments))
	return &model.ClaimResult{Mail: *mail, Token: token}, unread, nil
}

// Unclaim 领取后发放失败时按 token 恢复
func (m *MailManager) Unclaim(ctx context.Context, roleID, mailID int64, token string) error {
	if roleID <= 0 || mailID <= 0 || token == "" {
		return ErrUnclaimToken
	}
	ok, err := m.repo.Unclaim(ctx, roleID, mailID, token, time.Now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrUnclaimToken
	}
	log.Warnf("mail unclaimed role=%d mail=%d", roleID, mailID)
	return nil
}

func (m *MailManager) validateSend(in *model.SendInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(in.Content)
	in.SenderName = strings.TrimSpace(in.SenderName)
	if in.Title == "" {
		return ErrTitleRequired
	}
	if utf8.RuneCountInString(in.Title) > m.cfg.MaxTitleLen {
		return ErrTitleTooLong
	}
	if utf8.RuneCountInString(in.Content) > m.cfg.MaxContentLen {
		return ErrContentTooLong
	}
	if in.SenderName == "" {
		in.SenderName = mailTypeName(in.Type)
	}
	if len(in.Attachments) > m.cfg.MaxAttachments {
		return ErrTooManyAttach
	}
	for _, a := range in.Attachments {
		if (a.Type != model.AttachmentItem && a.Type != model.AttachmentCurrency) || a.ID <= 0 || a.Count <= 0 {
			return ErrBadAttachment
		}
	}
	if in.All && len(in.RoleIDs) > 0 {
		return ErrMixedRecipients
	}
	if !in.All && len(dedupeRoles(in.RoleIDs)) == 0 {
		return ErrNoRecipients
	}
	return nil
}

func (m *MailManager) expireAt(req *time.Time, now time.Time) *time.Time {
	if req != nil && !req.IsZero() {
		t := *req
		return &t
	}
	if m.cfg.DefaultExpireDays <= 0 {
		return nil
	}
	t := now.Add(time.Duration(m.cfg.DefaultExpireDays) * 24 * time.Hour)
	return &t
}

func newMail(roleID, mailID int64, in model.SendInput, now time.Time, expireAt *time.Time) model.Mail {
	return model.Mail{
		MailID: mailID, RoleID: roleID, Type: in.Type, Title: in.Title,
		Content: in.Content, SenderName: in.SenderName, SenderRoleID: in.SenderRoleID,
		Attachments: in.Attachments, CreatedAt: now, ExpireAt: expireAt,
		IdempotencyKey: in.IdempotencyKey,
	}
}

func (m *MailManager) push(roleIDs []int64, mail *model.Mail) {
	if m.notifier != nil && len(roleIDs) > 0 {
		m.notifier.Push(roleIDs, mail)
	}
}

func (m *MailManager) signal() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func dedupeRoles(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func newToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("mail claim token: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

func mailTypeName(t model.MailType) string {
	switch t {
	case model.MailTypeActivity:
		return "activity"
	case model.MailTypeGM:
		return "gm"
	case model.MailTypePlayer:
		return "player"
	default:
		return "system"
	}
}
