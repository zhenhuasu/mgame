package rank

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

func signRegisterRank(secret, gameID, serverID string) *pb.RegisterRank {
	req := &pb.RegisterRank{ClientId: gameID, Kind: "game", ServerId: serverID}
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
