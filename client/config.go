package main

import (
	"flag"
	"time"
)

type cliOptions struct {
	addr            string
	account         string
	uid             int64
	token           string
	jwtSecret       string
	version         string
	broadcast       bool
	uids            string
	content         string
	logout          bool
	hello           bool
	roleID          int64
	flow            string
	roleName        string
	wait            time.Duration
	guildOp         string
	guildName       string
	guildID         int64
	targetRole      int64
	targetName      string
	notice          string
	joinMode        string
	position        string
	accept          bool
	rankOp          string
	rankBoard       string
	rankOffset      int
	rankLimit       int
	taskOp          string
	taskID          int64
	itemOp          string
	itemID          int64
	itemCount       int64
	chatOp          string
	chatContent     string
	chatTo          int64
	chatChannel     string
	chatAfter       int64
	chatLimit       int
	chatSeq         int64
	chatRequestID   string
	mailOp          string
	mailID          int64
	mailOffset      int
	mailLimit       int
	mailUnread      bool
	activityOp      string
	activityID      int64
	payOp           string
	payProduct      int64
	payPlatform     string
	payOrder        int64
	payClientID     string
	worldOp         string
	worldCenterX    int
	worldCenterZ    int
	worldRadius     int
	worldTile       int64
	worldUnits      string
	worldMarchID    int64
	worldPurpose    string
	worldBattleID   int64
	worldCasterID   int64
	worldSkillID    int64
	worldTargetID   int64
	worldAction     string
	worldClientSeq  int64
	worldClientTick int
	worldFromTick   int
	worldLimit      int
	worldStop       bool
	logLevel        string
	logFormat       string
}

func parseFlags() *cliOptions {
	o := &cliOptions{}
	flag.StringVar(&o.addr, "addr", "ws://127.0.0.1:8801/ws", "ws:// 或 wss:// 地址")
	flag.StringVar(&o.account, "account", "", "账号（空=仅 Ping 测试）")
	flag.Int64Var(&o.uid, "uid", 0, "uid（>0 触发登录流程）")
	flag.StringVar(&o.token, "token", "", "token")
	flag.StringVar(&o.jwtSecret, "jwt-secret", "", "非空则本地签发 HS256 token（覆盖 -token）")
	flag.StringVar(&o.version, "version", "1.0.0", "客户端版本号（随登录上报）")
	flag.BoolVar(&o.broadcast, "broadcast", false, "登录后触发一次广播")
	flag.StringVar(&o.uids, "uids", "", "广播 uid 列表，逗号分隔；空=全局")
	flag.StringVar(&o.content, "content", "hello", "广播内容")
	flag.BoolVar(&o.logout, "logout", false, "广播后发送退出")
	flag.BoolVar(&o.hello, "hello", false, "登录后发送 HelloReq（经 gate→game 全链路）")
	flag.Int64Var(&o.roleID, "role", 0, "进入游戏的角色 id（0=按 -flow 自动处理；-flow enter 时 0 原样交服务端默认处理）")
	flag.StringVar(&o.flow, "flow", "", "进入流程：create=先建角色；enter=按 -role 直接进入；空=有角色进入/无角色先建")
	flag.StringVar(&o.roleName, "role-name", "", "CreateRole 角色名（空=账号名）")
	flag.DurationVar(&o.wait, "wait", 2*time.Second, "登录/广播后等待通知的时长")
	flag.StringVar(&o.guildOp, "guild", "", "公会操作: create|join|leave|kick|transfer|notice|disband|info|list.md|invite|invites|respond|set-join-mode|set-position")
	flag.StringVar(&o.guildName, "guild-name", "", "创建公会名")
	flag.Int64Var(&o.guildID, "guild-id", 0, "公会 id（join/info/respond/set-* 用；info 0=自己所在公会）")
	flag.Int64Var(&o.targetRole, "target-role", 0, "目标角色 id（kick/transfer/invite/set-position）")
	flag.StringVar(&o.targetName, "target-name", "", "目标角色名（invite 且 -target-role=0 时按名解析）")
	flag.StringVar(&o.notice, "notice", "", "公告内容（notice）")
	flag.StringVar(&o.joinMode, "join-mode", "", "加入方式: open|invite_only")
	flag.StringVar(&o.position, "position", "", "职位: vice|member")
	flag.BoolVar(&o.accept, "accept", false, "响应邀请：true=接受，false=拒绝")
	flag.StringVar(&o.rankOp, "rank", "", "排行榜操作: list.md")
	flag.StringVar(&o.rankBoard, "rank-board", "power", "榜单: power|level|kill")
	flag.IntVar(&o.rankOffset, "rank-offset", 0, "榜单偏移")
	flag.IntVar(&o.rankLimit, "rank-limit", 20, "榜单条数")
	flag.StringVar(&o.taskOp, "task", "", "任务操作: list.md|claim")
	flag.Int64Var(&o.taskID, "task-id", 0, "任务 id（claim 用）")
	flag.StringVar(&o.itemOp, "item", "", "道具操作: list.md|use")
	flag.Int64Var(&o.itemID, "item-id", 0, "道具 id（use 用）")
	flag.Int64Var(&o.itemCount, "item-count", 1, "使用数量（use 用）")
	flag.StringVar(&o.chatOp, "chat", "", "聊天操作: world|guild|private|history|read")
	flag.StringVar(&o.chatContent, "chat-content", "hello", "聊天内容")
	flag.Int64Var(&o.chatTo, "chat-to", 0, "私聊/历史/已读的对端角色 id")
	flag.StringVar(&o.chatChannel, "chat-channel", "world", "历史/已读频道: world|guild|private")
	flag.Int64Var(&o.chatAfter, "chat-after", 0, "历史起点 seq，>0 取之后；0=最近")
	flag.IntVar(&o.chatLimit, "chat-limit", 20, "历史条数")
	flag.Int64Var(&o.chatSeq, "chat-seq", 0, "已读推进到的 seq")
	flag.StringVar(&o.chatRequestID, "chat-request-id", "", "聊天发送幂等键（可选）")
	flag.StringVar(&o.mailOp, "mail", "", "邮件操作: list.md|detail|read|claim")
	flag.Int64Var(&o.mailID, "mail-id", 0, "邮件 id（detail/read/claim 用）")
	flag.IntVar(&o.mailOffset, "mail-offset", 0, "邮件列表偏移")
	flag.IntVar(&o.mailLimit, "mail-limit", 20, "邮件列表条数")
	flag.BoolVar(&o.mailUnread, "mail-unread", false, "邮件列表只看未读")
	flag.StringVar(&o.activityOp, "activity", "", "活动操作: list.md|claim")
	flag.Int64Var(&o.activityID, "activity-id", 0, "活动 id（claim 用）")
	flag.StringVar(&o.payOp, "pay", "", "支付操作: list.md|create|query")
	flag.Int64Var(&o.payProduct, "pay-product", 0, "商品 id（create 用）")
	flag.StringVar(&o.payPlatform, "pay-platform", "apple", "支付平台: apple|google")
	flag.Int64Var(&o.payOrder, "pay-order", 0, "支付订单号（query 用）")
	flag.StringVar(&o.payClientID, "pay-client-order", "", "客户端幂等订单号（create 用）")
	flag.StringVar(&o.worldOp, "world", "", "大地图操作: sync|viewport|tile|units|march-create|march-cancel|march-list.md|battle-cast|battle-action|battle-snapshot|battle-replay|battle-spectate")
	flag.IntVar(&o.worldCenterX, "world-x", 0, "视口中心 x（x/z 均为 0 时以主城为中心）")
	flag.IntVar(&o.worldCenterZ, "world-z", 0, "视口中心 z")
	flag.IntVar(&o.worldRadius, "world-radius", 1, "视口 chunk 半径")
	flag.Int64Var(&o.worldTile, "world-tile", 0, "地块 id（tile/march-create 用）")
	flag.StringVar(&o.worldUnits, "world-units", "1001:10", "出征单位，如 1001:10,1002:5")
	flag.Int64Var(&o.worldMarchID, "world-march-id", 0, "行军 id（march-cancel 用）")
	flag.StringVar(&o.worldPurpose, "world-purpose", "attack", "行军目的: attack|occupy|collect|reinforce")
	flag.Int64Var(&o.worldBattleID, "world-battle-id", 0, "战斗 id（battle-* 用）")
	flag.Int64Var(&o.worldCasterID, "world-caster-id", 0, "施法单位 id（battle-cast 用）")
	flag.Int64Var(&o.worldSkillID, "world-skill-id", 0, "技能 id（battle-cast 用）")
	flag.Int64Var(&o.worldTargetID, "world-target-id", 0, "目标单位 id（battle-cast 用）")
	flag.StringVar(&o.worldAction, "world-action", "retreat", "战斗动作: retreat")
	flag.Int64Var(&o.worldClientSeq, "world-client-seq", 0, "客户端幂等序号")
	flag.IntVar(&o.worldClientTick, "world-client-tick", 0, "客户端 tick（battle-cast 用）")
	flag.IntVar(&o.worldFromTick, "world-from-tick", 0, "回放起始 tick")
	flag.IntVar(&o.worldLimit, "world-limit", 50, "回放帧数上限")
	flag.BoolVar(&o.worldStop, "world-stop", false, "取消观战")
	flag.StringVar(&o.logLevel, "log-level", "debug", "日志级别: debug|info|warn|error")
	flag.StringVar(&o.logFormat, "log-format", "console", "日志格式: json|console")
	flag.Parse()
	return o
}
