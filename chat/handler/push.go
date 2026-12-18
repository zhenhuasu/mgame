package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/chat/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// Push 实现 service.Notifier：广播 Shell 给全部已握手 game，由 game 按目标下发
func (h *Handler) Push(msg *model.Message, d model.Delivery) {
	scope := "targeted"
	if d.All {
		scope = "all"
	}
	chatPushes.WithLabelValues(scope).Inc()
	out := &pb.ChatPush{
		All:           d.All,
		RoleIds:       d.RoleIDs,
		ExcludeRoleId: d.Exclude,
		Message:       toPBMessage(msg),
	}
	if h.mq != nil {
		h.publishPush(out)
		return
	}
	for _, ses := range h.sessions {
		ses.Send(out)
	}
}

// publishPush MQ 模式把推送写入 JetStream；每个 game 实例用临时消费者只接收新消息。
func (h *Handler) publishPush(out *pb.ChatPush) {
	data, err := link.EncodePush(out)
	if err != nil {
		log.Errorf("encode mq chat push: %v", err)
		return
	}
	header, err := h.topo.SignHeaders(time.Now())
	if err != nil {
		log.Errorf("sign mq chat push: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mq.Publish(ctx, mqMessage(h.topo.PushSubject(), header, data)); err != nil {
		log.Warnf("publish mq chat push: %v", err)
	}
}

// reply 编码回包并经 ChatS2C 返回给来源 game
func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	out, err := encodeReply(uid, msg)
	if err != nil {
		log.Errorf("encode chat reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(out)
}

// encodeReply 把最终 Ack 包进 ChatS2C，TCP 直接发送，MQ 作为 RPC 响应负载。
func encodeReply(uid int64, msg interface{}) (*pb.ChatS2C, error) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		return nil, err
	}
	return &pb.ChatS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data}, nil
}
