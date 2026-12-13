package main

import (
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

type worldOpts struct {
	op      string
	centerX int32
	centerZ int32
	radius  int32
	tileID  int64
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
		log.Errorf("unknown world op %q (want sync|viewport|tile)", o.op)
		exit(1)
	}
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
