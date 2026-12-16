// Package path 提供大地图四方向 A* 与共线路径压缩。
package path

import (
	"container/heap"
	"errors"
)

var (
	// ErrNoPath 表示目标不可达。
	ErrNoPath = errors.New("no path")
	// ErrTooLong 表示路径超过最大步数。
	ErrTooLong = errors.New("path too long")
)

// Grid 是寻路所需的只读地图视图。
type Grid interface {
	Width() int32
	Height() int32
	Passable(x, z int32) bool
	Blocked(x, z int32) bool
}

type node struct {
	idx  int
	g    int
	f    int
	prev int
}

type openHeap []*node

func (h openHeap) Len() int            { return len(h) }
func (h openHeap) Less(i, j int) bool  { return h[i].f < h[j].f }
func (h openHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *openHeap) Push(x interface{}) { *h = append(*h, x.(*node)) }
func (h *openHeap) Pop() interface{} {
	old := *h
	n := len(old)
	v := old[n-1]
	*h = old[:n-1]
	return v
}

// Find 在 grid 上计算从 (sx,sz) 到 (tx,tz) 的路径。
// 目标格允许是阻挡格（用于攻占据点），中间格必须可通行且未被阻挡。
// 返回 x/z 交替的压缩 waypoint 序列（包含起点和终点）。
func Find(grid Grid, sx, sz, tx, tz int32, maxSteps int) ([]int32, error) {
	if grid == nil {
		return nil, ErrNoPath
	}
	if !inRange(grid, sx, sz) || !inRange(grid, tx, tz) {
		return nil, ErrNoPath
	}
	if sx == tx && sz == tz {
		return []int32{sx, sz}, nil
	}
	w := int(grid.Width())
	h := int(grid.Height())
	total := w * h
	start := int(sz)*w + int(sx)
	target := int(tz)*w + int(tx)

	open := &openHeap{}
	heap.Init(open)
	nodes := make([]node, total)
	closed := make([]bool, total)
	for i := range nodes {
		nodes[i].idx = i
		nodes[i].prev = -1
		nodes[i].g = 1 << 30
	}
	nodes[start].g = 0
	nodes[start].f = heuristic(sx, sz, tx, tz)
	heap.Push(open, &nodes[start])

	var dirs = [4][2]int32{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for open.Len() > 0 {
		cur := heap.Pop(open).(*node)
		if closed[cur.idx] {
			continue
		}
		closed[cur.idx] = true
		if cur.idx == target {
			if maxSteps > 0 && cur.g > maxSteps {
				return nil, ErrTooLong
			}
			return compress(w, nodes, target), nil
		}
		cx := int32(cur.idx % w)
		cz := int32(cur.idx / w)
		for _, d := range dirs {
			nx, nz := cx+d[0], cz+d[1]
			if !inRange(grid, nx, nz) {
				continue
			}
			ni := int(nz)*w + int(nx)
			if closed[ni] {
				continue
			}
			isTarget := ni == target
			if !isTarget && (!grid.Passable(nx, nz) || grid.Blocked(nx, nz)) {
				continue
			}
			if !grid.Passable(nx, nz) {
				continue
			}
			ng := cur.g + 1
			if maxSteps > 0 && ng > maxSteps {
				continue
			}
			if ng >= nodes[ni].g {
				continue
			}
			nodes[ni].g = ng
			nodes[ni].f = ng + heuristic(nx, nz, tx, tz)
			nodes[ni].prev = cur.idx
			heap.Push(open, &nodes[ni])
		}
	}
	return nil, ErrNoPath
}

func inRange(g Grid, x, z int32) bool {
	return x >= 0 && z >= 0 && x < g.Width() && z < g.Height()
}

func heuristic(x, z, tx, tz int32) int {
	dx := int(x - tx)
	if dx < 0 {
		dx = -dx
	}
	dz := int(z - tz)
	if dz < 0 {
		dz = -dz
	}
	return dx + dz
}

func compress(w int, nodes []node, idx int) []int32 {
	raw := make([]int32, 0, 32)
	for idx >= 0 {
		raw = append(raw, int32(idx%w), int32(idx/w))
		idx = nodes[idx].prev
	}
	for i, j := 0, len(raw)-2; i < j; i, j = i+2, j-2 {
		raw[i], raw[j] = raw[j], raw[i]
		raw[i+1], raw[j+1] = raw[j+1], raw[i+1]
	}
	if len(raw) <= 4 {
		return raw
	}
	out := make([]int32, 0, len(raw)/2)
	out = append(out, raw[0], raw[1])
	for i := 2; i < len(raw)-2; i += 2 {
		px, pz := raw[i-2], raw[i-1]
		cx, cz := raw[i], raw[i+1]
		nx, nz := raw[i+2], raw[i+3]
		if (cx-px)*(nz-cz) == (cz-pz)*(nx-cx) {
			continue
		}
		out = append(out, cx, cz)
	}
	out = append(out, raw[len(raw)-2], raw[len(raw)-1])
	return out
}
