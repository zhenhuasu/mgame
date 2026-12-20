package handler

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	worldRegisters = metrics.NewCounterVec(
		"mgame_world_register_total",
		"Total number of world service registration attempts.",
		"result",
	)
	worldSyncs = metrics.NewCounterVec(
		"mgame_world_sync_total",
		"Total number of world city sync requests.",
		"result",
	)
	worldViewports = metrics.NewCounterVec(
		"mgame_world_viewport_total",
		"Total number of world viewport requests.",
		"result",
	)
	worldTileDetails = metrics.NewCounterVec(
		"mgame_world_tile_detail_total",
		"Total number of world tile detail requests.",
		"result",
	)
	worldChunksServed = metrics.NewCounter(
		"mgame_world_chunks_served_total",
		"Total number of chunks returned in viewport responses.",
	)
	// 集结操作按 op/result 计数，标签固定低基数。
	worldRallyOps = metrics.NewCounterVec(
		"mgame_world_rally_total",
		"Total number of world rally operations.",
		"op",
		"result",
	)
)

// recordRallyOp 统一记录集结接口成功/失败次数。
func recordRallyOp(op string, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	worldRallyOps.WithLabelValues(op, result).Inc()
}
