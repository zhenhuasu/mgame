package mapgen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"

	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

// Terrain 是静态地形类型，数值与 proto WorldTerrain 保持一致。
type Terrain uint8

const (
	TerrainPlain    Terrain = 1
	TerrainForest   Terrain = 2
	TerrainMountain Terrain = 3
	TerrainWater    Terrain = 4
)

// Generator 负责确定性静态地形生成与 chunk RLE 缓存。
// 全量地形只占 width*height 字节；chunk RLE 按需生成并缓存。
type Generator struct {
	worldID    int64
	mapVersion int32
	width      int32
	height     int32
	chunkSize  int32
	seed       uint64
	water      float64
	forest     float64
	mountain   float64
	octaves    int32
	noiseScale float64
	spawnRange int32

	terrain []Terrain
	hash    string
	cache   sync.Map

	objectByTile map[int64]Object
	objects      []Object
	objectHash   string
}

// New 根据 world.pb 配置生成完整静态地图。
// 同一 worldID + mapVersion + seed 必须得到完全一致的结果。
func New(world *worldpb.World, worldID int64, mapVersion int32, chunkSize int32) (*Generator, error) {
	return NewWithObjects(world, nil, worldID, mapVersion, chunkSize)
}

// NewWithObjects 生成静态地形与据点布局。
// 不传对象模板时保持旧行为，便于已有测试与部署平滑升级。
func NewWithObjects(world *worldpb.World, templates []*worldpb.WorldObject, worldID int64, mapVersion int32, chunkSize int32) (*Generator, error) {
	if world == nil {
		return nil, fmt.Errorf("world config is nil")
	}
	if world.Width <= 0 || world.Height <= 0 {
		return nil, fmt.Errorf("world size must be positive")
	}
	if chunkSize <= 0 || world.Width%chunkSize != 0 || world.Height%chunkSize != 0 {
		return nil, fmt.Errorf("chunk size %d must divide %dx%d", chunkSize, world.Width, world.Height)
	}
	if world.WaterThreshold < 0 || world.WaterThreshold > 100 ||
		world.ForestThreshold < 0 || world.ForestThreshold > 100 ||
		world.MountainThreshold < 0 || world.MountainThreshold > 100 {
		return nil, fmt.Errorf("terrain thresholds must be in [0,100]")
	}
	if world.NoiseScale <= 0 {
		return nil, fmt.Errorf("noise scale must be positive")
	}
	if world.SpawnRadius <= 0 {
		return nil, fmt.Errorf("spawn radius must be positive")
	}

	seed := uint64(world.Seed)
	seed ^= uint64(worldID) * 0x9e3779b97f4a7c15
	seed ^= uint64(uint32(mapVersion)) << 32

	g := &Generator{
		worldID:      worldID,
		mapVersion:   mapVersion,
		width:        world.Width,
		height:       world.Height,
		chunkSize:    chunkSize,
		seed:         seed,
		water:        float64(world.WaterThreshold) / 100,
		forest:       float64(world.ForestThreshold) / 100,
		mountain:     float64(world.MountainThreshold) / 100,
		octaves:      world.Octaves,
		noiseScale:   float64(world.NoiseScale),
		spawnRange:   world.SpawnRadius,
		terrain:      make([]Terrain, int(world.Width)*int(world.Height)),
		objectByTile: make(map[int64]Object),
	}
	for z := int32(0); z < world.Height; z++ {
		for x := int32(0); x < world.Width; x++ {
			g.terrain[g.index(x, z)] = g.generateAt(x, z)
		}
	}
	sum := sha256.Sum256(terrainBytes(g.terrain))
	g.hash = hex.EncodeToString(sum[:])
	if err := g.placeObjects(world, templates); err != nil {
		return nil, err
	}
	return g, nil
}

func terrainBytes(tiles []Terrain) []byte {
	out := make([]byte, len(tiles))
	for i, tile := range tiles {
		out[i] = byte(tile)
	}
	return out
}

func (g *Generator) index(x, z int32) int {
	return int(z)*int(g.width) + int(x)
}

// generateAt 使用高程噪声决定水/山，使用湿度噪声决定森林。
func (g *Generator) generateAt(x, z int32) Terrain {
	elevation := fbm(g.seed, float64(x), float64(z), g.octaves, g.noiseScale)
	if elevation < g.water {
		return TerrainWater
	}
	if elevation > g.mountain {
		return TerrainMountain
	}
	moisture := fbm(g.seed^0xd1b54a32d192ed03, float64(x), float64(z), g.octaves, g.noiseScale)
	if moisture > g.forest {
		return TerrainForest
	}
	return TerrainPlain
}

// TerrainAt 读取静态地形；越界返回 false。
func (g *Generator) TerrainAt(x, z int32) (Terrain, bool) {
	if x < 0 || z < 0 || x >= g.width || z >= g.height {
		return 0, false
	}
	return g.terrain[g.index(x, z)], true
}

// Passable 判断是否适合放置主城。水面与山体不可通行，森林/平原可通行。
func (g *Generator) Passable(x, z int32) bool {
	tile, ok := g.TerrainAt(x, z)
	return ok && tile != TerrainWater && tile != TerrainMountain
}

// Hash 返回静态地形内容哈希，用于客户端缓存与多实例一致性排查。
func (g *Generator) Hash() string { return g.hash }

// Width 返回地图宽度。
func (g *Generator) Width() int32 { return g.width }

// Height 返回地图高度。
func (g *Generator) Height() int32 { return g.height }

// ChunkSize 返回 chunk 边长。
func (g *Generator) ChunkSize() int32 { return g.chunkSize }

// SpawnRadius 返回主城落点搜索半径。
func (g *Generator) SpawnRadius() int32 { return g.spawnRange }

// ChunkRLE 生成并缓存指定 chunk 的静态地形 RLE。
func (g *Generator) ChunkRLE(cx, cy int32) ([]byte, bool) {
	if cx < 0 || cy < 0 || cx*g.chunkSize >= g.width || cy*g.chunkSize >= g.height {
		return nil, false
	}
	key := chunkKey(cx, cy)
	if v, ok := g.cache.Load(key); ok {
		return v.([]byte), true
	}
	tiles := make([]Terrain, 0, int(g.chunkSize)*int(g.chunkSize))
	x0 := cx * g.chunkSize
	z0 := cy * g.chunkSize
	for z := z0; z < z0+g.chunkSize; z++ {
		for x := x0; x < x0+g.chunkSize; x++ {
			tiles = append(tiles, g.terrain[g.index(x, z)])
		}
	}
	data := encodeRLE(tiles)
	actual, _ := g.cache.LoadOrStore(key, data)
	return actual.([]byte), true
}

func chunkKey(cx, cy int32) int64 {
	return int64(cx)<<32 | int64(uint32(cy))
}
