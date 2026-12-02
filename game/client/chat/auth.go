package chat

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

// chatSecret game↔chat 共享密钥（SetSecret 注入；空 = 不校验，仅联调）
var chatSecret string

// SetSecret 注入内网共享密钥，须在建连接前调用
func SetSecret(s string) {
	chatSecret = s
}

// signRegisterChat 构造带 HMAC 的握手消息；密钥为空则留空（联调）
func signRegisterChat(gameID, serverID string) *pb.RegisterChat {
	req := &pb.RegisterChat{GameId: gameID, ServerId: serverID}
	if chatSecret == "" {
		return req
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return req
	}
	req.Ts = time.Now().Unix()
	req.Nonce = hex.EncodeToString(b[:])
	req.Hmac = auth.SignPeer(chatSecret, gameID, req.Ts, req.Nonce)
	return req
}
