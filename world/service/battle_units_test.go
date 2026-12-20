package service

import (
	"testing"

	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/worlddata"

	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

func newBattleTestManager(t *testing.T) *Manager {
	t.Helper()
	cfg := &worldpb.World{
		Id: 1, Width: 64, Height: 64, Seed: 20260101,
		WaterThreshold: 20, ForestThreshold: 60, MountainThreshold: 85,
		Octaves: 4, NoiseScale: 48, SpawnRadius: 8,
		ResourceNodeCount: 10, FortCount: 2, NeutralCityCount: 2,
		ObjectMinSpacing: 2, ObjectSpawnClearRadius: 16,
	}
	data, err := worlddata.LoadAll("../../data/generated")
	if err != nil {
		t.Fatal(err)
	}
	gen, err := mapgen.NewWithObjects(cfg, data.Worldobjects.All(), 1, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	m := New(cfg, gen, newFakeRepo(), Options{WorldID: 1, MapVersion: 1, WorldConfigVersion: 1})
	m.units[1] = &worldpb.Unit{Id: 1, Hp: 10, Attack: 5, Defense: 1, SkillIds: []int64{10}, EnergyPerTick: 10, MaxEnergy: 100}
	m.skills[10] = &worldpb.Skill{Id: 10, EnergyCost: 10, CooldownTicks: 2, EffectType: "damage", EffectValue: 10}
	return m
}

func TestBattleUnitsUseGlobalUniqueIDsAndRows(t *testing.T) {
	m := newBattleTestManager(t)
	next := int64(0)
	attacker := m.battleSvc.BuildUnits(1, model.SideAttacker, []model.UnitStack{{UnitID: 1, Count: 2}, {UnitID: 1, Count: 3}}, 0, &next)
	defender := m.battleSvc.BuildUnits(2, model.SideDefender, []model.UnitStack{{UnitID: 1, Count: 1}}, 0, &next)
	if len(attacker) != 2 || len(defender) != 1 {
		t.Fatalf("units attacker=%d defender=%d", len(attacker), len(defender))
	}
	seen := map[int64]bool{}
	for _, u := range append(attacker, defender...) {
		if u.BattleUnitID <= 0 || seen[u.BattleUnitID] {
			t.Fatalf("duplicate/invalid battle unit id %d", u.BattleUnitID)
		}
		seen[u.BattleUnitID] = true
	}
	if attacker[0].Row != 0 || attacker[0].Col != 0 || attacker[1].Col != 1 {
		t.Fatalf("unexpected positions %+v %+v", attacker[0], attacker[1])
	}
}

func TestCastBattleIdempotent(t *testing.T) {
	m := newBattleTestManager(t)
	b := &model.Battle{BattleID: 1, State: model.BattleRunning, ServerTick: 3, AttackerRoleID: 7, DefenderRoleID: 8,
		Attacker: []model.BattleUnit{{BattleUnitID: 1, RoleID: 7, Side: model.SideAttacker, UnitID: 1, Count: 1, HP: 10, MaxHP: 10, Energy: 100, Cooldowns: map[int64]int32{}}},
		Defender: []model.BattleUnit{{BattleUnitID: 2, RoleID: 8, Side: model.SideDefender, UnitID: 1, Count: 1, HP: 10, MaxHP: 10, Cooldowns: map[int64]int32{}}},
	}
	m.mu.Lock()
	m.battleSvc.PutLocked(b)
	m.mu.Unlock()
	if tick, err := m.CastBattle(7, 1, 1, 10, 2, 99, 3); err != nil || tick != 3 {
		t.Fatalf("first cast tick=%d err=%v", tick, err)
	}
	if _, err := m.CastBattle(7, 1, 1, 10, 2, 99, 3); err != nil {
		t.Fatalf("duplicate cast: %v", err)
	}
	if got := m.battleSvc.PendingCastCount(1); got != 1 {
		t.Fatalf("duplicate cast queued: %d", got)
	}
}
