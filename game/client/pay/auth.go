package pay

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

func signRegisterPay(secret, clientID, serverID string) *pb.RegisterPay {
	req := &pb.RegisterPay{ClientId: clientID, ServerId: serverID}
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
