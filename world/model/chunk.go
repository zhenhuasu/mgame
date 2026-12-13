package model

// ChunkView 是视口返回的一个 chunk：静态地形 RLE + 动态地块差异。
type ChunkView struct {
	ChunkID    int64
	ChunkX     int32
	ChunkY     int32
	TerrainRLE []byte
	Version    uint32
	Changes    []Tile
}
