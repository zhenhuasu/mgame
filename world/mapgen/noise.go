package mapgen

import "math"

// splitmix64 是自实现的确定性混合函数。
// 同一 seed + 坐标必须永远得到同一格子值，因此不能使用 math/rand 的全局状态。
func splitmix64(v uint64) uint64 {
	v += 0x9e3779b97f4a7c15
	v = (v ^ (v >> 30)) * 0xbf58476d1ce4e5b9
	v = (v ^ (v >> 27)) * 0x94d049bb133111eb
	return v ^ (v >> 31)
}

// lattice 返回整数格点上的伪随机值，范围 [0,1)。
func lattice(seed uint64, x, z int32) float64 {
	h := splitmix64(seed)
	h = splitmix64(h ^ uint64(uint32(x))*0x9e3779b185ebca87)
	h = splitmix64(h ^ uint64(uint32(z))*0xc2b2ae3d27d4eb4f)
	return float64(h>>11) / float64(uint64(1)<<53)
}

// smoothstep 让格点之间的插值连续，避免生成明显方块。
func smoothstep(t float64) float64 {
	return t * t * (3 - 2*t)
}

// valueNoise 在二维平面做双线性插值，返回 [0,1]。
func valueNoise(seed uint64, x, z float64) float64 {
	x0 := int32(math.Floor(x))
	z0 := int32(math.Floor(z))
	tx := smoothstep(x - float64(x0))
	tz := smoothstep(z - float64(z0))

	v00 := lattice(seed, x0, z0)
	v10 := lattice(seed, x0+1, z0)
	v01 := lattice(seed, x0, z0+1)
	v11 := lattice(seed, x0+1, z0+1)

	a := v00 + (v10-v00)*tx
	b := v01 + (v11-v01)*tx
	return a + (b-a)*tz
}

// fbm 叠加多个频率的 valueNoise，形成更自然的地形起伏。
// scale 是基础格点间距；octaves 越多细节越丰富，但生成成本线性上升。
func fbm(seed uint64, x, z float64, octaves int32, scale float64) float64 {
	if octaves < 1 {
		octaves = 1
	}
	if scale < 1 {
		scale = 1
	}

	var sum float64
	var amp float64 = 1
	var norm float64
	freq := 1.0 / scale
	for i := int32(0); i < octaves; i++ {
		s := seed + uint64(i+1)*0x9e3779b97f4a7c15
		sum += valueNoise(s, x*freq, z*freq) * amp
		norm += amp
		amp *= 0.5
		freq *= 2
	}
	if norm == 0 {
		return 0
	}
	return sum / norm
}
