package model

// TileID 把二维坐标压成 int64。低 32 位存 z，高 32 位存 x。
// 该编码同时用于协议、日志与 map key，避免在热路径拼字符串。
func TileID(x, z int32) int64 {
	return int64(x)<<32 | int64(uint32(z))
}

// TileCoords 从 tile_id 还原坐标。
func TileCoords(id int64) (x, z int32) {
	return int32(id >> 32), int32(uint32(id))
}

// ChunkX 返回 x 所属 chunk 的横坐标。
func ChunkX(x, chunkSize int32) int32 {
	if chunkSize <= 0 {
		return 0
	}
	return x / chunkSize
}

// ChunkY 返回 z 所属 chunk 的纵坐标。
func ChunkY(z, chunkSize int32) int32 {
	if chunkSize <= 0 {
		return 0
	}
	return z / chunkSize
}

// ChunkID 把 chunk 坐标压成 int64。
func ChunkID(cx, cy int32) int64 {
	return int64(cx)<<32 | int64(uint32(cy))
}

// ChunkCoords 从 chunk_id 还原 chunk 坐标。
func ChunkCoords(id int64) (cx, cy int32) {
	return int32(id >> 32), int32(uint32(id))
}

// TileChunkID 返回坐标所属 chunk 的 ID。
func TileChunkID(x, z, chunkSize int32) int64 {
	return ChunkID(ChunkX(x, chunkSize), ChunkY(z, chunkSize))
}
