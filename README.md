# mgame

Go 分布式游戏服务器骨架：**gate（网关）+ game（游戏服）+ guild（公会服）+ rank（排行榜服）+ chat（聊天服）+ mail（邮件服）+ activity（活动服）+ pay（支付服）+ world（大地图服）+ center（中心服）十服务**，支持 etcd 服务注册发现、JWT 客户端鉴权、gate↔game / game↔guild / gate·game↔rank / game↔chat·mail·activity·pay·world HMAC 内网握手；center 提供 Gin HTTP 后台配置、客户端版本/热更/服务器列表接口，并托管 Web-GM 管理后台（登录、礼包、活动、版本、热更、服务器只读列表、操作日志）。

- 模块路径：`github.com/zhenhuasu/mgame`
- 单 Go 模块，`go build ./...` 即可运行；**用户/角色持久化在 MongoDB（users/roles 两集合），公会持久化在同一库的 guilds（内嵌 members）/guild_invites 两集合，聊天消息/已读在 chat_messages/chat_reads，邮件在 mailboxes/mail_jobs，支付订单在 pay_orders；世界动态地块/主城在 world_tiles/world_cities；排行榜用 Redis ZSET（不落 Mongo）；center 配置在 center_admins/center_client_versions/center_hot_updates/center_activities/center_gifts，操作日志在 center_operation_logs（TTL 90 天；服务器列表来自 etcd 发现的 gate，不落库），公开配置缓存与登录失败计数用 Redis；Redis 另做读缓存与全局 roleId/guildId/chatSeq/mailId/payOrderId 自增**，game/guild/chat/mail/world/center/pay 依赖 Mongo+Redis，rank 只依赖 Redis，activity 无 Mongo/Redis

## 目录结构

```
mgame/
├── core/                # 跨服务公共能力
│   ├── net/             # cellnet 装配、事件队列、统一消息分发、注册中心托管
│   ├── svcproc/         # 后端通信自定义 proc（LTV 帧 + Transmit 解包）
│   ├── auth/            # 内网 HMAC-SHA256 签名/校验（SignPeer/VerifyPeer）
│   ├── discover/        # 通用实例发现（静态 / etcd watch，gate→game、game→guild、gate/game→rank、game→chat/mail/activity/pay/world）
│   ├── registry/        # 服务注册与发现（etcd / 内存静态实现）
│   ├── redis/           # Redis 连接与 get/set/del/incr（fail-fast）
│   ├── redislock/       # 基于 Redis 的分布式锁（SET NX PX + token 校验释放/续期）
│   ├── mongo/           # MongoDB 连接 + 泛型 CRUD/索引助手（fail-fast）
│   ├── metrics/         # Prometheus 指标注册、HTTP 暴露、通用后端/连接指标
│   ├── scheduler/       # 通用定时调度（At/Every/Daily，RunInQueue/RunAsync）
│   └── mq/              # MQ 抽象 + NATS JetStream 连接器（RPC 核心 NATS，Push/GuildSync JetStream）
├── gate/                # 网关服务：ws/wss 接入客户端，tcp 连 game/rank
│   ├── main.go          # 入口：配置 + net.Init
│   ├── app.go           # 装配：前端/后端/rank/登录态接线 + 自注册 + 事件循环
│   ├── frontend/        # 与客户端通信：ws 装配（连接内串行，不挂全局队列）、客户端 handler、token 鉴权、RankListReq
│   ├── backend/         # 后端连接总目录
│   │   ├── game/        # gate→game：连接池、实例发现（core/discover）、内网 HMAC 握手、登录回包
│   │   └── rank/        # gate→rank：连接池、握手、RankListReq RPC
│   └── session/         # 共享登录态（顶号 / 过期 / 广播）
├── game/                # 游戏服务：用户/角色、在线管理、业务
│   ├── main.go          # 入口：配置 + net.Init + Mongo/Redis/仓储/管理器装配
│   ├── reload.go        # SIGHUP 成对热更 items/tasks，校验通过后替换引擎
│   ├── handler/         # 消息处理：gate 握手、登录/生命周期、角色进入、业务转发
│   ├── repo/            # 仓储：Mongo 两集合 + Redis 读缓存装饰器 + 唯一索引
│   ├── service/         # 业务：UserManager（在线/角色/进入游戏）、RoleIDGen（Redis INCR）
│   ├── model/           # 领域结构（User / Role）
│   ├── client/          # 后端连接公共池（pool.go）+ 各服务子包
│   │   ├── guild/       # game→guild 握手、GuildS2C/Notify 下行投递
│   │   ├── rank/        # game→rank 握手、RankUpdate 上报、RankChangeNotify
│   │   ├── chat/        # game→chat 握手、ChatS2C/Push 下行投递
│   │   ├── mail/        # game→mail 握手、MailS2C/Push 下行投递、领取 RPC
│   │   ├── activity/    # game→activity 握手、ActivitySync 下行同步
│   │   ├── pay/         # game→pay 握手、支付协议转发、发货回执/离线邮件
│   │   └── world/       # game→world 握手、主城同步、视口/地块转发
│   └── network/         # 传输装配（cellnet Listen + 自注册）
├── guild/               # 公会服：独立进程，game 连入，Mongo 唯一持久层
│   ├── main.go          # 入口：配置 + net.Init + Mongo/Redis/仓储/管理器装配
│   ├── handler/         # RegisterGame 握手、公会最终协议分发（Transmit 已解包）、GuildS2C/Notify
│   ├── repo/            # guilds（内嵌 members）/ guild_invites + 原子条件更新 + 迁移/索引
│   ├── service/         # GuildManager（权限/容量/邀请）、GuildIDGen（Redis INCR）
│   ├── model/           # 领域结构（Guild / GuildMember / GuildInvite）
│   └── network/         # 传输装配（cellnet Listen + 自注册）
├── rank/                # 排行榜服：独立进程，Redis ZSET 唯一存储
│   ├── main.go          # 入口：配置 + net.Init + Redis/仓储/管理器装配
│   ├── handler/         # RegisterRank 握手、RankUpdate、RankListReq RPC、RankChangeNotify 广播
│   ├── repo/            # Redis ZSET + profile Hash + 原子 Lua 更新、List pipeline
│   ├── service/         # RankManager（分页/校验）+ Dispatcher（分片更新/查询池/通知合并/背压）
│   ├── model/           # Board / Profile / Entry / UpdateMode / RankChange
│   └── network/         # 传输装配（cellnet Listen + 自注册）
├── chat/                # 聊天服：独立进程，世界/公会/私聊；Mongo 消息 + Redis 序号/房间
│   ├── main.go          # 入口：配置 + net.Init + Mongo/Redis/仓储/管理器装配
│   ├── handler/         # RegisterChat 握手、聊天协议、ChatPush 广播
│   ├── repo/            # chat_messages / chat_reads + Redis seq/room/role_guild
│   ├── service/         # ChatManager（频道/私聊/长度/历史已读）
│   ├── model/           # Channel / Message / 输入输出
│   └── network/         # 传输装配（cellnet Listen + 自注册）
├── mail/                # 邮件服：独立进程，收件箱/全服分发/附件领取；Mongo + Redis
│   ├── main.go          # 入口：配置 + net.Init + Mongo/Redis/仓储/管理器/分发 worker
│   ├── handler/         # RegisterMail 握手、列表/详情/已读、领取/补偿 RPC、MailPush
│   ├── repo/            # mailboxes / mail_jobs + Redis mailId/未读/列表缓存
│   ├── service/         # MailManager（校验/发送/分发/领取/补偿）
│   ├── model/           # Mail / Attachment / Job / 输入输出
│   └── network/         # 传输装配（cellnet Listen + 自注册）
├── activity/            # 活动服：独立进程，protobuf 活动数据/状态机/同步；无 Mongo/Redis
│   ├── main.go          # 入口：配置 + activities.pb 加载/SIGHUP 热重载 + Manager/Handler 装配
│   ├── handler/         # RegisterActivity 握手、注册即 ActivitySync、状态变化广播
│   ├── service/         # Manager（状态推导/开始结束调度/替换校验）
│   └── network/         # 传输装配（cellnet Listen + 自注册）
├── pay/                 # 支付服：Apple/Google IAP 下单/收据校验/发货/退款通知；Mongo 订单 + Redis 订单号
│   ├── main.go          # 入口：配置 + net.Init + Mongo/Redis/仓储/Manager/HTTP 装配
│   ├── app.go           # 装配 Apple/Google provider、发货路由、后台任务、SIGHUP 商品热更
│   ├── model/           # Order / 奖励 / 平台与状态
│   ├── repo/            # pay_orders 集合 + Redis 订单号 + 幂等索引
│   ├── provider/        # Apple verifyReceipt + 通知 JWS、Google Android Publisher 校验/确认
│   ├── service/         # 下单/收据/查询/退款/发货状态机/重试
│   ├── handler/         # RegisterPay 握手、Pay 业务协议、PayDeliver 广播
│   ├── http/            # Apple 通知回调 + healthz/readyz
│   └── network/         # cellnet Listen + 自注册
├── world/               # 大地图服：独立进程，确定性静态地形 + chunk 视口 + 主城；Mongo 动态地块 + Redis chunk 缓存
│   ├── main.go          # 入口：world.pb 加载 + 地图生成 + Mongo/Redis/仓储/管理器装配
│   ├── mapgen/          # 确定性 value noise/fBm、RLE、地形哈希
│   ├── handler/         # RegisterWorld 握手、WorldSync/Viewport/TileDetail、WorldPush
│   ├── repo/            # world_tiles / world_cities + Redis chunk 热缓存
│   ├── service/         # Manager（主城落点/内存索引/视口组包）
│   ├── model/           # 坐标压缩 / Tile / City
│   └── network/         # 传输装配（cellnet Listen + 自注册）
├── center/              # 中心服：独立 Gin HTTP，无 cellnet；Mongo 配置 + Redis 公开缓存 + etcd 发现 gate
│   ├── main.go          # 入口：配置 + logx/metrics + signal.NotifyContext
│   ├── app.go           # Mongo/Redis/Registry/GateDirectory/Repo/Manager/Auth/Auditor/Handler/Router/Network 装配 + 自注册
│   ├── discovery/       # 订阅 gate 注册，按 serverId 分组 + 客户端 IP 一致性哈希选 gate
│   ├── handler/         # 管理端登录/CRUD/操作日志、客户端版本/热更/服务器公开接口
│   ├── middleware/      # RequestID/Recovery/CORS/BodyLimit/Bearer JWT/操作日志
│   ├── router/          # Gin 路由、healthz/readyz、Web-GM SPA 兜底
│   ├── repo/            # 仓储接口 + mongo/ 六集合实现 + cache/ Redis 版本化缓存
│   ├── service/         # Auth（bcrypt/JWT/登录限流）+ 配置校验/CRUD + 服务器视图 + Auditor + semver
│   ├── model/           # Admin / ClientVersion / HotUpdate / ActivityConfig / GiftPack / OperationLog
│   ├── webui/           # //go:embed 托管 Web-GM 构建产物
│   └── network/         # HTTP server（优雅关闭）
├── web/                 # Web-GM 前端：Vue3 + TypeScript + Vite + Element Plus + Pinia + Vue Router
├── data/                # Excel 数据源 + 生成的 protobuf 二进制
│   ├── excel/           # _common.xlsx + items/tasks/activities/payments/world.xlsx（第 3 行 schema）
│   ├── generated/       # common/activities/items/payments/tasks.proto + schema.json + *.pb（含 world.pb）
│   └── world_generated/ # world.proto + world schema.json（独立 mgame.world 包）
├── gamedata/            # 数据表 Go 层：typed enum + 生成 Load*/Validate* + pb 结构
├── worlddata/           # 大地图数据 Go 层：world.pb 加载/校验 + 地图规则校验
├── tools/excelgen/      # Excel → protobuf 生成器（Python）
├── client/              # 测试客户端（Ping / 登录 / 广播 / Hello / 公会 / 排行榜 / 任务 / 道具 / 聊天 / 邮件 / 活动 / 支付 / 大地图）
├── proto/               # protobuf（gate.proto 客户端协议 + inner.proto 内网协议）
├── config/              # 配置加载与各服务 yaml
├── deploy/
│   ├── docker/          # 容器专用配置 + Compose
│   ├── k8s/             # Kustomize base / overlays / dev-deps
│   └── monitoring/      # Prometheus + Grafana（Compose / 抓取配置 / 预置面板）
├── Dockerfile           # 10 服务多目标镜像
├── Makefile             # Docker / Compose / K8s 快捷命令
└── AGENTS.md            # 项目约定与实现细节
```

## 快速开始

需要 Go 1.26+、本机 etcd（2379）、MongoDB（27017）、Redis（6379）与 NATS JetStream（4222）；game/chat 默认 `chatTransport: mq`，启动时 NATS 不可用会 fail-fast（两侧同时配置 `tcp` 可降级回原 TCP 链路）。game/guild/chat/mail/world/center/pay 依赖 MongoDB 与 Redis，rank 只依赖 Redis，activity 不依赖 Mongo/Redis；各服务默认启用 etcd 注册发现，缺失 etcd 时 center 启动失败、gate 无法被发现。

```bash
go build ./...
go vet ./...

# 修改 data/excel/*.xlsx 后重新生成 protobuf（生成物纳入版本库，日常构建无需执行）
./tools/excelgen/gen.sh

# 0. 起 etcd（默认配置已启用 registry.endpoints；center 发现 gate 依赖它）
etcd

# 0.1 起排行榜服（默认 127.0.0.1:8904；需 Redis）
go run ./rank -config config/rank.yaml

# 1. 起公会服（默认 127.0.0.1:8903；可选，game 启动后连它）
go run ./guild -config config/guild.yaml

# 0.2 起 NATS JetStream（game/chat 默认 chatTransport=mq，需 4222）
docker run -d --name mgame-nats -p 4222:4222 nats:2.10-alpine -js -sd /data

# 1.1 起聊天服（MQ 模式默认只连 NATS，需 Mongo + Redis；tcp 降级时监听 127.0.0.1:8905）
go run ./chat -config config/chat.yaml

# 1.2 起邮件服（默认 127.0.0.1:8906；可选，需 Mongo + Redis）
go run ./mail -config config/mail.yaml

# 1.3 起活动服（默认 127.0.0.1:8907；可选，无 Mongo/Redis；SIGHUP 热重载）
go run ./activity -config config/activity.yaml

# 1.4 起支付服（默认 cellnet 127.0.0.1:8908、HTTP 8809、metrics 9110；需 Mongo + Redis）
go run ./pay -config config/pay.yaml
# 商品表 payments.pb 支持 SIGHUP 热更（多实例需逐进程发送）
kill -HUP <pay-pid>

# 1.5 起大地图服（默认 127.0.0.1:8910、metrics 9112；需 Mongo + Redis）
go run ./world -config config/world.yaml
go run ./client -account a -uid 1001 -token t -world sync
go run ./client -account a -uid 1001 -token t -world viewport -world-radius 1
mongosh mgame --quiet --eval 'db.world_cities.find().toArray()'

# 1.6 起中心服（默认 127.0.0.1:8808，metrics 9109；需 Mongo + Redis + etcd，gate 也需启用 registry）
cd web && npm ci && npm run build && cd ..   # 构建 Web-GM 到 center/webui/dist（再 go build 才会嵌入）
go run ./center -config config/center.yaml
# 前端开发模式（热更新，/api 代理到 8808）：cd web && npm run dev
curl -s http://127.0.0.1:8808/healthz
curl -s -X POST http://127.0.0.1:8808/api/v1/admin/login -H 'Content-Type: application/json' -d '{"username":"admin","password":"admin123"}'
curl -s 'http://127.0.0.1:8808/api/v1/client/bootstrap?platform=android&channel=default&version=1.0.0'

# 2. 起游戏服（默认 127.0.0.1:8901；需本机 MongoDB + Redis + NATS，chatTransport=mq）
go run ./game -config config/game.yaml
# 第二个实例（负载均衡用，127.0.0.1:8902）
go run ./game -config config/game2.yaml
# 修改 Excel 并重新生成后热更 items/tasks（多实例需逐进程发送）
kill -HUP <game-pid>

# 3. 起网关（ws://0.0.0.0:8801/ws）
go run ./gate -config config/gate.yaml

# 4. 测试客户端
go run ./client -addr ws://127.0.0.1:8801/ws                          # Ping
go run ./client -account a -uid 1001 -token t -version v1.0.0          # 登录（打印角色）+ 自动建角色并进入
go run ./client -account a -uid 1001 -token t -flow enter -role 3      # 直接进入指定角色
go run ./client -account a -uid 1001 -token t -flow create -role-name b # 强制新建角色并进入
go run ./client -account a -uid 1001 -token t -broadcast -content hi   # 全局广播
go run ./client -account a -uid 1001 -token t -hello -content hi       # Hello 经 gate→game→gate 回包

# 公会（角色须先 EnterGame）
go run ./client -account a -uid 1001 -token t -flow create -guild create -guild-name G1
go run ./client -account b -uid 1002 -token t -flow create -guild join -guild-id 1
go run ./client -account a -uid 1001 -token t -guild info
go run ./client -account a -uid 1001 -token t -guild invite -target-name b
go run ./client -account b -uid 1002 -token t -guild respond -guild-id 1 -accept
go run ./client -account a -uid 1001 -token t -guild set-position -target-role 29 -position vice
go run ./client -account a -uid 1001 -token t -guild transfer -target-role 29
go run ./client -account b -uid 1002 -token t -guild disband

# 排行榜（角色须先 EnterGame；power|level）
go run ./client -account a -uid 1001 -token t -flow enter -role 3 -rank list.md -rank-board power -rank-limit 10
go run ./client -account a -uid 1001 -token t -rank list.md -rank-board level -rank-offset 0 -rank-limit 20

# 聊天 / 邮件（角色须先 EnterGame；邮件发送仅内部 API，客户端只读/领）
go run ./client -account a -uid 1001 -token t -chat world -chat-content hi
go run ./client -account a -uid 1001 -token t -chat world -chat-content hi -chat-request-id req-1  # 可用 request_id 幂等重试
go run ./client -account a -uid 1001 -token t -chat history -chat-channel world -chat-limit 20
go run ./client -account a -uid 1001 -token t -mail list.md -mail-limit 20
go run ./client -account a -uid 1001 -token t -mail detail -mail-id 1
go run ./client -account a -uid 1001 -token t -mail claim -mail-id 1

# 活动（角色须先 EnterGame；数据见 data/excel/activities.xlsx → data/generated/activities.pb）
go run ./client -account a -uid 1001 -token t -activity list.md
go run ./client -account a -uid 1001 -token t -activity claim -activity-id level_10

# 支付（角色须先 EnterGame；create 仅下单，收据由客户端/商店回调提交）
go run ./client -account a -uid 1001 -token t -pay list.md
go run ./client -account a -uid 1001 -token t -pay create -pay-product diamond_60 -pay-client-order demo-1
go run ./client -account a -uid 1001 -token t -pay query -pay-order 1

mongosh mgame --quiet --eval 'db.roles.find().toArray()'               # 角色集合
mongosh mgame --quiet --eval 'db.guilds.find().toArray()'              # 公会（含内嵌成员）
mongosh mgame --quiet --eval 'db.guild_invites.find().toArray()'       # 公会邀请
redis-cli get mgame:guild:id                                            # 全局公会 ID 计数器
redis-cli get mgame:user:a                                             # 用户读缓存（登录/写后失效）
redis-cli get mgame:role:id                                            # 全局角色 ID 计数器
redis-cli ZREVRANGE mgame:rank:power 0 9 WITHSCORES                     # 战力榜
redis-cli ZREVRANGE mgame:rank:level 0 9 WITHSCORES                     # 等级榜
redis-cli HGETALL mgame:rank:profile                                    # 榜单展示信息
mongosh mgame --quiet --eval 'db.chat_messages.find().toArray()'       # 聊天消息
redis-cli get mgame:chat:seq                                           # 聊天全局消息序号
mongosh mgame --quiet --eval 'db.mailboxes.find().toArray()'           # 收件箱
mongosh mgame --quiet --eval 'db.mail_jobs.find().toArray()'           # 全服分发任务
redis-cli get mgame:mail:seq                                           # 全局邮件 ID
mongosh mgame --quiet --eval 'db.pay_orders.find().toArray()'           # 支付订单
redis-cli get mgame:pay:order:id                                       # 全局支付订单号
```

> 构建二进制请输出到 `bin/`（`go build -o bin/ ./gate ./game ./guild ./rank ./chat ./mail ./activity ./pay ./center`），`/bin/` 已被 gitignore。

## Web-GM 管理后台

- **技术栈**：Vue3 + TypeScript + Vite + Element Plus + Pinia + Vue Router，源码在 `web/`；构建需要 Node 20+（本项目用 Node 24 验证）；构建产物输出到 `center/webui/dist`，由 center 通过 `//go:embed all:dist` 托管到 `http://127.0.0.1:8808/`。
- **页面**：登录、礼包、活动、版本、热更、服务器列表（只读）、操作日志；管理端使用 Bearer JWT，`src/router` 负责登录守卫。
- **构建/开发**：
  - 发布：`cd web && npm ci && npm run build && cd .. && go build -o bin/ ./center`
  - 开发：`cd web && npm run dev`（Vite 监听 5173，`/api` 代理到 `127.0.0.1:8808`）
- **管理端接口**：`/api/v1/admin/{login,me,versions,hot-updates,servers,activities,gifts,operation-logs}`；`servers` 仅只读，数据来自 etcd 中的 gate 注册。
- **操作日志**：记录登录成功/失败与管理端写操作（礼包/活动/版本/热更的 create/update/delete），不记录 GET、密码和请求体；字段含操作人、动作、方法、路径、目标 ID、IP、request_id、状态码、结果、说明、时间；`center_operation_logs.created_at` 建 90 天 TTL 索引。
- **初始管理员**：由 `config/center.yaml` 的 `admin.bootstrap*` 在管理员表为空时创建。

## Docker / Compose / Kubernetes

- **镜像**：`Dockerfile` 提供 `gate/game/guild/rank/chat/mail/activity/pay/world/center` 十个 target，默认镜像仓库 `ghcr.io/zhenhuasu/mgame`、tag `dev`；`game2` 复用 game 镜像，`gate-wss` 复用 gate 镜像；同目录 `docker-bake.hcl` 统一 10 服务多架构构建。
- **容器配置**：`deploy/docker/config/*.yaml` 是容器专用配置，本地 `config/*.yaml` 保持不变。容器配置把监听地址改为 `0.0.0.0`、etcd/Mongo/Redis 改为 Compose 服务名、关闭文件日志并开启 metrics。
- **多架构**：默认 `linux/amd64,linux/arm64`，通过 `docker buildx` 构建；Go/Node builder 使用 `BUILDPLATFORM`，最终镜像才切目标架构。
- **Compose**：包含 etcd/Mongo/Redis/NATS + 10 服务，gate `8801`、center `8808`、pay HTTP `8809` 默认只绑定 `127.0.0.1`；metrics `9101-9112` 绑定本机供现有 `deploy/monitoring` 抓取。
- **K8s**：`deploy/k8s/base` 连接外部 etcd/Mongo/Redis（NATS 可选）并全部单副本，镜像来自 GHCR；`overlays/dev` 引入单副本 `dev-deps`（含 NATS）并生成开发配置 Secret；`overlays/prod` 使用 `latest` 兜底，生产必须预创建 `mgame-config`（base 已不再生成 Secret）。详细部署步骤与每个文件的作用见 [deploy/k8s/README.md](deploy/k8s/README.md)。
- **CI/CD**：GitHub Actions + GHCR；PR 跑数据/协议/Go/Web/K8s/镜像检查，`main` 推 `sha-*`+`dev` 并部署开发环境，稳定 `vX.Y.Z` tag 在 production Environment 审批后部署生产。见 [.github/workflows/README.md](.github/workflows/README.md)。
- **单副本限制**：当前 `advertise` 是静态配置，K8s 多副本会让多个 Pod 注册同一地址；需要多 game 副本时再改 StatefulSet/headless 或每 Pod 配置注入。

```bash
# 本地单架构构建（网络受限时可指定 GOPROXY）
make docker-build TAG=dev
GOPROXY=https://goproxy.cn,direct make docker-build TAG=dev

# 多架构构建并推送（需要先 docker login ghcr.io && docker buildx create --use）
make docker-push REGISTRY=ghcr.io/zhenhuasu/mgame TAG=dev ALIAS_TAG=dev

# Compose 全栈（默认 gate 8801、center 8808、pay 8908/8809；metrics 9101-9112）
docker compose -f deploy/docker/docker-compose.yml up -d --build
curl -s http://127.0.0.1:8808/healthz
curl -s http://127.0.0.1:8808/api/v1/client/servers

# 可选：第二个 game 实例 / wss gate（需要 certs/ 下证书）
docker compose -f deploy/docker/docker-compose.yml --profile game2 up -d game2
docker compose -f deploy/docker/docker-compose.yml --profile wss up -d gate-wss

# K8s（需先安装 kubectl/kustomize；base 的 etcd/Mongo/Redis 为外部占位地址）
make k8s-dev
kubectl -n mgame get pods
kubectl -n mgame port-forward svc/gate 8801:8801
kubectl -n mgame port-forward svc/center 8808:8808

# 仅渲染 K8s 清单
make k8s-render
```

> 生产 secret（HMAC/JWT/Mongo/Redis/admin）不要提交；K8s `mgame-config` Secret 需提前创建，Secret 不是加密，建议使用 External Secrets / Sealed Secrets。GHCR 包默认可能私有，需设为 public 或配置 imagePullSecret。当前 etcd client 仅支持 endpoints，不支持 TLS 证书配置。

## 配置

各服务配置在 `config/*.yaml`：

| 字段 | 说明 |
|---|---|
| `serverId` | **所有服务必填**；注册到 etcd 并参与发现/内网握手过滤，只允许同服通信 |
| `serverName` | gate 注册的服务器展示名（客户端服务器列表），空 = 回退 `serverId` |
| `logLevel` | 全局日志级别：`debug` / `info` / `warn` / `error` |
| `log.format` | `json`（默认，适合 Loki/Promtail）或 `console` |
| `log.file.*` | 可选本地文件轮转；`enabled=false` 时仅 stdout，适合容器 |
| `log.loki.*` | 可选 Loki HTTP 直推；`enabled=true` 且配置 `url` 后批量推送 |
| `metrics.enabled` / `metrics.listen` | 是否暴露 Prometheus 指标端点及监听地址（默认各服务 `9101`-`9112`） |
| `metrics.path` | 指标路径，默认 `/metrics` |
| `listen` / `path` / `protocol` | 监听地址与协议（`ws` / `wss`） |
| `index` | game 实例序号（同 `serverId` 可多实例，活动服仅记录） |
| `serverOpenAt` | game 开服时间（RFC3339），活动周/循环调度上报给 activity |
| `auth.mode` | `dev`（占位校验）或 `jwt`（HS256 本地验签，需 `jwtSecret`） |
| `auth.tokenTTL` | 登录会话有效期（秒） |
| `gateSecret` | gate↔game 内网 HMAC 共享密钥，空 = 不校验（仅联调） |
| `guildServers` | game 连接的 guild 地址列表（未启用注册中心时用），空 = 无公会功能 |
| `guildSecret` | game↔guild 内网 HMAC 共享密钥，空 = 不校验（仅联调） |
| `payServers` / `paySecret` | game 连接的 pay 地址列表与内网 HMAC 密钥；pay 不可用时支付请求本地回 `pay unavailable` |
| `guild.maxMembers` | 公会成员上限，默认 50 |
| `guild.nameMaxLen` / `noticeMaxLen` | 公会名/公告最大长度，默认 24/200 |
| `rankServers` | gate/game 连接的 rank 地址列表（未启用注册中心时用），空 = 无排行榜功能 |
| `rankSecret` | gate/game↔rank 内网 HMAC 共享密钥，空 = 不校验（仅联调） |
| `chatServers` | game 连接的 chat 地址列表，空 = 无聊天功能 |
| `chatSecret` | game↔chat 内网 HMAC 共享密钥，空 = 不校验（仅联调） |
| `chat.maxContentLen` / `retentionDays` | 聊天内容最大长度 / 消息保留天数，默认 500 / 30 |
| `mailServers` | game 连接的 mail 地址列表，空 = 无邮件功能 |
| `mailSecret` | game↔mail 内网 HMAC 共享密钥，空 = 不校验（仅联调） |
| `mail.defaultExpireDays` / `batchSize` | 邮件默认过期天数 / 全服分发每批角色数，默认 30 / 200 |
| `mail.rolesCollection` | 全服收件人读取的共享角色集合，默认 `roles` |
| `activityServers` | game 连接的 activity 地址列表，空 = 无活动功能 |
| `activitySecret` | game↔activity 内网 HMAC 共享密钥，空 = 不校验（仅联调） |
| `worldServers` / `worldSecret` | game 连接的 world 地址列表与内网 HMAC 密钥；空 = 无大地图功能 |
| `worldId` / `mapVersion` / `chunkSize` | world 服务加载的地图行、地形版本与 chunk 边长，默认 1/1/64 |
| `maxViewportRadius` | world 视口允许的最大 chunk 半径，默认 3 |
| `data.dir` | game/activity/pay/world 静态数据目录，默认 `data/generated`；game/activity/pay 需 `items/tasks/activities/payments.pb`，world 需 `world.pb` |
| `center.admin.*` | center 管理员 JWT secret/TTL 与首次启动 bootstrap 账号（用户名密码须成对） |
| `center.cache.*` | center 公开配置 Redis 缓存前缀/TTL，默认 `mgame:center:`/60s |
| `center.http.*` / `center.cors.*` | center HTTP 超时/请求体限制与允许跨域来源 |
| `role.expBase` / `role.powerPerLevel` | 升级所需经验基数、每级战力增量，默认 100/100 |
| `role.maxLevel` | 角色最高等级，默认 100 |
| `rank.defaultLimit` / `rank.maxLimit` | rank 查询默认/最大条数，默认 20/100 |
| `rank.workers` / `rank.queueSize` | rank 更新分片 worker 数/每 shard 队列长度，默认 4/1024；同 roleID 保序，连续同榜 overwrite 合并 |
| `rank.queryWorkers` / `rank.queryQueueSize` | rank 查询 worker 数/队列长度，默认 4/1024；满或超时快速失败 |
| `rank.notifyIntervalMs` / `rank.notifyMaxPending` | rank 排名变化通知合并窗口/最大待合并 key 数，默认 100ms/1024 |
| `rank` 更新/查询超时 | 固定内部预算：更新 3s、查询 2s |
| `advertise` | 注册到 etcd 的对外地址，空 = 回退 `listen` |
| `registry.endpoints` | etcd 地址，**非空即启用**；仓库默认已启用；空 = 不注册且回退静态，center 无法发现 gate |
| `registry.prefix` | etcd 键前缀，空 = `/mgame` |
| `registry.ttl` | 租约秒数，默认 10s |
| `chatTransport` | game/chat 的 game↔chat 传输模式：`mq`（默认，NATS）或 `tcp`（降级保留）；两端须一致 |
| `mq.*` | game/chat 共用的 NATS JetStream 配置（enabled/addrs/prefix/超时/重连/streamReplicas/认证/TLS/consumer/rpcWorkers/streamMaxBytes/pushMaxAgeMs/guildMaxAgeMs；默认 8/256MB/1h/24h）；`mq` 模式要求 enabled 且 addrs 非空 |
| `mongo.uri` | MongoDB 连接串，**空 = game/guild/chat/mail/world/pay/center 启动失败** |
| `mongo.database` | 数据库名，空 = `mgame` |
| `redis.addr` | 各服务共用的 Redis 地址，**空 = game/guild/chat/mail/world/pay/center 启动失败** |
| `redis.password` / `redis.db` | Redis 密码与库序号 |
| `user.prefix` | game 用户读缓存键前缀，空 = `mgame:user:` |
| `user.ttl` | 读缓存过期秒数，0 = 不过期 |
| `user.autoCreateRole` | 角色列表为空时，允许 `EnterGame(role_id=0)` 由服务端默认建角 |

## 数据表（Excel → protobuf）

道具、任务、活动、支付、大地图规则五类静态数据以 Excel 维护，生成原始 protobuf 二进制；生成物纳入版本库，运行时不需要 Excel 或 Python。

| 数据 | Excel | 生成文件 | 加载方 |
|---|---|---|---|
| 道具 | `data/excel/items.xlsx` | `data/generated/items.pb` | `game` |
| 任务 | `data/excel/tasks.xlsx` | `data/generated/tasks.pb` | `game` |
| 活动 | `data/excel/activities.xlsx` | `data/generated/activities.pb` | `activity` |
| 支付商品 | `data/excel/payments.xlsx` | `data/generated/payments.pb` | `pay` |
| 大地图规则 | `data/excel/world.xlsx` | `data/generated/world.pb` | `world`（独立 `worlddata.LoadAll`） |

> game/activity/pay 通过 `gamedata.LoadAll(dir)` 统一加载四张表；world 使用独立 `worlddata.LoadAll(dir)` 只加载 `world.pb`。Docker 镜像已按服务内置对应数据。

- schema 不再手写 proto：`data/excel/*.xlsx` 第 3 行 DSL 是唯一 schema 源，`gen.sh` 按表生成 `data/generated/{common,activities,items,payments,tasks}.proto`，再生成 `schema.json`、`gamedata/{schema_gen,load_gen,validate_gen,dataconfig_gen}.go` 与 `gamedata/pb/*.pb.go`；world 表按 `group=world` 单独生成 `data/world_generated/world.proto`、`world_generated/schema.json` 与 `worlddata/*`；两份 schema 各自供对应通用校验器使用。
- `Schedule` 由 `_common.xlsx` 的 `@file(activities.proto)` 归到 `activities.proto`；普通表按 `output` 自动推导 proto 文件名，也可在 `__meta__` 用 `proto=xxx.proto` 显式指定。
- 每个工作簿第一行是 `__meta__` 元数据，第二行是列名，第三行是字段 schema：`__meta__ | table=mgame.data.ItemTable | output=items.pb | repeated=items | version=1`。第 4 行起才是数据；列名必须与生成字段同名。首列固定为 `int64` 主键 `id`（common 表除外）。可选 `proto=xxx.proto` 指定 proto 文件名、`api=Xxx` 覆盖 `LoadXxx`/`ValidateXxx`。
- 字段 schema 支持标量/`[]`/内联对象/共享 `_common.xlsx` message、字段级枚举、`!`/`?`、`@unique/@min/@max/@len/@regex/@default/@ref/@cycle/@atLeastOne/@when`；字段枚举会生成 `gamedata.<Message><Field>` typed enum（含 `From`/`Valid`/`String`），`@ops(NAME=op)` 决定常量后缀，如 `RewardTypeItem`。
- 新增普通表：只新增 `data/excel/<table>.xlsx` 并引用 `_common` schema，生成器与 `gamedata.ValidateTable` 自动处理并生成 `Load*`/`Validate*`；业务侧仍需按需接入运行时逻辑。
- 奖励单元格为二维数组：`[[1,1001,5],[2,1,100]]`，内层 `[type,id,count]`；`1=item`、`2=currency`。
- 活动 `schedule` 单元格为 JSON，key 使用 snake_case；支持 `fixed`、`weekly_range`、`weekly_daily`、`cycle`。
- 重新生成：`make data`（等价 `./tools/excelgen/gen.sh`）。依赖 `protoc`、`protoc-gen-gogofaster`、Python `openpyxl`/`protobuf`（`tools/excelgen/requirements.txt`）；DSL/生成器测试：`make data-test`。
- 生成器会校验重复 ID、奖励、任务前置/环、任务/活动/支付奖励道具存在、活动 schedule；`gamedata` 在服务启动时再次校验；world 表另由 `worlddata.ValidateWorldRules` 校验地图生成约束。
- 热更：`game` 收到 `SIGHUP` 后通过 `gamedata.LoadAll` 重新加载并成对校验 items/tasks，全部通过才在事件队列内替换引擎；任一文件非法则保留旧数据。`activity`/`pay` 同理重载。多实例需逐进程发送信号。
- 在线角色任务懒同步：热更后下次 `TaskList`/升级时补齐、裁剪并落库；移除道具定义不会清理背包，未知道具仍显示 ID 但不可使用。
- 生成器写 `.pb` 使用临时文件 + rename，避免热更读到半写文件。
- 数据表 schema 独立于 `proto/`，不参与 `msgid.go` 生成；`data/generated/gamedata.desc` 与 `data/world_generated/worlddata.desc` 为中间产物，已 gitignore。

wss 示例见 `config/gate.wss.yaml`，证书用 `certs/`（已被 gitignore，需自行用 openssl 生成）。

## 日志

- 所有服务统一使用 `core/log`（zap），业务代码只调用 `logx.New("name")`，不直接使用 `davyxu/golog`。
- 默认输出 JSON 到 stdout，字段包含 `ts/level/logger/caller/msg/service/server_id/instance`；`caller` 为真实文件:行号。
- 需要落盘时开启 `log.file.enabled`，按大小/数量/天数轮转；容器环境可关闭，交给 stdout 采集。
- 需要直推 Loki 时设置 `log.loki.enabled=true`、`log.loki.url`，可选 `labels`；失败会重试并降级为本地告警，不影响业务。
- cellnet 内部日志（`tcppeer`/`gorillaws`/`rpc` 等）由 `core/log.RedirectCellnet` 接管并统一格式。

## 登录、角色与进入游戏

1. 客户端发 `LoginReq{account,uid,token,version}` → gate `VerifyToken` 校验 → 按 uid 加锁后 `session.Manager` 登录（顶号踢旧连接）→ RoundRobin 分配 game → 生成 `login_id` 并发 `PlayerLogin{uid,account,ip,version,login_id}`（ip 为 gate 采集的客户端出口地址）。gate 的 ws 连接各自在 recvLoop 串行处理，不占用 game/rank 共用队列。
2. game `UserManager.Login`：Mongo `users` 幂等 upsert（刷新 uid/ip/version）→ 账号有角色时按 `roles.account` 加载角色基本信息 → 登记在线表；缓存装饰器随后失效该账号缓存。
3. game 回 `PlayerLoginAck{code,roles,login_id}` → gate `onPlayerLoginAck` 按 `login_id` 取 pending、校验 uid/session 仍是当前登录后回投 `LoginAck{code,reason,uid,roles}`；旧/迟到回包丢弃，失败则回滚路由与登录态，5s 未回包回 `login timeout`。**新账号此时 roles 为空，登录不创建角色**。
4. 无 game 可用时 gate 直接回 `LoginAck{code:1, reason:"no game available"}`（快速失败，不等待）。
5. 客户端随后走进入流程：
   - `CreateRoleReq{name}` → `RoleIDGen` 从 Redis `mgame:role:id` **INCR** 取全局 ID（单命令原子，**无需分布式锁**，失败只留空洞）→ 插 `roles` 集合（**角色名全局唯一**，重名被唯一索引拦截，回 `code=1 reason=role name already exists`）→ `CreateRoleAck{role}`；
   - `EnterGameReq{role_id}` → 按 `account` 加载角色**完整数据**校验归属 → **仅内存**置 `OnlineRole` → `EnterGameAck{role}`（不写库）。`role_id=0` 仅当 `user.autoCreateRole=true` 且账号无角色时自动建默认角色，否则报 `role_id required`。
6. 下线/退出：`PlayerOffline` 仅清理内存与在线表（**不写库**）；gate 连接断开只摘在线记录；gate 重连后 `PlayerOnline` 从仓储恢复（`OnlineRole` 不落库故为 nil，需客户端重新 `EnterGame`）。
7. 角色成长：`Role` 含 `avatar/exp/power`；`GainExp` 按 `expBase*当前等级` 扣经验并升级、每级 `power += powerPerLevel`，`maxLevel` 封顶后经验清零；进入游戏/升级/改头像后异步更新 power/level 两个榜单。

### 持久化结构（MongoDB `mgame` 库）

| 集合 | 唯一索引 | 关键字段 |
|---|---|---|
| `users` | `account` | `uid` `ip` `version` `created_at` `updated_at`（**不存角色/在线角色**） |
| `roles` | `role_id`、`name`（全局唯一） | `role_id`(全局) `account` `name` `level` `avatar` `exp` `power` `guild_id` `tasks` `items` `currencies` `activities` `pay_orders` `created_at` `updated_at` |
| `guilds` | `guild_id`、`name`、`members.role_id` | `guild_id` `name` `leader_role_id` `notice` `level` `join_mode` `member_count` `members[]`(`guild_id` `role_id` `role_name` `role_level` `position` `joined_at`) `created_at` `updated_at` |
| `guild_invites` | `(guild_id,role_id)`、`(role_id,created_at:-1)` | `guild_id` `role_id` `invited_by` `invited_by_name` `created_at` |
| `chat_messages` | `seq`、`(channel,guild_id,seq)`、`(channel,conv_id,seq)` | `seq` `channel` `guild_id` `conv_id` `from_role_id` `content` `created_at`（TTL 默认 30 天） |
| `chat_reads` | `(role_id,channel,channel_id)` | `role_id` `channel` `channel_id` `seq`（只进不退） |
| `mailboxes` | `(role_id,mail_id)` | `mail_id` `role_id` `type` `title` `content` `attachments` `read` `claimed` `claim_token` `expire_at`（TTL） |
| `mail_jobs` | `_id=mail-<mailId>` | `mail_id` `status` `last_role_id` `recipients` `created_at` `updated_at` |
| `pay_orders` | `order_id`、`(platform,provider_transaction_id)`、`(platform,purchase_token)`、`(uid,product_id,client_order_id)` | `order_id` `uid` `role_id` `product_id` `platform` `status` `rewards` `expire_at` `paid_at` `delivered_at` `next_retry_at` |

`users` 不存角色列表：登录时按 `roles.account` 反查派生内存 `RoleIDs`；`OnlineRole` 仅进程内存。公会侧成员内嵌 `guilds.members[]`，`members.role_id` 唯一 = 一角色一公会；成员增删与 `member_count` 通过单文档条件原子更新保持一致。启动时 `MigrateLegacy` 会校验并合并旧 `guild_members` 后删除旧集合，失败则保留旧数据可重试。Redis 键：`mgame:user:<account>`（读缓存）、`mgame:role:id`（角色 ID 自增）、`mgame:guild:id`（公会 ID 自增）、`mgame:rank:<board>`（排行榜 ZSET）、`mgame:rank:profile`（角色展示信息 Hash）、`mgame:chat:seq` / `mgame:chat:role_guild` / `mgame:chat:room:guild:<id>`（聊天序号/归属/房间）、`mgame:mail:seq` / `mgame:mail:unread:*` / `mgame:mail:list:*` / `mgame:mail:ver:*`（邮件序号/未读/列表缓存）、`mgame:pay:order:id`（支付订单号自增）。

## 公会服务

1. **拓扑**：客户端公会消息仍走 `client → gate → game`（gate 零改动，默认转发未注册消息）；game 校验 `OnlineRole` 后组 `Transmit{uid,role_id,role_name,role_level,msg_id,payload}` 经 `game/client/guild` 发往 guild（guild 侧 svcproc 解包为最终协议）；guild 回 `GuildS2C` 经 game `ForwardS2C` 回客户端。
2. **功能**：创建、直接加入（`join_mode=open|invite_only` 由会长开关控制）、邀请/查看邀请/接受或拒绝、退出、踢人、转让会长、任免副会长、改公告、公会列表/信息/成员列表、解散。会长不可退出/被踢；转让后旧会长降为普通成员。
3. **权限**：会长=一切；副会长=邀请/改公告/踢普通成员；加入开关/任免/转让/解散仅会长。
4. **容量与存储**：成员内嵌 `guilds.members[]`（`members.role_id` 唯一），创建/加入/退出/踢人/转让/解散/设置通过单文档条件原子更新成员与 `member_count`，无事务下防超员且计数一致；`stripedLocker`（角色分片锁 + 公会锁）串行化同角色/同公会变更，repo 成功后再通知。
5. **邀请**：列表最多 100 条，批量加载公会并清理失效邀请；接受/拒绝按邀请状态清理。
6. **推送与指标**：邀请到达推 `GuildInviteNtf`；被踢/解散/转让/职位变更推 `GuildEventNtf`（guild 广播 `GuildNotify` 给所有已握手 game，game 按在线角色命中后转发）；handler 使用有界 worker pool（`clamp(GOMAXPROCS*4,4,64)` + 1024 缓冲），并记录 `mgame_guild_op_duration_seconds{op}` 延迟直方图。
7. **失败语义**：game 启动时 guild 不可用不致命（公会操作本地回 `guild unavailable`）；guild 自身 Mongo/Redis 不可用 fail-fast；迁移失败保留旧集合可重试。

## 排行榜服务

1. **拓扑**：gate/game 各自用 `tcp.Connector` 连 rank（默认 8904），发 `RegisterRank{client_id,kind,ts,nonce,hmac}`（`kind=gate|game`）；rank 回 `RegisterRankAck`。客户端查询走 `client → gate → rank`，gate 用 cellnet RPC（`RankListReq/RankListAck`），不经过 game。
2. **写入与异步调度**：game 在 `EnterGame`、`SetAvatar`、升级（`GainExp` 触发）后异步 `Transmit` 两条 `RankUpdate`（power/level，覆盖模式）；rank 用 Lua 原子完成旧排名→`ZADD`/`ZINCRBY`→新排名→写 profile。也支持 `RANK_UPDATE_DELTA` 增量模式。更新不再在全局事件队列内同步访问 Redis：按 roleID 哈希分片到有界 worker，同一角色更新串行；尚未执行的连续同 `(roleID,board)` overwrite 合并为最新值，delta 按 FIFO 保序且不与 overwrite 合并；队列满时丢弃并计数。
3. **查询与背压**：`RankListReq{board,offset,limit,role_id}`，limit 默认 20、上限 100；`RankListAck` 返回 1-based 排名、总分、总人数与自身排名。查询提交到独立有界 worker 池，List 将榜单页/ZCard/自身排名与分数 pipeline 化；队列满或 2s 超时回 `code=1`。gate 只允许已登录会话查询，rank 不可用时回 `code=1`。
4. **成长**：升到下一级需 `expBase*当前等级` 经验；每次升级 `power += powerPerLevel`；`maxLevel` 封顶后经验清零。角色新增 `avatar/exp/power`，经验增加与头像设置目前仅服务端内部接口，不暴露客户端协议。
5. **通知**：排名变化按 `(roleID, board)` 在 `notifyIntervalMs` 窗口内合并（保留首次 OldRank 与最后 NewRank/Score），最终排名未变化则跳过；广播前对已握手 game session 取快照并锁外发送。
6. **失败语义**：rank 不可用不影响 game/gate 启动；上报失败仅日志，客户端查询快速失败。rank 只依赖 Redis，自身 Redis 不可用 fail-fast；本阶段不提供 Redis 丢失重建、持久化 outbox 或 game→rank ACK/重试。

## 聊天服务

1. **拓扑**：默认 `chatTransport: mq`，game 通过 NATS 核心 Request/Reply 发聊天请求/历史/已读（subject `{prefix}.chat.{serverId}.rpc`，queue group `mq.request`，请求带 `mq.HeaderDeadline`）；chat 回 `ChatS2C` 经 game `ForwardS2C` 回客户端。`ChatPush` 与 `ChatGuildSync` 拆分为两个 JetStream stream：`MGAME_CHAT_<serverId>_PUSH`（实时推送，默认 256MB/1h，每 game 实例临时 `DeliverNew` 消费者）与 `MGAME_CHAT_<serverId>_GUILD`（GuildSync 与死信，默认 256MB/24h，chat 共享 durable Pull 消费）。消息带 `Mgame-Server-Id/Ts/Nonce/Hmac` 签名；客户端仍走 `client → gate → game`。配置 `chatTransport: tcp` 时 game/chat 自动回退原 TCP 连接池（默认 8905，`RegisterChat` 握手），两端须同时切换。
2. **频道**：世界=全服；联盟=按 `guild_id` 房间；私聊 `conv_id=min:max` 且仅接收方可见。世界广播排除发送者；公会 Push 在 game 侧还会按角色当前 `GuildID` 过滤，避免成员变更后旧成员收到旧公会消息。
3. **存储**：消息在 `chat_messages`，`created_at` TTL 默认 30 天；非空 `request_id` 建立 `(from_role_id, request_id)` 部分唯一索引，重复 `ChatSendReq` 幂等返回原消息（不重复分配 seq/推送）；已读索引 `chat_reads` 每 `(role_id,channel,channel_id)` 只保存最大 seq（`$max`）。Redis 存 `mgame:chat:seq`、`mgame:chat:role_guild`、`mgame:chat:room:guild:<id>`。
4. **公会同步**：guild 成员变化经 game 原子更新 `roles.guild_version` 后发布 `ChatGuildSync{role_id, old_guild_id, new_guild_id, version}`（MQ 发往 Guild stream，内存合并队列失败退避重试，TCP 走原链路）；chat 用 Lua 原子校验版本并清理旧房间/加入新房间，旧版本返回 `applied=false`，重试耗尽进死信 subject。EnterGame/chat 重连会补同步在线角色公会房间，作为持久化补偿。Push 在 MQ 模式经后台队列发布并重试，避免阻塞 RPC。
5. **失败语义**：chat 不可用不致命，聊天请求回错误 Ack（`code=1` / `chat unavailable`）；MQ 模式 chat/game 启动时 NATS 连接/stream/订阅失败均 fail-fast，不会自动切 TCP；chat 自身 Mongo/Redis 不可用 fail-fast。`ChatSendReq.request_id` 可选，测试客户端用 `-chat-request-id` 传入；MQ 指标按 subject 归并低基数并统计 `mgame_mq_dead_letter_total`。

## 邮件服务

1. **拓扑**：game 用 `tcp.Connector` 连 mail（默认 8906），`RegisterMail` HMAC 握手；列表/详情/已读经 `Transmit` 转发，附件领取由 game 调 mail RPC；新邮件通过 `MailPush` 广播给 game，按在线角色下发 `MailNotify`。**客户端不发邮件，发送仅内部 `MailSendReq`**。
2. **发送**：定向 `role_ids` 同步写收件箱并推送；`all=true` 只创建 `mail_jobs`，后台按共享 `roles.role_id` 升序分批写入、断点续传、幂等去重并限速。
3. **领取**：mail 原子标记 `claimed=true/read=true` 并返回 `claim_token` + 附件；game `GrantGoods` 一次持久化发放道具/货币，失败按 token `Unclaim` 回滚；重复领取不重复发放。**V1 不限制背包容量**。
4. **过期**：`expire_at` Mongo TTL + 查询过滤，不跑独立 cron；缓存为版本化列表/未读数，写后失效。
5. **失败语义**：mail 不可用不致命，game 邮件请求本地回 `mail unavailable`；mail 自身 Mongo/Redis 不可用 fail-fast。

## 活动服务

1. **拓扑**：game 用 `tcp.Connector` 连 activity（默认 8907），`RegisterActivity` 携带 `server_id/index/server_open_at` 并做 HMAC 握手；activity 校验同 `serverId` 后注册成功即回 `ActivitySync` 全量活动，开始/结束/数据重载也广播 `ActivitySync`。客户端请求仍走 `client → gate → game`，game 本地计算与发奖，不转发 activity。
2. **数据**：activity 从 `config/activity.yaml` 的 `data.dir` 加载 `activities.pb`（源数据 `data/excel/activities.xlsx`），支持 `SIGHUP` 热重载；非法数据保留旧值。条件为 `level|login`，登录仅 `EnterGame` 计数。`schedule.type` 支持 `fixed`（固定起止）、`weekly_range`（开服后每周区间，支持跨周）、`weekly_daily`（每周固定日期时段，不支持跨午夜）、`cycle`（开服后按自然日循环）；周/循环活动由 game 上报的 `serverOpenAt` 锚定，每轮使用新 `startAt/endAt`，轮次间保持 `ended`。
3. **存储**：game 把进度内嵌到 `roles.activities[]`（`activity_id/round_start/progress/claimed/last_login_date`），`UpdateRoleActivities` 只更新该字段；每轮 `startAt` 变化时重置进度/领奖/登录日期；activity 本身无 Mongo/Redis。
4. **领奖**：校验活动进行中、进度达标、未领取；先持久化 `claimed` 防重复，再 `GrantGoods` 发道具/货币，失败回滚。
5. **失败语义**：activity 不可用不致命，game 活动列表为空/领奖失败；activity 自身数据非法启动失败，SIGHUP 重载非法时保留旧数据。

## 支付服务

1. **拓扑**：game 用 `tcp.Connector` 连 pay（默认 8908），`RegisterPay` HMAC 握手后转发 `PayProductListReq`/`PayCreateOrderReq`/`PaySubmitReceiptReq`/`PayOrderQueryReq`；pay 回 `PayS2C` 经 game `ForwardS2C` 回客户端。gate 不参与支付链路。
2. **商品**：`data/excel/payments.xlsx` → `data/generated/payments.pb`，一个逻辑商品同时配置 Apple/Google 商店 ID、价格、类型和奖励；pay 启动加载，`SIGHUP` 热更，非法数据保留旧值。订单创建时快照奖励，后续改表不影响已创建订单。
3. **订单**：状态 `pending → paid → delivering → delivered`，另有 `expired/refunded/revoked`；`mgame:pay:order:id` 生成全局单号，`(uid,product_id,client_order_id)` 幂等。未支付订单过期后收到有效收据允许补付。
4. **校验**：Apple 首期 `verifyReceipt`（生产失败回退沙箱，可配置是否允许沙箱），并接收 App Store Server Notifications V2 的 `REFUND`/`REVOKE`；Google 通过 Android Publisher 查询一次性商品/订阅并 consume/acknowledge，首期不接 RTDN，订阅续订不自动发货。
5. **发货**：pay 广播 `PayDeliverReq{online_only=true}`，持有在线角色的 game 用 `GrantPayRewards` 直发并原子写 `roles.pay_orders` 防重复；所有 game 都回离线后再指定一个 game 以 `online_only=false` 发离线邮件（`MailSendReq` RPC + `pay:<order_id>` 幂等，邮件服确认后 game 才回 `PayDeliverAck`）。发货失败按 `retryIntervalMs` 重试，达到上限保留 `last_error`。
6. **失败语义**：pay 不可用不致命，game 支付请求本地回 `pay unavailable`；pay 自身 Mongo/Redis 不可用 fail-fast，Apple/Google 未配置时对应平台不可用。

## 服务注册与发现

仓库默认配置已启用 `registry.endpoints`，启动服务前先启动 etcd；关闭后各服务回退静态配置，但 center 无法发现 gate。

- 各服务注册的 record 含 `server_id`；game 监听就绪后注册 `/mgame/services/game/<id>`，gate 注册 `/mgame/services/gate/<id>`，guild/rank/chat/mail/activity/pay 分别注册 `guild`/`rank`/`chat`/`mail`/`activity`/`pay`
- gate 通过 etcd watch 发现 game；game 发现 guild/rank/chat/mail/activity/pay；gate 也发现 rank；center 发现 gate 并按 `serverId` 聚合成服务器列表；发现结果只保留与本服务 `serverId` 相同的实例；未启用时 gate/game 分别回退静态 `gameServers` / `guildServers` / `rankServers` / `chatServers` / `mailServers` / `activityServers` / `payServers`（center 不支持回退）
- `SIGINT` / `SIGTERM` 优雅下线：注销自身键后再退出

```bash
etcdctl get --prefix /mgame/services/            # 查看注册结果
```

## 鉴权

1. **客户端 → gate**：`auth.mode=dev` 时 token 为占位；`jwt` 时本地 HS256 验签，`uid` / `account` 以 token 为准。未登录消息一律拒绝。
2. **gate → game**：`RegisterGate` 携带 `server_id` 与 `gate_id|ts|nonce` 的 HMAC-SHA256 签名（30s 时间窗），game 校验签名且 `serverId` 一致后才接受该会话的业务消息。
3. **game → guild/chat/mail/activity/pay / gate·game → rank**：`RegisterGame`/`RegisterChat`/`RegisterMail`/`RegisterActivity`/`RegisterPay`/`RegisterRank` 携带 `server_id` 与 `client_id|ts|nonce` HMAC（`guildSecret`/`chatSecret`/`mailSecret`/`activitySecret`/`paySecret`/`rankSecret`），对端校验签名且 `serverId` 一致后才接受请求。均复用 `core/auth.SignPeer`/`VerifyPeer`。
4. JWT 测试需在客户端传 `-jwt-secret`，与 `auth.jwtSecret` 一致。

## 开发约定

详见 [AGENTS.md](./AGENTS.md)。要点：

- 改 `.proto` 后运行 `./proto/gen.sh` 重新生成，勿手改 `*.pb.go` / `msgid.go`
- 改 Excel 数据后运行 `./tools/excelgen/gen.sh`，同时提交 `data/excel/*.xlsx`、`data/generated/{common,activities,items,payments,tasks}.proto`、`data/generated/schema.json`、`data/generated/*.pb`、`data/world_generated/{world.proto,schema.json}`、`gamedata/{schema_gen,load_gen,validate_gen,dataconfig_gen}.go`、`gamedata/pb/*.go`、`worlddata/{schema_gen,load_gen,validate_gen,dataconfig_gen}.go`、`worlddata/pb/*.go`
- `gate.proto` 与 `inner.proto` 必须同属 proto package `gate`；msgid 只由 `inner.proto` 生成一份 `proto/msgid.go`
- 数据表 schema 由 Excel 第 3 行生成，不再维护 `data/proto/*.proto`；不加入 `proto/gen.sh`，避免污染 `msgid.go`
- 提交前：`gofmt -l .`、`go build ./...`、`go vet ./...`、`go test ./...`；改前端后另跑 `cd web && npm run typecheck && npm run build`

## License

[MIT](./LICENSE)

## Prometheus / Grafana

各服务通过 `core/metrics` 暴露 `/metrics`（gate 9101、game 9102/9103、guild 9104、rank 9105、chat 9106、mail 9107、activity 9108、center 9109、pay 9110、gate-wss 9111、world 9112）。指标含 Go/process 运行时、统一 dispatch/连接、后端连接池，以及各业务计数与延迟直方图（登录、在线、公会、排行榜、聊天、邮件、活动、支付、大地图）。

```bash
# 先启动各服务（metrics.enabled=true 已写入 config/*.yaml）
go run ./gate -config config/gate.yaml
# ... 其他服务

# 启动 Prometheus + Grafana
cd deploy/monitoring && docker compose up -d

curl -s http://127.0.0.1:9101/metrics | head          # gate 指标
open http://127.0.0.1:9090/targets                    # Prometheus targets
open http://127.0.0.1:3000                            # Grafana（admin/admin）
```

- Prometheus 按 `deploy/monitoring/prometheus/prometheus.yml` 抓取 `host.docker.internal:910x`，并用 target labels 注入 `service/server_id/instance_id`。
- Grafana 自动加载 `mgame Overview` 面板（folder `mgame`），数据源指向 `http://prometheus:9090`。
- 容器内访问宿主机服务依赖 Compose 的 `host.docker.internal:host-gateway`；Linux 需较新 Docker Compose。
- 应用内 `mgame_build_info{version,go_version}` 只保留版本信息；服务维度统一用 target label `service`，避免与内置 `service` 冲突。
