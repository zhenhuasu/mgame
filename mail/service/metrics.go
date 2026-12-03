package service

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	distributionBatches = metrics.NewCounter(
		"mgame_mail_distribution_batches_total",
		"Total number of all-server mail distribution batches.",
	)
	distributionRecipients = metrics.NewCounter(
		"mgame_mail_distribution_recipients_total",
		"Total number of all-server mail recipients.",
	)
	distributionErrors = metrics.NewCounter(
		"mgame_mail_distribution_errors_total",
		"Total number of all-server mail distribution errors.",
	)
)
