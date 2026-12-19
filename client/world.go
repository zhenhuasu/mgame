package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

type worldOpts struct {
	op         string
	centerX    int32
	centerZ    int32
	radius     int32
	tileID     int64
	units      string
	marchID    int64
	purpose    string
	battleID   int64
	casterID   int64
	skillID    int64
	targetID   int64
	action     string
	clientSeq  int64
	clientTick int32
	fromTick   int32
	limit      int32
	stop       bool
}

func runWorld(conn cellnet.Session, o worldOpts, waitFor func(string, time.Duration) (interface{}, bool), exit func(int)) {
	switch o.op {
	case "sync":
		conn.Send(&pb.WorldSyncReq{})
		raw, ok := waitFor("worldsyncack", 3*time.Second)
		if !ok {
			log.Errorf("world sync ack timeout")
			exit(1)
		}
		ack := raw.(*pb.WorldSyncAck)
		if ack.Code != 0 {
			log.Errorf("world sync failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		printWorldInfo(ack.World)
		if c := ack.City; c != nil {
			log.Infof("world city role=%d tile=%d x=%d z=%d name=%q level=%d guild=%d",
				c.RoleId, c.TileId, c.X, c.Z, c.Name, c.Level, c.GuildId)
		}

	case "viewport":
		conn.Send(&pb.WorldViewportReq{CenterX: o.centerX, CenterZ: o.centerZ, ChunkRadius: o.radius})
		raw, ok := waitFor("worldviewportack", 3*time.Second)
		if !ok {
			log.Errorf("world viewport ack timeout")
			exit(1)
		}
		ack := raw.(*pb.WorldViewportAck)
		if ack.Code != 0 {
			log.Errorf("world viewport failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		printWorldInfo(ack.World)
		for _, ch := range ack.Chunks {
			var plain, forest, mountain, water uint64
			decodeRLE(ch.TerrainRle, func(t pb.WorldTerrain, n int) {
				switch t {
				case pb.WorldTerrain_WORLD_TERRAIN_PLAIN:
					plain += uint64(n)
				case pb.WorldTerrain_WORLD_TERRAIN_FOREST:
					forest += uint64(n)
				case pb.WorldTerrain_WORLD_TERRAIN_MOUNTAIN:
					mountain += uint64(n)
				case pb.WorldTerrain_WORLD_TERRAIN_WATER:
					water += uint64(n)
				}
			})
			log.Infof("world chunk id=%d cx=%d cy=%d version=%d changes=%d rle=%dB plain=%d forest=%d mountain=%d water=%d",
				ch.ChunkId, ch.ChunkX, ch.ChunkY, ch.Version, len(ch.Changes), len(ch.TerrainRle),
				plain, forest, mountain, water)
		}

	case "units":
		conn.Send(&pb.WorldUnitListReq{})
		raw, ok := waitFor("worldunitlistack", 3*time.Second)
		if !ok {
			log.Errorf("world units ack timeout")
			exit(1)
		}
		ack := raw.(*pb.WorldUnitListAck)
		if ack.Code != 0 {
			log.Errorf("world units failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		for _, u := range ack.Units {
			log.Infof("world unit id=%d count=%d locked=%d available=%d", u.UnitId, u.Count, u.Locked, u.Count-u.Locked)
		}

	case "march-create":
		units, err := parseUnitStacks(o.units)
		if err != nil {
			log.Errorf("bad -world-units: %v", err)
			exit(1)
		}
		conn.Send(&pb.MarchCreateReq{
			TargetX: int64(o.centerX), TargetZ: int64(o.centerZ), TargetTileId: o.tileID,
			Units: units, Purpose: marchPurpose(o.purpose), ClientSeq: o.clientSeq,
		})
		raw, ok := waitFor("marchcreateack", 3*time.Second)
		if !ok {
			log.Errorf("march create ack timeout")
			exit(1)
		}
		ack := raw.(*pb.MarchCreateAck)
		if ack.Code != 0 {
			log.Errorf("march create failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("march created id=%d seq=%d depart=%d arrive=%d steps=%d", ack.MarchId, ack.ClientSeq, ack.DepartAtMs, ack.ArriveAtMs, len(ack.Path))

	case "march-cancel":
		conn.Send(&pb.MarchCancelReq{MarchId: o.marchID, ClientSeq: o.clientSeq})
		raw, ok := waitFor("marchcancelack", 3*time.Second)
		if !ok {
			log.Errorf("march cancel ack timeout")
			exit(1)
		}
		ack := raw.(*pb.MarchCancelAck)
		if ack.Code != 0 {
			log.Errorf("march cancel failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("march cancelled id=%d", ack.MarchId)

	case "march-list.md":
		conn.Send(&pb.MarchListReq{})
		raw, ok := waitFor("marchlistack", 3*time.Second)
		if !ok {
			log.Errorf("march list.md ack timeout")
			exit(1)
		}
		ack := raw.(*pb.MarchListAck)
		if ack.Code != 0 {
			log.Errorf("march list.md failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("marches total=%d", len(ack.Marches))
		for _, m := range ack.Marches {
			log.Infof("march id=%d role=%d purpose=%s state=%s from=%d to=%d units=%s",
				m.MarchId, m.RoleId, m.Purpose.String(), m.State.String(), m.FromTileId, m.ToTileId, unitText(m.Units))
		}

	case "battle-cast":
		conn.Send(&pb.BattleCastReq{
			BattleId: o.battleID, CasterId: o.casterID,
			SkillId: o.skillID, TargetId: o.targetID, ClientSeq: o.clientSeq, ClientTick: o.clientTick,
		})
		raw, ok := waitFor("battlecastack", 3*time.Second)
		if !ok {
			log.Errorf("battle cast ack timeout")
			exit(1)
		}
		ack := raw.(*pb.BattleCastAck)
		if ack.Code != 0 {
			log.Errorf("battle cast failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("battle cast battle=%d tick=%d seq=%d", ack.BattleId, ack.ServerTick, ack.ClientSeq)

	case "battle-action":
		conn.Send(&pb.BattleActionReq{
			BattleId: o.battleID, Action: battleAction(o.action), ClientSeq: o.clientSeq,
		})
		raw, ok := waitFor("battleactionack", 3*time.Second)
		if !ok {
			log.Errorf("battle action ack timeout")
			exit(1)
		}
		ack := raw.(*pb.BattleActionAck)
		if ack.Code != 0 {
			log.Errorf("battle action failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("battle action battle=%d tick=%d", ack.BattleId, ack.ServerTick)

	case "battle-snapshot":
		conn.Send(&pb.BattleSnapshotReq{BattleId: o.battleID, ClientSeq: o.clientSeq})
		raw, ok := waitFor("battlesnapshotack", 3*time.Second)
		if !ok {
			log.Errorf("battle snapshot ack timeout")
			exit(1)
		}
		ack := raw.(*pb.BattleSnapshotAck)
		if ack.Code != 0 {
			log.Errorf("battle snapshot failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		printBattleSnapshot(ack.Snapshot)

	case "battle-replay":
		conn.Send(&pb.BattleReplayReq{BattleId: o.battleID, FromTick: o.fromTick, Limit: o.limit})
		raw, ok := waitFor("battlereplayack", 5*time.Second)
		if !ok {
			log.Errorf("battle replay ack timeout")
			exit(1)
		}
		ack := raw.(*pb.BattleReplayAck)
		if ack.Code != 0 {
			log.Errorf("battle replay failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		if b := ack.Battle; b != nil {
			log.Infof("battle replay battle=%d tile=%d state=%s ticks=%d", b.BattleId, b.TileId, b.State.String(), b.ServerTick)
		}
		for _, f := range ack.Frames {
			log.Infof("battle replay frame tick=%d units=%d events=%d commands=%d", f.Tick, len(f.GetSnapshot().GetUnits()), len(f.GetSnapshot().GetEvents()), len(f.Commands))
		}

	case "battle-spectate":
		conn.Send(&pb.BattleSpectateReq{BattleId: o.battleID, Stop: o.stop})
		raw, ok := waitFor("battlespectateack", 3*time.Second)
		if !ok {
			log.Errorf("battle spectate ack timeout")
			exit(1)
		}
		ack := raw.(*pb.BattleSpectateAck)
		if ack.Code != 0 {
			log.Errorf("battle spectate failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("battle spectate battle=%d stop=%t", ack.BattleId, o.stop)

	case "tile":
		conn.Send(&pb.TileDetailReq{TileId: o.tileID})
		raw, ok := waitFor("worldtiledetailack", 3*time.Second)
		if !ok {
			log.Errorf("world tile ack timeout")
			exit(1)
		}
		ack := raw.(*pb.TileDetailAck)
		if ack.Code != 0 {
			log.Errorf("world tile failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		if t := ack.Tile; t != nil {
			log.Infof("world tile id=%d x=%d z=%d terrain=%s owner_role=%d owner_guild=%d structure=%s level=%d version=%d",
				t.TileId, t.X, t.Z, t.Terrain.String(), t.OwnerRoleId, t.OwnerGuildId,
				t.Structure.String(), t.Level, t.Version)
		}
		if c := ack.City; c != nil {
			log.Infof("world tile city role=%d name=%q level=%d guild=%d", c.RoleId, c.Name, c.Level, c.GuildId)
		}

	default:
		log.Errorf("unknown world op %q (want sync|viewport|tile|march-create|march-cancel|march-list.md|battle-cast|battle-action|battle-snapshot|battle-replay|battle-spectate)", o.op)
		exit(1)
	}
}

func printBattleSnapshot(s *pb.BattleSnapshotNotify) {
	if s == nil || s.Battle == nil {
		log.Infof("battle snapshot empty")
		return
	}
	b := s.Battle
	log.Infof("battle id=%d tile=%d state=%s tick=%d attacker=%d defender=%d units=%d events=%d casts=%d",
		b.BattleId, b.TileId, b.State.String(), b.ServerTick, b.AttackerRoleId, b.DefenderRoleId,
		len(s.Units), len(s.Events), len(s.CastResults))
	for _, u := range s.Units {
		log.Infof("  unit id=%d role=%d side=%d unit=%d count=%d hp=%d/%d row=%d col=%d retreat=%t next=%d",
			u.BattleUnitId, u.RoleId, u.Side, u.UnitId, u.Count, u.Hp, u.MaxHp, u.Row, u.Col, u.Retreating, u.NextAttackTick)
	}
	for _, c := range s.CastResults {
		log.Infof("  cast tick=%d role=%d caster=%d skill=%d target=%d seq=%d code=%d reason=%q",
			c.ServerTick, c.RoleId, c.CasterId, c.SkillId, c.TargetId, c.ClientSeq, c.Code, c.Reason)
	}
}

func parseUnitStacks(in string) ([]*pb.UnitStack, error) {
	var out []*pb.UnitStack
	for _, part := range strings.Split(in, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		pair := strings.SplitN(part, ":", 2)
		if len(pair) != 2 {
			return nil, fmt.Errorf("bad unit %q", part)
		}
		id, err := strconv.ParseInt(pair[0], 10, 64)
		if err != nil {
			return nil, err
		}
		n, err := strconv.ParseInt(pair[1], 10, 64)
		if err != nil {
			return nil, err
		}
		out = append(out, &pb.UnitStack{UnitId: id, Count: n})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty units")
	}
	return out, nil
}

func marchPurpose(s string) pb.MarchPurpose {
	switch strings.ToLower(s) {
	case "occupy":
		return pb.MarchPurpose_MARCH_PURPOSE_OCCUPY
	case "collect":
		return pb.MarchPurpose_MARCH_PURPOSE_COLLECT
	case "reinforce":
		return pb.MarchPurpose_MARCH_PURPOSE_REINFORCE
	default:
		return pb.MarchPurpose_MARCH_PURPOSE_ATTACK
	}
}

func battleAction(s string) pb.BattleAction {
	if strings.EqualFold(s, "retreat") {
		return pb.BattleAction_BATTLE_ACTION_RETREAT
	}
	return pb.BattleAction_BATTLE_ACTION_NONE
}

func unitText(units []*pb.UnitStack) string {
	parts := make([]string, 0, len(units))
	for _, u := range units {
		if u != nil {
			parts = append(parts, fmt.Sprintf("%d:%d", u.UnitId, u.Count))
		}
	}
	return strings.Join(parts, ",")
}

func printWorldInfo(w *pb.WorldInfo) {
	if w == nil {
		return
	}
	log.Infof("world info id=%d map_version=%d size=%dx%d chunk=%d hash=%s",
		w.WorldId, w.MapVersion, w.Width, w.Height, w.ChunkSize, w.TerrainHash)
}

// decodeRLE 解码服务端静态地形 RLE，仅用于测试客户端打印统计。
func decodeRLE(data []byte, fn func(pb.WorldTerrain, int)) {
	for i := 0; i+2 < len(data); i += 3 {
		t := pb.WorldTerrain(data[i])
		n := int(data[i+1]) | int(data[i+2])<<8
		fn(t, n)
	}
}
