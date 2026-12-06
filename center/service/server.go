package service

import "github.com/zhenhuasu/mgame/center/discovery"

// ClientServers 返回公开服务器列表；每个 serverId 按客户端 IP 一致性哈希选一个 gate。
func (m *Manager) ClientServers(clientIP string) []ClientServerView {
	return m.clientServers(clientIP)
}

func (m *Manager) clientServers(clientIP string) []ClientServerView {
	if m.gates == nil {
		return []ClientServerView{}
	}
	servers := m.gates.Servers()
	out := make([]ClientServerView, 0, len(servers))
	for _, s := range servers {
		g, ok := m.gates.Pick(s.ServerID, clientIP)
		if !ok {
			continue
		}
		out = append(out, ClientServerView{
			ServerID:    s.ServerID,
			Name:        s.Name,
			GateURL:     g.URL,
			Status:      s.Status,
			Recommended: s.Recommended,
			OpenAt:      s.OpenAt,
		})
	}
	return out
}

// ListServers 管理端只读服务器视图（按 serverId 分组展示全部 gate）。
func (m *Manager) ListServers() []discovery.Server {
	if m.gates == nil {
		return []discovery.Server{}
	}
	return m.gates.Servers()
}
