package model

// Object 是 mapgen 生成到静态地图上的据点。
type Object struct {
	ID                 int64
	Kind               string
	Level              int32
	Name               string
	ResourceCurrencyID int64
	ResourceStockMax   int64
	ResourceRegenPerHr int64
	ProtectMS          int64
	RespawnMS          int64
	NPCUnits           []UnitStack
	X                  int32
	Z                  int32
	TileID             int64
	ChunkID            int64
}
