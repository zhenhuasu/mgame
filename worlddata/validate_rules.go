package worlddata

import (
	"fmt"

	"github.com/zhenhuasu/mgame/worlddata/pb"
)

// ValidateWorldRules 校验 schema 之外的地图生成约束。
// 这些约束直接决定 mapgen 能否工作，因此不放进通用字段校验。
func ValidateWorldRules(w *pb.World) error {
	if w == nil {
		return fmt.Errorf("world is nil")
	}
	if w.Id <= 0 {
		return fmt.Errorf("id must be positive")
	}
	if w.Width <= 0 || w.Height <= 0 {
		return fmt.Errorf("width/height must be positive")
	}
	if w.Seed == 0 {
		return fmt.Errorf("seed must be non-zero")
	}
	if w.WaterThreshold < 0 || w.WaterThreshold > 100 {
		return fmt.Errorf("water_threshold must be in [0,100]")
	}
	if w.ForestThreshold < 0 || w.ForestThreshold > 100 {
		return fmt.Errorf("forest_threshold must be in [0,100]")
	}
	if w.MountainThreshold < 0 || w.MountainThreshold > 100 {
		return fmt.Errorf("mountain_threshold must be in [0,100]")
	}
	if w.Octaves < 1 || w.Octaves > 8 {
		return fmt.Errorf("octaves must be in [1,8]")
	}
	if w.NoiseScale <= 0 {
		return fmt.Errorf("noise_scale must be positive")
	}
	if w.SpawnRadius <= 0 {
		return fmt.Errorf("spawn_radius must be positive")
	}
	if w.SpawnRadius > w.Width/2 || w.SpawnRadius > w.Height/2 {
		return fmt.Errorf("spawn_radius %d too large for %dx%d", w.SpawnRadius, w.Width, w.Height)
	}
	return nil
}

// ValidateWorldData 校验地图/单位/技能/据点之间的引用关系。
func ValidateWorldData(world *pb.World, units *pb.UnitTable, skills *pb.SkillTable, objects *pb.WorldObjectTable) error {
	if world == nil || units == nil || skills == nil || objects == nil {
		return fmt.Errorf("world data is incomplete")
	}
	skillSet := make(map[int64]bool, len(skills.Skills))
	for _, s := range skills.Skills {
		skillSet[s.Id] = true
	}
	unitSet := make(map[int64]bool, len(units.Units))
	for _, u := range units.Units {
		if len(u.SkillIds) > 3 {
			return fmt.Errorf("unit %d has %d skills, max 3", u.Id, len(u.SkillIds))
		}
		for _, sid := range u.SkillIds {
			if !skillSet[sid] {
				return fmt.Errorf("unit %d references missing skill %d", u.Id, sid)
			}
		}
		unitSet[u.Id] = true
	}
	for _, o := range objects.WorldObjects {
		switch o.Kind {
		case "resource", "fort", "neutral_city", "monster":
		default:
			return fmt.Errorf("world object %d has unknown kind %q", o.Id, o.Kind)
		}
		if o.Kind == "monster" && o.RespawnMs <= 0 {
			return fmt.Errorf("monster object %d requires respawn_ms", o.Id)
		}
		if o.Kind == "resource" && o.ResourceCurrencyId <= 0 {
			return fmt.Errorf("resource object %d requires resource_currency_id", o.Id)
		}
		for _, u := range o.NpcUnits {
			if !unitSet[u.UnitId] {
				return fmt.Errorf("object %d references missing unit %d", o.Id, u.UnitId)
			}
			if u.Count <= 0 {
				return fmt.Errorf("object %d unit %d count must be positive", o.Id, u.UnitId)
			}
		}
		if o.ProtectMs < 0 || o.ResourceRegenPerHour < 0 || o.ResourceStockMax < 0 {
			return fmt.Errorf("object %d has negative resource/protect field", o.Id)
		}
	}
	if world.MonsterCount > 0 {
		found := false
		for _, o := range objects.WorldObjects {
			if o.Kind == "monster" {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("monster_count requires monster object templates")
		}
	}
	if world.ResourceNodeCount > 0 {
		found := false
		for _, o := range objects.WorldObjects {
			if o.Kind == "resource" {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("resource_node_count requires resource object templates")
		}
	}
	return nil
}
