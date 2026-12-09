package activity

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

func signRegisterActivity(secret, clientID, serverID string, index int32, openAt time.Time) *pb.RegisterActivity {
	req := &pb.RegisterActivity{ClientId: clientID, ServerId: serverID, Index: index}
	if !openAt.IsZero() {
		req.ServerOpenAt = openAt.Unix()
		_, offset := openAt.Zone()
		req.ServerOpenAtOffset = int32(offset)
	}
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
