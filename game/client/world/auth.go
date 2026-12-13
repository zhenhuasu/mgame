package world

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

// signRegisterWorld 构造带 HMAC 的握手消息；密钥为空则留空（联调）。
func signRegisterWorld(secret, gameID, serverID string) *pb.RegisterWorld {
	req := &pb.RegisterWorld{GameId: gameID, ServerId: serverID}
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
