package mapgen

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"sort"

	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

// NPCUnit 是据点初始守军。
type NPCUnit struct {
	UnitID int64
	Count  int64
}

// BattleReward 是据点战斗胜利奖励配置。
type BattleReward struct {
	Type  string
	ID    int64
	Count int64
}

// Object 是确定性生成的静态据点实例。
type Object struct {
	TemplateID         int64
	Kind               string
	Level              int32
	Name               string
	ResourceCurrencyID int64
	ResourceStockMax   int64
	ResourceRegenPerHr int64
	ProtectMS          int64
	RespawnMS          int64
	NPCUnits           []NPCUnit
	X                  int32
	Z                  int32
	TileID             int64
	ChunkID            int64
	BattleRewards      []BattleReward
}

// Objects 返回按生成顺序排列的据点快照。
func (g *Generator) Objects() []Object {
	out := make([]Object, len(g.objects))
	copy(out, g.objects)
	return out
}

// ObjectAt 返回指定坐标上的据点。
func (g *Generator) ObjectAt(x, z int32) (Object, bool) {
	obj, ok := g.objectByTile[objectTileID(x, z)]
	return obj, ok
}

// ObjectHash 返回地形 + 据点布局哈希，客户端用于缓存校验。
func (g *Generator) ObjectHash() string { return g.objectHash }

func (g *Generator) placeObjects(world *worldpb.World, templates []*worldpb.WorldObject) error {
	if len(templates) == 0 {
		g.objectHash = hashObjects(nil)
		return nil
	}
	var resources, forts, cities, monsters []*worldpb.WorldObject
	for _, tpl := range templates {
		if tpl == nil {
			continue
		}
		switch tpl.Kind {
		case "resource":
			resources = append(resources, tpl)
		case "fort":
			forts = append(forts, tpl)
		case "neutral_city":
			cities = append(cities, tpl)
		case "monster":
			monsters = append(monsters, tpl)
		default:
			return fmt.Errorf("world object %d: unknown kind %q", tpl.Id, tpl.Kind)
		}
	}
	if len(resources) == 0 && world.ResourceNodeCount > 0 {
		return fmt.Errorf("resource_node_count=%d but no resource templates", world.ResourceNodeCount)
	}
	if len(forts) == 0 && world.FortCount > 0 {
		return fmt.Errorf("fort_count=%d but no fort templates", world.FortCount)
	}
	if len(cities) == 0 && world.NeutralCityCount > 0 {
		return fmt.Errorf("neutral_city_count=%d but no neutral_city templates", world.NeutralCityCount)
	}
	if len(monsters) == 0 && world.MonsterCount > 0 {
		return fmt.Errorf("monster_count=%d but no monster templates", world.MonsterCount)
	}

	spacing := world.ObjectMinSpacing
	if spacing <= 0 {
		spacing = 1
	}
	clear := world.ObjectSpawnClearRadius
	if clear < world.SpawnRadius+8 {
		clear = world.SpawnRadius + 8
	}
	centerX := world.Width / 2
	centerZ := world.Height / 2
	seed := g.seed ^ 0x6a09e667f3bcc909
	attempts := int(world.Width*world.Height) / 8
	if attempts < 10000 {
		attempts = 10000
	}

	place := func(count int32, pool []*worldpb.WorldObject) {
		placed := 0
		for i := 0; placed < int(count) && i < attempts*4; i++ {
			x, z := randomCoord(seed, uint64(i), world.Width, world.Height)
			if abs32(x-centerX) <= clear && abs32(z-centerZ) <= clear {
				continue
			}
			if !g.Passable(x, z) {
				continue
			}
			if !g.spaceAvailable(x, z, spacing) {
				continue
			}
			tpl := weightedTemplate(pool, seed, uint64(i))
			if tpl == nil {
				continue
			}
			obj := objectFromTemplate(tpl, x, z, g.chunkSize)
			g.objects = append(g.objects, obj)
			g.objectByTile[obj.TileID] = obj
			placed++
		}
	}
	place(world.ResourceNodeCount, resources)
	place(world.FortCount, forts)
	place(world.NeutralCityCount, cities)
	place(world.MonsterCount, monsters)

	sort.Slice(g.objects, func(i, j int) bool { return g.objects[i].TileID < g.objects[j].TileID })
	g.objectHash = hashObjects(g.objects)
	return nil
}

func (g *Generator) spaceAvailable(x, z, spacing int32) bool {
	for oz := z - spacing; oz <= z+spacing; oz++ {
		for ox := x - spacing; ox <= x+spacing; ox++ {
			if _, ok := g.objectByTile[objectTileID(ox, oz)]; ok {
				return false
			}
		}
	}
	return true
}

func objectFromTemplate(tpl *worldpb.WorldObject, x, z, chunkSize int32) Object {
	obj := Object{
		TemplateID:         tpl.Id,
		Kind:               tpl.Kind,
		Level:              tpl.Level,
		Name:               tpl.Name,
		ResourceCurrencyID: tpl.ResourceCurrencyId,
		ResourceStockMax:   tpl.ResourceStockMax,
		ResourceRegenPerHr: tpl.ResourceRegenPerHour,
		ProtectMS:          tpl.ProtectMs,
		RespawnMS:          tpl.RespawnMs,
		X:                  x,
		Z:                  z,
		TileID:             objectTileID(x, z),
		ChunkID:            int64(x/chunkSize)<<32 | int64(uint32(z/chunkSize)),
	}
	for _, u := range tpl.NpcUnits {
		obj.NPCUnits = append(obj.NPCUnits, NPCUnit{UnitID: u.UnitId, Count: u.Count})
	}
	for _, r := range tpl.BattleRewards {
		obj.BattleRewards = append(obj.BattleRewards, BattleReward{Type: r.Type, ID: r.Id, Count: r.Count})
	}
	return obj
}

func weightedTemplate(pool []*worldpb.WorldObject, seed, n uint64) *worldpb.WorldObject {
	if len(pool) == 0 {
		return nil
	}
	total := 0
	for _, tpl := range pool {
		w := int(tpl.SpawnWeight)
		if w <= 0 {
			w = 1
		}
		total += w
	}
	if total <= 0 {
		return pool[0]
	}
	pick := int(randomU64(seed, n) % uint64(total))
	for _, tpl := range pool {
		w := int(tpl.SpawnWeight)
		if w <= 0 {
			w = 1
		}
		if pick < w {
			return tpl
		}
		pick -= w
	}
	return pool[len(pool)-1]
}

func hashObjects(objects []Object) string {
	h := sha256.New()
	var buf [8]byte
	for _, obj := range objects {
		binary.LittleEndian.PutUint64(buf[:], uint64(obj.TileID))
		h.Write(buf[:])
		binary.LittleEndian.PutUint64(buf[:], uint64(obj.TemplateID))
		h.Write(buf[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func objectTileID(x, z int32) int64 {
	return int64(x)<<32 | int64(uint32(z))
}

func randomCoord(seed, n uint64, width, height int32) (int32, int32) {
	v := randomU64(seed, n)
	x := int32(v % uint64(width))
	z := int32((v >> 32) % uint64(height))
	return x, z
}

func randomU64(seed, n uint64) uint64 {
	h := fnv.New64a()
	var buf [16]byte
	binary.LittleEndian.PutUint64(buf[:8], seed)
	binary.LittleEndian.PutUint64(buf[8:], n)
	_, _ = h.Write(buf[:])
	return h.Sum64() * 0x9e3779b97f4a7c15
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
