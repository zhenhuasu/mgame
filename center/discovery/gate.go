// Package discovery 中心服服务发现。
package discovery

import (
	"context"
	"fmt"
	"hash/crc32"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/registry"
)

// 服务器状态（客户端展示用）。
const (
	StatusOpen        = "open"
	StatusMaintenance = "maintenance"
	StatusComingSoon  = "coming_soon"
)

const virtualNodes = 128

// Gate 一个已注册的 gate 实例。
type Gate struct {
	ID       string `json:"id"`
	ServerID string `json:"server_id"`
	Addr     string `json:"addr"`
	URL      string `json:"url"`
	Protocol string `json:"protocol"`
	Path     string `json:"path,omitempty"`
}

// Server 按 serverId 聚合后的服务器视图。
type Server struct {
	ServerID    string     `json:"server_id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Recommended bool       `json:"recommended"`
	OpenAt      *time.Time `json:"open_at,omitempty"`
	Gates       []Gate     `json:"gates"`
}

type serverMeta struct {
	name        string
	status      string
	recommended bool
	openAt      *time.Time
}

type serverEntry struct {
	meta  serverMeta
	gates []Gate
	ring  *hashRing
}

// Directory 订阅 etcd gate 注册，按 serverId 分组并提供一致性哈希选择。
type Directory struct {
	reg registry.Registry
	log *logx.Logger

	mu      sync.RWMutex
	servers map[string]*serverEntry
}

// NewDirectory 创建 gate 目录。
func NewDirectory(reg registry.Registry) *Directory {
	return &Directory{
		reg:     reg,
		log:     logx.New("center.discovery"),
		servers: make(map[string]*serverEntry),
	}
}

// Start 订阅 gate 实例并同步首份快照。
func (d *Directory) Start(ctx context.Context) error {
	if d.reg == nil {
		return fmt.Errorf("gate discovery: registry required")
	}
	ch, err := d.reg.Watch(ctx, registry.ServiceGate)
	if err != nil {
		return fmt.Errorf("watch gates: %w", err)
	}
	select {
	case insts, ok := <-ch:
		if !ok {
			return fmt.Errorf("watch gates: closed before initial snapshot")
		}
		d.apply(insts)
	case <-ctx.Done():
		return ctx.Err()
	}
	go d.loop(ctx, ch)
	return nil
}

func (d *Directory) loop(ctx context.Context, ch <-chan []registry.Instance) {
	for {
		select {
		case <-ctx.Done():
			return
		case insts, ok := <-ch:
			if !ok {
				d.log.Warnf("gate watch closed")
				return
			}
			d.apply(insts)
		}
	}
}

// Servers 返回按 serverId 排序的服务器快照。
func (d *Directory) Servers() []Server {
	d.mu.RLock()
	defer d.mu.RUnlock()

	out := make([]Server, 0, len(d.servers))
	for _, e := range d.servers {
		out = append(out, Server{
			ServerID:    e.gates[0].ServerID,
			Name:        e.meta.name,
			Status:      e.meta.status,
			Recommended: e.meta.recommended,
			OpenAt:      e.meta.openAt,
			Gates:       append([]Gate(nil), e.gates...),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ServerID < out[j].ServerID })
	return out
}

// Pick 按客户端 key（通常为 IP）为指定 serverId 选择一个 gate。
func (d *Directory) Pick(serverID, key string) (Gate, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	e, ok := d.servers[serverID]
	if !ok || e.ring == nil {
		return Gate{}, false
	}
	return e.ring.pick(key)
}

func (d *Directory) apply(insts []registry.Instance) {
	type candidate struct {
		gate Gate
		meta map[string]string
	}
	grouped := make(map[string][]candidate)
	for _, inst := range insts {
		if strings.TrimSpace(inst.ServerID) == "" {
			continue
		}
		g, err := gateFromInstance(inst)
		if err != nil {
			d.log.Warnf("skip gate server_id=%s id=%s addr=%q: %v", inst.ServerID, inst.ID, inst.Addr, err)
			continue
		}
		grouped[inst.ServerID] = append(grouped[inst.ServerID], candidate{gate: g, meta: inst.Meta})
	}

	next := make(map[string]*serverEntry, len(grouped))
	for serverID, candidates := range grouped {
		if len(candidates) == 0 {
			continue
		}
		sort.Slice(candidates, func(i, j int) bool { return candidates[i].gate.ID < candidates[j].gate.ID })
		chosen := parseServerMeta(serverID, candidates[0].meta)
		for _, c := range candidates[1:] {
			other := parseServerMeta(serverID, c.meta)
			if !metaEqual(chosen, other) {
				d.log.Warnf("gate metadata conflict server_id=%s id=%s; using gate=%s", serverID, c.gate.ID, candidates[0].gate.ID)
			}
		}
		gates := make([]Gate, 0, len(candidates))
		for _, c := range candidates {
			gates = append(gates, c.gate)
		}
		next[serverID] = &serverEntry{meta: chosen, gates: gates, ring: newHashRing(gates)}
	}

	d.mu.Lock()
	d.servers = next
	d.mu.Unlock()
}

func gateFromInstance(inst registry.Instance) (Gate, error) {
	addr := strings.TrimSpace(inst.Addr)
	if addr == "" {
		return Gate{}, fmt.Errorf("empty addr")
	}
	protocol := strings.ToLower(strings.TrimSpace(inst.Meta["protocol"]))
	if protocol != "ws" && protocol != "wss" {
		protocol = "ws"
	}
	path := strings.TrimSpace(inst.Meta["path"])
	if path == "" {
		path = "/ws"
	}
	raw := addr
	if !strings.Contains(raw, "://") {
		raw = protocol + "://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Gate{}, fmt.Errorf("parse url: %w", err)
	}
	if u.Host == "" {
		return Gate{}, fmt.Errorf("missing host")
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return Gate{}, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = path
	}
	host := u.Hostname()
	if host == "" {
		return Gate{}, fmt.Errorf("missing hostname")
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return Gate{}, fmt.Errorf("unspecified host %q", host)
	}
	return Gate{
		ID:       inst.ID,
		ServerID: inst.ServerID,
		Addr:     addr,
		URL:      u.String(),
		Protocol: u.Scheme,
		Path:     u.Path,
	}, nil
}

func parseServerMeta(serverID string, meta map[string]string) serverMeta {
	name := strings.TrimSpace(meta["server_name"])
	if name == "" {
		name = serverID
	}
	status := strings.TrimSpace(meta["server_status"])
	switch status {
	case StatusOpen, StatusMaintenance, StatusComingSoon:
	case "":
		status = StatusOpen
	default:
		status = StatusOpen
	}
	recommended := false
	if raw := strings.TrimSpace(meta["server_recommended"]); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			recommended = v
		}
	}
	var openAt *time.Time
	if raw := strings.TrimSpace(meta["server_open_at"]); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			openAt = &t
		}
	}
	return serverMeta{name: name, status: status, recommended: recommended, openAt: openAt}
}

func metaEqual(a, b serverMeta) bool {
	if a.name != b.name || a.status != b.status || a.recommended != b.recommended {
		return false
	}
	if a.openAt == nil || b.openAt == nil {
		return a.openAt == nil && b.openAt == nil
	}
	return a.openAt.Equal(*b.openAt)
}

type hashRing struct {
	points []uint32
	owner  []Gate
}

type ringPoint struct {
	hash uint32
	gate Gate
}

func newHashRing(gates []Gate) *hashRing {
	points := make([]ringPoint, 0, len(gates)*virtualNodes)
	used := make(map[uint32]struct{}, len(gates)*virtualNodes)
	for _, g := range gates {
		for i := 0; i < virtualNodes; i++ {
			h := crc32.ChecksumIEEE([]byte(g.ID + "#" + strconv.Itoa(i)))
			for {
				if _, ok := used[h]; !ok {
					break
				}
				h++
			}
			used[h] = struct{}{}
			points = append(points, ringPoint{hash: h, gate: g})
		}
	}
	sort.Slice(points, func(i, j int) bool { return points[i].hash < points[j].hash })

	r := &hashRing{points: make([]uint32, len(points)), owner: make([]Gate, len(points))}
	for i, p := range points {
		r.points[i] = p.hash
		r.owner[i] = p.gate
	}
	return r
}

func (r *hashRing) pick(key string) (Gate, bool) {
	if len(r.points) == 0 {
		return Gate{}, false
	}
	if key == "" {
		key = "unknown"
	}
	h := crc32.ChecksumIEEE([]byte(key))
	idx := sort.Search(len(r.points), func(i int) bool { return r.points[i] >= h })
	if idx == len(r.points) {
		idx = 0
	}
	return r.owner[idx], true
}
