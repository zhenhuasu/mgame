package frontend

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	pb "github.com/zhenhuasu/mgame/proto"
)

// forwardC2S 未被 gate 处理的业务消息 → 编码后经所属 game 转发（net 默认处理）
func (s *Server) forwardC2S(ev cellnet.Event) {
	if ev.Session().Peer().TypeName() != "gorillaws.Acceptor" {
		return
	}
	ses := ev.Session()
	msg := ev.Message()

	uid, ok := s.requireLogin(ev)
	if !ok {
		gateForwards.WithLabelValues("not_logged_in").Inc()
		log.Debugf("drop unlogged/expired msg %T session=%d", msg, ses.ID())
		return
	}
	fwd, err := EncodeTransmit(uid, msg)
	if err != nil {
		gateForwards.WithLabelValues("encode_error").Inc()
		log.Errorf("encode forward uid=%d msg=%T: %v", uid, msg, err)
		return
	}
	if !s.games.SendToUID(uid, fwd) {
		gateForwards.WithLabelValues("unavailable").Inc()
		log.Warnf("game unavailable uid=%d msg=%T", uid, msg)
		return
	}
	gateForwards.WithLabelValues("ok").Inc()
}

// EncodeTransmit 将业务消息编码为通用 Transmit 信封
func EncodeTransmit(uid int64, msg interface{}) (*pb.Transmit, error) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		return nil, err
	}
	return &pb.Transmit{Uid: uid, MsgId: uint32(meta.ID), Payload: data}, nil
}
