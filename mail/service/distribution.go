package service

import (
	"context"
	"time"

	"github.com/zhenhuasu/mgame/mail/model"
)

const distributionRetry = 5 * time.Second

// RunDistribution 全服邮件后台分发：启动即续传未完成任务，之后按信号/定时轮询。
func (m *MailManager) RunDistribution(ctx context.Context) {
	m.processJobs(ctx)
	ticker := time.NewTicker(distributionRetry)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
			m.processJobs(ctx)
		case <-ticker.C:
			m.processJobs(ctx)
		}
	}
}

func (m *MailManager) processJobs(ctx context.Context) {
	jobs, err := m.repo.PendingJobs(ctx)
	if err != nil {
		distributionErrors.Inc()
		log.Warnf("mail pending jobs: %v", err)
		return
	}
	for i := range jobs {
		if ctx.Err() != nil {
			return
		}
		if err := m.processJob(ctx, &jobs[i]); err != nil {
			distributionErrors.Inc()
			log.Warnf("mail job %s: %v", jobs[i].JobID, err)
			_ = m.repo.FailJob(context.Background(), jobs[i].JobID, err.Error())
		}
	}
}

func (m *MailManager) processJob(ctx context.Context, job *model.Job) error {
	now := time.Now()
	if job.ExpireAt != nil && !job.ExpireAt.After(now) {
		return m.repo.FinishJob(ctx, job.JobID)
	}

	last := job.LastRoleID
	recipients := job.Recipients
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		ids, err := m.repo.EnumerateRoles(ctx, last, m.cfg.BatchSize)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			log.Infof("mail job done job=%s mail=%d recipients=%d", job.JobID, job.MailID, recipients)
			return m.repo.FinishJob(ctx, job.JobID)
		}

		template := jobMail(job)
		mails := make([]model.Mail, 0, len(ids))
		for _, roleID := range ids {
			mail := template
			mail.RoleID = roleID
			mails = append(mails, mail)
		}
		inserted, err := m.repo.InsertMails(ctx, mails)
		if err != nil {
			return err
		}
		distributionBatches.Inc()
		distributionRecipients.Add(float64(inserted))
		recipients += int64(inserted)
		last = ids[len(ids)-1]
		if err := m.repo.UpdateJobProgress(ctx, job.JobID, last, recipients); err != nil {
			return err
		}
		if inserted > 0 {
			m.push(ids, &mails[0])
		}
		if len(ids) < m.cfg.BatchSize {
			log.Infof("mail job done job=%s mail=%d recipients=%d", job.JobID, job.MailID, recipients)
			return m.repo.FinishJob(ctx, job.JobID)
		}
		if m.cfg.BatchInterval > 0 {
			timer := time.NewTimer(m.cfg.BatchInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
}

func jobMail(job *model.Job) model.Mail {
	return model.Mail{
		MailID: job.MailID, Type: job.Type, Title: job.Title, Content: job.Content,
		SenderName: job.SenderName, SenderRoleID: job.SenderRoleID,
		Attachments: job.Attachments, CreatedAt: job.CreatedAt, ExpireAt: job.ExpireAt,
	}
}
