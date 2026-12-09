// Package guild game→guild 内网 HMAC 握手。
package guild

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

// signRegisterGame 构造带 HMAC 的握手消息；密钥为空则留空（联调）
func signRegisterGame(secret, gameID, serverID string) *pb.RegisterGame {
	req := &pb.RegisterGame{GameId: gameID, ServerId: serverID}
	if secret == "" {
		return req
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return req
	}
	req.Ts = time.Now().Unix()
	req.Nonce = hex.EncodeToString(b[:])
	req.Hmac = auth.SignPeer(secret, gameID, req.Ts, req.Nonce)
	return req
}
