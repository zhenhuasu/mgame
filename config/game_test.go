package config

import "testing"

func TestLoadGameItemTable(t *testing.T) {
	for _, path := range []string{"game.yaml", "game2.yaml"} {
		cfg, err := LoadGame(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(cfg.Item.Items) == 0 {
			t.Fatalf("%s: item.items empty", path)
		}
		usable := 0
		for _, it := range cfg.Item.Items {
			if it.Usable {
				usable++
			}
		}
		if usable == 0 {
			t.Fatalf("%s: no usable item", path)
		}
	}
}

func TestValidateTaskItemsRejectsUnknown(t *testing.T) {
	cfg := &Game{
		Item: ItemData{Items: []ItemConfig{{ID: 1, Name: "a"}}},
		Task: TaskData{Tasks: []TaskConfig{{
			ID: "t", Condition: TaskConditionConfig{Type: "level", Target: 1},
			Rewards: []TaskRewardConfig{{Type: "item", ID: 2, Count: 1}},
		}}},
	}
	if err := cfg.validateTaskItems(); err == nil {
		t.Fatal("expected error for unknown reward item")
	}
}
