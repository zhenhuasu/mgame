package mail

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

// signRegisterMail 构造带 HMAC 的握手消息；密钥为空则留空（联调）
func signRegisterMail(secret, clientID, serverID string) *pb.RegisterMail {
	req := &pb.RegisterMail{ClientId: clientID, ServerId: serverID}
	if secret == "" {
		return req
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return req
	}
	req.Ts = time.Now().Unix()
	req.Nonce = hex.EncodeToString(b[:])
	req.Hmac = auth.SignPeer(secret, clientID, req.Ts, req.Nonce)
	return req
}
