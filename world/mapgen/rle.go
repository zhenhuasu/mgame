package mapgen

import "encoding/binary"

// encodeRLE 把连续地形压成 3 字节 run：1 字节地形 + 2 字节小端数量。
// chunk 最大 64x64=4096，远小于 uint16 上限，因此无需跨 run 拆分。
func encodeRLE(tiles []Terrain) []byte {
	if len(tiles) == 0 {
		return nil
	}
	out := make([]byte, 0, len(tiles)*3)
	var current = tiles[0]
	var count uint16 = 1
	flush := func() {
		var run [3]byte
		run[0] = byte(current)
		binary.LittleEndian.PutUint16(run[1:], count)
		out = append(out, run[:]...)
	}
	for _, tile := range tiles[1:] {
		if tile == current && count < ^uint16(0) {
			count++
			continue
		}
		flush()
		current = tile
		count = 1
	}
	flush()
	return out
}

// DecodeRLE 供测试与客户端工具解码静态地形。
func DecodeRLE(data []byte) []Terrain {
	if len(data)%3 != 0 {
		return nil
	}
	out := make([]Terrain, 0, len(data)/3)
	for i := 0; i < len(data); i += 3 {
		tile := Terrain(data[i])
		count := int(binary.LittleEndian.Uint16(data[i+1 : i+3]))
		for j := 0; j < count; j++ {
			out = append(out, tile)
		}
	}
	return out
}
