package activity

import (
	"context"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.activityclient")

type Forwarder interface {
	SyncActivities(defs []*pb.ActivityDefinition)
}

type Pool struct {
	*client.Pool

	serverID string
	index    int32
	openAt   time.Time

	mu  sync.RWMutex
	fwd Forwarder
}

func New(gameID, serverID, secret string, index int32, openAt time.Time, dis discover.Discovery) *Pool {
	return &Pool{
		serverID: serverID,
		index:    index,
		openAt:   openAt,
		Pool: client.NewPool(client.Options{
			Service:         "activity",
			Logger:          log,
			Discovery:       dis,
			MarkUpOnConnect: true,
			RequireAuth:     true,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterActivity(secret, gameID, serverID, index, openAt))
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
