package pay

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

var paySecret string

// SetSecret 注入 game↔pay 共享密钥，须在建连接前调用。
func SetSecret(s string) { paySecret = s }

func signRegisterPay(clientID, serverID string) *pb.RegisterPay {
	req := &pb.RegisterPay{ClientId: clientID, ServerId: serverID}
	if paySecret == "" {
		return req
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return req
	}
	req.Ts = time.Now().Unix()
	req.Nonce = hex.EncodeToString(b[:])
	req.Hmac = auth.SignPeer(paySecret, clientID, req.Ts, req.Nonce)
	return req
}
