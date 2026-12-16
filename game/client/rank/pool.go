// Package rank game→rank 内网：连接池、HMAC 握手、排行榜更新与变更通知。
package rank

import (
	"context"
	"sync"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"
	"github.com/zhenhuasu/mgame/game/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.rankclient")

// Forwarder 下行投递回调（game handler 实现：排名变化通知）
type Forwarder interface {
	NotifyRankChange(roleID int64, board pb.RankBoard, oldRank, newRank int32, score int64)
}

// Pool game→rank 连接池：公共连接管理来自 client.Pool，
// rank 在 RegisterRankAck 成功后才标记可发送。
type Pool struct {
	*client.Pool

	mu  sync.RWMutex
	fwd Forwarder
}

// New 创建连接池
func New(gameID, serverID, secret string, dis discover.Discovery) *Pool {
	return &Pool{
		Pool: client.NewPool(client.Options{
			Service:   "rank",
			Logger:    log,
			Discovery: dis,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterRank(secret, gameID, serverID))
			},
		}),
	}
}

// Start 注册 rank 协议并订阅 rank 实例发现
func (g *Pool) Start(ctx context.Context) {
	g.Pool.Start(ctx, func() { registerHandlers(g) })
}

// SetForwarder 注入下行投递回调，须在 Start 之前调用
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

// UpdateRole 上报战力/等级/击杀三条覆盖更新
func (g *Pool) UpdateRole(uid int64, role *model.Role) bool {
	ok := true
	ok = g.send(uid, role, pb.RankBoard_RANK_BOARD_POWER, role.Power) && ok
	ok = g.send(uid, role, pb.RankBoard_RANK_BOARD_LEVEL, int64(role.Level)) && ok
	ok = g.send(uid, role, pb.RankBoard_RANK_BOARD_KILL, role.WorldKills) && ok
	return ok
}

func (g *Pool) send(uid int64, role *model.Role, board pb.RankBoard, value int64) bool {
	update := &pb.RankUpdate{
		Profile: &pb.RankProfile{
			RoleId: role.ID,
			Name:   role.Name,
			Avatar: role.Avatar,
			Level:  role.Level,
		},
		Board: board,
		Mode:  pb.RankUpdateMode_RANK_UPDATE_OVERWRITE,
		Value: value,
	}
	data, meta, err := encode(update)
	if err != nil {
		log.Errorf("encode rank update role=%d board=%d: %v", role.ID, board, err)
		return false
	}
	return g.Pool.Send(&pb.Transmit{
		Uid:       uid,
		RoleId:    role.ID,
		RoleName:  role.Name,
		RoleLevel: role.Level,
		MsgId:     uint32(meta.ID),
		Payload:   data,
	})
}
