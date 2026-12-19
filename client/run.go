package main

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/peer"
	"github.com/davyxu/cellnet/proc"
	"github.com/golang-jwt/jwt/v5"
	logx "github.com/zhenhuasu/mgame/core/log"

	pb "github.com/zhenhuasu/mgame/proto"
)

func run(o *cliOptions) {
	if err := logx.Init(logx.Options{
		Service: "client",
		Level:   o.logLevel,
		Format:  o.logFormat,
	}); err != nil {
		log.Fatalf("init log: %v", err)
	}
	defer logx.Close()
	logx.RedirectCellnet()

	queue := cellnet.NewEventQueue()
	p := peer.NewGenericPeer("gorillaws.Connector", "client", o.addr, queue)

	events := make(chan evt, 64)
	// done 由外部关闭，handler 内 once 保护
	done := make(chan struct{})

	proc.BindProcessorHandler(p, "gorillaws.ltv", func(ev cellnet.Event) {
		handleEvent(ev.Message(), events, done)
	})

	p.Start()
	queue.StartLoop()

	exit := func(code int) {
		p.(cellnet.GenericPeer).Stop()
		queue.StopLoop()
		_ = logx.Sync()
		os.Exit(code)
	}

	// 等待指定事件类型；找到返回 (payload, true)，断开/连接失败/超时返回 (nil, false)
	waitFor := func(kind string, timeout time.Duration) (interface{}, bool) {
		deadline := time.After(timeout)
		for {
			select {
			case e := <-events:
				if e.kind == kind {
					return e.raw, true
				}
				if e.kind == "closed" || e.kind == "connecterr" {
					return nil, false
				}
				// 非目标事件丢弃（notify/kick 已由 handler 打日志）
			case <-deadline:
				return nil, false
			case <-done:
				return nil, false
			}
		}
	}

	// 1. 连接
	if _, ok := waitFor("connected", 5*time.Second); !ok {
		log.Errorf("connect timeout")
		exit(1)
	}
	log.Infof("connected")

	// 2. Ping 回环（无登录参数时只做这个）
	if o.uid <= 0 {
		connectorSession(p).Send(&pb.PingReq{Timestamp: time.Now().UnixMilli()})
		if _, ok := waitFor("pingack", 3*time.Second); !ok {
			log.Errorf("ping timeout")
			exit(1)
		}
		time.Sleep(100 * time.Millisecond)
		exit(0)
	}

	// 3. 登录（-jwt-secret 非空时本地签发 token）
	conn := connectorSession(p)
	loginToken := o.token
	if o.jwtSecret != "" {
		t, err := signJWT(o.jwtSecret, o.uid, o.account)
		if err != nil {
			log.Errorf("sign jwt: %v", err)
			exit(1)
		}
		loginToken = t
	}
	conn.Send(&pb.LoginReq{Account: o.account, Uid: o.uid, Token: loginToken, Version: o.version})
	rawAck, ok := waitFor("loginack", 3*time.Second)
	if !ok {
		log.Errorf("login ack timeout")
		exit(1)
	}
	ack := rawAck.(*pb.LoginAck)
	if ack.Code != 0 {
		log.Errorf("login failed code=%d reason=%q", ack.Code, ack.Reason)
		exit(1)
	}
	log.Infof("login ok uid=%d roles=%d", ack.Uid, len(ack.Roles))
	for _, r := range ack.Roles {
		log.Infof("  role id=%d name=%q level=%d", r.RoleId, r.Name, r.Level)
	}

	createRole := func() *pb.RoleInfo {
		conn.Send(&pb.CreateRoleReq{Name: o.roleName})
		raw, ok := waitFor("createroleack", 3*time.Second)
		if !ok {
			log.Errorf("create role ack timeout")
			exit(1)
		}
		crAck := raw.(*pb.CreateRoleAck)
		if crAck.Code != 0 {
			log.Errorf("create role failed code=%d reason=%q", crAck.Code, crAck.Reason)
			exit(1)
		}
		log.Infof("create role ok id=%d name=%q level=%d", crAck.Role.RoleId, crAck.Role.Name, crAck.Role.Level)
		return crAck.Role
	}
	enterGame := func(id int64) *pb.RoleInfo {
		conn.Send(&pb.EnterGameReq{RoleId: id})
		raw, ok := waitFor("entergameack", 3*time.Second)
		if !ok {
			log.Errorf("enter game ack timeout")
			exit(1)
		}
		egAck := raw.(*pb.EnterGameAck)
		if egAck.Code != 0 {
			log.Errorf("enter game failed code=%d reason=%q", egAck.Code, egAck.Reason)
			exit(1)
		}
		log.Infof("enter game ok role_id=%d name=%q level=%d exp=%d power=%d",
			egAck.Role.RoleId, egAck.Role.Name, egAck.Role.Level, egAck.Role.Exp, egAck.Role.Power)
		return egAck.Role
	}

	var currentRole *pb.RoleInfo
	switch o.flow {
	case "create":
		currentRole = enterGame(createRole().RoleId)
	case "enter":
		currentRole = enterGame(o.roleID)
	default:
		if len(ack.Roles) == 0 {
			currentRole = enterGame(createRole().RoleId)
		} else {
			id := o.roleID
			if id == 0 {
				id = ack.Roles[0].RoleId
			}
			currentRole = enterGame(id)
		}
	}

	if o.rankOp != "" {
		runRank(conn, o.rankOp, o.rankBoard, o.rankOffset, o.rankLimit, currentRole, waitFor, exit)
	}
	if o.taskOp != "" {
		runTask(conn, o.taskOp, o.taskID, waitFor, exit)
	}
	if o.itemOp != "" {
		runItem(conn, o.itemOp, o.itemID, o.itemCount, waitFor, exit)
	}
	if o.payOp != "" {
		runPay(conn, payOpts{
			op: o.payOp, product: o.payProduct, platform: o.payPlatform,
			order: o.payOrder, clientOrder: o.payClientID,
		}, waitFor, exit)
	}
	if o.chatOp != "" {
		runChat(conn, chatOpts{
			op: o.chatOp, content: o.chatContent, to: o.chatTo,
			channel: o.chatChannel, after: o.chatAfter, limit: int32(o.chatLimit), seq: o.chatSeq,
			requestID: o.chatRequestID,
		}, waitFor, exit)
	}
	if o.mailOp != "" {
		runMail(conn, mailOpts{
			op: o.mailOp, mailID: o.mailID, offset: int32(o.mailOffset),
			limit: int32(o.mailLimit), onlyUnread: o.mailUnread,
		}, waitFor, exit)
	}
	if o.activityOp != "" {
		runActivity(conn, activityOpts{op: o.activityOp, id: o.activityID}, waitFor, exit)
	}
	if o.worldOp != "" {
		runWorld(conn, worldOpts{
			op: o.worldOp, centerX: int32(o.worldCenterX), centerZ: int32(o.worldCenterZ),
			radius: int32(o.worldRadius), tileID: o.worldTile,
			units: o.worldUnits, marchID: o.worldMarchID, purpose: o.worldPurpose,
			battleID: o.worldBattleID, casterID: o.worldCasterID, skillID: o.worldSkillID,
			targetID: o.worldTargetID, action: o.worldAction, clientSeq: o.worldClientSeq,
			clientTick: int32(o.worldClientTick), fromTick: int32(o.worldFromTick),
			limit: int32(o.worldLimit), stop: o.worldStop,
		}, waitFor, exit)
	}
	if o.guildOp != "" {
		runGuild(conn, guildOpts{
			op: o.guildOp, name: o.guildName, id: o.guildID,
			target: o.targetRole, targetName: o.targetName, notice: o.notice,
			joinMode: o.joinMode, position: o.position, accept: o.accept,
		}, waitFor, exit)
	}

	if o.hello {
		conn.Send(&pb.HelloReq{Content: o.content})
		rawHl, ok := waitFor("helloack", 3*time.Second)
		if !ok {
			log.Errorf("hello ack timeout")
			exit(1)
		}
		hlAck := rawHl.(*pb.HelloAck)
		if hlAck.Content != o.content {
			log.Errorf("hello content mismatch: got %q want %q", hlAck.Content, o.content)
			exit(1)
		}
		log.Infof("hello ok content=%q", hlAck.Content)
	}

	if o.broadcast {
		var uids []int64
		for _, s := range strings.Split(o.uids, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			v, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				log.Errorf("bad uids %q: %v", o.uids, err)
				exit(1)
			}
			uids = append(uids, v)
		}
		conn.Send(&pb.BroadcastReq{Uids: uids, Content: o.content})
		rawBc, ok := waitFor("broadcastack", 3*time.Second)
		if !ok {
			log.Errorf("broadcast ack timeout")
			exit(1)
		}
		bcAck := rawBc.(*pb.BroadcastAck)
		log.Infof("BroadcastAck count=%d", bcAck.Count)
	}

	if o.logout {
		conn.Send(&pb.LogoutReq{})
		rawLg, ok := waitFor("logoutack", 3*time.Second)
		if !ok {
			log.Errorf("logout ack timeout")
			exit(1)
		}
		lgAck := rawLg.(*pb.LogoutAck)
		if lgAck.Code != 0 {
			log.Errorf("logout failed code=%d reason=%q", lgAck.Code, lgAck.Reason)
			exit(1)
		}
		log.Infof("logout ok")
	}

	if o.wait > 0 {
		timer := time.After(o.wait)
	loop:
		for {
			select {
			case e := <-events:
				if e.kind == "closed" || e.kind == "connecterr" {
					break loop
				}
				// notify/kick 已由 handler 打日志
			case <-timer:
				break loop
			case <-done:
				break loop
			}
		}
	}

	exit(0)
}

// connectorSession 取默认会话
func connectorSession(p cellnet.Peer) cellnet.Session {
	return p.(cellnet.WSConnector).Session()
}

// signJWT 本地签发 HS256 测试 token
func signJWT(secret string, uid int64, account string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"uid":     uid,
		"account": account,
		"iat":     now.Unix(),
		"exp":     now.Add(time.Hour).Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}
