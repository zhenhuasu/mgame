package handler

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	mailSends = metrics.NewCounterVec(
		"mgame_mail_sent_total",
		"Total number of mail send requests.",
		"scope", "result",
	)
	mailLists = metrics.NewCounterVec(
		"mgame_mail_list_total",
		"Total number of mailbox list.md requests.",
		"result",
	)
	mailDetails = metrics.NewCounterVec(
		"mgame_mail_detail_total",
		"Total number of mail detail requests.",
		"result",
	)
	mailReads = metrics.NewCounterVec(
		"mgame_mail_read_total",
		"Total number of mail read requests.",
		"result",
	)
	mailClaims = metrics.NewCounterVec(
		"mgame_mail_claim_total",
		"Total number of mail attachment claims.",
		"result",
	)
	mailUnclaims = metrics.NewCounterVec(
		"mgame_mail_unclaim_total",
		"Total number of mail unclaim compensations.",
		"result",
	)
)

func mailResult(err error) string {
	if err != nil {
		return "failed"
	}
	return "ok"
}
