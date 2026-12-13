package worlddata

import (
	"path/filepath"
	"testing"
)

func TestLoadWorldData(t *testing.T) {
	cfg, err := LoadAll(filepath.Join("..", "data", "generated"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.World.Len() == 0 {
		t.Fatal("world table is empty")
	}
	w, ok := cfg.World.Get(1)
	if !ok {
		t.Fatal("world id 1 not found")
	}
	if err := ValidateWorldRules(w); err != nil {
		t.Fatal(err)
	}
	if w.Width != 1024 || w.Height != 1024 || w.Seed == 0 {
		t.Fatalf("unexpected world row: %+v", w)
	}
}
