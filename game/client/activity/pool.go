package activity

import (
	"context"
	"sync"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/golog"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = golog.New("game.activityclient")

type Forwarder interface {
	SyncActivities(defs []*pb.ActivityDefinition)
}

type Pool struct {
	*client.Pool

	mu  sync.RWMutex
	fwd Forwarder
}

func New(gameID string, dis discover.Discovery) *Pool {
	return &Pool{
		Pool: client.NewPool(client.Options{
			Service:         "activity",
			Logger:          log,
			Discovery:       dis,
			MarkUpOnConnect: true,
			RequireAuth:     true,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterActivity(gameID))
			},
		}),
	}
}

func (g *Pool) Start(ctx context.Context) {
	g.Pool.Start(ctx, func() { registerHandlers(g) })
}

func (g *Pool) SetForwarder(f Forwarder) {
	g.mu.Lock()
	g.fwd = f
	g.mu.Unlock()
}

func (g *Pool) forwarder() Forwarder {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.fwd
}
