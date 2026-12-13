package mapgen

import (
	"bytes"
	"testing"

	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

func testWorld() *worldpb.World {
	return &worldpb.World{
		Id: 1, Width: 64, Height: 64, Seed: 20260101,
		WaterThreshold: 20, ForestThreshold: 60, MountainThreshold: 85,
		Octaves: 4, NoiseScale: 48, SpawnRadius: 8,
	}
}

func TestDeterministicTerrain(t *testing.T) {
	a, err := New(testWorld(), 1, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(testWorld(), 1, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hash() != b.Hash() {
		t.Fatalf("hash mismatch %s != %s", a.Hash(), b.Hash())
	}
	for z := int32(0); z < a.Height(); z++ {
		for x := int32(0); x < a.Width(); x++ {
			ta, _ := a.TerrainAt(x, z)
			tb, _ := b.TerrainAt(x, z)
			if ta != tb {
				t.Fatalf("terrain mismatch at %d,%d", x, z)
			}
		}
	}
}

func TestVersionChangesHash(t *testing.T) {
	a, err := New(testWorld(), 1, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(testWorld(), 1, 2, 16)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hash() == b.Hash() {
		t.Fatal("map version should change terrain hash")
	}
}

func TestChunkRLE(t *testing.T) {
	g, err := New(testWorld(), 1, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	data, ok := g.ChunkRLE(0, 0)
	if !ok {
		t.Fatal("chunk missing")
	}
	tiles := DecodeRLE(data)
	if len(tiles) != 16*16 {
		t.Fatalf("decoded %d tiles, want %d", len(tiles), 16*16)
	}
	encodedAgain := encodeRLE(tiles)
	if !bytes.Equal(data, encodedAgain) {
		t.Fatal("RLE round-trip mismatch")
	}
}

func TestChunkRejectsOutOfRange(t *testing.T) {
	g, err := New(testWorld(), 1, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.ChunkRLE(4, 0); ok {
		t.Fatal("expected out-of-range chunk to be rejected")
	}
}
