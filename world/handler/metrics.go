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
)
