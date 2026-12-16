# SLG 大地图设计方案

- 状态：方案（部分实现）
- 实现状态：见第 16 节
- 适用规模：单服 5,000 在线、单世界 `1024×1024`
- 关联文档：[SLG 行军设计方案](SLG行军设计方案.md)
- 参考方案：[百万在线与百万 QPS 架构方案](百万在线与百万QPS架构方案.md)

> 首期**不拆分独立战斗服**。实时持续战斗与手动技能作为 `world` 服务内的独立 `battle` 模块运行。文档必须保留拆分条件与迁移计划，详见第 13 节和 [SLG 行军设计方案](SLG行军设计方案.md)。

## 1. 目标与范围

### 1.1 目标

- 单世界地图 `1024×1024`，支持单服 5,000 在线。
- 地图数据服务端权威，客户端只做表现，不上报可信位置或战斗结果。
- 地图视口按 chunk 拉取，地图变化按差异推送，不做全图广播。
- 首期把地图、城市、占格、视野、行军、实时战斗放在独立 `world` 服务，避免阻塞现有 `game` 单事件队列。
- 实时持续战斗支持手动释放技能，战斗 tick 默认 200ms。
- 首期单 `world` 进程多 worker；逻辑分片设计允许后续多进程扩容与独立战斗服拆分。

### 1.2 非目标

- 首期不做跨服王国、赛季合服、跨世界迁移。
- 首期不做战争迷雾精细视野，仅预留 P1 扩展点。
- 首期不实现资源产线、建筑升级、部队训练完整经济系统；只定义与地图/行军/战斗的边界。
- 首期不拆独立战斗服。

### 1.3 关键指标

| 指标 | 目标 |
| --- | --- |
| 地图视口请求 p99 | < 200ms |
| 地块变化推送延迟 | 200ms 批量，p99 < 500ms |
| 行军创建 p99 | < 300ms（含路径计算与关键状态持久化） |
| 战斗 tick | 默认 200ms |
| 战斗快照延迟 | p99 < 200ms |
| 地块动态状态崩溃丢失窗口 | ≤ 2 秒 |
| 占领/战斗结果等关键事件丢失 | 0（outbox + 幂等） |
| 单进程地图常驻内存 | 目标 < 256MB |

## 2. 结论摘要

1. 新增独立 `world` 服务，`game` 作为 connector 连接 `world`，gate 不参与世界地图链路。
2. 地图按 `64×64` chunk 切分，`1024×1024` 共 256 个 chunk，逻辑上分到 16 个 chunk shard；每个 chunk 单写者。
3. 角色世界态与行军按 `role_id` 分到 16 个 role shard；角色指令顺序由单写者保证。
4. 静态地形由服务端按 `world_id + map_version + seed + 规则表` 确定性生成；Mongo/Redis 只存动态地块，不存 100 万格全量状态。
5. 客户端按视口订阅 chunk；服务端下发静态地形 RLE + 动态地块差异。
6. 实时战斗由 `world` 内独立 `battle` 模块执行，独立 worker 池、独立有界队列、独立 tick 调度，不与地图 chunk 共用执行队列。
7. 战斗结果通过 `world_outbox` 可靠投递 `game`，由 `game` 幂等结算角色部队与资源。
8. 数据表 ID 全部使用 `int64`，枚举使用生成器生成 typed enum；SLG 专属表由 `worlddata.LoadAll` 独立加载，不并入通用 `gamedata.LoadAll`。

## 3. 架构定位

### 3.1 服务拓扑

```text
Client
  -> gate(ws)
  -> game(角色、成长、资源、部队养成)
  -> world(世界地图、城市、行军、实时战斗)
       ├─ guild(领地/联盟)
       ├─ chat(频道)
       ├─ mail(离线战报/奖励)
       └─ rank(排行榜)
```

- 客户端世界协议经 gate 默认转发到 `game`，`game` 校验在线角色后转发 `world`。
- `world` 下行通过 `WorldS2C` 回包、`WorldPush` 在线推送、`WorldEvent` 可靠事件。
- gate 零改动，避免在 gate 维护世界业务状态。
- `world` 不直接修改角色文档；部队、资源、奖励结算由 `game` 幂等处理。

### 3.2 world 内部模块

```text
world
├── handler         svcproc 解包、RegisterWorld、协议入口
├── role shard      城市、角色世界态、行军生命周期、玩家指令串行
├── chunk shard     地块状态、占格、建筑、驻守、战斗锁定
├── battle shard    实时战斗、技能指令、200ms tick、快照
├── path worker     A* 路径计算，有界 worker 池
├── persist worker  批量落库、checkpoint、outbox
├── map generator   静态地形确定性生成与 chunk 缓存
└── notifier        WorldS2C / WorldPush / WorldEvent
```

### 3.3 为什么放在独立 world 服务

| 问题 | 如果放进 game |
| --- | --- |
| `game` 单事件队列 | 行军到达、战斗 tick、地图推送会阻塞登录、任务、道具等业务 |
| 地图热点 | 单进程全局锁或单队列无法隔离热点 chunk |
| 重启恢复 | 地图、行军、战斗状态恢复与角色在线状态耦合 |
| 扩容 | 只能整体扩 `game`，无法按地图/战斗单独扩容 |
| 安全边界 | 战斗 tick 与角色结算混在一起，容易把 DB I/O 带进热路径 |

独立 `world` 的代价是多一次内网跳转和一套存储/部署，但换来清晰的故障域和后续拆分战斗服的空间。

## 4. 世界与地图模型

### 4.1 世界标识

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `world_id` | `int64` | 世界 ID，单服首期固定为 `1` |
| `map_version` | `int32` | 地图版本，地形/规则变更必须递增，不热改运行中地图 |
| `world_config_version` | `int32` | 世界参数版本 |
| `seed` | `int64` | 静态地形确定性生成种子 |
| `width` / `height` | `int32` | 首期 `1024×1024` |
| `chunk_size` | `int32` | 首期 `64` |

地图版本变化视为新世界/新赛季：

- 不在旧世界上原地替换地形。
- 新版本使用新的 `map_version`，客户端重新拉取静态地形。
- 动态地块、行军、战斗禁止跨版本复用。

### 4.2 坐标与 tile_id

- 坐标使用 `x`、`z`，均为 `int32`，范围 `[0, width)`、`[0, height)`。
- `tile_id` 使用 `int64`：

```text
tile_id = (int64(x) << 32) | uint32(z)
```

- `chunk_x = x / chunk_size`，`chunk_y = z / chunk_size`。
- `chunk_id = (int64(chunk_x) << 32) | uint32(chunk_y)`。
- 路径、协议、Mongo、Redis 统一使用 `tile_id` 或 `chunk_id`，禁止字符串坐标。

### 4.3 静态地形与动态地块

地图分两层：

| 层 | 内容 | 存储 |
| --- | --- | --- |
| 静态地形 | 地形类型、河流、山脉、资源点模板、中立城模板 | 服务端确定性生成，chunk 缓存 RLE |
| 动态地块 | 归属、建筑、等级、驻守、保护期、战斗锁定、资源枯竭 | Mongo 稀疏存储 + Redis 热缓存 |

静态地形生成规则来自 `world.xlsx`：

- 地形类型权重、河流/山脉生成参数、资源点密度、中立城分布。
- 同一 `world_id + map_version + seed` 生成结果必须完全一致。
- 生成结果带校验哈希；启动时校验。
- 客户端不负责生成权威地形；服务端下发静态 chunk RLE，客户端只渲染。

### 4.4 动态地块状态

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `world_id` | `int64` | 世界 ID |
| `tile_id` | `int64` | 地块 ID |
| `x` / `z` | `int32` | 坐标，便于索引与展示 |
| `owner_role_id` | `int64` | 所属角色，0=无 |
| `owner_guild_id` | `int64` | 所属公会，0=无 |
| `structure` | `uint8` | 0=无，1=主城，2=要塞，3=资源点，4=中立城 |
| `level` | `uint8` | 建筑/资源点等级 |
| `occupy_role_id` | `int64` | 当前驻守角色，0=无 |
| `protect_until_ms` | `int64` | 保护期截止，0=无 |
| `battle_id` | `int64` | 当前战斗，0=无 |
| `state_flags` | `uint32` | 可通行、可采集、免战等位标记 |
| `version` | `uint32` | 地块版本，每次有效变更递增 |
| `updated_at_ms` | `int64` | 最后更新时间 |

约定：

- 默认地形/无归属地块不落 Mongo。
- 只有非默认动态状态进入 `world_tiles`。
- 地块 `version` 用于客户端差异合并和旧消息丢弃。
- 战斗中的地块由 `battle_id` 锁定，普通占格/建筑操作必须拒绝或排队。

## 5. 分片与并发模型

### 5.1 逻辑分片

| 类型 | 数量 | 路由 |
| --- | --- | --- |
| chunk shard | 16 | `murmur3(chunk_id) % 16` |
| role shard | 16 | `murmur3(role_id) % 16` |
| battle shard | 16 | `murmur3(battle_id) % 16` |

- `1024 / 64 = 16`，两个方向共 256 个 chunk。
- 每个 chunk shard 大致持有 16 个 chunk。
- 首期单 `world` 进程内每个逻辑 shard 一个 goroutine + 有界队列。
- 后续多进程时，逻辑 shard 通过配置/注册中心映射到物理实例；不重新哈希。
- 分片数量保持 2 的幂，便于扩展和定位。

### 5.2 单写者规则

- 一个 chunk 在任意时刻只由一个 chunk shard 修改。
- 一个角色的世界态与行军生命周期只由一个 role shard 修改。
- 一场战斗只由一个 battle shard 修改。
- 跨 shard 只发消息，不做同步嵌套调用。
- 禁止在 chunk shard 内等待 Mongo/Redis；持久化通过 persist worker。
- 队列有界；满时快速失败并返回 `world busy` 或降级，不允许无限堆积。

### 5.3 跨分片消息

| 场景 | 发送方 | 接收方 |
| --- | --- | --- |
| 创建行军 | role shard | 目标 chunk shard 校验落点 |
| 行军到达 | role shard | 目标 chunk shard |
| 战斗开始 | chunk shard | battle shard |
| 战斗结束 | battle shard | chunk shard + role shard |
| 地块变化推送 | chunk shard | role shard / notifier |
| 战斗结果回 game | battle shard | outbox -> game |

跨分片消息带 `world_id`、`version`、`request_id`/`event_id`，接收方幂等处理。

### 5.4 多进程演进

首期单进程足够 5,000 在线。后续扩容不改变客户端协议：

1. 逻辑 shard 数不变。
2. 通过 etcd 或静态配置把 shard 分配到多个 `world` 实例。
3. 入口按 `chunk_id`/`role_id`/`battle_id` 路由到 owner 实例。
4. 跨实例消息走内网 RPC 或 NATS，仍保持单写者。
5. 迁移以 shard 为单位，带 owner/epoch/fencing token，禁止旧 owner 继续写。

## 6. 存储设计

### 6.1 MongoDB

| 集合 | 用途 | 关键索引 |
| --- | --- | --- |
| `world_tiles` | 稀疏动态地块 | `(world_id, tile_id)` 唯一、`(world_id, owner_guild_id)`、`(world_id, owner_role_id)`、`(world_id, chunk_id, updated_at_ms)` |
| `world_cities` | 角色主城/世界位置 | `role_id` 唯一、`(world_id, tile_id)` 唯一 |
| `world_marches` | 行军状态 | `march_id` 唯一、`(world_id, role_id, state)`、`(world_id, arrive_at_ms)` |
| `world_battles` | 战斗与 checkpoint | `battle_id` 唯一、`(world_id, tile_id, state)`、`(world_id, updated_at_ms)` |
| `world_outbox` | 可靠事件 | `event_id` 唯一、`(state, next_retry_at_ms)` |

写入策略：

- 普通地块变更：内存标记 dirty，按 chunk 每 2 秒或 256 条批量 `BulkWrite`。
- 占领、建筑完成、战斗结果等关键转换：进入 outbox，关键记录同步/快速确认，不依赖 2 秒窗口。
- 行军创建/到达/返程：状态转换落 `world_marches`，由 persist worker 异步执行，shard 不阻塞等待 DB。
- 战斗 tick 不落库；每 10 tick 或 2 秒写 checkpoint。
- 优雅关闭时 flush 所有 dirty chunk 和 checkpoint。

### 6.2 Redis

| Key | 类型 | 说明 |
| --- | --- | --- |
| `mgame:world:{wid}:chunk:{cx}:{cy}` | Hash | 动态地块热缓存，field=`tile_id`，value=紧凑编码 |
| `mgame:world:{wid}:chunkver:{cx}:{cy}` | String | chunk 版本 |
| `mgame:world:{wid}:march:{march_id}` | String | 活跃行军快照，TTL=到达时间+宽限 |
| `mgame:world:{wid}:battle:{battle_id}` | String | 战斗 checkpoint |
| `mgame:world:{wid}:seq:march` | String | 行军 ID 自增 |
| `mgame:world:{wid}:seq:battle` | String | 战斗 ID 自增 |
| `mgame:world:{wid}:seq:event` | String | outbox 事件 ID 自增 |

规则：

- 禁止单一 `mgame:world:map` 大 key。
- 使用 hash tag `{wid}` 保证同世界多 key Lua 落在同一 slot；不同世界可分散。
- Redis 是热缓存/恢复辅助，不是唯一持久层。
- 活跃行军/战斗 key 带 TTL，结束状态由 Mongo 保留。
- ID 自增首期可直接 `INCR`；后续高并发改为号段分配，避免单 key 热点。

### 6.3 启动恢复

1. 加载世界配置，重新生成静态地图并校验哈希。
2. 从 `world_tiles` 加载非默认动态地块到对应 chunk shard。
3. 从 `world_marches` 加载 `state in (marching, arriving, fighting, returning)` 的行军。
4. 从 `world_battles` 加载活跃战斗 checkpoint。
5. 重建到达时间堆和战斗 tick 堆。
6. 对已过期行军补结算或返程；对无法恢复的战斗按规则终止并回滚。
7. outbox 中未确认事件继续重试投递。

## 7. 地图可见性与同步

### 7.1 视口订阅

- 客户端进入游戏后请求 `WorldViewportReq`，包含中心坐标和 chunk 半径。
- 服务端返回视口内 chunk 的静态地形 RLE + 动态地块差异。
- role shard 记录该角色的视口 chunk 集合。
- chunk shard 维护 `chunk -> 订阅角色集合`，地块变化时批量通知。
- 玩家移动/切图时更新订阅集合；断线清理。

### 7.2 同步策略

- 静态地形只随 `map_version` 变化，客户端缓存。
- 动态地块按 `version` 合并，旧版本丢弃。
- 推送按 200ms 批量合并；同一 chunk 多格变更合并为一条。
- 单条消息限制大小；超限拆包。
- 禁止把整张地图或全服地块变化广播给所有玩家。

### 7.3 战争迷雾（P1）

首期不做严格战争迷雾。P1 可增加：

- 每个角色已探索 chunk 位图。
- 视口内实时地块 + 已探索历史地块分层。
- 推送前按订阅者过滤。
- 探索数据独立存储，避免与动态地块强耦合。

## 8. 协议设计

### 8.1 客户端协议

在 `proto/gate.proto` 新增：

| 协议 | 方向 | 用途 |
| --- | --- | --- |
| `WorldSyncReq/Ack` | C/S | 进入世界，返回世界参数、主城、活跃行军/战斗 |
| `WorldViewportReq/Ack` | C/S | 拉取视口 chunk 静态地形 + 动态差异 |
| `TileDetailReq/Ack` | C/S | 查看地块详情 |
| `MarchCreateReq/Ack` | C/S | 创建行军 |
| `MarchCancelReq/Ack` | C/S | 取消行军 |
| `MarchListReq/Ack` | C/S | 我的行军队列 |
| `MarchUpdateNotify` | S/C | 行军状态变化 |
| `BattleSnapshotNotify` | S/C | 战斗快照 |
| `BattleCastReq/Ack` | C/S | 手动释放技能 |
| `BattleActionReq/Ack` | C/S | 撤退等战斗指令 |
| `BattleEndNotify` | S/C | 战斗结束与结果 |

约定：

- 所有 ID 使用 `int64`，坐标使用 `int32`，时间使用 Unix 毫秒。
- 客户端请求带 `client_seq`，服务端按 `(role_id, client_seq)` 幂等。
- 地图/战斗消息带 `world_id`、`map_version`、`version`/`server_tick`，用于丢弃旧消息。
- 单帧大小限制；视口和战斗快照支持分片/压缩。

### 8.2 内网协议

在 `proto/inner.proto` 新增：

| 协议 | 用途 |
| --- | --- |
| `RegisterWorld` | game 连 world 的 HMAC 握手，带 `game_id/server_id/ts/nonce/hmac` |
| `RegisterWorldAck` | 握手结果 |
| `WorldS2C` | 请求回包，`uid/msg_id/payload` |
| `WorldPush` | 在线推送，`role_ids/msg_id/payload` |
| `WorldEvent` | 可靠事件（战斗结果、占领结果、奖励结算） |
| `WorldEventAck` | game 幂等处理后的确认 |

- `world` 只接受同 `server_id` 且 HMAC 校验通过的 game。
- `WorldPush` 只做在线通知；离线结果走 `WorldEvent` + `game` 邮件/离线结算。
- `WorldEvent` 带 `event_id`，由 `world_outbox` 重试，game 按 `event_id` 幂等。

## 9. 数据表、配置与代码落点

### 9.1 数据表

新增 Excel 源表：

| 文件 | 生成 | 内容 |
| --- | --- | --- |
| `data/excel/world.xlsx` | `world.pb` | 世界尺寸、种子、地形权重、资源点/中立城规则 |
| `data/excel/units.xlsx` | `units.pb` | 兵种属性、速度、攻击、防御、生命、技能 |
| `data/excel/skills.xlsx` | `skills.pb` | 技能冷却、消耗、射程、目标类型、效果 |

规则：

- 首列 `id` 为 `int64!@unique@min(1)`。
- 枚举通过 schema DSL 生成 typed enum，禁止魔法字符串。
- 新增 `worlddata.LoadAll(dir)`，只由 `world` 加载；不并入通用 `gamedata.LoadAll`，避免 activity/pay 等被强制加载大地图数据。
- 数据非法时 `world` 启动失败；运行中热更只允许不影响已开局战斗的字段，P1 再评估。

### 9.2 配置

新增 `config/world.go` + `config/world.yaml`：

| 配置 | 默认 | 说明 |
| --- | --- | --- |
| `listen` | `127.0.0.1:8910` | cellnet 监听 |
| `metrics.listen` | `0.0.0.0:9112` | Prometheus |
| `worldId` | `1` | 世界 ID |
| `mapVersion` | `1` | 地图版本 |
| `chunkSize` | `64` | chunk 边长 |
| `chunkShards` | `16` | chunk/role/battle shard 数 |
| `battleTickMs` | `200` | 战斗 tick |
| `maxMarchesPerRole` | `3` | 单角色行军队列上限 |
| `flushIntervalMs` | `2000` | dirty chunk 批量落库 |
| `battleCheckpointTicks` | `10` | 战斗 checkpoint 间隔 |
| `data.dir` | `data/generated` | 世界/兵种/技能表 |
| `mongo` / `redis` | 必填 | 持久层与热缓存 |
| `registry` | 可选 | etcd 注册发现 |

`game.yaml` 增加：

- `worldServers: ["127.0.0.1:8910"]`
- `worldSecret: "dev-world-secret"`

### 9.3 代码落点

```text
world/
├── main.go
├── app.go
├── model/          World / Tile / City / March / Battle 基础结构
├── data/           worlddata 加载（或独立 worlddata 包）
├── repo/           Mongo + Redis
├── service/        地图、城市、占格、行军编排
├── shard/          role / chunk / battle shard 运行时
├── battle/         实时战斗、技能、tick、快照（可拆模块）
├── handler/        RegisterWorld、协议入口
├── network/        net.Listen + RegisterSelf
└── metrics/        世界指标

game/client/world/  game→world 连接池、HMAC、S2C/Push 处理
game/handler/world.go  客户端世界协议注册与转发
```

- 新增 `registry.ServiceWorld`、`registry.ServiceBattle`（拆分后使用）。
- Docker/K8s 增加 `world` 服务与 `9112` metrics；端口 `8910`（`9111` 已被 gate-wss 占用）。
- 部署时 `world` 与 `game` 同 `serverId`；`advertise` 使用内网可达地址。

## 10. 容量估算

### 10.1 内存

| 项 | 估算 |
| --- | --- |
| 静态地形 | 1024×1024×1~2B ≈ 1~2MB |
| chunk 静态 RLE 缓存 | < 10MB |
| 动态地块最坏 100 万格 × 约 64~128B | 64~128MB |
| 角色世界态 5,000 | < 5MB |
| 行军 5,000~10,000 | < 10MB |
| 活跃战斗 300 × 双方单位/技能态 | < 30MB |
| 合计目标 | < 256MB |

### 10.2 消息与写入

- 视口：5,000 角色 × 9 chunk 订阅，变化时按 chunk 合并，不做逐格单播。
- 行军：5,000~10,000 活跃，到达事件按时间堆处理。
- 战斗：假设 300 场活跃、200ms tick，约 1,500 tick/秒；每场双方快照，约 3,000 条/秒。
- Mongo：普通地块 dirty 批量写，目标 < 5,000 文档/秒；战斗 checkpoint 300 场 / 2 秒约 150 写/秒。
- Redis：chunk hash + 活跃实体 key，避免全局大 key。

## 11. 可观测性与压测

### 11.1 指标

- `mgame_world_online_roles`
- `mgame_world_marches_active`
- `mgame_world_battles_active`
- `mgame_world_shard_queue_depth{kind}`
- `mgame_world_dispatch_duration_seconds{msg,result}`
- `mgame_world_persist_lag_seconds`
- `mgame_world_dirty_tiles`
- `mgame_world_battle_tick_duration_seconds`
- `mgame_world_battle_snapshots_total`
- `mgame_world_outbox_pending`

禁止把 `role_id`、`tile_id`、`battle_id` 作为 Prometheus label。

### 11.2 日志

- 关键事件：世界启动/恢复、行军创建/到达/取消、战斗开始/结束、outbox 重试。
- 字段包含 `world_id`、`shard_id`、`role_id`、`march_id`、`battle_id`，便于排障。
- 战斗 tick 内不打印逐 tick 日志；采样或仅错误日志。

### 11.3 压测场景

1. 5,000 在线稳定态，视口拉取与地块变化。
2. 2,000 并发行军，集中到达同一 chunk。
3. 300 场实时战斗，200ms tick，手动技能指令。
4. 单 chunk 热点：大量玩家争夺同一区域。
5. `world` 重启恢复：活跃行军 + 活跃战斗。
6. Redis/Mongo 延迟抖动。
7. outbox 堆积与重试。
8. 战斗 CPU 占用上升时地图 p99 是否受影响。

## 12. 避坑清单

| 坑 | 规避 |
| --- | --- |
| 把地图塞进 game 单事件队列 | 独立 `world` 服务 + 分片队列 |
| 全局地图锁 | chunk/role/battle 单写者 |
| 每个地块一个 goroutine/timer | 只给活跃行军/战斗建堆调度 |
| 每 tick 写 Mongo | 战斗 checkpoint + 地块 dirty 批量写 |
| 单一 Redis 大 hash | 按 chunk/实体拆 key，使用 `{wid}` hash tag |
| 全图广播 | 视口订阅 + 200ms 差异批量推送 |
| 客户端权威坐标 | 服务端校验路径、到达时间、战斗结果 |
| 同步 DB I/O 阻塞 shard | persist worker + outbox |
| string ID / 魔法值 | `int64` + 生成 pb + typed enum |
| 通用 `LoadAll` 膨胀 | 新增 `worlddata.LoadAll`，只 world 加载 |
| 战斗与地图共享执行队列 | 独立 battle worker 池和有界队列 |
| 战斗 tick 每场一个 goroutine | 每 battle shard 一个 tick 堆 |
| 跨分片同步嵌套调用 | 异步消息 + 幂等 event_id |
| 高基数指标 | 只按 msg/kind/result 等低基数标签 |

## 13. 战斗服务边界与拆分计划

### 13.1 首期边界

- `world` 内 `battle` 模块拥有：战斗状态、技能指令、tick、快照、checkpoint。
- chunk shard 只持有 `battle_id`、地块锁定状态和战斗结果回调。
- `battle` 不允许直接写 chunk 内存；只能发消息。
- `battle` 不允许直接写 Mongo/Redis；通过 persist worker/outbox。
- `battle` 的接口必须可替换为远程实现。

建议接口：

```text
BattleRuntime
  Start(BattleStart) (battle_id, error)
  Command(BattleCommand) error
  Snapshot(battle_id) (BattleSnapshot, bool)
  Stop(battle_id) error

BattleSink
  OnSnapshot(BattleSnapshot)
  OnFinished(BattleResult)
```

### 13.2 拆分触发条件

满足任意 2 条即启动拆分评估：

| 指标 | 阈值 |
| --- | --- |
| 活跃战斗数 | 持续 10 分钟 > 300，或峰值 > 500 |
| 战斗 tick | 提升到 100ms / 10Hz |
| 单场规模 | 单方 > 20 个单位，或活跃技能/buff > 50 |
| battle worker CPU | 占 `world` 进程 CPU > 50% |
| 战斗 tick p99 | > 80ms |
| 地图消息 p99 | 因战斗 CPU 上升 > 20% |
| 战斗快照 fanout | > 20,000 条/秒 |
| 部署要求 | 需要独立扩缩容、独立发布或故障隔离 |

阈值不是永久硬编码，需用压测数据校准。

### 13.3 拆分迁移计划

1. **接口先行**：`world/battle` 只暴露 `BattleRuntime/Command/Snapshot/BattleSink`，禁止跨包访问内部状态。
2. **本地/远程双实现**：保留 `LocalBattleRuntime`，新增 `RemoteBattleRuntime`，协议与本地接口一致。
3. **拆出 battle 服务**：新增 `battle/` 服务、`RegisterBattle`/`BattleS2C`/`BattlePush`，注册 `ServiceBattle`；`world` 按 `battle_id` 路由。
4. **只迁新战斗**：新战斗进入 battle 服务；`world` 内旧战斗 drain 或 checkpoint 后迁移，避免热迁移未完成战斗。
5. **幂等与回滚**：`battle_id + version + server_tick` 幂等；保留切回 `LocalBattleRuntime` 的开关。
6. **扩容验收**：2,000 活跃战斗、10Hz tick、p99 < 80ms，地图链路不受影响；客户端协议不变。

详细行军/战斗拆分见 [SLG 行军设计方案](SLG行军设计方案.md) 第 12 节。

## 14. 分阶段落地与验收

### Phase 0：数据与骨架

- 新增 `world` 服务、配置、注册发现、metrics。
- 新增 `world.xlsx`/`units.xlsx`/`skills.xlsx` 与 `worlddata.LoadAll`。
- `game/client/world` 握手与协议转发。
- 验收：game↔world 握手成功，world 注册到 etcd，非法数据启动失败。

### Phase 1：地图视口与城市

- 静态地图生成、chunk 缓存、视口拉取、城市落点。
- 动态地块读、地块详情、差异推送。
- 验收：5,000 在线下视口 p99 < 200ms，无全图广播。

### Phase 2：行军

- 行军创建/取消/到达/返程，路径 worker、到达时间堆、重启恢复。
- 验收：2,000 并发行军；重启后行军可恢复；重复请求幂等。

### Phase 3：实时战斗与手动技能

- battle 模块、200ms tick、技能指令、快照、 checkpoint、结果 outbox。
- 验收：300 场活跃战斗；技能冷却/射程/目标校验；断线重连收到最新快照。

### Phase 4：领地与拆分预演

- guild 领地、战斗结果结算、离线战报。
- 压测触发阈值，预演 `RemoteBattleRuntime` 与 battle 服务拆分。
- 验收：拆分开关可回滚，客户端协议不变。

## 15. 待确认项

1. 单场战斗单位上限、技能数量、战斗最长时长。
2. 是否需要战斗回放/观战；若需要，快照保留时长与存储成本。
3. 战争迷雾是否进入 P1。
4. guild 领地是否需要按公会宣战/免战期。
5. 地图静态数据是否随客户端包发布，还是全部由服务端下发。
6. 跨服/赛季是否在未来 6 个月内进入排期。

## 16. 实现状态对照（2026-12-16）

> 本节以当前代码为准；第 1-15 节记录设计目标与规划，不代表已全部落地。状态定义：`已实现`=主要能力可用；`部分实现`=已有基础代码但缺设计中关键能力；`未实现`=没有对应实现。

### 16.1 实现状态

| 设计内容 | 状态 | 代码对照 |
| --- | --- | --- |
| 独立 `world` 服务、game 连接、gate 不参与 | 已实现 | `world/main.go`、`game/client/world/`、`game/handler/world.go` |
| 静态地形确定性生成、chunk RLE、地形/据点哈希 | 已实现 | `world/mapgen/terrain.go`、`world/mapgen/objects.go` |
| 世界标识、坐标压缩、`chunk_id` | 已实现 | `world/model/tile.go`、`world/mapgen/` |
| 主城落点、城市持久化、视口拉取、地块详情 | 已实现 | `world/service/manager.go` 的 `Sync`/`Viewport`/`TileDetail` |
| 资源点/要塞/中立城、NPC 守军、占点、采集 | 已实现 | `world/mapgen/objects.go`、`world/service/march.go` |
| 动态地块 Mongo + Redis chunk 缓存 | 部分实现 | `world/repo/mongo.go`；写穿缓存已有，缺 dirty 批量写与活跃行军/战斗 Redis key |
| chunk/role/battle 分片、单写者 | 未实现 | 当前是 `world/service/manager.go` 的全局 `Manager.mu`，无分片调度 |
| path worker / persist worker | 未实现 | A* 在 `CreateMarch` 内同步执行，`world/service/march.go:92`；`SaveMarch` 同步写，`:122` |
| 视口订阅、200ms 合并、差异推送 | 未实现 | `world/service/notify.go:18` 的 `viewSub` 未使用；当前变化即时推送，无 chunk 订阅集合 |
| 客户端/内网协议、HMAC、WorldEvent outbox | 部分实现 | `proto/gate.proto`、`proto/inner.proto`、`world/service/outbox_runtime.go`；基础链路可用，部分字段/指标未补齐 |
| `world_config_version`、启动地形哈希校验 | 未实现 | 只有 `map_version`；生成哈希但未与持久化值校验 |
| 存储批处理、启动恢复 | 部分实现 | `world/repo/mongo.go`、`world/service/manager.go:163` 加载活跃行军/战斗；无 dirty flush/checkpoint |
| 战斗模块边界 `BattleRuntime/BattleSink` | 未实现 | 只有 `world/service/battle.go` 具体实现，没有接口层 |
| 远程战斗服骨架 | 未实现 | `inner.proto` 有 `RegisterBattle/BattleS2C/BattlePush`；`battle.remote` 仅传入 `world/main.go:113`，未接入 |
| guild 领地、mail 离线战报、rank 击杀 | 未实现 | world 未接 guild/mail/rank 业务链路 |
| 指标与压测 | 未实现 | `world/handler/metrics.go` 仅有少量基础指标；无活跃行军/战斗、持久化延迟、outbox pending 指标 |
| Docker/K8s 部署 | 已实现 | `Dockerfile`、`docker-bake.hcl`、`deploy/docker/`、`deploy/k8s/` |

### 16.2 关键缺口

- 分片与并发：没有 chunk/role/battle shard、单写者队列、worker 池；全局锁 + 单 ticker 是当前实现。
- 持久化：关键状态同步写 Mongo，战斗 tick 内也写；没有 dirty 批量落库、持久化 worker 和 checkpoint。
- 同步：没有真正的视口订阅、200ms 合并和差异基线；占点后推送范围偏大。
- 拆分：`BattleRuntime/BattleSink` 与远程战斗服未实现，当前无法通过开关切换本地/远程战斗。
- 集成：guild 领地、mail 离线战报、rank 击杀结算未接入。
- 验证：缺少 5,000 在线视口、2,000 并发行军、300 场战斗的压测与恢复演练。

### 16.3 代码落点

- 服务与装配：`world/main.go`、`world/network/`、`config/world.go`、`config/world.yaml`
- 地图生成：`world/mapgen/terrain.go`、`world/mapgen/objects.go`、`world/path/path.go`
- 业务：`world/service/manager.go`、`world/service/march.go`、`world/service/battle.go`、`world/service/notify.go`、`world/service/outbox_runtime.go`
- 协议与处理：`world/handler/`、`proto/gate.proto`、`proto/inner.proto`
- 持久化：`world/repo/`
- game 集成：`game/client/world/`、`game/handler/world.go`、`game/service/world.go`

### 16.4 关联状态

行军与战斗实现状态见 [SLG 行军设计方案](SLG行军设计方案.md) 第 16 节。
