package main

import (
	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/core/registry"
)

func newDiscovery(reg registry.Registry, service, serverID string, fallback []string) discover.Discovery {
	d := discover.Static(fallback)
	if reg != nil {
		return discover.NewRegistry(reg, service, serverID, d)
	}
	return d
}
