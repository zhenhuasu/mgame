package model

import "testing"

func TestTileAndChunkRoundTrip(t *testing.T) {
	for _, tc := range []struct{ x, z int32 }{{0, 0}, {1, 1023}, {1023, 1}, {512, 512}} {
		id := TileID(tc.x, tc.z)
		x, z := TileCoords(id)
		if x != tc.x || z != tc.z {
			t.Fatalf("tile round trip got (%d,%d) want (%d,%d)", x, z, tc.x, tc.z)
		}
		chunk := TileChunkID(tc.x, tc.z, 64)
		cx, cy := ChunkCoords(chunk)
		if cx != tc.x/64 || cy != tc.z/64 {
			t.Fatalf("chunk round trip got (%d,%d) want (%d,%d)", cx, cy, tc.x/64, tc.z/64)
		}
	}
}
