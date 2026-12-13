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
