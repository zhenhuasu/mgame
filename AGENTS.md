# AGENTS.md

Go 游戏服务器项目：gate/game/guild/rank/chat/mail/activity/pay/world/center 十服务，单模块；已 git 初始化（远端 `github.com/zhenhuasu/mgame`，分支 `main`），有 `README.md` 与 MIT `LICENSE`；无 CI / lint 配置，已有少量 `go test`。构建输出请用 `go build -o bin/ ./gate ./game ./guild ./rank ./chat ./mail ./activity ./pay ./world ./center ./client`（`/gate`、`/game`、`/guild`、`/rank`、`/chat`、`/mail`、`/activity`、`/pay`、`/world`、`/center` 是源码目录，构建产物放 `bin/`，`.gitignore` 已忽略 `/bin/`）。`web/` 是 center 托管的 Web-GM 前端（Vue3 + Element Plus + Vite），发布前先 `cd web && npm ci && npm run build`，产物写入 `center/webui/dist` 并由 `go:embed` 打进 center 二进制。

## 架构（已确认的意图）

- 单模块 `github.com/zhenhuasu/mgame`（根目录一个 `go.mod`），不拆多模块。
- `core/` — 目录容器，按功能分包（当前 `dsa`、`net`、`log`、`svcproc`、`auth`、`registry`、`redis`、`mongo`、`discover`、`scheduler`、`metrics`，后续其他功能加兄弟包）
  - `core/auth/` — 内网握手共享签名：通用 `SignPeer`/`VerifyPeer`（HMAC-SHA256 over `id|ts|nonce`，30s 时间窗，constant-time 比较）+ `SignGate`/`VerifyGate` 包装；gate↔game 与 game↔guild 共用，勿重复实现
  - `core/log/` — **各服务共用 zap 日志**：`log.go` `Init(Options)`（service/server_id/instance、level、json|console、stdout、可选 lumberjack 文件轮转、可选 Loki HTTP 直推）、`New(name)` 命名 logger、`Close/Sync` flush；日志固定字段 `ts/level/logger/caller/msg/service/server_id/instance`，`caller` 为真实文件:行号；`cellnet.go` `RedirectCellnet()` 遍历 golog logger，把 cellnet 内部日志（tcppeer/gorillaws/rpc 等）重定向到 zap 并保留原 logger 名；`loki.go` 批量 JSON push `/loki/api/v1/push`，静态 labels 默认 service/server_id/instance，失败重试后降级本地告警；业务代码只用 `logx.New`，不直接 import golog
  - `core/metrics/` — **各服务共用的 Prometheus 指标**：`metrics.go` `Options{Enabled,Listen,Path,Version}` + `Init/Close/Handler/Registry` + `NewCounter/NewGauge/NewCounterVec/NewGaugeVec/NewHistogramVec`；独立 registry 注册 Go/process collector 与 `mgame_build_info{version,go_version}`，`promhttp` 暴露 `/metrics`，bind 失败 fail-fast；`backend.go` 共享 `BackendMetrics`（`mgame_backend_up/connect_total/send_total/rpc_duration_seconds`），gate/game 多个后端池复用，避免重复注册；服务身份由 Prometheus target labels 注入（`service/server_id/instance_id`），业务指标勿加 role_id/guild_id 等高基数 label
  - `core/dsa/` — **通用数据结构**：根目录定义 `Iterable/Container/Queue/Map` 等泛型接口；`queue/` 提供 Ring/Linked/Deque/Priority/MPSC/Sync，`maps/` 提供 HashMap/SyncMap/TreeMap（AVL，满足 NavigableMap/RankMap）；后续新增数据结构统一放 `core/dsa/<类型>/`，不散落到业务包
  - `core/net/` — cellnet 公共装配与统一消息分发（gate/game/guild 共用；包名 `net`，import `github.com/zhenhuasu/mgame/core/net`）
    - `init.go` — `Init`（建 EventQueue + 调用 `core/log.Init` 初始化 zap（服务名/serverId/实例/文件轮转/Loki）+ `core/log.RedirectCellnet` 接管 cellnet golog + 按 `InitOptions.Registry` 建注册中心 + 按 `InitOptions.Metrics` 启动指标端点，**返回 error**，不起 loop）、`SignalContext()`（SIGINT/SIGTERM ctx，优雅下线入口）、`Queue()`（暴露统一队列；gate ws 已不复用，ws 事件在连接自身 recvLoop 串行）、`Registry()`/`CloseRegistry()`/`RegisterSelf(ctx, inst)`（托管注册中心：未启用时 `RegisterSelf` 返回可安全 Close 的 no-op）、`Post(fn)`（投递到事件队列执行）、`Bind(peer, procName)`（绑统一 dispatch）、`Listen(opt Options)`（tcp.Acceptor 对内监听）、`Connect(opt Options)`（tcp.Connector + 可选重连，返回 peer 供 Send）、`Run`（StartLoop+Wait）、`RunContext(ctx)`（同 Run，ctx 取消时 StopLoop，优雅下线入口）、`CloseMetrics()`；`Options` 为 Listen/Connect 合并参数（PeerType 空时各自兜底 Acceptor/Connector，ProcName 空时兜底 `"svc.backend"`，Reconnect 仅 Connect 用）；blank imports（`peer/tcp`、`codec/gogopb`、`_ github.com/zhenhuasu/mgame/core/svcproc`、`_ github.com/zhenhuasu/mgame/proto`）集中在此；所有日志统一走 `core/log`，不再使用 golog 正则级别
    - `metrics.go` — 统一连接与 dispatch 指标：`mgame_connections_total/active{peer_type}`、`mgame_dispatch_total/duration_seconds{msg,kind,result}`；注册 `SessionAccepted/SessionConnected/SessionClosed`
    - `dispatch.go` — `Register(key, h)` 统一注册表（键：消息ID / 协议名 `"gate.X"` / 消息实例 / 系统事件名 `"SessionClosed"`；同键多 handler 依次执行）、`RegisterDefault(h)`（业务消息未命中兜底，如 gate 转发）、统一 `dispatch`（系统事件按类型名、业务消息按 meta.ID 查表），并对处理耗时/结果埋点
  - `core/svcproc/` — **所有后端通信共用**的自定义 proc（gate→game、game→guild、gate/game→rank、game→chat/mail/activity；`setup.go` 注册 `"svc.backend"`、`transmitter.go` LTV 帧收发、`event.go` Transmit 解包、`hooker.go` 仅入站解包（出站原样透传，不引入 rpc/relay/msglog），logger 名 `svcproc`，级别由 `core/log` 全局控制）；`hooker.OnInboundEvent` 解 `*pb.Transmit`（`codec.DecodeMessage`）为最终协议并返回 `*TransmitEvent`，携带 `TransmitContext{UID,RoleID,RoleName,RoleLevel}`（业务层 `svcproc.ContextOf(ev)` 取），解码失败日志丢弃；**业务层只注册最终协议**；骨架复制 cellnet `proc/tcp`（wire 兼容），`core/net` Listen/Connect 默认 ProcName 即此名，后续改帧/统计填 `TODO` 处；`SetCallback` 必须 `proc.NewQueuedEventCallback` 保单队列串行；`RegisterProcessor` 重名 panic，仅 `core/net/init.go` 一处 blank import；**不得反向 import `core/net`**（防环）
  - `core/registry/` — 统一服务注册与发现（etcd，依赖 `go.etcd.io/etcd/client/v3`）：`registry.go` 定义 `Registry`（`Register`/`Discover`/`Watch`）+ `Instance{Service,ServerID,ID,Addr,Meta}` + `NewFromConfig`（endpoints 空返回 `(nil,nil)`）、`etcd.go` 租约注册（Grant+Put+KeepAlive，续约断开自动重注册、`Close` 删键）、`static.go` 进程内实现（测试/联调用）；**实例化由 `net.Init` 托管**（不再在 main 里单独 New/Close），logger 名 `registry` 也由 Init 自动纳入 LogLevel
  - `core/redis/` — **各服务共用的 Redis 客户端**（依赖 `github.com/redis/go-redis/v9`，以 `goredis` 别名导入避免包名冲突）：`redis.go` `Client` + **`New(config.Redis)`（启动 `Ping` 3s 校验，失败返回 error → 调用方 fail-fast）** + `Get/Set/Del/Incr/Raw/Close`；**不碰业务语义**——键前缀/过期/缓存策略由各业务自带（game 见 `config.UserData` 与 `repo.NewCached`）；`Incr` 供全局 ID 生成（单命令原子，**无需分布式锁**）；无 logger（失败直接返回错误）
  - `core/redislock/` — **基于 `core/redis` 的分布式互斥锁**：`New(*redis.Client, WithPrefix/WithRetryInterval)` → `Locker`；`TryLock(ctx,key,ttl)` 不等待、`Lock(ctx,key,ttl)` 阻塞重试、`WithLock(ctx,key,ttl,fn)` 自动释放；`SET NX PX` 获取 + `crypto/rand` token，Lua compare-and-delete/`PEXPIRE` 释放与续期，避免误删其他持有者的锁；`Lock.Refresh` 续期、`Unlock` 丢失时返回 `ErrNotHeld`；进程崩溃由 TTL 自动释放，长任务须保证 TTL 覆盖或自行续期；无 logger
  - `core/mongo/` — **各服务共用的 MongoDB 连接与通用助手**（依赖 `go.mongodb.org/mongo-driver/v2`）：`mongo.go` **`Open(ctx, config.Mongo) (*Client, error)`**（Enabled 校验 → v2 `mongo.Connect(opts)`（不收 ctx）→ 带超时 ctx `Ping` 3s → 选定数据库；失败返回 error → 调用方 fail-fast）+ `Client{Database,Collection,Raw,Close}`；`crud.go` **泛型反复样板**：`Get[T]`（`ErrNoDocuments`→`(zero,false,nil)`）、`Find[T]`、`Insert[T]`、`UpdateOne/UpdateMany`、`Upsert`、`DeleteOne/DeleteMany`、`Count`、`Aggregate[T]`，选项用 v2 `options.Lister[...]`，错误统一带集合名；`index.go`：`Ensure`、`DropIfExists`（吞 IndexNotFound code 27）、`IsDuplicate`、`DuplicateKeyValue`。**文档结构/集合名/索引定义/业务错误仍归各业务仓储（game 见 `game/repo`，guild 见 `guild/repo`）**
  - `core/discover/` — 通用实例发现：`Discovery{Addrs,Watch}` + `Static`（静态列表，立即回调）+ `NewRegistry(reg, service, serverID, fallback)`（etcd watch latest-wins 快照，只保留同 `serverID` 实例，watch 启动失败回退静态）；gate 发现 game/rank、game 发现 guild/rank/chat/mail/activity/pay 共用（原 gate 侧 `discovery.go` 已迁入）；logger 名 `discover`
  - `core/scheduler/` — 通用定时调度：`New(queue cellnet.EventQueue, Options)` + `Start(ctx)`/`Stop()`；`At` 绝对时间一次性、`Every` 固定间隔、`Daily` 每日 `HH:MM:SS`（**不含 cron 表达式**）；`RunInQueue` 经 `queue.Post` 与 cellnet 事件串行执行，`RunAsync` 独立 goroutine 异步执行；默认 `SkipIfRunning` 防重入，可 `AllowOverlap`；间隔按计划时间固定步进、错过 tick 不补跑；`Job.Cancel()` 取消，`Stop` 取消 ctx 并等待调度 loop/Async 任务；panic 隔离并记录日志；logger 名 `scheduler`
  - `core/mq/` — **各服务共用的消息队列抽象与 NATS JetStream 实现**：`mq.go` 定义 `Message{ID,Subject,Key,Header,Payload}`、`Publisher`/`Subscriber`/`Requester`/`Client`、`SubscribeOptions`；`stream.go` 定义 `StreamConfig/Retention/Storage`；`errors.go` 定义 `ErrClosed/ErrUnavailable/ErrUnsupportedMessage`；`nats/` 提供 `nats.Open(ctx, Options{Config,Queue,OnEvent}) (*Connector,error)`（`Config: config.MQ`，未启用返回 `(nil,nil)`；首次连接+JetStream `AccountInfo` 失败 fail-fast，成功后 nats.go 自动重连）——`Connector` 实现 `mq.Client` 与 `cellnet.TCPConnector`（peer `nats.Connector`、proc `mq.nats`），一条 NATS 连接映射一个 cellnet Session，事件与订阅回调经传入 `Queue` 串行；`Publish` 走 JetStream `PublishMsg`（`ID` 写 `Nats-Msg-Id` 去重），`Request` 走 core NATS `RequestMsgWithContext`（无 deadline 用 `requestTimeoutMs`），`Subscribe` 支持 push（默认 durable；`Ephemeral` 临时消费者且不可设 durable，`DeliverNew` 仅消费订阅后新消息）与 `Pull` 显式 durable/Fetch（`Batch`/`MaxAckPending`/`DeliverAll`、`DeadLetterSubject` 耗尽转 DLQ、`Delivered/StreamSeq/HeaderDeadline` 元数据），handler 返回 nil→ACK、error/panic→`NakWithDelay(500ms)`；`ServeRequests` 在核心 NATS 上提供 queue group `mq.request` 多实例竞争应答（1s Flush，重复 subject 拒绝，注册失败不回复）并按 `rpcWorkers` 限制并发、`HeaderDeadline`/`requestTimeoutMs` 取更早者；`EnsureStream` 创建/更新 stream（并发创建冲突自动转 UpdateStream）；`OnReconnect` 注册重连回调；`Peer` 支持 TLS；`Close` 取消订阅+Drain（5s 上限）；不得注册为 protobuf 消息/不得走 `net.dispatch`；logger 名 `mq.nats`，指标 `mgame_mq_*`（subject 归并低基数、`dead_letter_total`）
- `gate/` — 网关服务（ws/wss 接入客户端；tcp Connector 连 game/rank）
  - `gate/main.go` — 入口：`flag` → `config.LoadGate` → `net.SignalContext()` 建 ctx → `net.Init`（队列+zap 日志+注册中心，返回 error，`Registry: cfg.Registry`，`defer net.CloseRegistry()`）→ `run(ctx,cfg)`（见 app.go）；main 不直接接触 cellnet/registry
  - `gate/app.go` — package main 装配（**无中间 network 层**）：`frontend.Configure(cfg.Auth)`（**必须调**，注入 token 校验器）+ `backendgame.SetSecret(cfg.GateSecret)` + `backendrank.SetSecret(cfg.RankSecret)` → `session.New(tokenTTL)` → `net.Registry()` 非 nil 用 `discover.NewRegistry(reg, registry.ServiceGame, cfg.ServerID, discover.Static(cfg.GameServers))` 否则静态地址 → `backendgame.New(...).Start(ctx)` → rank 发现/`backendrank.New(...).Start(ctx)` → `frontend.New(cfg,mgr,pool,rpool).Start()`（注册客户端 handler + 起 ws）→ `net.RegisterSelf`（`Service=gate`，`Addr=cfg.PublicURL()`，meta 含 `protocol/path/server_name`）→ `net.RunContext(ctx)` 阻塞，ctx 取消后 defer 注销注册
  - `gate/frontend/` — **与客户端通信**（ws）：`server.go` 的 `Start()`：ws 装配（gorillaws.Acceptor、wss 证书、`session.SetLookup` 注入会话查找）、**peer 队列传 `nil`**（ws 事件在连接自身 recvLoop 串行，不再争抢全局 EventQueue）、`net.Bind(p,"gate.ws")`；`handler.go` 定义 `GameRouter` 接口（Assign/Unassign/SendTo/SendToUID，由 `backend/game.Pool` 实现，**frontend 不 import backend/game**）+ `RankQuerier` 接口（由 `backend/rank.Pool` 实现）+ `Server{cfg,mgr,games,rank}` + 客户端 handler（onAccepted/onClosed/onPing/onLogin/onLogout/onRankList/onBroadcast/requireLogin/forwardC2S）+ `EncodeTransmit`；`RankListReq` 在 gate 直接 RPC 查 rank（2s 超时，未登录/不可用回 `RankListAck{code:1}`）；`handleLogin` 按 uid 加锁后 `mgr.Login`（顶号）→ `Assign` → 生成 `login_id` 并 `SendTo(PlayerLogin{uid,account,ip,version,login_id})`，**不即时回成功 LoginAck**（由 game 结果驱动，见 backend/game `onPlayerLoginAck`），5s 超时回 `LoginAck{code:1}` 并回滚；失败路径（校验不过 / 无 game / 发送失败）回 `LoginAck{code:1}` 并回滚登录态与路由；`forwardC2S` 用 `SendToUID` 原子查路由+发送；`clientIP` 从 `ses.Raw()` 取客户端出口 IP；`auth.go` `TokenVerifier`/`VerifyToken`（`Configure` 按 `auth.mode` 注入 dev 占位或 JWT HS256 验签，uid/account 以 token 为准）+ `debugHandlers`（联调后门仅 dev 注册）
  - `gate/backend/game/` — **与 game 服务通信**：`pool.go` `Pool`（实现 `frontend.GameRouter`：连接/重连、RoundRobin 分配、uid 路由、`SendTo`、`SendToUID`、断线补发 PlayerOnline；`up` 表示**已收到 RegisterAck 且可发送**，`onConnected` 先置 false/发握手/补发 PlayerOnline，收到 `RegisterAck code=0` 才置 true；`pickLocked`/`SendTo`/`SendToUID` 只认 `up=true`；`owns(addr)` 用 conns/discovery 过滤非 game connector，避免 rank 连接触发 game 的 Connected/Closed）、`handler.go` onConnected/onClosed/onRegisterAck/**onPlayerLoginAck**（按 `login_id` 取 pending 并校验 uid/session 仍是当前登录，回投 `LoginAck{code,reason,uid,roles}`；旧/迟到回包丢弃，失败码时回滚 `Unassign`+`RemoveBySession`）/onForwardS2C（回投经 `hub.SessionByUID`）、实例发现来自 `core/discover`（`Static`/`NewRegistry`）、`auth.go` `gateSecret` + `SetSecret` + `signRegisterGate`（HMAC 握手）；**game 子包不 import frontend**
  - `gate/backend/rank/` — **与 rank 服务通信**：`pool.go` `Pool`（实现 `frontend.RankQuerier`：连接/重连、RoundRobin、`Query` 走 cellnet RPC，收到 `RegisterRankAck` 才 `SetUp`/可查询；`owns(addr)` 用 conns/discovery 过滤非 rank connector）、`handler.go` 注册 SessionConnected/SessionClosed/RegisterRankAck、`auth.go` `rankSecret` + `SetSecret` + `signRegisterRank`（kind=gate，HMAC 握手）；logger 名 `gate.backend.rank`
  - `gate/session/` — 共享登录态（frontend 维护、backend 回投查询，靠它避免 frontend↔backend 循环 import）：`manager.go` `Manager`/`LoginInfo`/`New(ttl)`（ttl 来自 `auth.tokenTTL`）+ `SetLookup`（frontend ws acceptor 注入）+ `SessionByUID`/`UIDBySession`/`SessionIDByUID`/`Broadcast`/`BroadcastToUids`；**按 uid 分片锁**串行化登录/退出/断线/回包，锁顺序 `uid 锁 → Manager 锁 → backend/game.Pool 锁`；`PendingLogin`（`New/Take/Cancel...`）用 `login_id` 关联登录尝试；`Touch` 只读查表 + 原子/按秒节流刷新过期时间
  - `gate/frontend/wproc/` — gate ws 自定义 proc（`setup.go` 注册 `"gate.ws"`、`transmitter.go` 帧收发、`hooker.go` 收发拦截，logger 名 `gateproc`）；骨架复制 cellnet `proc/gorillaws`（wire 兼容，客户端仍绑 `"gorillaws.ltv"`），后续改帧/加密/统计填 `TODO` 处；`SetCallback` 必须 `proc.NewQueuedEventCallback`；peer queue 为 nil 时走 `SessionQueuedCall` 直接在连接 recvLoop 执行，仍保证单连接串行；`RegisterProcessor` 重名 panic，该包仅 gate 一处 blank import
  - `client/` — 测试客户端（Ping / 登录 / 广播 / Hello / 进入游戏 / 公会 / 排行榜 / 任务 / 道具 / 聊天 / 邮件 / 活动 / 支付，flags 驱动；`-guild create|join|leave|kick|transfer|notice|disband|info|list|invite|invites|respond|set-join-mode|set-position` + `-guild-name/-guild-id/-target-role/-target-name/-notice/-join-mode/-position/-accept`；`-rank list` + `-rank-board/-rank-offset/-rank-limit`；`-task list|claim` + `-task-id`；`-item list|use` + `-item-id/-item-count`；`-chat world|guild|private|history|read` + `-chat-content/-chat-to/-chat-channel/-chat-after/-chat-limit/-chat-seq`，收 `ChatNotify` 实时打印；`-mail list|detail|read|claim` + `-mail-id/-mail-offset/-mail-limit/-mail-unread`，收 `MailNotify` 实时打印；`-activity list|claim` + `-activity-id`，收 `ActivityStateNotify` 实时打印；`-pay list|create|query` + `-pay-product/-pay-platform/-pay-order/-pay-client-order`，收 `PayOrderNotify` 实时打印；`-world sync|viewport|tile|march-create|march-cancel|march-list|battle-cast|battle-action|battle-snapshot|battle-replay|battle-spectate` + `-world-x/-world-z/-world-radius/-world-tile/-world-client-tick/-world-from-tick/-world-limit/-world-stop`，打印 `WorldInfo`/chunk 地形统计/地块详情；`-version` 随登录上报，登录后打印 `LoginAck.roles`，再按 `-flow create|enter`（空=有角色进入、无角色先建）发 `CreateRoleReq`/`EnterGameReq` 并打印 Ack；原 `gate/client`，已上移到根）
- `game/` — 游戏服务（tcp Acceptor 接 gate；以 `account` 为唯一键加载用户、维护在线表、角色与进入游戏）
  - `game/main.go` — 入口：`net.SignalContext()` → `net.Init`（队列+zap 日志+注册中心）→ `gamedata.LoadAll(cfg.Data.Dir)`（统一加载/校验 items/tasks/activities/payments，fail-fast）→ **`mongo.Open`（fail-fast）→ `redis.New`（fail-fast）→ `repo.NewMongo` → `EnsureIndexes` → `repo.NewCached` → `service.NewUserManager(..., RoleRules)` → `buildEngines`（`service.NewTaskEngine` + `service.NewItemEngine`，非法条件/道具/效果 fail-fast）→ `mgr.SetTaskEngine`/`mgr.SetItemEngine` → `mgr.SetTaskRewardGranter(mgr)` → `mgr.SetActivityEngine(service.NewActivityEngine())` → guild/rank/chat/mail/activity/pay/world 发现 + `client/guild.New`/`client/rank.New`/`client/chat.New`/`client/mail.New`/`client/activity.New`/`client/pay.New`/`client/world.New`（均带 `cfg.ServerID`，activity 另带 `cfg.Index/cfg.ServerOpenAtTime`）+ `SetForwarder`/`SetResync` + `Start(ctx)` → `handler.New(mgr,gateSecret,cfg.ServerID,gpool,rpool,cpool,mpool)` → `mgr.SetProgressNotifier(h)`/`mgr.SetTaskNotifier(h)` → `go watchDataReload`** → `network.Listen(ctx,cfg,h)`；退出时 `Close`
  - `game/reload.go` — **数据表热更**：`watchDataReload` 监听 `SIGHUP`，goroutine 中 `gamedata.LoadAll` + `buildEngines` 成对校验 items/tasks，全成功才 `net.Post` 调 `mgr.ReplaceData` 在事件队列内原子替换；任一失败仅日志并保留旧引擎。多实例需逐进程发送信号。
  - `game/data/` — 已删除；数据统一由 `gamedata.LoadAll` 返回 `DataConfig`，任务/道具引擎直接使用生成 pb（`*datapb.Task`/`*datapb.Item`），不再维护 service 侧 Def 镜像。
  - `game/service/`（热更相关） — `UserManager.ReplaceData(tasks,items)` 仅替换两引擎指针，必须在事件队列内调用；在线角色任务懒同步，`syncTasks`/`applyTaskEvent` 除事件外还比较任务列表变化，即使 `events` 为空也会把裁剪/补齐后的 `role.Tasks` 持久化，失败回滚。
  - `game/model/` — 领域结构：`User{Account,UID,IP,Version,RoleIDs,OnlineRole}` + `Role{ID,Account,Name,Level,Avatar,Exp,Power,GuildID,WorldUnits,WorldKills,Tasks,Items,Currencies,Activities}`（JSON 标签）+ `task.go` `RoleTask{TaskID,Progress,Status}`/`TaskStatus` + `item.go` `RoleItem{ItemID,Count}`/`RoleCurrency{CurrencyID,Count}`/`GoodsKind`（=`TaskRewardType`）+ `activity.go` `RoleActivity{ActivityID,RoundStart,Progress,Claimed,LastLoginDate}`；**`RoleIDs` 由 `roles.account` 反查派生、不落库，`OnlineRole` 仅进程内存、不落库**（重启后需重新 EnterGame）；**登录不建角色**，`DefaultRoles` 已移除；**任务/道具/货币/活动均内嵌 roles 文档**，仅 `LoadRole` 加载（登录列表不带）；**`GuildID` 由 guild 成员变化通知实时更新**
  - `game/repo/` — **仓储：Mongo 为唯一持久层，Redis 只做读缓存**：`repo.go` 接口 `UserRepo{Login,Load,LoadRoles,LoadRole,LoadRoleByName,CreateRole,UpdateRole,UpdateRoleTasks,UpdateRoleInventory,UpdateRoleActivities,UpdateRoleGuild,EnsureIndexes}` + `ErrNotOnline`/`ErrRoleNameExists`；`mongo.go` 基于 `core/mongo` 泛型助手（`Get/Find/Insert/Count/Upsert`、`Ensure/DropIfExists/IsDuplicate`），两集合 `users`（唯一 `account`，字段 `uid/ip/version/created_at/updated_at`，**不存角色/online_role_id**）与 `roles`（唯一 `role_id`、`name`——**角色名全局唯一**，`role_id` 全局，含 `account` 归属与 `guild_id`，内嵌 `tasks[]`/`items[]`/`currencies[]`/`activities[]`），`Login` 为幂等 upsert（刷新登录信息）后回读；`Load` 读 user 文档并按 `account` 查 `roles` 投影 `{role_id}` 派生 `RoleIDs`；`LoadRoles(account)` 角色基本信息（登录回包）、`LoadRole(account,roleID)` 单角色完整数据（按 `account` 限定归属，EnterGame 用，含 tasks/items/currencies）、`LoadRoleByName(name)` 按全局唯一角色名查（公会邀请解析）；`CreateRole` **仅插 roles 不写 users**，重复键映射 `ErrRoleNameExists`；`UpdateRole` 按 `{role_id,account}` 更新 `avatar/exp/level/power/updated_at`（不碰 tasks），`UpdateRoleTasks` 只更新 `tasks`，`UpdateRoleInventory` 只更新 `items/currencies`，`UpdateRoleActivities` 只更新 `activities`，`UpdateRoleGuild` 只更新 `guild_id`（不要求在线/加载），`MatchedCount=0` 报 not found；`EnsureIndexes` 先 Drop 旧的 `roles_account_name_uq` 再建 `roles_name_uq`（**幂等**）；`cache.go` **`NewCached(inner, kv, prefix, ttl)` 装饰器**：`Load` 读穿透（miss 回源并回填，值含 `role_ids`）、`Login/CreateRole` 写后 `Del` 失效、`LoadRoles/LoadRole` 直通不缓存，缓存错误仅 `Warnf` 不阻断业务；logger 名 `game.repo`
  - `game/service/` — 业务逻辑：`usermanager.go` **`UserManager{repo,idgen,users,autoCreateRole,rules,notifier,taskEngine,taskNotifier,taskHooks,rewardGranter,itemEngine,activityEngine}`**（进程内在线表 `uid→OnlineUser`，**事件单队列串行，无锁**）+ `RoleRules{ExpBase,PowerPerLevel,MaxLevel,StartingUnits}` + `world.go`（`WorldUnits`/`LockWorldUnits`/`UnlockWorldUnits`/`ApplyWorldEvent`：按 `client_seq` 锁定与结算，COLLECT 发货币、RETURN 结算存活单位、REINFORCE 扣除、MARCH_FAILED 解锁；BATTLE 在线/离线均按 `event_id` 幂等累加 `Role.WorldKills` 并推送击杀榜）+ `ProgressNotifier`/`TaskNotifier`/`TaskCompletionHook`/`TaskRewardGranter`；`Login`、`MarkOnline`、`Offline`、`RemoveBySession`、`CreateRole`、`EnterGame`（进入/自动建角后 `syncTasks` + `notifyProgress` 播种榜单）；`GainExp`（按 `expBase*level` 循环升级、加战力、持久化，升级才通知，并推进任务）与 `SetAvatar`（持久化并通知）；`ListTasks`/`ClaimTaskReward`（领取已完成任务奖励：先标记已领取防重复，再调 `TaskRewardGranter`，失败回滚已领取并返回错误；未注入仅日志）；`activity.go` **`ActivityEngine`**：`*pb.ActivityDefinition`（直接复用 gate proto）、`ActivityView`、`Replace` 校验、`Sync`（level/login 进度；`StartAt` 变化视为新轮次，重置 `RoundStart/Progress/Claimed/LastLoginDate`）、`ListActivities`/`ClaimActivityReward`（先落 claimed 再 `GrantGoods`，失败回滚）、`SetActivityEngine`/`ReplaceActivities`；`item.go` **`ItemEngine`**（纯计算：直接使用 `*datapb.Item`、`ItemEffect{Type,Apply}`、`NewExpItemEffect(ExpGainer)`、`ItemView/CurrencyView/ItemUseResult`、`ErrItemUnknown/ErrItemNotUsable/ErrGoodsNotEnough/ErrGoodsKind`）；`ListItems`/`AddGoods`/`RemoveGoods`/`UseItem`（扣减→持久化→执行效果，失败回补库存）/`GrantGoods`（邮件等通用发放，在线角色批量增减一次持久化、失败整体回滚）/`GrantTaskReward`（实现 `TaskRewardGranter`，复用 `GrantGoods` 内部逻辑）；`OnlineRole(uid)`/`RoleByName(name)`/`FindOnlineByRole(roleID)`/`OnlineUsers()`/`UpdateRoleGuild(roleID,guildID)`（持久化并同步在线角色内存）；`task.go` **`TaskEngine`**（纯计算）：直接使用 `*datapb.Task` + `model.TaskReward{Type,ID,Count}`（item/currency）+ `TaskTrigger` 接口（`Kind/Init/Apply`，V1 仅 `level`，预留 kill/item）+ `Sync`（补建/初始化/完成判定/前置解锁）+ `Apply`（事件推进）+ `Reward`（防重复领取），`NewTaskEngine` 校验 ID/条件/奖励/前置/环，数据非法启动失败；`roleid.go` **`RoleIDGen`**：`Next = kv.Incr("mgame:role:id",1)`；logger 名 `game.service`
  - `game/handler/` — 消息处理：`handler.go` `Handler{mgr,secret,guild,rank,chat,mail,pay,world,authed}` + `RankSender`/`ChatSender`/`MailSender`/`PaySender`/`WorldBackend` 接口 + `Register()` + `registerAuthed` + `RoleProgressChanged`（上报 power/level 两条覆盖更新）/`NotifyRankChange`（仅日志）；（队列内校验 gate 握手与 `svcproc.ContextOf`，业务函数收 `TransmitContext`）；`gate.go` SessionAccepted/Closed（**`mgr.RemoveBySession`**，按 peer 类型只处理 `tcp.Acceptor`）+ RegisterGate（校验 HMAC；Player* 未认证一律丢弃，客户端业务在队列内 wrapper 校验）；`player.go` **`PlayerLogin`（`mgr.Login` → `PlayerLoginAck{code,reason,roles,login_id}`，roles 为登录时加载的基本信息）**、PlayerOnline（`mgr.MarkOnline`）、PlayerOffline（`mgr.Offline` 仅清内存）；`forward.go` **直接注册最终协议 Hello / `CreateRoleReq` / `EnterGameReq`**（svcproc 已解包 Transmit），`task.go` 注册 `TaskListReq`/`ClaimTaskRewardReq` 并实现 `TaskNotifier`（`TaskUpdateNtf` 经 `ForwardS2C` 实时推送），`item.go` 注册 `ItemListReq`/`UseItemReq`，`guild.go` 逐个注册 13 个公会协议并绑定各自失败 Ack（`registerGuildReq`），`InviteMemberReq` 单独强类型处理（按名解析 role_id），统一经 `forwardGuild`/`sendGuild` 校验 `OnlineRole`、组 `Transmit{uid,role_id,role_name,role_level,msg_id,payload}` 交 `GuildSender.Send`，无可用 guild 本地回 `guild unavailable`；无协议 `switch`）→ `sendForwardS2C` 经 `ForwardS2C` 回包；`guild.go` 同时实现 `game/client/guild.Forwarder`（GuildS2C→客户端、GuildNotify→`FindOnlineByRole` 命中、GuildMembershipNotify→`UpdateRoleGuild`+chat 房间同步）；`chat.go` 注册 `ChatSendReq/HistoryReq/ReadReq`，校验 `OnlineRole` 后组 `Transmit` 发 chat、实现 `game/client/chat.Forwarder`（ChatS2C→客户端、ChatPush→世界全量/role_ids 命中、`ResyncChatGuild`）；`mail.go` 注册 `MailListReq/MailDetailReq/MailReadReq`（经 `Transmit` 转发）与 `ClaimMailReq`（mail RPC 领取→`GrantGoods` 入包，失败按 token `Unclaim`），实现 `game/client/mail.Forwarder`（MailS2C→客户端、MailPush→在线角色 `MailNotify`）；`activity.go` 注册 `ActivityListReq/ClaimActivityRewardReq` 并实现 `game/client/activity.Forwarder`（ActivitySync→`mgr.ReplaceActivities`、`State/StartAt/EndAt` 变化推 `ActivityStateNotify`）；`pay.go` 注册支付四个协议并转发 `Transmit`，实现 `game/client/pay.Forwarder`（`PayS2C` 回客户端、`PayDeliverReq` 在线 `GrantPayRewards` 或离线邮件并回 `PayDeliverAck`）；`world.go` 注册 `WorldSyncReq/WorldViewportReq/TileDetailReq`，EnterGame 后 `SyncRole` 主动建/取主城，视口/地块经 `Transmit` 转发，实现 `game/client/world.Forwarder`（`WorldS2C` 回客户端、`WorldPush` 按 role_ids/全量在线下发），world 重连后 `ResyncWorldCities` 补同步；logger 名 `game.handler`
  - `game/network/` — `server.go` 仅传输装配：`Listen(ctx,cfg,h)` → `h.Register()` → `net.Listen` → `net.RegisterSelf(ServiceGame)` → `net.RunContext(ctx)`；**main 不接触 cellnet**
  - `game/client/` — **后端连接公共层**：`pool.go` `client.Pool` 统一实例发现/1s 重连/RoundRobin 发送/`SessionConnected|Closed` 按 `owns(addr)` 过滤；`Options{Service,Logger,Discovery,Reconnect,MarkUpOnConnect,RequireAuth,OnConnected}`，子包只保留握手与业务协议
    - `guild/` — game→guild：`pool.go` 连接即 `SetUp` 并发 `signRegisterGame`、`Send(Transmit)`；`handler.go` 处理 `RegisterAck`/`GuildS2C`/`GuildNotify`/`GuildMembershipNotify` 并回调 `Forwarder`；`auth.go` `SetSecret`
    - `rank/` — game→rank：连接后发 `signRegisterRank(kind=game)`，`RegisterRankAck` 成功才 `SetUp`；`UpdateRole` 发 power/level 两条 `Transmit{RankUpdate}`，`handler.go` 处理 `RegisterRankAck`/`RankChangeNotify` 并回调 `Forwarder`
    - `chat/` — game→chat：`chatTransport=mq`（默认）用 `mq.go` `MQPool`（`conn mq.Client` + `link.Topology`）：`EnsureStream`，`Start` 订阅 Push ephemeral `DeliverNew` 并触发 resync，`SendChat` 异步核心 NATS Request（3s 超时/解码失败经 `net.Post` 回事件队列调 onFail），`SyncGuild` 入缓冲通道后单 worker 顺序 Publish JetStream，`onPush` 验签/解码后回调 Forwarder；`handler.go` 仍为 TCP 模式（连接即 `SetUp`+`signRegisterChat`，`RequireAuth` 只选 up+已握手，`RegisterChatAck` 后 `SetAuthed`+`SetResync`）/`ChatS2C`/`ChatPush`，降级由 `tcp` 配置切换
    - `mail/` — game→mail：连接即 `SetUp` 并发 `signRegisterMail`，`RequireAuth` 只选已握手连接；`SendMail` 走公共发送，`Claim`/`Unclaim` 走 `client.Pool.Call` RPC，`handler.go` 处理 `RegisterMailAck`/`MailS2C`/`MailPush` 并回调 `Forwarder`
    - `activity/` — game→activity：连接即 `SetUp` 并发 `signRegisterActivity`，`RequireAuth` 只选已握手连接；`handler.go` 处理 `RegisterActivityAck`/`ActivitySync` 并回调 `Forwarder`
    - `world/` — game→world：连接即 `SetUp` 并发 `signRegisterWorld`，`RequireAuth` 只选已握手连接；`SyncRole(uid,role)` 组 `Transmit{WorldSyncReq}` 主动同步主城，`handler.go` 处理 `RegisterWorldAck`（成功后 `SetResync` 补同步在线角色）/`WorldS2C`/`WorldPush` 并回调 `Forwarder`
- `guild/` — 公会服务（**独立进程**：Mongo 为公会数据唯一持久层，Redis 做全局 guildId 自增；game 连入，gate 零改动）
  - `guild/main.go` — `net.SignalContext` → `net.Init`（zap 日志 + 注册中心）→ `mongo.Open`/`redis.New`（fail-fast）→ `repo.NewMongo` + `MigrateLegacy`（30s，合并旧内嵌前数据）→ `EnsureIndexes` → `service.NewGuildManager` → `handler.New`+`SetNotifier` → `network.Listen`
  - `guild/model/` — `Guild{ID,Name,LeaderRoleID,Notice,Level,JoinMode,MemberCount,Members []GuildMember}`（成员内嵌）、`GuildMember{GuildID,RoleID,RoleName,RoleLevel,Position}`、`GuildInvite`；职位 `1=会长,2=副会长,3=成员`，加入方式 `0=open,1=invite_only`，事件 `1=kicked,2=disbanded,3=transfer,4=position`
  - `guild/repo/` — `GuildRepo` 接口 + `Err*`；两集合 `guilds`（`guild_id`/`name`/`members.role_id` 唯一，成员与 `member_count` 内嵌）、`guild_invites`（`(guild_id,role_id)` 唯一、`(role_id,created_at:-1)`）；Create/Join/Leave/Kick/Transfer/Disband/SetNotice/SetJoinMode/SetPosition 用单文档条件更新（`$push`/`$pull` + `$inc`/`FindOneAndUpdate`/`FindOneAndDelete`）保证无事务下的成员与计数原子一致，`member_count` 与数组长度一致；`ListInvites` 最多 100 条并用 `ListGuildsByIDs` + `DeleteInvitesByRoleGuilds` 批量补全/清理；`migrate.go` 启动时校验全局角色唯一、公会存在与会长一致，合并旧 `guild_members` 后回读验证才 drop 旧集合，失败保留可重试
  - `guild/service/` — `GuildManager` 权限/容量/邀请逻辑；`stripedLocker` 按角色分片锁 + 公会锁（角色锁序号排序防死锁）串行化变更，repo 写成功后经 `Notifier`（handler 实现）推送；`guildid.go` `GuildIDGen` 用 `kv.Incr("mgame:guild:id",1)`
  - `guild/handler/` — `handler.go` `RegisterGame`（`auth.VerifyPeer`，失败回 `RegisterAck{code:1}` 并 Close）、`reply`/`notify`、有界 worker pool（`clamp(GOMAXPROCS*4,4,64)` 个 worker + 1024 缓冲；事件队列只鉴权并提交任务，worker 不捕获 `cellnet.Event`）、`sessions` 锁内快照后发送、`Start`/`Stop` 生命周期；`requests.go` 逐个注册 14 个公会最终协议到强类型函数（`registerReq[T]`，`handle` 内校验握手与 `TransmitContext`），`handlers.go` 为每个协议独立业务函数（无 `switch`）→ `GuildManager`、回包 `GuildS2C{uid,msg_id,payload}`；`GuildNotify` 广播给全部已握手 game；`metrics.go` 记录 `mgame_guild_op_duration_seconds{op}`（handler 入口到 repo 返回，含锁等待）
  - `guild/network/` — `Listen`：注册 handler → `handler.Start` → `defer Stop` → `net.Listen` → `net.RegisterSelf(ServiceGuild)` → `net.RunContext`
- `rank/` — 排行榜服务（**独立进程**，Redis ZSET 唯一存储，不依赖 Mongo）
  - `rank/main.go` — `net.Init` → `redis.New`（fail-fast）→ `repo.NewRedis` → `service.NewRankManager` → `service.NewDispatcher`（SetBroadcaster(h)、mgr.SetNotifier(dispatcher)、Start、defer Close）→ `handler.New(dispatcher,...)` → `network.Listen`
  - `rank/model/` — `Board`（power/level/kill）、`Profile`、`Entry`、`UpdateMode`、`UpdateResult`/`ListResult`、`RankChange`
  - `rank/repo/` — `RankRepo` 接口 + Redis 实现：键 `mgame:rank:<board>`（ZSET）与 `mgame:rank:profile`（Hash JSON）；`Board` 支持 `power|level|kill`；Lua 原子完成旧排名→`ZADD`/`ZINCRBY`→新排名→`HSET`，支持 DELTA/OVERWRITE；`List` 用 pipeline 合并榜单页/ZCard/自身排名与分数
  - `rank/service/` — `RankManager`（board/mode 校验、分页默认/上限、同步 API）；`Dispatcher`（实现 Notifier）：更新按 roleID 哈希分片到有界 worker、同角色串行、连续同 `(roleID,board)` overwrite 合并、delta FIFO 且不与 overwrite 合并、队列满丢弃；独立查询有界 worker 池（满/2s 超时快速失败）；`changeNotifier` 按 `(roleID,board)` 在 notifyIntervalMs 窗口合并（首次 OldRank + 最后 NewRank/Score，最终不变跳过）；更新 3s/查询 2s 内部超时；指标 `mgame_rank_operation_duration_seconds`、`mgame_rank_queue_wait_seconds`、`mgame_rank_queue_dropped_total`、`mgame_rank_notify_dropped_total`
  - `rank/handler/` — `RegisterRank`（HMAC，kind=game|gate）、`RankUpdate`（仅 game，提交 Dispatcher，回调只记日志/指标）、`RankListReq`（cellnet RPC，任意已握手，提交查询池，回调 Reply）、`BroadcastRankChanges`（合并通知；session map 加锁快照、锁外发送）广播给已握手 game
  - `rank/network/` — `Listen`：注册 handler → `net.Listen` → `net.RegisterSelf(ServiceRank)` → `net.RunContext`
- `chat/` — 聊天服务（**独立进程**：世界/联盟（公会）/私聊；Mongo 存消息与已读索引，Redis 存全局 seq/公会房间/role→guild；game 连入，gate 零改动）
  - `chat/main.go` — `net.SignalContext` → `net.Init`（zap 日志 + 注册中心）→ `mongo.Open`/`redis.New`（fail-fast）→ `repo.NewMongo` + `EnsureIndexes` → `service.NewChatManager` → `handler.New`+`SetNotifier` → `network.Listen`
  - `chat/model/` — `Channel{World=0,Guild=1,Private=2}`、`Message{Seq,Channel,GuildID,FromRoleID,FromName,FromLevel,ToRoleID,ConvID,Content,CreatedAt}`、`SendInput`/`HistoryInput`/`HistoryResult`/`Delivery`；私聊 `ConvID=min:max`
  - `chat/repo/` — `ChatRepo` 接口 + Mongo/Redis 实现：集合 `chat_messages`（`seq` 唯一、`(channel,guild_id,seq)`、`(channel,conv_id,seq)`、`created_at` TTL 默认 30 天）与 `chat_reads`（`(role_id,channel,channel_id)` 唯一，`$max` 只进不退）；Redis `mgame:chat:seq`（INCR）、`mgame:chat:role_guild`（Hash）、`mgame:chat:room:guild:<id>`（Set）；`History` after>0 取之后否则最近 limit 条；`Append` 对非空 `request_id` 的部分唯一索引 `(from_role_id,request_id)` 冲突返回 `ErrDuplicateRequest`；`SyncGuild` Lua 原子校验 `version`、清理旧/当前房间并写映射/版本
  - `chat/service/` — `ChatManager`：内容 trim/长度（rune）/频道/私聊目标校验；`Send` 带 `request_id` 先查/唯一冲突回读实现幂等（返回原消息不重复推送）；世界广播排除发送者、公会按房间成员、私聊仅接收方；历史自动推进已读；`SyncGuild` 在 old=0 时用 chat 已知归属清理旧房间，并透传版本给 repo 原子校验
  - `chat/handler/` — TCP：`RegisterChat`（HMAC，失败 `RegisterChatAck{code:1}` 并 Close）、`ChatSendReq`/`ChatHistoryReq`/`ChatReadReq`（经 Transmit 解包，校验握手与 `TransmitContext`）→ `ChatS2C{uid,msg_id,payload}`；`ChatGuildSync` 直发；`ChatPush` 广播给已握手 game。MQ：`mq.go` `StartMQ`（EnsureStream 两个 stream + `ServeRequests` RPC + Guild stream durable Pull 订阅 `GuildSyncWildcard`，Batch/MaxAckPending/DLQ）、`onMQRPC` 解 `Transmit` 复用 `handleSend/History/Read` 并回 `ChatS2C`、`onMQGuildSync` 验签/角色 subject 校验后复用 `handleGuildSync`（版本判断 applied/stale/failed，永久错误丢弃 ACK，临时错误返回 error 触发 NAK，耗尽进 DLQ）、`push.go` MQ 模式入 `pushCh` 后台 worker 发布 JetStream（最多 5 次退避重试，TCP 模式保留会话广播）；事件单队列串行
  - `chat/network/` — `run.go` `Run`：MQ 模式 `nats.Open`（失败 fail-fast）→ `handler.StartMQ` → `net.RunContext`，不创建 TCP listener/不注册发现；`Listen` 为 TCP 降级：注册 handler → `net.Listen` → `net.RegisterSelf(ServiceChat)` → `net.RunContext`
- `mail/` — 邮件服务（**独立进程**：收件箱/全服异步分发/附件领取；Mongo 存 mailboxes/mail_jobs，Redis 存全局 mailId/未读数/版本化列表缓存；game 连入，gate 零改动）
  - `mail/main.go` — `net.SignalContext` → `net.Init`（zap 日志 + 注册中心）→ `mongo.Open`/`redis.New`（fail-fast）→ `repo.NewMongo` + `EnsureIndexes` → `service.NewMailManager` → `handler.New`+`SetNotifier` → `go RunDistribution` → `network.Listen`
  - `mail/model/` — `Mail{mail_id,role_id,type,title,content,sender_name,sender_role_id,attachments,created_at,expire_at,read,claimed,claimed_at,claim_token}`、`Attachment{type,id,count}`、`SendInput`/`ListInput`/`ListResult`/`ClaimResult`、`Job{job_id,mail_id,...,status,last_role_id,recipients}`；`MailType` system/activity/gm/player
  - `mail/repo/` — `MailRepo` 接口 + Mongo/Redis 实现：`mailboxes`（唯一 `(role_id,mail_id)`、`(role_id,read,created_at)`、`expire_at` TTL）与 `mail_jobs`（`_id=mail-<mailId>`、status 索引）；`NextMailID=INCR mgame:mail:seq`；列表/未读数带版本失效缓存（`mgame:mail:list:*`、`mgame:mail:unread:*`、`mgame:mail:ver:*`）；`EnumerateRoles` 读共享 `roles.role_id` 升序
  - `mail/service/` — `MailManager`：标题/正文 trim+长度（rune）/附件数/目标校验；定向发送同步写邮箱+推送，`all` 仅建 job 由 `RunDistribution` 批处理（`role_id > last_role_id` 续传、`InsertMails` 幂等、限速）；`List`/`Detail`（自动已读）/`Read`/`Claim`（原子标记+token）/`Unclaim`（发放失败补偿）
  - `mail/handler/` — `RegisterMail`（HMAC，失败 `RegisterMailAck{code:1}` 并 Close）、`MailSendReq`/`MailClaimAttachmentReq`/`MailUnclaimReq`（cellnet RPC）、`MailListReq`/`MailDetailReq`/`MailReadReq`（经 Transmit 解包，校验握手与 `TransmitContext`）→ `MailS2C{uid,msg_id,payload}`；`MailPush{role_ids,mail}` 广播给全部已握手 game；事件单队列串行
  - `mail/network/` — `Listen`：注册 handler → `net.Listen` → `net.RegisterSelf(ServiceMail)` → `net.RunContext`
- `activity/` — 活动服务（**独立进程**：protobuf 活动数据/固定或周期调度/同步；无 Mongo/Redis，game 连入，gate 零改动）
  - `activity/main.go` — `net.SignalContext` → `net.Init`（zap 日志 + 注册中心）→ `config.LoadActivity` → `gamedata.LoadAll(cfg.Data.Dir)`（activities.pb → `service.Parse` schedule 校验 → runtime Definition）→ `service.New(defs)` → `handler.New(mgr,ActivitySecret,ServerID)` + `SetNotifier` → `go watchReload`（SIGHUP 重载 activities.pb，非法数据保留旧值）→ `network.Listen`
  - `activity/data/`、`activity/model/` — 已删除；`activity/service/definition.go` 提供 runtime `Definition{ID,Name,Data *datapb.Activity,State,StartAt,EndAt,Schedule}` 与 `Parse`，`schedule.go` 直接解析生成 pb 的 `Schedule`。
  - `activity/service/` — `Manager`：`SetServerOpenAt` 首个上报生效（冲突告警保留首个），动态调度绑定前不排期；`schedule.go` 解析固定/周区间/周时段/循环轮次（`weekly_range` 支持跨周、`weekly_daily` 不支持跨午夜、`cycle` 按自然日），轮次间保持 ENDED；`Start`/`Replace` 用 `core/scheduler` 在开始/结束时刻全量广播并重排；`Definitions` 快照；开始/结束/重载均走事件队列串行
  - `activity/handler/` — `RegisterActivity`（HMAC + `serverId` 校验；动态活动要求 `serverOpenAt>0`；失败回 `RegisterActivityAck{code:1}` 并 Close）、注册成功即发 `ActivitySync` 全量活动；`SyncActivities` 广播给全部已握手 game；`ActivityStateNotify` 由 `ActivitySync` 驱动 game 侧推送
  - `activity/network/` — `Listen`：注册 handler → `mgr.Start(ctx,net.Queue())` → `net.Listen` → `net.RegisterSelf(ServiceActivity)` → `net.RunContext`
- `pay/` — 支付服（**独立进程**：Apple/Google IAP 下单、收据校验、幂等发货、退款通知；Mongo 存 `pay_orders`，Redis 存全局订单号；game 连入，gate 零改动）
  - `pay/main.go` — `net.SignalContext` → `net.Init`（zap + 注册中心）→ `config.LoadPay` → `net.RunContext`（见 app.go）
  - `pay/app.go` — 装配 Mongo/Redis/Repo/Provider/Manager/Handler/HTTP/Cellnet；启动时 `BackfillDeliveryLeases` 回填存量 `delivering` 租约；启动后台 `RunJobs`（过期订单 + 租约回收 + 耗尽终态 + finalization 补偿 + 重试）与 `watchReload`（SIGHUP 重载 `payments.pb`）；设置 `SetSecret`/`SetDeliverer`；HTTP readiness 注入 Mongo/Redis ping；监听成功后注册 `ServicePay`
  - `pay/model/` — `Product{ID,Name,Desc,Type,AppleProductID,GoogleProductID,Price,Currency,Rewards,Enabled}`、`Order{OrderID,UID,RoleID,ProductID,Platform,StoreProductID,ProductType,Price,Currency,Rewards,Status,...,LeaseUntil,DeliverAttempts}`；状态 `pending=0,paid=1,delivering=2,delivered=3,expired=4,refunded=5,revoked=6,delivery_failed=7`，并提供 `Retryable/InFlight/Terminal`
  - `pay/data/` — 已删除；pay 启动 `gamedata.LoadAll`，Catalog 直接使用 `*datapb.PaymentProduct`，`gamedata.ValidatePayments` 校验目录商品。
  - `pay/repo/` — `OrderRepo` 接口 + Mongo 实现：`pay_orders` 唯一索引 `order_id`、`(platform,provider_transaction_id)`、`(platform,purchase_token)`、`(uid,product_id,client_order_id)`，新增 `(status,lease_until)` 与 `(platform,original_transaction_id,created_at:-1)`；`NextOrderID=INCR mgame:pay:order:id`；`MarkPaid/MarkDelivering(lease)/MarkDelivered(允许 paid 迟到 ACK)/MarkDeliveryFailure/MarkExhausted/MarkRefunded/ExpirePending/BackfillDeliveryLeases/ListStaleDelivering/RecoverStaleDelivery/ListRetry(过滤耗尽)`；交易查询拆 `GetByProviderTransaction`（精确）与 `GetByOriginalTransactionLatest`（仅通知缺 transactionId 兜底）
  - `pay/provider/` — `Provider.Verify/Finalize` + `ProviderError`（`ErrProviderUnavailable`/`ErrProviderRejected` 最小分类）；Apple `verifyReceipt` 生产/沙箱回退 + App Store Server Notifications V2（JWS x5c 证书链/ES256/RS256、bundle/sandbox 校验），`selectAppleTxn` 指定项只精确匹配 `transaction_id`、未指定时有效最新订阅优先，禁止原交易号冒充入账交易号；Google Android Publisher 一次性商品/订阅查询、consume/acknowledge，首期不接 RTDN
  - `pay/service/` — `Manager` 门面 + `Catalog`（atomic 商品快照）+ `deliveryEngine`/`attemptRegistry`（独立锁、不做 I/O）：`CreateOrder`（`(uid,product_id,client_order_id)` 幂等）、`SubmitReceipt`（校验、`MarkPaid`、异步 `finalize`、触发 `Deliver`）、`QueryOrder`、`HandleAppleNotification`；发货先占位再 `MarkDelivering`，在线广播 `PayDeliverReq{online_only=true}`，失败/全离线切 `online_only=false` 邮件并等 `PayDeliverAck`；ACK 早到可暂存，租约 `deliverTimeout+retryInterval` 由 `RunJobs` 回收；最终状态写失败保留 finalizing attempt 后台补偿，耗尽迁移 `delivery_failed`
  - `pay/handler/` — `RegisterPay`（HMAC + 同 `serverId`）、业务协议 `PayProductListReq/PayCreateOrderReq/PaySubmitReceiptReq/PayOrderQueryReq` 经 `svcproc` 解包后处理，回 `PayS2C`；`PayDeliverAck` 驱动发货状态机；`publicPayError` 只回稳定安全文案；`SendOffline` 先快照连接再锁外发送
  - `pay/http/` — `healthz`（永远 200）/`readyz`（Mongo+Redis ping，失败 503）+ Apple 通知回调（校验 `apple.notificationEnabled`；不存在 200、非法 400、瞬态 500）
  - `pay/network/` — `Listen`：注册 handler → `net.Listen` → `net.RegisterSelf(ServicePay)` → `net.RunContext`
- `world/` — 大地图服务（**独立进程**：静态地形确定性生成、chunk 视口、主城落点、动态地块稀疏存储；Mongo 存 `world_tiles`/`world_cities`，Redis 做 chunk 热缓存；game 连入，gate 零改动）
  - `world/main.go` — `net.SignalContext` → `net.Init` → `worlddata.LoadAll` → `ValidateWorldRules` → `mapgen.New`（fail-fast）→ `mongo.Open`/`redis.New` → `repo.NewMongo` + `EnsureIndexes` → `service.New` + `Load`（启动加载全部动态地块/主城）→ `handler.New` → `network.Listen`
  - `world/model/` — 坐标压缩 `TileID(x,z)=int64(x)<<32|uint32(z)`、`ChunkID` 同构；`Tile`/`City`/`ChunkView`、`Battle`/`BattleUnit`/`BattleCommand`/`BattleReplayFrame`/`WorldMeta`；仅非默认动态状态落库
  - `world/mapgen/` — 自研确定性 value noise + fBm；`Generator` 持有全量 `[]Terrain`（1 字节/格）与 `terrain_hash`；`ChunkRLE` 按需生成/缓存（1 字节地形 + 2 字节数量）；`Passable` 排除水/山；同一 `world_id+map_version+seed+规则` 结果一致
  - `world/repo/` — `Repo` 接口 + Mongo/Redis：`world_tiles` 唯一 `(world_id,tile_id)`、`(world_id,chunk_id)`、`(world_id,owner_role_id)`、`(world_id,owner_guild_id)`；`world_cities` 唯一 `(world_id,role_id)`、`(world_id,tile_id)`；`world_meta` 存地图/配置/地形/对象哈希；`world_battle_commands` 唯一 `(battle_id,role_id,client_seq)`；`world_battle_replay` 唯一 `(battle_id,tick)`；写穿 `mgame:world:{wid}:chunk:{cx}:{cy}` Hash 与 `chunkver` String，Redis 失败只告警不回滚 Mongo；提供批量 `SaveTiles/CacheTiles`、行军/战斗缓存、`MarkOutboxDead`
  - `world/service/` — `Manager`：启动 `ensureWorldMeta` 校验地图/配置/地形/对象哈希并重建内存索引（RWMutex 读视口）；`Sync` 主城存在即返回、否则在中心 `spawnRadius` 内确定性找可通行空格，先插 city 再 upsert tile，失败补偿删除；`Viewport` 按 chunk 半径返回静态 RLE + 动态 changes 并登记视口订阅；`TileDetail` 返回静态地形与动态状态；`march.go`（A* 行军/采集/返程/增援/撤退、到达/占领/返程 ticker，增援可并入进行中战斗防守方）、`battle.go`（200ms tick、前后排/射程/冷却/能量校验、`client_seq` 幂等、`client_tick`、普攻/技能、撤退下一 tick 生效、双方结算、checkpoint、回放、观战、快照）、`notify.go`（WorldPush/WorldEvent、200ms 脏 chunk 批量推送）、`outbox_runtime.go`（事件持久化/重试/ACK/死信）；`StartTicker` 同时推进行军、战斗、视口批量与 outbox
  - `world/handler/` — `RegisterWorld`（HMAC + 同 `serverId`）、`WorldSyncReq`/`WorldViewportReq`/`TileDetailReq`/`MarchCreate/Cancel/List`/`BattleCast/Action` 经 `Transmit` 解包校验 roles，回 `WorldS2C`；`WorldEventAck` 删除已确认 outbox；`WorldPush` 推送 chunk/行军/战斗快照；事件单队列串行
  - `world/network/` — `Listen`：注册 handler → `net.Listen` → `net.RegisterSelf(ServiceWorld)` → `net.RunContext`
- `config/battle.go`+`battle.yaml` — 独立 battle 服务配置骨架（`listen 127.0.0.1:8911`、`metrics 9114`、tick/上限/指令限额/registry/secret）；远程引擎尚未接入，`battle.mode=remote` 启动告警并回退 local
- `center/` — 中心服（**独立 HTTP 服务**：Gin，无 cellnet；Mongo 为后台配置持久层，Redis 做公开配置缓存与登录失败计数；**服务器列表不落库，改为 etcd 发现 gate**；托管 Web-GM 前端并嵌入二进制；gate/game 零改动）
  - `center/main.go` — 加载 `config/center.yaml` → `logx.Init` → `metrics.Init` → `signal.NotifyContext` → `run`；`app.go` 装配 Mongo/Redis/Registry/GateDirectory/Repo/Manager/Auth/Handler/Router/Network，监听成功后注册 `ServiceCenter`，退出优雅关闭 HTTP/注册中心/Mongo/Redis
  - `center/discovery/` — **gate 目录**：`gate.go` 订阅 `registry.ServiceGate`，同步首快照后后台 latest-wins；按 `serverId` 分组、地址归一化（完整 `ws/wss://host:port/path` 或 `host:port` + meta，过滤空/非法/`0.0.0.0`/`::`）、解析 `server_name/server_status/server_recommended/server_open_at`，每个 serverId 独立 `hash/crc32` 一致性哈希环（每 gate 128 虚拟节点，`Pick(serverID, clientIP)`）；同 serverId 元数据冲突按 gate ID 稳定选择并告警
  - `center/model/` — `Admin`、`ClientVersion`、`HotUpdate`、`ActivityConfig`、`GiftPack`、`OperationLog`；**无 GameServer**，服务器视图由 discovery 提供；**活动/礼包本期仅后台配置 CRUD，不接入 activity/game，不实现兑换**
  - `center/repo/` — 外层仅 `Repo` 组合接口 + 按功能分文件（`admin.go`/`version.go`/`hotupdate.go`/`activity.go`/`gift.go`/`operationlog.go`）与 `ErrNotFound`/`ErrConflict`；具体实现分 `repo/mongo/`（六集合：`center_admins` username 唯一、`center_client_versions`/`center_hot_updates` platform+channel 唯一、`center_activities` activity_id 唯一、`center_gifts` code 唯一、`center_operation_logs` created_at TTL 90 天）与 `repo/cache/`（公开读缓存按 `mgame:center:cfgver:{version|hotupdate}` 版本化，写后 `INCR`，旧 key 自然过期；操作日志直通 Mongo）；管理端读写直连 Mongo
  - `center/service/` — `Auth`：bcrypt 密码、JWT HS256（issuer `mgame-center`）、Redis 登录失败限流（`ratelimit.go`）、空表时按 `admin.bootstrap*` 建超级管理员；`Manager`：版本/热更/活动/礼包校验与 CRUD、公开 bootstrap 聚合、客户端服务器列表（经 discovery 按 IP 选 gate）与后台只读分组视图；`Auditor`：操作日志写入/分页查询（默认 20、上限 100，审计写入不阻断业务）；`semver.go` 本地数字点分 semver 比较（支持 `v` 前缀/prerelease）
  - `center/handler/` + `middleware/` + `router/` — 均按功能分文件；Gin 统一响应 `{code,message,request_id,data}`；RequestID/Recovery/CORS/BodyLimit；管理端 Bearer JWT 鉴权；公开接口 `/api/v1/client/{bootstrap,version,hot-update,servers}`、健康检查 `/healthz`/`/readyz`、管理端 `/api/v1/admin/{login,me,versions,hot-updates,servers,activities,gifts,operation-logs}`（**servers 仅只读**）；`middleware/operation_log.go` 记录已鉴权写操作（登录成功/失败单独记），非 API GET/HEAD 未命中回退 Web-GM `index.html`
  - `center/webui/` — `//go:embed all:dist` 托管 Vue Web-GM；`dist/.keep` 入库保证未构建也能 `go build`，`web/scripts/ensure-dist.mjs` 在 Vite 构建后重建；SPA 静态资源 + 前端路由兜底
  - `center/network/` — HTTP server 装配（监听成功回调注册、ctx 取消优雅 Shutdown）
  - **端口**：HTTP `127.0.0.1:8808`（同时提供 Web-GM 页面与 API），metrics `0.0.0.0:9109`；`centerId` 空自动 `center-<pid>`；`advertise` 注册到 etcd；**`registry.endpoints` 必填，缺失启动失败**（gate 发现依赖 etcd）
- `web/` — **Web-GM 前端**：Vue3 + TypeScript + Vite + Element Plus + Pinia + Vue Router；`src/api` 统一 axios 封装（Bearer token、401 清理登录态、统一错误提示），`src/stores/auth.ts` 登录态，`src/router` 路由守卫，`src/views` 登录/礼包/活动/版本/热更/服务器/操作日志；`vite.config.ts` 开发代理 `/api` → `127.0.0.1:8808`，`build.outDir=../center/webui/dist`；`scripts/ensure-dist.mjs` 构建后重建 `dist/.keep`
- `data/` — **Excel 静态数据源**：`excel/_common.xlsx` + `items.xlsx`/`tasks.xlsx`/`activities.xlsx`/`payments.xlsx`/`world.xlsx`；**第 3 行 schema DSL 是唯一 schema 源**（第 1 行 `__meta__`、第 2 行列名、第 4 行起数据），不再维护 `data/proto/*.proto`；`generated/{common,activities,items,payments,tasks}.proto` 与 `generated/world.pb`，`schema.json` 保持单份；`world.xlsx` 用 `__meta__` 的 `group=world`/`package=mgame.world` 走独立流水线，生成 `world_generated/world.proto` + `world_generated/schema.json`，数据仍写 `generated/world.pb`；`Schedule` 由 `_common.xlsx` 的 `@file(activities.proto)` 归属 activities；普通表可用 `__meta__` 的 `proto=xxx.proto` 显式指定文件名，`api=xxx` 覆盖生成的 `LoadXxx/ValidateXxx` 名称；`gamedata.desc`/`worlddata.desc` 为中间产物（gitignore）
- `worlddata/` — **大地图数据 Go 层**：独立 `package worlddata`，`pb/world.pb.go` 由 `protoc-gen-gogofaster` 生成（勿手改）；`schema_gen.go` 嵌入 world schema 并生成 typed enum；`load_gen.go`/`validate_gen.go`/`dataconfig_gen.go` 提供 `LoadWorld/ValidateWorld/LoadAll`（只加载 `world.pb`）；`table.go`/`load.go`/`validate.go` 复制自 gamedata 的通用只读表与校验助手；`validate_rules.go` 补充 mapgen 约束（宽高/seed/阈值/octaves/noiseScale/spawnRadius，`ValidateWorldRules` 由 world/main 在 `LoadAll` 后调用）。
- `gamedata/` — **数据表 Go 层**：`pb/{common,activities,items,payments,tasks}.pb.go` 由 `protoc-gen-gogofaster` 按 proto 分文件生成（勿手改）；`schema_gen.go` 嵌入单份 schema JSON + 按字段枚举生成的 typed enum（如 `RewardType`/`ScheduleType`/`ItemType`，含常量、`From`/`Valid`/`String`）；`load_gen.go` 生成 `LoadItems/LoadTasks/LoadActivities/LoadPayments`，`validate_gen.go` 生成逐表 `Validate*`；`dataconfig_gen.go` 提供 `DataConfig` + `LoadAll(dir)`（统一加载/校验四表）；`table.go` 提供只读 `ReadOnlyTable[V]`（`Get/IDs/All/Len`）；`load.go` 仅保留通用 pb 解码 helper，`validate.go` 保留 `ValidateTable` 与 `ValidateTaskItems/ValidatePaymentItems` 跨表校验（可选引用字段/引用值为 0 时跳过）
- `tools/excelgen/` — **Excel → schema/protobuf 生成器**：`schema.py` 解析 DSL（首列 ID 固定 `int64`，非 common 表校验首列名 `id`）（标量/`[]`/内联对象/共享 common/字段级枚举/规则/`@ops`/`@file`/`group`），按 message 归属拆分生成 `common.proto` + 各表 `.proto` 并自动加 import；`@ops` 决定 Go 枚举常量后缀（如 `RewardTypeItem`），运维开关用 `gamedata.<Type>` 常量而非字符串；`gen.py` 支持 `--group`/`--go-package`/`--go-data-package`/`--go-pb-import`，按 group 过滤 Excel、输出到不同 proto/Go 包；`gen.sh` 固定两段流水线（gamedata 四表 + world 独立包），每段“Excel schema → protoc → 数据 pb”，生成物原子替换；`requirements.txt` 声明 `openpyxl`/`protobuf`
- `deploy/monitoring/` — 本地监控栈：`docker-compose.yml`（Prometheus `9090` + Grafana `3000`）、`prometheus/prometheus.yml`（抓 `host.docker.internal:9101`-`9112`，target labels 注入 `service/server_id/instance_id`）、`grafana/provisioning`（Prometheus datasource + dashboard provider）、`grafana/dashboards/mgame-overview.json`（mgame Overview 预置面板）；Grafana 默认 `admin/admin`，数据源 `http://prometheus:9090`，Compose 用 `extra_hosts: host.docker.internal:host-gateway`
- `proto/` — **全局** protobuf 包（`github.com/zhenhuasu/mgame/proto`），gate/game/guild/rank/chat/mail/activity/pay/world 共用；改 `.proto` 后跑 `./proto/gen.sh` 重新生成，勿手改 `*.pb.go` / `msgid.go`。`gate.proto`（客户端协议：LoginReq.version、LoginAck.roles、RoleInfo{avatar,exp,power}、CreateRoleReq/Ack、EnterGameReq/Ack、公会协议 + `RankBoard`/`RankEntry`/`RankListReq/Ack` + 任务 `TaskInfo`/`TaskReward{Type,ID,Count}`/`TaskListReq/Ack`/`ClaimTaskRewardReq/Ack`/`TaskUpdateNtf` + 道具 `ItemInfo`/`CurrencyInfo`/`ItemListReq/Ack`/`UseItemReq/Ack` + 聊天 `ChatChannel`/`ChatMessage`/`ChatSendReq/Ack`/`ChatHistoryReq/Ack`/`ChatReadReq/Ack`/`ChatNotify` + 邮件 `MailType`/`MailAttachmentType`/`MailAttachment`/`MailInfo`/`MailListReq/Ack`/`MailDetailReq/Ack`/`MailReadReq/Ack`/`ClaimMailReq/Ack`/`MailNotify` + 活动 `ActivityDefinition`/`ActivityInfo`/`ActivityState`/`ActivityConditionType`/`ActivityListReq/Ack`/`ClaimActivityRewardReq/Ack`/`ActivityStateNotify` + 大地图 `WorldTerrain`/`WorldStructure`/`WorldInfo`/`WorldTile`/`WorldCity`/`WorldChunk`/`WorldSyncReq/Ack`/`WorldViewportReq/Ack`/`TileDetailReq/Ack`/`WorldChunkNotify`）与 `inner.proto`（内网协议：`Transmit`、`PlayerLogin{...,login_id}`/`PlayerLoginAck{...,login_id}`、`ForwardS2C`、`RegisterGame`/`GuildS2C`/`GuildNotify`/`GuildMembershipNotify`、`RegisterRank`/`RegisterRankAck`/`RankProfile`/`RankUpdateMode`/`RankUpdate`/`RankChangeNotify`、`RegisterChat`/`RegisterChatAck`/`ChatS2C`/`ChatPush`/`ChatGuildSync`、`RegisterMail`/`RegisterMailAck`/`MailS2C`/`MailPush`/`MailSendReq/Ack`/`MailClaimAttachmentReq/Ack`/`MailUnclaimReq/Ack`、`RegisterActivity{client_id,server_id,index,server_open_at,server_open_at_offset,ts,nonce,hmac}`/`RegisterActivityAck`/`ActivitySync`、`RegisterWorld`/`RegisterWorldAck`/`WorldS2C`/`WorldPush`）**必须同属一个 proto package `gate`**（protoc-gen-msg 按 proto package 名生成 Go package，同目录不能有两个 Go package）；`inner.proto` `import "gate.proto"` 复用 `RoleInfo`，故 **msgid 只由 `inner.proto` 生成一份 `msgid.go`**（protoc-gen-msg 会把被 import 的文件也注册，按文件各生成一份会重复注册而 panic）
- `config/` — **全局** 配置包（各服务均含必填 `ServerID` 与可选 `Metrics`；共用 `logging.go` 的 `Logging{Format,File,Loki}` 与 `metrics.go` 的 `Metrics{Enabled,Listen,Path}`，`logLevel` 仍为全局级别），分服务：`gate.go`+`gate.yaml`（及 `gate.wss.yaml`，含 `RankServers`/`RankSecret`）、`game.go`+`game.yaml`（多实例 `game2.yaml`，含 `ServerID/Index/ServerOpenAt`、`UserData`、`GuildServers`/`GuildSecret`、`RankServers`/`RankSecret`、`ChatServers`/`ChatSecret`/`ChatTransport`/`MQ`、`MailServers`/`MailSecret`、`ActivityServers`/`ActivitySecret`、`PayServers`/`PaySecret`、`RoleData{ExpBase,PowerPerLevel,MaxLevel}`、`GameDataConfig{Dir}`（默认 `data/generated`），**`LoadGame` 校验 mongo/redis；数据文件由 game/main 通过 gamedata 加载校验**）、`rank.go`+`rank.yaml`（`RankData{DefaultLimit,MaxLimit,Workers,QueueSize,QueryWorkers,QueryQueueSize,NotifyIntervalMs,NotifyMaxPending}` 默认 20/100/4/1024/4/1024/100/1024，**只校验 redis**）、`guild.go`+`guild.yaml`（`GuildData{MaxMembers,NameMaxLen,NoticeMaxLen}` 默认 50/24/200，**`LoadGuild` 校验 mongo/redis，缺则启动失败**）、`chat.go`+`chat.yaml`（`ChatData{MaxContentLen,DefaultHistory,MaxHistory,RetentionDays}` 默认 500/20/100/30；`ChatTransport` 默认 `mq`，`MQ` 同 config/mq.go；**`LoadChat` 校验 mongo/redis、ChatTransport，`mq` 模式要求 mq active，缺则启动失败**）、`mail.go`+`mail.yaml`（`MailData{MaxTitleLen,MaxContentLen,MaxAttachments,DefaultPageSize,MaxPageSize,DefaultExpireDays,BatchSize,BatchIntervalMs,CacheTTLSeconds,RolesCollection}` 默认 100/2000/20/20/100/30/200/50/30/roles，**`LoadMail` 校验 mongo/redis，缺则启动失败**；game 另含 `MailServers`/`MailSecret`）、`activity.go`+`activity.yaml`（`ActivityData{Dir}`，默认 `data/generated`；**无 Mongo/Redis 校验**，数据文件由 `gamedata.LoadAll` 加载校验；game 另含 `ActivityServers`/`ActivitySecret`）、`pay.go`+`pay.yaml`（`Pay{Listen,HTTPListen,HTTP,ServerID,PaySecret,PayID,Advertise,Registry,Mongo,Redis,Data,Order,Apple,Google}`；`LoadPay` 校验 mongo/redis、serverId、Apple bundle/通知开关、Google package/serviceAccount；`PayData{Dir}` 默认 `data/generated`；`PayHTTP` 有读写/空闲超时与 body 限制；`Order` 默认 900s/3s/5 次/5s，另含 `jobIntervalSeconds=30`、`retryBatchSize=200`，`DeliveryLease=deliverTimeout+retryInterval`）、`center.go`+`center.yaml`（`Center{CenterID,Advertise,Cache,Admin,Client,HTTP,CORS}`；**`LoadCenter` 校验 mongo/redis、admin.jwtSecret、bootstrap 用户名密码成对、HTTP 超时/体积、CORS origin**）、`world.go`+`world.yaml`（`World{Listen,ServerID,WorldID,MapVersion,ChunkSize,MaxViewportRadius,WorldSecret,WorldIDTag,Advertise,Registry,Mongo,Redis,Data}`；**`LoadWorld` 校验 mongo/redis、serverId**；game 另含 `WorldServers`/`WorldSecret`）、`mongo.go`（**各服务共用** `Mongo{URI,Database}`，`Enabled()`/`ApplyDefaults()` db=`mgame`）、`registry.go`（各服务共用的 `Registry{Endpoints,Prefix,TTL}`，`Enabled()`/`ApplyDefaults()`）、`redis.go`（**各服务共用的连接** `Redis{Addr,Password,DB}`，`Enabled()`=Addr 非空，无 ApplyDefaults——键前缀/过期归各业务配置）、`mq.go`（**各服务共用** `MQ{Enabled,Addrs,Prefix,ConnectTimeoutMs,ReconnectWaitMs,RequestTimeoutMs,MaxReconnects,StreamReplicas,RPCWorkers,StreamMaxBytes,PushMaxAgeMs,GuildMaxAgeMs,User,Password,Token,Consumer,TLS}`；`Active()`=Enabled+Addrs 非空、`ApplyDefaults()`/`Validate()`；game/chat YAML 已接入；`ChatTransport` 默认 mq）

## 运行与验证

```bash
go build ./...
go vet ./...

# NATS JetStream（game/chat 默认 chatTransport=mq，必启；不可用时启动 fail-fast）
docker run -d --name mgame-nats -p 4222:4222 nats:2.10-alpine -js -sd /data

# rank（可选；gate/game 启动时连它；只依赖 Redis）
go run ./rank -config config/rank.yaml     # 127.0.0.1:8904

# guild（可选；game 启动时连它；公会数据在 Mongo，需 Redis 做 guildId 自增）
go run ./guild -config config/guild.yaml   # 127.0.0.1:8903

# chat（可选；game 启动时连它；消息/已读在 Mongo，seq/房间在 Redis；MQ 默认无 TCP 监听，tcp 降级才监听 8905）
go run ./chat -config config/chat.yaml

# mail（可选；game 启动时连它；收件箱/任务在 Mongo，mailId/缓存/未读数在 Redis）
go run ./mail -config config/mail.yaml      # 127.0.0.1:8906

# activity（可选；game 启动时连它；protobuf 限时活动，无 Mongo/Redis）
go run ./activity -config config/activity.yaml  # 127.0.0.1:8907
kill -HUP <activity-pid>                         # 热重载 activities.pb

# world（可选；game 启动时连它；静态地图确定性生成，动态地块/主城需 Mongo+Redis）
go run ./world -config config/world.yaml          # 127.0.0.1:8910 / metrics 9112
go run ./client -account a -uid 1001 -token t -world sync
go run ./client -account a -uid 1001 -token t -world viewport -world-radius 1
go run ./client -account a -uid 1001 -token t -world tile -world-tile 512
mongosh mgame --quiet --eval 'db.world_cities.find().toArray()'
mongosh mgame --quiet --eval 'db.world_tiles.find().toArray()'

# pay（可选；game 启动时连它；Apple/Google IAP，需 Mongo+Redis）
go run ./pay -config config/pay.yaml             # cellnet 127.0.0.1:8908 / HTTP 8809 / metrics 9110
kill -HUP <pay-pid>                              # 热重载 payments.pb
mongosh mgame --quiet --eval 'db.pay_orders.find().toArray()'
redis-cli get mgame:pay:order:id

# center（可选；后台配置 + Web-GM + 客户端版本/热更/服务器列表；Gin HTTP，需 Mongo+Redis）
cd web && npm ci && npm run build && cd ..   # 构建 Web-GM 到 center/webui/dist
go run ./center -config config/center.yaml     # 127.0.0.1:8808，metrics 9109
# 前端开发模式（热更新，/api 代理到 8808）：cd web && npm run dev
curl -s http://127.0.0.1:8808/healthz
curl -s -X POST http://127.0.0.1:8808/api/v1/admin/login -H 'Content-Type: application/json' -d '{"username":"admin","password":"admin123"}'
curl -s 'http://127.0.0.1:8808/api/v1/client/bootstrap?platform=android&channel=default&version=1.0.0'

# ws
go run ./gate -config config/gate.yaml
go run ./client -addr ws://127.0.0.1:8801/ws                          # Ping
go run ./client -account a -uid 1001 -token t -wait 1s -logout         # 登录/退出
go run ./client -account a -uid 1001 -token t -broadcast -content hi   # 全局广播
go run ./client -account a -uid 1001 -token t -broadcast -uids 1002    # 定向广播

# wss（证书在 certs/，已 gitignore；用 openssl 自签生成）
go run ./gate -config config/gate.wss.yaml

# game（gate 连入前需先起；多实例做负载均衡；需本机 MongoDB 27017 + Redis 6379，任一连不上启动失败）
go run ./game -config config/game.yaml    # 127.0.0.1:8901
go run ./game -config config/game2.yaml   # 127.0.0.1:8902
kill -HUP <game-pid>                      # 热重载 items.pb + tasks.pb（成对校验，非法保留旧值）

# gate↔game 全链路（需 game 在线）
go run ./client -account a -uid 1001 -token t -hello -content hi   # Hello 经 gate→game→gate 回包
go run ./client -account a -uid 1001 -token t -hello -logout       # 退出触发 PlayerOffline

# 登录与进入游戏（新账号登录 roles 为空，登录不建角色）
go run ./client -account a -uid 1001 -token t -version v1.0.0            # 自动建角色并进入（默认 flow）
go run ./client -account a -uid 1001 -token t -flow enter -role 3        # 直接进入指定角色
go run ./client -account a -uid 1001 -token t -flow create -role-name b  # 强制新建角色并进入
go run ./client -account a -uid 1001 -token t -flow enter                # role_id=0（开关关则报 role_id required）

# 任务（需 game 在线；角色须先 EnterGame；数据见 data/excel/tasks.xlsx → tasks.pb）
go run ./client -account a -uid 1001 -token t -task list.md                     # 任务列表
go run ./client -account a -uid 1001 -token t -task claim -task-id level_1   # 领奖（返回 item/currency 奖励列表）

# 道具（需 game 在线；角色须先 EnterGame；数据见 data/excel/items.xlsx → items.pb）
go run ./client -account a -uid 1001 -token t -item list.md                    # 背包+货币
go run ./client -account a -uid 1001 -token t -item use -item-id 1001 -item-count 1  # 使用经验药水（exp 效果可升级并推进任务）

# 排行榜（需 rank 在线；角色须先 EnterGame；power|level）
go run ./client -account a -uid 1001 -token t -flow enter -role 3 -rank list.md -rank-board power -rank-limit 10
go run ./client -account a -uid 1001 -token t -rank list.md -rank-board level -rank-offset 0 -rank-limit 20
redis-cli ZREVRANGE mgame:rank:power 0 9 WITHSCORES   # 战力榜
redis-cli ZREVRANGE mgame:rank:level 0 9 WITHSCORES   # 等级榜
redis-cli HGETALL mgame:rank:profile                  # 榜单展示信息

# 公会（需 guild 在线；角色须先 EnterGame）
go run ./client -account a -uid 1001 -token t -flow create -guild create -guild-name G1  # 建会（会长）
go run ./client -account b -uid 1002 -token t -flow create -guild join -guild-id 1       # 直接加入（open）
go run ./client -account a -uid 1001 -token t -guild info                                # 自己公会+成员
go run ./client -account a -uid 1001 -token t -guild list.md                                # 公会列表
go run ./client -account a -uid 1001 -token t -guild invite -target-name b               # 按角色名邀请
go run ./client -account b -uid 1002 -token t -guild invites                             # 我的邀请
go run ./client -account b -uid 1002 -token t -guild respond -guild-id 1 -accept         # 接受邀请
go run ./client -account a -uid 1001 -token t -guild set-position -target-role 29 -position vice
go run ./client -account a -uid 1001 -token t -guild notice -notice hi
go run ./client -account a -uid 1001 -token t -guild set-join-mode -join-mode invite_only
go run ./client -account a -uid 1001 -token t -guild transfer -target-role 29
go run ./client -account b -uid 1002 -token t -guild kick -target-role 28
go run ./client -account b -uid 1002 -token t -guild disband

# 聊天（需 chat 在线；角色须先 EnterGame；world|guild|private；guild 需已入会）
go run ./client -account a -uid 1001 -token t -chat world -chat-content hi
go run ./client -account a -uid 1001 -token t -chat guild -chat-content hello
go run ./client -account a -uid 1001 -token t -chat private -chat-to 29 -chat-content yo
go run ./client -account b -uid 1002 -token t -chat history -chat-channel world -chat-limit 20
go run ./client -account b -uid 1002 -token t -chat history -chat-channel private -chat-to 28 -chat-after 0
go run ./client -account b -uid 1002 -token t -chat read -chat-channel world -chat-seq 10
go run ./client -account a -uid 1001 -token t -mail list.md -mail-limit 20
go run ./client -account a -uid 1001 -token t -mail detail -mail-id 1
go run ./client -account a -uid 1001 -token t -mail claim -mail-id 1
go run ./client -account a -uid 1001 -token t -activity list.md
go run ./client -account a -uid 1001 -token t -activity claim -activity-id level_10
mongosh mgame --quiet --eval 'db.guilds.find().toArray()'                 # 公会
mongosh mgame --quiet --eval 'db.guilds.find({},{members:1}).toArray()'   # 成员（内嵌）
mongosh mgame --quiet --eval 'db.guild_invites.find().toArray()'          # 邀请
redis-cli get mgame:guild:id                                              # 全局公会 ID 计数器
# 存量角色一次性回填 guild_id（首次升级到聊天版时执行）
mongosh mgame --quiet --eval 'db.guilds.find({},{members:1}).forEach(g=>(g.members||[]).forEach(m=>db.roles.updateOne({role_id:m.role_id},{$set:{guild_id:g.guild_id}})))'
redis-cli get mgame:chat:seq                                             # 聊天全局消息序号
redis-cli HGETALL mgame:chat:role_guild                                   # 角色→公会（聊天房间）
redis-cli SMEMBERS mgame:chat:room:guild:1                                # 公会聊天房间成员
mongosh mgame --quiet --eval 'db.chat_messages.find().toArray()'          # 聊天消息
mongosh mgame --quiet --eval 'db.chat_reads.find().toArray()'             # 已读最大索引
mongosh mgame --quiet --eval 'db.mailboxes.find().toArray()'              # 收件箱
mongosh mgame --quiet --eval 'db.mail_jobs.find().toArray()'              # 全服分发任务
redis-cli get mgame:mail:seq                                             # 全局邮件 ID
mongosh mgame --quiet --eval 'db.users.find().toArray()'                 # users 集合（不存角色/online_role_id）
mongosh mgame --quiet --eval 'db.roles.find().toArray()'                 # roles 集合（role_id 全局、account 归属、name 全局唯一）
redis-cli get mgame:user:a    # 读缓存（登录/改角色后失效，miss 回源回填）
redis-cli get mgame:role:id   # 全局角色 ID 计数器（INCR）

# 注册发现（仓库默认配置已启用 registry.endpoints；etcd 不可用则 center 启动失败、gate 不注册）
etcd   # 或 docker run -d -p 2379:2379 quay.io/coreos/etcd:v3.5.0 etcd --advertise-client-urls http://127.0.0.1:2379 --listen-client-urls http://0.0.0.0:2379
etcdctl get --prefix /mgame/services/            # 看注册结果
go run ./game -config config/game.yaml             # 启动即注册 /mgame/services/game/<id>
go run ./gate -config config/gate.yaml             # 启动即发现 game 并注册 gate
kill -TERM <pid>                                    # 优雅下线：键立即消失
```

## guild↔game 连接层（公会服务）

- **方向**：game = `tcp.Connector`（`game/client/guild.Pool`，复用公共 `client.Pool`，1s 重连），guild = `tcp.Acceptor`（8903）；地址来自 `registry` 发现 guild（`ServiceGuild`）或回退 `config.Game.GuildServers`。gate 不参与公会链路。
- **握手**：game 发 `RegisterGame{game_id,ts,nonce,hmac}`（`hmac=base64(HMAC-SHA256(guildSecret, game_id|ts|nonce))`），guild 校验后回 `RegisterAck`；`guildSecret` 空 = 不校验（仅联调）。
- **上行**：客户端公会消息经 gate 默认转发到 game → `game/handler/guild.go` 校验 `OnlineRole` 并填 `uid/role_id/role_name/role_level` → 组 `Transmit{uid,role_id,role_name,role_level,msg_id,payload}` → 轮询已就绪 guild 连接；guild 的 svcproc 解包后直接按最终协议分发。
- **下行**：guild 回 `GuildS2C{uid,msg_id,payload}` → game 经 `ForwardS2C` 回客户端；推送 `GuildNotify{role_id,msg_id,payload}` 广播给所有已握手 game，game 用 `FindOnlineByRole` 命中在线角色后转发。
- **权限**：会长=任免副会长/加入开关/转让/解散/踢任何人；副会长=邀请/改公告/踢普通成员；会长不可退出/被踢（须转让或解散）；转让后旧会长降为成员。
- **容量**：`guilds.members.role_id` 唯一（一角色一公会）+ 单文档条件 `$push` + `member_count<maxMembers` 时 `$inc`（成员与计数原子一致）；服务层分片锁保证同角色/同公会操作顺序。旧独立 `guild_members` 集合由启动迁移合并后删除，失败保留可重试。
- **失败语义**：game 启动时 guild 不可用不致命（操作本地回 `guild unavailable`）；guild 自身 Mongo/Redis 不可用 fail-fast。

## rank↔gate/game 连接层（排行榜服务）

- **方向**：gate 与 game 各自 = `tcp.Connector`（game 侧 `game/client/rank.Pool`，1s 重连），rank = `tcp.Acceptor`（8904）；地址来自 registry 发现 `ServiceRank` 或回退 `RankServers`。
- **握手**：`RegisterRank{client_id,kind,ts,nonce,hmac}`，`kind=game|gate`，`hmac=base64(HMAC-SHA256(rankSecret, client_id|ts|nonce))`；rank 回 `RegisterRankAck`。`rankSecret` 空 = 不校验。
- **写入**：game `RoleProgressChanged` 在 EnterGame/SetAvatar/升级后组两条 `Transmit{RankUpdate}`（power/level，覆盖模式）→ rank 的 `svcproc` 解包 → `Handler` 提交 `Dispatcher`（不在全局事件队列内同步访问 Redis）→ 分片 worker 调 `RankManager.Update` → Redis Lua 原子更新。`RANK_UPDATE_DELTA` 也支持；队列满丢弃并计数，无 game→rank ACK/重试/持久化。
- **查询**：客户端 `RankListReq` 由 gate 直接处理（不转发 game），gate `rpc.Call` 到 rank，2s 超时；rank 提交独立查询池，worker 回调 `rpcEv.Reply(RankListAck)`。未登录/rank 不可用/队列满/超时回 `code=1`。
- **通知**：rank 排名变化经合并器按 `(roleID,board)` 合并（窗口默认 100ms，最终不变跳过）后由 handler 广播 `RankChangeNotify` 给所有已握手 game；game 当前只记录日志（预留成就/任务）。
- **失败语义**：rank 不可用不影响 game/gate 启动；game 上报失败只 Warn，gate 查询快速失败；rank 自身 Redis 不可用 fail-fast。

## chat↔game 连接层（聊天服务）

- **传输模式**：`chatTransport: mq|tcp`（默认 `mq`），game/chat 两端必须一致；`tcp` 保留原链路用于联调/降级，不会自动探测切换。`mq` 模式启动时 NATS 不可用 fail-fast；`tcp` 模式仍用 etcd `ServiceChat` 发现或回退 `Game.ChatServers`。
- **TCP 降级**：game = `tcp.Connector`（`game/client/chat.Pool`），chat = `tcp.Acceptor`（8905）；`RegisterChat{game_id,server_id,ts,nonce,hmac}` / `RegisterChatAck`，只向已握手连接发送；`ChatS2C` 回包、`ChatPush` 广播、`ChatGuildSync` 直发。
- **MQ 拓扑**（`chat/link.Topology`）：RPC subject `{prefix}.chat.{serverId}.rpc` 走核心 NATS Request/Reply（响应不持久化，请求 Header 带 `mq.HeaderDeadline`），chat responder `ServeRequests` 使用 queue group `mq.request`，多跳实例竞争单次请求；Push subject `{prefix}.chat.{serverId}.push` 写入 JetStream stream `MGAME_CHAT_<serverId>_PUSH`（`RetentionLimits`、File、MaxBytes 默认 256MB、MaxAge 默认 1h、副本 `streamReplicas`）；GuildSync `{prefix}.chat.{serverId}.guild.{roleID}`（通配 `...guild.>`）与 DLQ `...guilddlq` 写入独立 stream `MGAME_CHAT_<serverId>_GUILD`（默认 256MB/24h）；GuildSync durable `{serverId}_chat_guild_sync`（Pull/Batch/MaxAckPending/DLQ），多 chat 实例共享 durable 按版本幂等。
- **握手/签名**：MQ 消息 Header 带 `Mgame-Server-Id`/`Mgame-Ts`/`Mgame-Nonce`/`Mgame-Hmac`；`hmac=base64(HMAC-SHA256(chatSecret, serverID|ts|nonce))`，30s 时间窗，要求 serverId 相同；`chatSecret` 空只跳过 HMAC（联调）。Push/GuildSync/RPC 请求均验签；RPC 错误响应不带签名由调用方超时兜底。
- **RPC 上行**：客户端 `ChatSend/History/Read` 经 gate 转发到 game → game 校验 `OnlineRole` 组 `Transmit` → `MQPool.SendChat` 异步核心 NATS Request（`mq.requestTimeoutMs`，默认 3s，失败/超时/解码失败经 `net.Post` 回事件队列调 onFail 返回 `Ack{code:1}`）→ chat `onMQRPC` 解 `Transmit`/最终协议，复用 `handleSend/History/Read` → `ChatS2C{uid,msg_id,payload}` 响应 → game `DecodeChatS2C` 后 `ForwardS2C` 回客户端；非法签名/解码/role_id 返回 error 不回复，请求方超时回错误 Ack。
- **Push 下行**：chat `Push` 在 MQ 模式发布 JetStream `ChatPush`（验签）→ 每个 game 实例启动时订阅 ephemeral `DeliverNew` 消费者（只收订阅后的新推送，离线/断线期间漏推由客户端历史接口补齐）→ game 按 `all`/`role_ids`/`exclude_role_id` 命中在线角色下发 `ChatNotify`（`ForwardS2C` 必须逐目标填 UID，gate 才能路由到客户端）。
- **GuildSync**：guild 成员变化 → game `UpdateRoleGuild` 原子更新 `roles.guild_id` 并 `$inc roles.guild_version`、同步在线角色 → `ChatGuildSync{version}`（MQ 入 `pendingSync` 按 role 合并版本、单 worker 顺序 Publish JetStream，失败指数退避重试；TCP 原直发）→ chat Pull durable 消费后按 role_id 顺序处理，Lua 校验版本（旧版本 `applied=false` 跳过）并清理旧/当前房间、加入新房间；成功后 ACK，Redis/瞬时错误 return error 触发 NAK 重试，验签/解码/subject 不匹配属永久错误日志后 ACK 丢弃，重试耗尽进 DLQ。EnterGame 与 MQ 订阅建立/重连后通过 `ResyncChatGuild` 为在线上报全量角色公会房间（TCP 在 RegisterChatAck 后触发）；未做持久化 outbox，依赖该 resync 补偿。
- **频道**：世界=全服；联盟=`guild_id` 房间；私聊按 `conv_id=min:max`。`chat_reads` 只存每个角色在 `(channel,channel_id)` 的已读最大 seq（world=0、guild=guild_id、private=对端 role_id），历史拉取自动推进，显式 read 只进不退。
- **失败语义**：chat 不可用不致命，game 聊天请求回错误 Ack（`code=1`/`chat unavailable`）；MQ 模式 chat/game 启动时 NATS 连接、EnsureStream（并发创建冲突自动更新）、RPC ServeRequests/订阅失败均 fail-fast，运行中 NATS 断线由 nats.go 自动重连，不自动降级 TCP；chat 自身 Mongo/Redis 不可用 fail-fast。消息 TTL 默认 30 天（`retentionDays=0` 关闭）。

## mail↔game 连接层（邮件服务）

- **方向**：game = `tcp.Connector`（`game/client/mail.Pool`，1s 重连），mail = `tcp.Acceptor`（8906）；地址来自 registry 发现 `ServiceMail` 或回退 `config.Game.MailServers`。gate 不参与邮件链路。
- **握手**：game 发 `RegisterMail{client_id,ts,nonce,hmac}`（`hmac=base64(HMAC-SHA256(mailSecret, client_id|ts|nonce))`），mail 回 `RegisterMailAck`；`mailSecret` 空 = 不校验。连接池只向已握手连接发送。
- **上行**：客户端 `MailList/Detail/Read` 经 gate 默认转发到 game → game 校验 `OnlineRole`，以角色信息组 `Transmit{uid,role_id,role_name,role_level,msg_id,payload}` → mail svcproc 解包 → `MailManager`；`ClaimMail` 由 game 调 mail RPC `MailClaimAttachmentReq`（3s 超时）。
- **下行**：mail 回 `MailS2C{uid,msg_id,payload}` → game 经 `ForwardS2C` 回客户端；推送 `MailPush{role_ids,mail}` 广播给所有已握手 game，game 按在线角色命中后下发 `MailNotify`。
- **发送**：仅内部 `MailSendReq`（客户端不发）。定向 `role_ids` 同步写邮箱；`all=true` 建 `mail_jobs`，mail 后台按 `roles.role_id` 升序分批写入并推送，`last_role_id` 断点续传，默认 200/批、50ms 间隔。
- **领取/补偿**：mail 原子 `FindOneAndUpdate` 标记 `claimed=true/read=true/claim_token` 并返回附件；game `GrantGoods` 道具/货币一次持久化，失败按 token `MailUnclaimReq` 恢复未领取；重复领取回 `already claimed`，不重复发放。**V1 不限制背包容量**。
- **失败语义**：mail 不可用不致命，game 邮件请求本地回 `mail unavailable`；mail 自身 Mongo/Redis 不可用 fail-fast；过期由 Mongo TTL + 查询过滤，不跑独立 cron。

## activity↔game 连接层（活动服务）

- **方向**：game = `tcp.Connector`（`game/client/activity.Pool`，1s 重连），activity = `tcp.Acceptor`（8907）；地址来自 registry 发现 `ServiceActivity` 或回退 `config.Game.ActivityServers`。gate 不参与活动链路（活动请求经 gate 默认转发/回投）。
- **握手**：game 发 `RegisterActivity{client_id,server_id,index,server_open_at,server_open_at_offset,ts,nonce,hmac}`（`hmac=base64(HMAC-SHA256(activitySecret, client_id|ts|nonce))`），activity 校验 HMAC + 同 `serverId`，动态活动还要求 `server_open_at>0`；回 `RegisterActivityAck`；`activitySecret` 空 = 不校验 HMAC。连接池只向已握手连接发送。
- **上行**：客户端 `ActivityListReq/ClaimActivityRewardReq` 经 gate 默认转发到 game → game 校验 `OnlineRole` 后本地处理（不转发 activity），领奖由 game `ActivityEngine` + `GrantGoods` 完成。
- **下行**：activity 注册成功即向 game 发 `ActivitySync` 全量活动；活动开始/结束/重载也发 `ActivitySync` → game `ReplaceActivities`，活动状态变化再向在线角色推 `ActivityStateNotify{activity}`。
- **配置**：activity 自身从 `config/activity.yaml` 读取 `data.dir`（目录内 `activities.pb`，源数据 `data/excel/activities.xlsx`；`schedule.type=fixed|weekly_range|weekly_daily|cycle`），支持 SIGHUP 重载；game 的 `game.yaml` 只配置 `serverId/index/serverOpenAt`，不重复配置活动内容。
- **失败语义**：activity 不可用不致命，game 活动列表返回空/领奖失败；activity 无 Mongo/Redis，数据非法启动失败，重载非法保留旧数据。

## 活动系统（game）

- **定义**：activity 服务从 `config/activity.yaml` 的 `data.dir` 加载 `activities.pb`（源数据 `data/excel/activities.xlsx`，字段 `ID/Name/Desc/Schedule/ConditionType/Target/Rewards`）；条件仅 `level|login`，目标 >0，奖励 `type=item|currency`；每服可独立部署 activity。`fixed` 使用固定起止；`weekly_range` 用 `afterOpenDays/startWeekday/endWeekday`（支持跨周）；`weekly_daily` 用 `afterOpenDays/weekdays/startTime/endTime`（不支持跨午夜）；`cycle` 用 `afterOpenDays/durationDays/intervalDays`（按自然日）。
- **同步**：game `ActivitySync` → `game/handler/activity.go` 转 `*pb.ActivityDefinition` → `UserManager.ReplaceActivities`；game 侧 `ActivityEngine` 只校验/计算，不读 Excel/protobuf。
- **状态**：`0=not_started,1=running,2=ended`，由 activity 解析后的 `StartAt/EndAt` + 当前时间推导；`settling` 仅预留。动态活动以 game 上报的 `serverOpenAt` 为锚，每轮生成新 `StartAt/EndAt`，轮次间保持 ended；过期活动不可领奖；开始/结束通知由 activity 广播驱动。
- **存储**：进度内嵌 `roles.activities[]`（`{activity_id,round_start,progress,claimed,last_login_date}`），`LoadRole`（EnterGame）加载；`UpdateRoleActivities` 只写 activities，其他更新不碰；`round_start` 与当前 `StartAt` 不同即重置本轮进度/领奖/登录日期。
- **进度**：`level` 取角色等级（可超过 target 时截断）；`login` 在 EnterGame 时每个服务器本地自然日 +1，`LastLoginDate` 防重复；活动开始/重载/List/Claim 不追溯登录天数。
- **领奖**：校验 running/达标/未领取；先持久化 `claimed=true` 防重复，再 `GrantGoods`（道具/货币一次性持久化）；发奖失败回滚 `claimed` 并返回错误。
- **协议**：`ActivityListReq/Ack`、`ClaimActivityRewardReq/Ack`、`ActivityStateNotify`；经 gate 默认转发/`ForwardS2C` 回投，gate 零改动。
- **V1 不做**：全服进度聚合、结束排名结算、GM 后台、灰度/A-B、离线邮件补发、活动掉落/商店。

## pay↔game 连接层（支付服务）

- **方向**：game = `tcp.Connector`（`game/client/pay.Pool`，1s 重连），pay = `tcp.Acceptor`（8908），另开 HTTP 8809 接收 Apple 通知；地址来自 registry 发现 `ServicePay` 或回退 `config.Game.PayServers`。gate 不参与支付链路。
- **握手**：game 发 `RegisterPay{client_id,server_id,ts,nonce,hmac}`（`hmac=base64(HMAC-SHA256(paySecret, client_id|ts|nonce))`），pay 校验 HMAC + 同 `serverId`；回 `RegisterPayAck`；`paySecret` 空 = 不校验。连接池只向已握手连接发送。
- **上行**：客户端 `PayProductList/CreateOrder/SubmitReceipt/OrderQuery` 经 gate 默认转发到 game → game 校验 `OnlineRole` 后组 `Transmit{uid,role_id,role_name,role_level,msg_id,payload}` → pay svcproc 解包 → `Manager`；回 `PayS2C` 经 game `ForwardS2C` 回客户端。
- **发货**：pay 广播 `PayDeliverReq{online_only=true}` 给全部已握手 game；game 命中在线角色时 `GrantPayRewards`（奖励与 `roles.pay_orders` 同次持久化，`pay_orders` 防重复）并回 `PayDeliverAck{online=true,code=0}`；角色不在线回 `{online=false,code=0}`。全部离线后 pay 指定一个 game `online_only=false` 发送离线邮件（game 以 cellnet RPC 发 `MailSendReq.IdempotencyKey=pay:<order_id>`，收到 `MailSendAck code=0` 后才回 `PayDeliverAck`），game 回 ack 后 pay 才标记 delivered；超时/失败触发重试。
- **退款**：Apple App Store Server Notifications V2 `REFUND/REVOKE` 经 HTTP 回调更新订单状态；已发货奖励不自动回收（V1）。
- **失败语义**：pay 不可用不致命，game 支付请求本地回 `pay unavailable`；pay 自身 Mongo/Redis 不可用 fail-fast，未配置 provider 的平台不可用。

## 任务系统（game）

- **定义**：`data/excel/tasks.xlsx` → `data/generated/tasks.pb`（`gamedata.LoadTasks` + `ValidateTasks/ValidateTaskItems` 校验 ID 唯一/条件/target/奖励（`rewards[]` 的 type=item|currency、id、count）/前置存在/任务奖励道具存在）；`service.NewTaskEngine` 再校验条件类型（V1 仅 `level`）、奖励与前置环，非法启动失败。
- **存储**：任务进度内嵌 `roles.tasks[]`（`{task_id,progress,status}`，status 0=进行中 1=已完成 2=已领取），`LoadRole`（EnterGame）加载；`UpdateRoleTasks` 只写 tasks，`UpdateRole` 不碰 tasks。老角色在 EnterGame 时自动补建任务，无需迁移。
- **奖励**：`*datapb.Task.Rewards []*datapb.Reward{Type,ID,Count}`，领取时转 `model.TaskReward`（`item`/`currency`）；领取时先置 `REWARDED` 持久化防重复，再调 `TaskRewardGranter`（`UserManager.GrantTaskReward`，批量一次持久化）；失败回滚已领取并返回错误，未注入仅日志；Ack 返回本次 `rewards`。不再直接发经验。
- **条件扩展**：实现 `service.TaskTrigger{Kind,Init,Apply}` 并在 `NewTaskEngine` 的 triggers 注册新 `type` 即可（预留 `kill`/`item` 事件）。
- **流程**：EnterGame `Sync`（补建/按等级初始化/完成判定/前置解锁，不推送，客户端随后 `TaskListReq`）→ 升级 `GainExp` 触发 `Apply(TaskEventLevel)`（推送 `TaskUpdateNtf`）→ `ClaimTaskReward` 标记已领取并调奖励接口；完成时调用 `TaskCompletionHook`（成就/后续任务扩展点）。
- **前置**：`prevTaskId` 前置任务 `completed` 后解锁；任务完成后 `Sync` 会继续解锁依赖它的任务。
- **协议**：`TaskListReq/Ack`、`ClaimTaskRewardReq/Ack`、`TaskUpdateNtf`（change=unlocked/progress/completed/rewarded），经 gate 默认转发/`ForwardS2C` 回投，gate 零改动。

## 道具/背包（game）

- **定义**：`data/excel/items.xlsx` → `data/generated/items.pb`（`gamedata.LoadItems` + `ValidateItems` 校验 ID 唯一/name/usable 需 effectType+effectValue），并通过 `ValidateTaskItems` 交叉校验任务奖励中的 item 必须在道具表；`service.NewItemEngine` 再校验效果类型（V1 仅 `exp`），非法启动失败。
- **存储**：道具 `roles.items[]`（`{item_id,count}`）、货币 `roles.currencies[]`（`{currency_id,count}`），均内嵌 roles 文档，`LoadRole`（EnterGame）加载；`UpdateRoleInventory` 只写 items/currencies，`UpdateRole`/`UpdateRoleTasks` 不碰它们。
- **使用**：`UseItem` 扣减库存→持久化→执行 `ItemEffect`（`exp` 走 `UserManager.GainExp`，可升级并推进任务）；效果失败回补库存。`ItemUseAck` 返回 `remaining/gainedExp/newLevel`。
- **发放**：`AddGoods`/`RemoveGoods` 供服务端内部增减；`GrantGoods` 给在线角色批量发放道具/货币（邮件等复用），一次持久化、失败整体回滚；`GrantTaskReward` 实现 `TaskRewardGranter` 并复用同一逻辑。客户端仅暴露 list/use，不暴露 add/remove。
- **协议**：`ItemListReq/Ack`、`UseItemReq/Ack`，经 gate 默认转发/`ForwardS2C` 回投，gate 零改动。
- **扩展**：实现 `service.ItemEffect{Type,Apply}` 并在 `NewItemEngine` 注册新 `effectType` 即可（如 add_goods/buff）。

## gate↔game 连接层

- **方向**：gate = `tcp.Connector`（主动连 game，`SetReconnectDuration(1s)` 自动重连），game = `tcp.Acceptor`；地址来自 `registry` 发现 game 服务（`registry.endpoints` 非空时纯 etcd watch），否则回退 `config.Gate.GameServers` 静态列表。
- **握手**：连接成功后 gate 发 `RegisterGate{gate_id}`，game 回 `RegisterAck`。
- **路由**：登录时 `GamePool.Assign(uid)` RoundRobin 选**已就绪**实例，`uid→addr` 存 GamePool；重连后按路由补发 `PlayerOnline`（game 状态已丢，仅补登记在线表），且 `RegisterAck code=0` 前不标记 `up`。
- **登录握手**（客户端真正登录时才走）：gate `handleLogin`（uid 加锁）→ `Assign` → `PlayerLogin{uid,account,ip,version,login_id}` → game `UserManager.Login`（Mongo upsert + 登记在线）→ `PlayerLoginAck{code,reason,roles,login_id}` → gate `onPlayerLoginAck` 按 `login_id` 取 pending、校验 uid/session 仍是当前登录后回投 `LoginAck`（含 `roles`）给客户端；旧/迟到回包丢弃，失败（code≠0）时 gate 回滚路由与登录态。**新账号 roles 为空，登录不建角色**；gate 5s 未收到回包则回 `LoginAck{code:1}` 并回滚。
- **角色与进入游戏**（登录后经 gate 默认转发）：`CreateRoleReq{name}` → game 取全局 roleId（Redis INCR）→ 插 `roles`（`account` 归属）→ `CreateRoleAck`；`EnterGameReq{role_id}` → 按 `account` 加载角色完整数据校验归属 → **仅内存**置 `OnlineRole` → `EnterGameAck`。gate 不解析业务，只封 `Transmit`/回投 `ForwardS2C`。
- **玩家生命周期** `PlayerOnline/PlayerOffline`：reason 0=主动退出 1=断线 2=顶号迁移到其他实例（旧实例下线）；`PlayerLogin` 成功即等价于上线登记。
- **业务转发**：gate 未处理的消息 → `Transmit{uid, msg_id, payload}`（信封不解析业务）→ `core/svcproc` 解包为最终协议 → game 按注册类型处理 → `ForwardS2C` 回包 → gate 查 `SessionByUID` 发 `RawPacket` 给客户端。
- gate **后端连接**（game/rank）仍共用 `net.Init` 创建的全局 EventQueue 串行处理；**客户端 ws 连接不挂该队列**（acceptor peer queue 传 `nil`），事件在各自连接 recvLoop 串行，通过 `gate/session` 与 `backend/game.Pool` 内部锁共享状态。

## core 装配与注册（启动约定）

- **启动顺序**：`net.Init` → `Register`（藏在 `backend/game.Pool.Start`/`frontend.Server.Start` 开头，由 `gate/app.go` 的 `run` 调用）→ 建 peer → `net.Run`/`net.RunContext`。事件在 `Run` 前只入队不派发（`SessionQueuedCall` → `queue.Post`），所以先起后端连接池、后起前端监听、handler 注册晚于 peer 启动也安全。
- **统一 dispatch**：Listen/Connect 内部与 gate ws 装配（`net.Bind`）共用同一个处理函数；系统事件（实现 `SystemMessage()`）按**类型名**（`"SessionClosed"`）查表，业务消息按 **meta.ID** 查表。
- **协议名注册**：`Register("gate.X", h)` 经 `util.StringHash` → `MessageMetaByID` 归一到消息 ID（cellnet 的 `FullName()` 是 Go 包名 `proto.X`，与 proto 包名 `gate.X` 不同，两条路都试）。
- **SessionConnected/SessionClosed 分流**：gate 进程有 ws、game、rank 连接，game 进程有 gate、guild、rank 连接；所有 `SessionConnected`/`SessionClosed` handler 都注册在全局 key 上，**每个连接池必须用 `owns(addr)`（conns/discovery）过滤自己的地址**，不能只按 `tcp.Connector` 判断，否则 rank 连接会触发 game/guild 的握手或把 `up` 标错。
- **默认兜底**：`RegisterDefault` 只对业务消息生效（gate 用它做未注册消息的 C2S 转发）；`forwardC2S` 必须先判断 `ev.Session().Peer().TypeName()=="gorillaws.Acceptor"`，否则 rank/game 回包（如 `RankListAck`）会因 session ID 撞车被误转发到 game。

## 登录态与广播（gate）

- 状态在 `gate/session.Manager`：`byUID`（uid→LoginInfo）+ `bySession`（sessionID→uid）+ `PendingLogin`（`login_id`→等待 game 回包的登录），断线 `SessionClosed` 清理（幂等）。
- **顶号**：同 uid 重复登录 → 旧会话收 `KickNtf` 后 Close，新会话接管；`RemoveBySession` 只删仍指向该会话的记录，不误删新登录态；同 uid 的登录/退出/断线/回包用分片锁串行，旧 `login_id` 回包按当前 session 校验后丢弃。
- **广播统一入口** `Manager.BroadcastToUids(uids, msg)`：uids 空=全局（仅已登录会话），非空=按列表——预留 game 服务消息驱动；先取快照再 Send，锁外做网络 IO。
- `BroadcastReq` 是**联调后门**（客户端可触发广播），仅 `auth.mode=dev` 注册；生产（jwt）不暴露。

## 鉴权

- **客户端**：登录时 `VerifyToken` 校验 token，uid/account 以校验结果为准（不信任客户端自报 uid）。`auth.mode=dev` 保留占位校验（account/uid/token 非空），`jwt` 用 HS256 本地验签并校验 `exp`（依赖 `github.com/golang-jwt/jwt/v5`）。`auth.tokenTTL>0` 时会话过期，业务消息经 `requireLogin` 刷新 `Touch`（只读查表 + 原子/按秒节流），过期踢下线。
- **登录守卫**：`requireLogin(ev)` 用于 `forwardC2S`/`onBroadcast`，未登录或过期直接丢弃。
- **内网**：所有 Register* 均携带 `server_id`，接收方在 HMAC 后校验与本服务 `serverId` 相同；gate 连上 game 发 `RegisterGate`；game 连 guild 发 `RegisterGame`；gate/game 连 rank 发 `RegisterRank{client_id,kind,server_id,ts,nonce,hmac}`；game 连 chat/mail/activity 发 `RegisterChat`/`RegisterMail`/`RegisterActivity`（activity 另带 `index/server_open_at/server_open_at_offset`）。均用 `core/auth` 的 HMAC（`gateSecret`/`guildSecret`/`rankSecret`/`chatSecret`/`mailSecret`/`activitySecret`），时间窗 ±30s + constant-time 比较；secret 空=不校验 HMAC（仅联调），两侧须配相同值。

## 服务注册与发现（etcd）

- **键布局**：`{prefix}/services/{service}/{id}` → `{"addr":"...","server_id":"...","meta":{...}}`；服务名常量 `registry.ServiceGate`/`ServiceGame`/`ServiceGuild`/`ServiceRank`/`ServiceChat`/`ServiceMail`/`ServiceActivity`/`ServiceCenter`。
- **配置**：各服务 `serverId` 必填；`registry.endpoints` 非空即启用（默认 `prefix=/mgame`、`ttl=10s`），仓库默认 yaml 已启用；`endpoints` 空 = 不注册且回退静态——gate 回退 `gameServers`/`rankServers`，game 回退 `guildServers`/`rankServers`/`chatServers`/`mailServers`/`activityServers`/`payServers`/`worldServers`；**center 的 `registry.endpoints` 必填**（未配置启动失败）；gate 未启用 registry 时日志会 warn，center 服务器列表为空。
- **注册时机**：都在**监听启动之后**注册（game/rank 在 `net.Listen` 后、gate 在 `p.Start()` 后、center 在 HTTP `net.Listen` 后），确保别人拿到地址即可拨号；`GameID`/`GateID` 为空自动生成 `<service>-<pid>`，`advertise` 为空回退 `listen`（多机部署必须配，`0.0.0.0` 注册出来拨不通）。
- **租约**：`Grant+Put(WithLease)+KeepAlive` 后台续约；续约通道关闭（etcd 不可达/租约过期）自动重新 Grant+Put；进程崩溃由 ttl 自动清理。
- **优雅下线**：main 用 `net.SignalContext()`（SIGINT/SIGTERM）→ ctx 取消 → `net.RunContext` 停事件循环 → `defer` 执行 `Registration.Close()`（删键，`gate/app.go` 的 `run` 内）与 `net.CloseRegistry()`。**`net.Run` 无此语义，各服务已改用 `RunContext`。**
- **gate 侧发现**：`core/discover` 的 `Registry` 包装 `reg.Watch("game")`（latest-wins 快照，只保留同 `serverId`），watch 启动失败（etcd 不可达）回退静态地址；`backend/game.Pool.reconcile` 只做**增删 connector**，不做玩家迁移——game 消失后其路由玩家需重连重登。
- **game 侧发现 guild/rank/chat/mail/activity**：`discover.NewRegistry(reg, registry.ServiceGuild/ServiceRank/ServiceChat/ServiceMail/ServiceActivity, cfg.ServerID, discover.Static(...))`，`game/client/{guild,rank,chat,mail,activity}.Pool`（内嵌 `client.Pool`）的 `reconcile` 只增删 connector。
- **gate 侧发现 rank**：`discover.NewRegistry(reg, registry.ServiceRank, cfg.ServerID, discover.Static(cfg.RankServers))`，`backend/rank.Pool` 只增删 connector。
- **已知坑**：`gate/app.go` 的 `run` 必须先 `frontend.Configure(cfg.Auth)` + `backendgame.SetSecret(cfg.GateSecret)` + `backendrank.SetSecret(cfg.RankSecret)` 再建连接池（`backendgame.New/backendrank.New` 均传 `cfg.ServerID`）（漏调 → 无签名 → 对端拒连并重连风暴）；`forwardC2S` 必须只处理 ws 会话，否则 rank/game 回包会误转发。

## cellnet 诡异点（踩过的坑）

- 框架：`github.com/davyxu/cellnet@v4.1.0`（+incompatible，无 go.mod）。
- 必须 blank import 才能注册 peer/proc/codec：`peer/tcp`、`codec/gogopb`、`_ github.com/zhenhuasu/mgame/core/svcproc`（注册 `"svc.backend"`，替代 `proc/tcp`）、`_ github.com/zhenhuasu/mgame/proto` 已集中在 `core/net/init.go`；gate 另需 `peer/gorillaws` + `_ github.com/zhenhuasu/mgame/gate/frontend/wproc`（注册 `"gate.ws"`，替代 `proc/gorillaws`，在 `gate/frontend/server.go`）。tcp peer 依赖 `github.com/davyxu/protoplus`（已在 go.mod）。
- **WS/TCP 帧格式**：2 字节小端 msgID + protobuf body；msgID 是 **uint16**（`util.StringHash("proto包名.消息名")`），注册时 ID=0 或重复会 panic。
- cellnet 没有 `cellnet.Connector` 接口，tcp connector 断言用 `cellnet.TCPConnector`（含 `Session()`/`SetReconnectDuration`）；peer 名取 `ev.Session().Peer().(cellnet.PeerProperty).Name()`（Peer 接口本身无 Name）。
- tcp connector 的 `SessionConnected` 每次重连都会触发——`RegisterGate`/`RegisterGame`/`RegisterRank`/补发 `PlayerOnline` 挂在该事件上；但该事件是全局 key，同进程多连接池必须用 `owns(addr)` 过滤，不能只判断 `tcp.Connector`。
- wss 由 `WSAcceptor.SetHttps(certFile, keyFile)` 切换（`config.protocol: wss` 时调用）；地址需 `scheme://host:port/path` 格式（`config.Gate.Addr()` 已拼好）。
- cellnet 自带 ws connector 默认不信任自签证书；wss 客户端测试需自行设置 `TLSClientConfig.InsecureSkipVerify` 或用受信证书。
- `protoc-gen-msg` 的 `--msg_out` 参数必须是**输出文件名**（如 `msgid.go:.`），传目录会报 "First file chunk..." 错误；且它会为请求内**所有** `.proto`（含被 import 的）生成注册，因此本项目只用 `inner.proto`（import 了 `gate.proto`）生成一份 `proto/msgid.go`。
- **日志**：业务代码统一 `logx "github.com/zhenhuasu/mgame/core/log"` + `logx.New("name")`，禁止直接 import `davyxu/golog`。`net.Init` 调 `logx.Init`（字段 `service/server_id/instance`、`logLevel`、`log.format`、文件轮转、Loki）并调 `logx.RedirectCellnet()`；cellnet 的 golog logger 在 import 时已注册，重定向后仍保留 `tcppeer`/`gorillaws`/`rpc` 等 logger 名。JSON 日志默认写 stdout，`log.file.enabled` 控制 lumberjack 轮转，`log.loki.enabled` 控制直推。`caller` 由 `core/log` 手动填 `zapcore.EntryCaller`，确保包装后仍是真实文件:行号。

## protoc 工具链

```bash
brew install protobuf
go install github.com/gogo/protobuf/protoc-gen-gogofaster@v1.3.2
go install github.com/davyxu/cellnet/protoc-gen-msg@v4.1.0
./proto/gen.sh

# 数据表（Excel → protobuf）
python3 -m pip install -r tools/excelgen/requirements.txt
./tools/excelgen/gen.sh
```

## Prometheus 指标（core/metrics）

- **开关**：各服务 `metrics.enabled`（默认 yaml 已开启）+ `metrics.listen` + `metrics.path`，`enabled=true` 且 `listen` 空启动失败；`defer net.CloseMetrics()` 优雅关闭。
- **端口**：battle `9114`（预留）、gate `9101`、game `9102`、game2 `9103`、guild `9104`、rank `9105`、chat `9106`、mail `9107`、activity `9108`、center `9109`、pay `9110`、gate-wss `9111`、world `9112`。
- **标签**：服务身份由 Prometheus target labels 注入 `service/server_id/instance_id`；应用内不重复注册 `service`，`mgame_build_info{version,go_version}` 只保留版本信息。业务 label 仅低基数（result/board/channel/op 等），禁止 role_id/guild_id。
- **通用指标**：Go/process collector、`mgame_connections_*`、`mgame_dispatch_*`、`mgame_backend_*`（共享 `BackendMetrics`，gate/game 后端池复用）。
- **业务指标**：gate 登录/在线/转发/rank 查询/广播；game 在线/经验/升级/建角/进入/任务/道具/活动领取；guild 操作计数与延迟直方图；rank 更新/查询/变化；chat 消息/历史/已读/公会同步/推送；mail 发送/列表/详情/已读/领取/补偿/全服分发；activity 注册/同步/状态变化/运行中数量；world 注册/同步/视口/地块详情/视口 chunk 数。
- **监控栈**：`deploy/monitoring` 的 Compose 启动 Prometheus/Grafana，Prometheus 抓 `host.docker.internal:9101`-`9112`，Grafana 自动加载 `mgame Overview` 面板；宿主服务先启动。

## Docker / Compose / Kubernetes

- **Dockerfile**：根目录多目标 `gate/game/guild/rank/chat/mail/activity/pay/world/center`；Go/Node builder 用 `BUILDPLATFORM` 交叉编译，最终 Alpine 运行时非 root（uid 10001）、关闭文件日志依赖、内置对应 `deploy/docker/config/*.yaml`；game 内置 items/tasks，activity 内置 activities，pay 内置 payments，world 内置 world，center 先由 `web-builder` 构建 `center/webui/dist` 再 `go:embed`。
- **镜像**：默认 `ghcr.io/zhenhuasu/mgame/<service>`；`docker-bake.hcl` 统一 10 服务多架构（`linux/amd64,linux/arm64`），tag `dev`/`sha-*`/`vX.Y.Z`；`game2` 复用 game 镜像，`gate-wss` 复用 gate 镜像。
- **容器配置**：`deploy/docker/config/*.yaml` 与本地 `config/*.yaml` 分离；容器内 `listen=0.0.0.0`、`registry.endpoints=["etcd:2379"]`、`mongo=mongodb://mongo:27017`、`redis=redis:6379`、`log.file.enabled=false`；`advertise` 用 Compose 服务名/客户端可达地址。
- **Compose**：`deploy/docker/docker-compose.yml` 含 etcd/Mongo/Redis/NATS JetStream + 10 服务；chat/game/game2 依赖 nats healthy，chat/game 配置 `nats:4222`、`chatTransport=mq`；gate 8801、center 8808、pay HTTP 8809 默认绑 `127.0.0.1`；metrics 9101-9112（除 gate-wss 9111 外）绑本机供 `deploy/monitoring` 抓取；`game2`/`gate-wss` 用 Compose profile。
- **K8s**：`deploy/k8s/base` 为外部 etcd/Mongo/Redis/NATS JetStream + 全部单副本，镜像来自 GHCR；`overlays/dev` 引入 `dev-deps`（单副本 StatefulSet）并生成 dev 配置 Secret；`overlays/prod` 使用 `latest` 兜底，生产必须预创建 `mgame-config`（base 不再生成 Secret，避免覆盖生产）。配置文件因 `config.LoadYAML` 无环境变量插值需完整 YAML 挂载，Secret 不是加密。部署步骤与逐文件说明见 `deploy/k8s/README.md`。
- **K8s 探针**：center `/healthz` + `/readyz`；服务 liveness/readiness/startup 走 metrics `/metrics`（chat MQ 模式无 TCP 业务监听，startup/readiness 也走 metrics）；`strategy: Recreate` + 单副本，避免静态 `advertise` 同时注册两个 Pod。
- **限制**：多副本需 StatefulSet/headless 或每 Pod 配置注入；etcd client 仅支持 endpoints，不支持 TLS 证书；gate/game 滚动更新会丢进程内在线态，客户端需重连/重登。
- **命令**：`make check`、`make docker-build`、`make docker-bake`、`make docker-push`（buildx 多架构）、`docker compose -f deploy/docker/docker-compose.yml up -d --build`、`make k8s-dev`、`make k8s-prod`、`make k8s-render`。
- **CI/CD**：`.github/workflows/{ci,release}.yml`；PR 跑数据/协议/Go/Web/K8s/镜像检查，`main` 推 `sha-*`+`dev` 部署 development，稳定 `vX.Y.Z` 在 production Environment 审批后部署生产；使用 GHCR 与 `KUBE_CONFIG_DEV/PROD`，详见 `.github/workflows/README.md`。

## 约定与怪癖

- **文件组织**：同一包内按功能拆文件（如 `handler.go` 公共/注册、`lifecycle.go` 握手/断连、`query.go`/`update.go` 按协议分类；`mongo.go` 类型/构造，`mongo_*.go` 按实体，`cache.go` 缓存；`service` 按 Create/Query/Progress/Invite 等业务域拆）。新增功能沿用同级同名模块拆分，避免继续堆大文件；同类功能需要多文件时放到新增同级目录。
- 禁用 `github.com/pkg/errors` 和 `golang.org/x/net/context`（见 `.idea/go.imports.xml` 的排除列表）。
- `.idea/` 中 `workspace.xml` 等已被 `.idea/.gitignore` 忽略，勿提交无关 IDE 文件；`certs/`、构建产物见根 `.gitignore`。
- 已 `git init`（远端 `github.com/zhenhuasu/mgame`，分支 `main`）。
- 数据表改 `data/excel/*.xlsx` 后跑 `./tools/excelgen/gen.sh`，提交 `data/excel/*.xlsx`、`data/generated/{common,activities,items,payments,tasks}.proto`、`data/generated/schema.json`、`data/generated/*.pb`、`data/world_generated/{world.proto,schema.json}`、`gamedata/{schema_gen,load_gen,validate_gen,dataconfig_gen}.go`、`gamedata/pb/*.go`、`worlddata/{schema_gen,load_gen,validate_gen,dataconfig_gen}.go`、`worlddata/pb/*.go`；数据 schema 不加入 `proto/gen.sh`，避免 `msgid.go` 重复注册；game/activity 运行中可 `kill -HUP <pid>` 热更，多实例需逐进程发送。
- 验证命令：`gofmt -l .`、`go build ./...`、`go vet ./...`、`go test ./...`；改 `web/` 后另跑 `cd web && npm run typecheck && npm run build`；新增工具链后必须同步更新本文件。
- 文档与代码冲突时，以代码为准。
