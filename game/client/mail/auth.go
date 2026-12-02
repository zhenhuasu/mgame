package mail

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/zhenhuasu/mgame/core/auth"

	pb "github.com/zhenhuasu/mgame/proto"
)

// mailSecret game↔mail 共享密钥（SetSecret 注入；空 = 不校验，仅联调）
var mailSecret string

// SetSecret 注入内网共享密钥，须在建连接前调用
func SetSecret(s string) {
	mailSecret = s
}

// signRegisterMail 构造带 HMAC 的握手消息；密钥为空则留空（联调）
func signRegisterMail(clientID, serverID string) *pb.RegisterMail {
	req := &pb.RegisterMail{ClientId: clientID, ServerId: serverID}
	if mailSecret == "" {
		return req
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return req
	}
	req.Ts = time.Now().Unix()
	req.Nonce = hex.EncodeToString(b[:])
	req.Hmac = auth.SignPeer(mailSecret, clientID, req.Ts, req.Nonce)
	return req
}
