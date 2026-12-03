package config

import "testing"

func TestLoadGameDataFiles(t *testing.T) {
	for _, path := range []string{"game.yaml", "game2.yaml"} {
		cfg, err := LoadGame(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if cfg.Data.ItemsFile == "" || cfg.Data.TasksFile == "" {
			t.Fatalf("%s: data files not filled: %+v", path, cfg.Data)
		}
	}
}
