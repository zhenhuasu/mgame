# SLG 行军设计方案

- 状态：方案（部分实现）
- 实现状态：见第 16 节
- 适用规模：单服 5,000 在线、单世界 `1024×1024`
- 关联文档：[SLG 大地图设计方案](SLG大地图设计方案.md)
- 参考方案：[百万在线与百万 QPS 架构方案](百万在线与百万QPS架构方案.md)

> 首期**不拆分独立战斗服**。实时持续战斗与手动技能运行在 `world` 服务内的 `battle` 模块，但对接口、协议、数据和状态做可拆分设计。拆分触发条件与迁移计划见第 12 节。

## 1. 目标与范围

### 1.1 目标

- 行军采用**网格路径 + 服务端到达时间**：服务端保存路径、出发时间、到达时间，客户端按时间插值表现。
- 行军途中不做逐格 tick，不逐格落库，不逐格推送。
- 到达目标格后进入**实时持续战斗**，默认 200ms tick，支持手动释放技能。
- 战斗服务端权威：冷却、能量、射程、目标、伤害、死亡、胜负全部由服务端计算。
- 首期战斗在 `world` 进程内独立 worker 池运行，与地图 chunk、角色指令、持久化队列隔离。
- 支持行军创建、取消、到达、返程、援军、撤退、战斗断线重连、服务重启恢复。
- 关键状态转换幂等，战斗结果通过 outbox 可靠回传 `game` 结算。

### 1.2 非目标

- 首期不做行军途中实时拦截；遭遇战只在目标格/驻守格发生。途中拦截列为 P1 扩展。
- 首期不做实时位置逐帧同步；客户端只做路径与时间插值。
- 首期不做 50v50 以上大规模战场、技能连招编辑器、观战和完整战斗回放。
- 首期不拆独立战斗服。

### 1.3 关键指标

| 指标 | 目标 |
| --- | --- |
| 行军创建 p99 | < 300ms |
| 到达事件处理延迟 | p99 < 100ms |
| 战斗 tick | 默认 200ms |
| 技能指令入队到生效 | ≤ 2 个 tick |
| 战斗快照 p99 | < 200ms |
| 战斗 checkpoint 间隔 | 10 tick / 2 秒 |
| 战斗结果可靠投递 | outbox 保证，game 幂等 |
| 行军/战斗崩溃恢复窗口 | 行军 ≤ 2 秒；战斗 ≤ 1 个 checkpoint |
| 活跃战斗拆分观察线 | 持续 > 300 场或峰值 > 500 场 |

## 2. 结论摘要

1. `game` 负责角色成长、部队养成、资源与奖励结算；`world` 负责地图、城市、行军、战斗运行时。
2. 行军是“路径 + 时间”的状态机，不是逐格推进；到达时间堆由 role shard 维护。
3. 战斗由目标地块所属 chunk shard 发起，交给 `world/battle` 的 battle shard。
4. 战斗按 `battle_id` 分片，每场战斗一个内存 actor 状态；每 shard 一个 tick 堆，禁止每场战斗一个 goroutine。
5. 手动技能采用“指令队列 + 下一 tick 结算”，默认 200ms tick。
6. 战斗 tick 内不写 Mongo/Redis；每 10 tick checkpoint，结束才同步写终态。
7. 战斗结果、占领结果、奖励/损失通过 `world_outbox` 投递 `game`，客户端协议不感知战斗服是否拆分。
8. 首期不拆战斗服；达到第 12 节阈值后按接口、远程适配、拆服务、迁移、扩容五步执行。

## 3. 领域边界

| 模块 | 职责 | 不负责 |
| --- | --- | --- |
| `game` | 角色在线、部队养成、资源扣除/返还、奖励、邮件、排行榜 | 地图格状态、行军时间、战斗 tick |
| `world` | 城市、地图、占格、行军、战斗运行时 | 角色成长、背包、支付、聊天 |
| `battle`（首期在 world 内） | 战斗状态、技能指令、tick、快照、checkpoint | 地图格直接写入、DB 直写 |
| `guild` | 公会/联盟关系、领地权限 | 战斗伤害与地块归属落库 |
| `mail` | 离线战报、离线奖励 | 战斗结算 |
| `rank` | 战力/击杀等排行 | 战斗逻辑 |

关键原则：

- `world` 不直接修改 `roles` 文档。
- `battle` 不直接修改 chunk 内存，只通过消息通知结果。
- `game` 不信任客户端上报的部队、位置、伤害、冷却。
- 战斗结果以 `event_id` 幂等，重复投递不重复发奖/扣兵。

## 4. 行军模型

### 4.1 状态机

```text
created
  -> marching
       -> arriving
            -> fighting
                 -> returning
                      -> done
            -> returning        （目标不可用/无战斗）
       -> cancelled
            -> returning
                      -> done
```

补充：

- `created` 仅表示请求已受理，尚未持久化完成。
- `marching` 表示已持久化、等待到达。
- `arriving` 表示到达时间已到，正在向目标 chunk 确认落点。
- `fighting` 表示已进入战斗，行军暂停等待战斗结果。
- `returning` 表示携带幸存部队返程。
- `done` 表示部队与结果已结算，可归档。

### 4.2 时间语义

- 所有时间使用 Unix 毫秒，服务端时间为唯一权威。
- `depart_at_ms`：服务端受理并开始行军的时间。
- `arrive_at_ms`：按路径长度、部队速度、地形修正计算。
- 客户端只做插值表现，不允许修改 `arrive_at_ms`。
- 客户端时钟偏差通过登录/同步时的 `server_time_ms` 校正。

### 4.3 行军数据

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `march_id` | `int64` | 行军 ID，世界内唯一 |
| `world_id` | `int64` | 世界 ID |
| `role_id` | `int64` | 发起角色 |
| `from_tile_id` | `int64` | 出发地块 |
| `to_tile_id` | `int64` | 目标地块 |
| `path` | `[]int32` | 压缩路径（x/z 交替或增量编码） |
| `path_version` | `int32` | 地图/路径版本 |
| `purpose` | `uint8` | 占领/攻击/增援/采集/侦察/返程 |
| `units` | `[]UnitStack` | 出发时的部队快照 |
| `speed` | `int32` | 最慢部队速度，服务端计算 |
| `depart_at_ms` | `int64` | 出发时间 |
| `arrive_at_ms` | `int64` | 到达时间 |
| `state` | `uint8` | 行军状态 |
| `battle_id` | `int64` | 关联战斗，0=无 |
| `client_seq` | `int64` | 客户端幂等序号 |
| `version` | `uint32` | 状态版本 |
| `created_at_ms` | `int64` | 创建时间 |

部队快照：

```text
UnitStack {
  unit_id int64
  count   int64
  hp      int64
  morale  int32
}
```

- 行军创建后，部队由 `world` 在途状态持有；`game` 侧做预扣/冻结。
- 返程或战斗结束后，幸存部队、损失、资源变化通过 `WorldEvent` 回传 `game`。
- 首期不限制背包容量；部队上限由配置与角色养成校验。

### 4.4 创建流程

1. 客户端发送 `MarchCreateReq{target_x, target_z, units, purpose, client_seq}`。
2. `game` 校验在线角色、部队归属、数量、行军队列上限，预扣/冻结部队。
3. `game` 组装 `Transmit{uid, role_id, role_name, role_level, msg_id, payload}` 发 `world`。
4. role shard 校验城市、目标范围、地图版本、行军队列上限、`client_seq` 幂等。
5. path worker 计算路径；role shard 校验路径合法、可通行、最大步数。
6. 生成 `march_id`，写入内存并提交持久化；持久化成功或可恢复后回 `MarchCreateAck`。
7. role shard 注册到达时间堆；目标 chunk shard 记录即将到达的行军（可选，用于热点预警）。
8. 到达时 role shard 发 `MarchArrive` 给目标 chunk shard。

失败处理：

- 路径失败、目标非法、队列已满：回明确错误，`game` 解冻部队。
- 持久化失败：不返回成功；客户端用同一 `client_seq` 重试。
- `world` 不可用：`game` 本地回 `world unavailable` 并解冻。

### 4.5 路径规划

- 使用 A*，四方向或八方向由地图规则决定；首期建议四方向，避免穿角争议。
- 代价：地形移动消耗 + 动态阻挡；水域/山脉不可通行。
- 最大路径步数：默认 2,048，超过直接拒绝。
- 路径缓存：`(from_tile, to_tile, map_version, terrain_version)`；缓存只缓存静态路径，动态阻挡在创建时校验。
- 路径压缩：A* 结果按共线点压缩为 waypoint，Mongo/Redis 存压缩路径。
- path worker 使用有界 worker 池（2~4 个），请求队列满时快速失败；禁止在 role shard 内同步跑 A*。
- 行军途中不重算路径。到达时目标被占/不可通行，按规则返程或进入战斗。

### 4.6 取消、返程与增援

- `MarchCancelReq` 只在 `marching`/`arriving` 允许，已进入 `fighting` 需走撤退。
- 取消后立即转 `returning`，按当前位置到出发点的路径返程；首期可简化为“原路返程 + 剩余时间按比例”。
- 返程也使用到达时间模型，不逐格 tick。
- 增援：友军到达己方驻守地块进入 `reinforce`，不创建战斗；若目标正在战斗，加入同侧。
- 战斗中的新援军有最大参战单位/队列上限，超限排队或返程。
- 撤退：`BattleActionReq{action=retreat}`，下一 tick 开始撤离；全部撤退则战斗结束，幸存部队返程。

## 5. 定时器与恢复

### 5.1 到达时间堆

- 每个 role shard 维护 `arrive_at_ms` 最小堆。
- 堆节点只存 `march_id/arrive_at_ms/version`，完整状态在角色世界态。
- 处理到达时校验 `state == marching` 且 `version` 未变，避免取消后的旧 tick 误触发。
- 同一角色多条行军可并行，但到达事件按时间顺序处理。
- 禁止为每条行军创建独立 goroutine/timer；一个 shard 一个循环 + 一个 timer。

### 5.2 启动恢复

1. 从 `world_marches` 加载活跃行军。
2. 按 `arrive_at_ms` 重建堆。
3. `arrive_at_ms <= now` 的行军立即进入 `arriving`，补做目标校验。
4. 对 `fighting` 状态行军，从 `world_battles` 恢复战斗；找不到有效战斗则按规则返程或终止。
5. 对 `returning` 状态行军，按返程到达时间重建。
6. 所有恢复操作幂等，重复执行不重复扣兵/发奖。

### 5.3 崩溃窗口

- 行军创建：持久化成功后才对客户端可见；失败可重试。
- 行军到达：先推进内存状态并发事件，再 checkpoint/持久化；崩溃后按到达时间重放。
- 战斗：每 10 tick checkpoint；崩溃最多回退一个 checkpoint，客户端重连收到新快照。
- 关键结果：战斗结束先写 outbox，再允许对外可见。

## 6. 实时持续战斗与手动技能

### 6.1 战斗生命周期

```text
created
  -> running
       -> finished（胜负/全灭/超时）
       -> cancelled（双方撤离/异常）
  -> archived
```

- 创建：目标 chunk shard 确认目标格有敌方驻守/占领冲突。
- 开场快照：双方部队、位置、技能冷却、战斗种子、server_tick。
- 运行：200ms tick，自动普攻 + 手动技能指令。
- 结束：一方全灭、撤退完成、超时或异常。
- 归档：写 checkpoint/终态、outbox、通知客户端。

### 6.2 战斗 tick

默认 200ms。每个 battle shard 一个 tick 堆：

```text
for each due battle:
  1. 摘取本 tick 指令，最多 N 条
  2. 校验指令（server_tick、冷却、能量、射程、目标、施法者状态）
  3. 应用技能/普攻/持续效果/死亡
  4. 更新冷却、buff、士气、位置（如规则需要）
  5. 判定胜负/撤退/超时
  6. 生成快照；需要时 checkpoint
  7. 未结束则安排下一 tick
```

规则：

- 禁止每场战斗一个 goroutine。
- 禁止 tick 内写 Mongo/Redis。
- 单 tick 指令上限默认 8 条/场，防止刷指令。
- 单场最长 30 分钟，超时按剩余兵力/规则结算。
- 快照默认每 tick 下发；若带宽压力大，可改为每 2 tick 关键帧 + 插值。
- 战斗 tick 与地图 chunk 执行队列隔离，避免战斗 CPU 拖慢地图。

### 6.3 手动技能

#### 协议

```text
BattleCastReq {
  battle_id    int64
  caster_id    int64
  skill_id     int64
  target_id    int64
  client_seq   int64
  client_tick  int32   // 客户端预测 tick，仅参考
}

BattleCastAck {
  code         int32
  reason       string
  battle_id    int64
  client_seq   int64
  server_tick  int32   // 服务端受理/预计生效 tick
}
```

#### 受理语义

- 服务端收到后先做快速校验：战斗存在、角色参战、技能属于施法单位、指令未重复。
- 合法则入该战斗的指令队列，回 `BattleCastAck{code=0}`；实际效果在下一 tick 结算。
- 冷却、能量、射程、目标死亡等在 tick 结算时再校验；失败通过快照中的 `cast_results` 返回，不重复扣资源。
- `client_tick` 不参与权威判定；服务端使用自己的 `server_tick`。
- `client_seq` 用于幂等，重复请求返回同一受理结果。
- 客户端可以做表现预测，但以服务端快照为准回滚。

#### 校验项

| 校验 | 说明 |
| --- | --- |
| 参战 | `role_id` 属于该战斗一方 |
| 施法者 | `caster_id` 属于该角色且存活 |
| 技能归属 | `skill_id` 在该兵种技能列表 |
| 冷却 | 服务端 tick 计算，不能用客户端时间 |
| 能量/资源 | 服务端扣除，不足拒绝 |
| 射程/目标 | 目标存活、阵营合法、距离满足 |
| 控制状态 | 沉默/眩晕/冷却中拒绝 |
| 频率 | 每角色/每场每 tick 指令上限 |
| 版本 | `battle_id + version/server_tick` 过期丢弃 |

### 6.4 战斗数据表

新增：

| 文件 | 生成 | 内容 |
| --- | --- | --- |
| `data/excel/units.xlsx` | `units.pb` | 兵种攻击/防御/生命/速度/射程/技能列表 |
| `data/excel/skills.xlsx` | `skills.pb` | 冷却、消耗、射程、目标类型、伤害/治疗/控制效果 |
| `data/excel/world.xlsx` | `world.pb` | 世界参数、地形、资源点、中立城规则 |

约定：

- 首列 `id` 为 `int64!@unique@min(1)`。
- 枚举使用 `@ops` 生成 typed enum。
- `worlddata.LoadAll(dir)` 只由 `world` 加载世界/兵种/技能表；不并入通用 `gamedata.LoadAll`。
- 战斗公式、效果类型必须数据驱动；禁止在业务代码里硬编码技能 ID。
- 数据非法时启动失败；热更只允许 P1 评估的安全字段。

### 6.5 战斗状态与快照

```text
Battle {
  battle_id       int64
  world_id        int64
  tile_id         int64
  state           uint8
  seed            int64
  server_tick     int32
  start_at_ms     int64
  next_tick_at_ms int64
  max_ticks       int32
  attacker        BattleSide
  defender        BattleSide
  version         uint32
}

BattleUnit {
  battle_unit_id  int64
  role_id         int64
  side            uint8
  unit_id         int64
  count           int64
  hp              int64
  max_hp          int64
  morale          int32
  cooldowns       map<int64, int32>
  statuses        []Status
}
```

快照字段：

- `battle_id`、`server_tick`、`server_time_ms`、`state`。
- 双方单位/兵力/生命/士气/冷却/状态。
- 本 tick 的技能结果、伤害事件、死亡事件。
- 战斗结束时的胜负、幸存、损失、战利品、战报摘要。

### 6.6 确定性、回放与反作弊

- 战斗种子 `seed` 持久化；同一 seed + 指令序列产生相同结果。
- 指令日志按 `battle_id + server_tick + client_seq` 保存，可用于回放/客服核查。
- 服务端拥有全部随机数；客户端不产生伤害/掉落。
- 技能冷却、能量、射程、目标全部服务端校验。
- 对高频指令、重复 `client_seq`、越权 `caster_id` 记日志并拒绝。
- 首期不做完整回放 UI，但保存战报摘要与关键事件。

## 7. 数据模型

### 7.1 行军

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `march_id` | `int64` | 主键 |
| `world_id` | `int64` | 世界 |
| `role_id` | `int64` | 角色 |
| `from_tile_id` / `to_tile_id` | `int64` | 起终点 |
| `path_blob` | `bytes` | 压缩路径 |
| `path_version` | `int32` | 路径/地图版本 |
| `purpose` | `uint8` | 目的 |
| `units_blob` | `bytes` | 部队快照 |
| `state` | `uint8` | 状态 |
| `depart_at_ms` / `arrive_at_ms` | `int64` | 时间 |
| `battle_id` | `int64` | 关联战斗 |
| `client_seq` | `int64` | 幂等 |
| `version` | `uint32` | 乐观版本 |
| `created_at_ms` / `updated_at_ms` | `int64` | 审计 |

### 7.2 战斗

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `battle_id` | `int64` | 主键 |
| `world_id` | `int64` | 世界 |
| `tile_id` | `int64` | 战斗地块 |
| `state` | `uint8` | running/finished/cancelled |
| `seed` | `int64` | 随机种子 |
| `server_tick` | `int32` | 当前 tick |
| `checkpoint_blob` | `bytes` | 战斗快照 |
| `result_blob` | `bytes` | 结果/战报摘要 |
| `version` | `uint32` | 版本 |
| `start_at_ms` / `end_at_ms` | `int64` | 时间 |

### 7.3 战斗事件

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `event_id` | `int64` | 唯一事件 ID |
| `world_id` | `int64` | 世界 |
| `role_id` | `int64` | 目标角色 |
| `type` | `uint8` | battle_result/occupy/reward/return |
| `payload` | `bytes` | protobuf |
| `state` | `uint8` | pending/sent/acked |
| `next_retry_at_ms` | `int64` | 重试时间 |

## 8. 持久化与一致性

### 8.1 写路径

```text
客户端请求
  -> game 预扣/冻结
  -> world role shard 校验并更新内存
  -> persist worker 写 world_marches
  -> 成功回调后回 Ack
  -> 到达时间堆调度
```

规则：

- shard 不直接等待 Mongo/Redis；持久化 worker 完成后回调投递回 shard。
- 单角色短时间多次状态变化可合并写，但 `created/arriving/fighting/finished` 等关键转换不可丢失。
- 行军完成/战斗结束先写 outbox，再对外确认。
- 战斗 tick 不落库；checkpoint 每 10 tick 或 2 秒。
- 优雅关闭 flush 活跃行军、战斗 checkpoint、outbox。

### 8.2 幂等键

| 操作 | 幂等键 |
| --- | --- |
| 创建行军 | `(role_id, client_seq)` |
| 取消行军 | `(role_id, client_seq)` |
| 到达/返程 | `march_id + version` |
| 战斗指令 | `(battle_id, role_id, client_seq)` |
| 战斗结束 | `battle_id` |
| 结果结算 | `event_id` |

### 8.3 失败语义

- `world` Mongo/Redis 不可用：启动失败；运行中关键写失败则返回可重试错误，不假装成功。
- `game` 预扣成功但 `world` 创建失败：`game` 解冻部队，客户端可用同 `client_seq` 重试。
- 战斗 checkpoint 失败：继续内存运行，记录告警；连续失败超过阈值则终止战斗并走补偿。
- outbox 投递失败：指数退避重试；超过上限进入死信并告警。
- 重复 `WorldEvent`：`game` 按 `event_id` 幂等，不重复发奖/扣兵。

## 9. 协议设计

### 9.1 客户端协议

| 协议 | 关键字段 |
| --- | --- |
| `MarchCreateReq` | `target_x`、`target_z`、`units[]`、`purpose`、`client_seq` |
| `MarchCreateAck` | `code`、`reason`、`march_id`、`depart_at_ms`、`arrive_at_ms`、`path[]` |
| `MarchCancelReq/Ack` | `march_id`、`client_seq` |
| `MarchListReq/Ack` | 我的活跃行军 |
| `MarchUpdateNotify` | `march_id`、`state`、`arrive_at_ms`、`version` |
| `BattleSnapshotNotify` | `battle_id`、`server_tick`、`server_time_ms`、双方单位、冷却、事件 |
| `BattleCastReq/Ack` | `battle_id`、`caster_id`、`skill_id`、`target_id`、`client_seq` |
| `BattleActionReq/Ack` | `battle_id`、`action`（撤退）、`client_seq` |
| `BattleEndNotify` | 胜负、幸存、损失、战利品摘要 |

约定：

- 所有 ID `int64`，时间 Unix 毫秒，`server_tick` 单调递增。
- 客户端请求带 `client_seq`，重试不重复生效。
- 快照带 `version`；旧 tick 包丢弃。
- 单帧大小限制；大体量快照分片/压缩。

### 9.2 内网协议

| 协议 | 用途 |
| --- | --- |
| `RegisterWorld` | game→world HMAC 握手，带 `game_id/server_id/ts/nonce/hmac` |
| `RegisterWorldAck` | 握手结果 |
| `WorldS2C` | 请求回包，`uid/msg_id/payload` |
| `WorldPush` | 在线推送，`role_ids/msg_id/payload` |
| `WorldEvent` | 可靠事件（战斗结果/返程/奖励） |
| `WorldEventAck` | game 幂等确认 |

拆分战斗服后新增，但客户端无感知：

| 协议 | 用途 |
| --- | --- |
| `RegisterBattle` | world→battle HMAC 握手 |
| `RegisterBattleAck` | 结果 |
| `BattleS2C` | 战斗请求回包 |
| `BattlePush` | 战斗快照/结束推送 |

## 10. 与现有服务的集成

### 10.1 game ↔ world

- 新增 `game/client/world/`，复用 `game/client.Pool`：
  - 连接即发 `RegisterWorld`。
  - `RequireAuth` 只选择已握手连接。
  - `WorldS2C` 回投 gate；`WorldPush` 按在线角色下发。
  - `WorldEvent` 交给 game 世界事件处理器，处理后回 `WorldEventAck`。
- `game/handler/world.go` 注册客户端世界协议，校验 `OnlineRole` 后组 `Transmit` 转发。
- `game/backends.go` 增加 world 连接池；`game.yaml` 增加 `worldServers`/`worldSecret`。

### 10.2 战斗结果结算

`WorldEvent{battle_result}` 内容包括：

- `event_id`、`battle_id`、`role_id`、`result`。
- 幸存部队、损失部队、资源变化、战利品。
- 占领/驻守变化、地块 `tile_id`。

`game` 处理：

1. 按 `event_id` 查重。
2. 更新角色部队、资源、奖励。
3. 在线推送 `BattleEndNotify`；离线写邮件/战报。
4. 回 `WorldEventAck`。

### 10.3 guild / mail / rank

- guild：世界只记录 `owner_guild_id`，领地权限由 guild 服务提供；世界通过事件通知领地变化，不直接改 guild 文档。
- mail：离线战报、离线奖励由 game 触发 mail 发送。
- rank：击杀/战力等排名由 game 在结算后上报 rank，world 不直接写 rank。

## 11. 容量与压测

### 11.1 容量假设

| 项 | 假设 |
| --- | --- |
| 在线 | 5,000 |
| 同时行军 | 2,000 |
| 活跃战斗 | 300 |
| 战斗 tick | 200ms |
| 单场单位 | 首期 ≤ 20/方 |
| 技能指令 | 峰值 500 条/秒 |
| 战斗快照 | 300 场 × 2 方 × 5 次/秒 ≈ 3,000 条/秒 |

### 11.2 压测场景

1. 2,000 行军同时到达同一 chunk。
2. 300 场持续战斗 + 手动技能刷指令。
3. 单场 20v20、技能/buff 密集。
4. 战斗 checkpoint 与 Mongo 延迟抖动。
5. world 重启恢复活跃行军 + 战斗。
6. 战斗 CPU 升高时地图视口与到达延迟。
7. outbox 堆积/重试/死信。
8. 客户端断线重连战斗快照。

### 11.3 观察指标

- `mgame_world_marches_active`
- `mgame_world_battles_active`
- `mgame_world_battle_tick_duration_seconds`
- `mgame_world_battle_command_queue_depth`
- `mgame_world_battle_snapshot_total`
- `mgame_world_battle_cast_rejected_total{reason}`
- `mgame_world_checkpoint_lag_seconds`
- `mgame_world_outbox_pending`

禁止 `role_id`/`battle_id`/`tile_id` 作为指标 label。

## 12. 独立战斗服拆分

### 12.1 首期结论

- 首期不拆战斗服。
- 战斗作为 `world` 内独立模块，有独立 worker、队列、tick 堆和持久化路径。
- 拆分前必须保持接口、协议、数据模型可替换。

### 12.2 拆分触发条件

满足任意 2 条启动拆分评估：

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

阈值需以压测结果校准，不能只看在线人数。

### 12.3 拆分迁移计划

#### 第 1 步：接口冻结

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

- `world/battle` 只通过接口暴露能力。
- chunk shard 不访问战斗内部字段，只持有 `battle_id`。
- 战斗不直接写 chunk 内存或 DB。

#### 第 2 步：本地/远程双实现

- `LocalBattleRuntime`：首期进程内实现。
- `RemoteBattleRuntime`：与 battle 服务通信，接口不变。
- 配置开关 `battle.mode=local|remote`。
- 客户端协议与 game 链路完全不变。

#### 第 3 步：拆出 battle 服务

- 新增 `battle/` 服务：
  - `RegisterBattle`、`BattleS2C`、`BattlePush`。
  - `net.Listen`、`net.RegisterSelf(ServiceBattle)`。
  - 独立 metrics 端口（建议 `9112`）。
- `world` 作为 battle 的 connector：
  - 按 `battle_id` 路由。
  - 战斗开始/指令/快照/结束全部带 `battle_id + version + server_tick`。
- 地图 chunk 仍由 `world` 持有；battle 只回结果，不直接改地块。

#### 第 4 步：状态迁移

- 只迁移新战斗到 battle 服务。
- `world` 内旧战斗 drain 完成或 checkpoint 后迁移，禁止热迁移未完成战斗。
- 迁移后 `world` 保留 `battle_id -> owner` 路由表。
- 旧战斗结束前，`world` 继续本地 tick 或转发到旧 owner。
- 回滚开关：切回 `LocalBattleRuntime`，已迁移战斗继续在 battle 服务 drain。

#### 第 5 步：扩容与验收

- battle 服务按 `battle_id` 分片扩容，注册到 etcd。
- 压测验收：
  - 2,000 活跃战斗。
  - 10Hz tick。
  - 战斗 tick p99 < 80ms。
  - 地图视口/行军 p99 不受影响。
  - 断线重连/重启恢复。
- 客户端协议、`game` 协议、地图协议不变。

## 13. 避坑清单

| 坑 | 规避 |
| --- | --- |
| 行军逐格 tick | 只存路径 + 到达时间，客户端插值 |
| 每条行军一个 goroutine/timer | 每 role shard 一个到达时间堆 |
| 每场战斗一个 goroutine | 每 battle shard 一个 tick 堆 |
| tick 内写 Mongo/Redis | checkpoint + outbox + 批量写 |
| 全局战斗锁 | `battle_id` 分片 + 单写者 |
| 跨 shard 同步嵌套调用 | 异步消息 + `event_id` 幂等 |
| 客户端权威位置/伤害/冷却 | 服务端计算，客户端只做预测表现 |
| 战斗直接改地块/角色文档 | 结果事件回 `world`/`game` 结算 |
| 单一 Redis 大 key | 按 `world_id`/`battle_id`/chunk 拆 key |
| string 技能/兵种 ID | `int64` + 生成 pb + typed enum |
| 通用 `LoadAll` 膨胀 | `worlddata.LoadAll` 独立加载 |
| 热更影响进行中战斗 | 战斗开始快照数据，P1 再评估安全热更 |
| 高基数指标 | 只按 reason/msg/kind 等低基数标签 |
| 只依赖客户端重试保证幂等 | 服务端 `client_seq`/`event_id` 幂等 |
| 战斗服拆分时改客户端协议 | 拆分只换运行时，协议保持兼容 |

## 14. 分阶段落地与验收

### Phase 0：数据与接口

- `units.xlsx`/`skills.xlsx`/`world.xlsx` 与 `worlddata.LoadAll`。
- `March/Battle/Unit/Skill` 模型与协议。
- `BattleRuntime/BattleSink` 接口。
- 验收：非法数据启动失败；协议可编解码；接口无跨包私有依赖。

### Phase 1：行军

- 创建/取消/到达/返程。
- A* worker、到达时间堆、持久化 worker、重启恢复。
- 验收：2,000 并发行军；重复 `client_seq` 幂等；重启恢复；目标不可用返程。

### Phase 2：实时战斗与手动技能

- battle shard、200ms tick、指令队列、技能校验、快照。
- 自动普攻 + 手动技能 + 撤退。
- 验收：300 场战斗；冷却/能量/射程/目标校验；断线重连最新快照；tick 内无 DB 写。

### Phase 3：结算与恢复

- 战斗结果 outbox、game 幂等结算、离线战报/邮件。
- 战斗 checkpoint、崩溃恢复、异常终止补偿。
- 验收：重复事件不重复发奖；checkpoint 恢复；outbox 重试/死信告警。

### Phase 4：拆分预演与扩容

- `RemoteBattleRuntime` + 本地/远程开关。
- battle 服务骨架、压测触发阈值、迁移演练。
- 验收：拆分开关可回滚；客户端与 game 协议不变；地图 p99 不受影响。

## 15. 待确认项

1. 单场单位上限、技能数量、战斗最长时长。
2. 手动技能是否需要施法前摇/打断/连招。
3. 是否需要战斗回放/观战；若需要，保留 tick 与指令日志的周期。
4. 行军途中拦截是否进入 P1；若进入，需要额外的路径相交/时间窗检测。
5. 增援上限与战斗排队规则。
6. 战斗结果是否直接邮件补发，还是仅在线推送 + 战报入口。
7. 拆独立战斗服的目标时间点和预算。

## 16. 实现状态对照（2026-12-16）

> 本节以当前代码为准；第 1-15 节记录设计目标与规划，不代表已全部落地。状态定义：`已实现`=主要能力可用；`部分实现`=已有基础代码但缺设计中关键能力；`未实现`=没有对应实现。

### 16.1 实现状态

| 设计内容 | 状态 | 代码对照 |
| --- | --- | --- |
| 网格路径 + 服务端到达时间，不逐格 tick | 已实现 | `world/service/march.go:29`、`:277`、`world/path/path.go` |
| 创建、取消、到达、返程、采集、增援、撤退 | 部分实现 | `world/service/march.go:133`、`:309`、`:409`、`:499`；撤退在 `world/service/battle.go:134`；增援未加入进行中战斗 |
| 状态机 `created/arriving/reinforcing` | 部分实现 | 状态常量存在，实际多数直接 `marching -> fighting/returning` |
| 四方向 A*、路径压缩、动态阻挡 | 部分实现 | `world/path/path.go`；A* 同步执行，无路径缓存，最大步数 512 |
| 每 role shard 到达时间最小堆 | 未实现 | 每 tick 全量扫描 `m.marches`，`world/service/march.go:277` |
| 持久化 worker、关键转换异步确认 | 未实现 | 多数操作在事件处理内同步 `SaveMarch`/`SaveTile` |
| 重启恢复 | 部分实现 | `world/service/manager.go:163` 加载活跃行军/战斗；无到达堆重建、无战斗 checkpoint/指令日志恢复 |
| 200ms 战斗 tick、自动普攻、技能、快照 | 部分实现 | `world/service/battle.go:168`、`:189`、`:246`、`:301`、`:608` |
| 每 battle shard 独立 tick 堆 | 未实现 | 单 ticker 遍历所有战斗，还持有全局锁 |
| tick 内不写 Mongo/Redis | 未实现 | 每 tick `SaveBattle`，`world/service/battle.go:218` |
| 10 tick checkpoint / 2 秒 checkpoint | 未实现 | 没有 checkpoint 机制，当前是逐 tick 全量保存 |
| 技能冷却、能量、目标、施法者校验 | 部分实现 | 有冷却、能量、目标、施法者校验；缺射程、控制状态、频率限制 |
| `client_seq` 战斗指令幂等 | 未实现 | `CastBattle` 保存了 `clientSeq` 但没有去重，`world/service/battle.go:99` |
| `client_tick`、施法前摇/打断 | 未实现 | `BattleCastReq` 没有 `client_tick` |
| 战斗快照断线重连 | 部分实现 | `Battles` 只返回 `BattleInfo`，没有恢复完整快照；`BattleSnapshot` 存在但未注册协议，`world/service/battle.go:567` |
| 战斗结果 outbox、game 幂等结算 | 部分实现 | `WorldEvent` outbox 可用；game 在线幂等结算可用，离线角色直接失败 |
| 战斗结束占领、守军损失、防守方结算 | 部分实现且有缺口 | `finishBattleLocked` 只在采集胜利时占点，`world/service/battle.go:380`；防守方驻军未更新；事件只发给攻击方，`:414` |
| 战斗中增援加入同侧 | 未实现 | 目标存在 `BattleID` 时创建直接拒绝，`world/service/march.go:82`；到达增援只写驻军 |
| 撤退下一 tick 生效 | 未实现 | `BattleAction` 立即结束战斗，`world/service/battle.go:134` |
| 战斗回放、指令日志、确定性随机 | 未实现 | 有 `seed` 字段但未用于随机；无指令日志/回放 |
| 数据表、模型与协议 | 部分实现 | `data/excel/{units,skills,world_objects}.xlsx`、`world/model/`、`proto/gate.proto`；部分字段和快照能力未补齐 |
| 离线战报/邮件、guild 领地、rank 结算 | 未实现 | game 对 `BATTLE` 事件当前直接返回，`game/service/world.go:182` |
| 独立战斗服拆分与迁移 | 未实现 | 无 `BattleRuntime`、无 battle 服务、无远程连接池 |
| 指标、压测与自动化测试 | 部分实现 | 有基础 world 指标和 `game/service/world_test.go`；`world/service/manager_test.go` 未覆盖行军/战斗 |

### 16.2 关键缺口

- 结算完整性：攻击/占领战斗胜利后不占点，防守方驻军不更新，防守方没有对应 `WorldEvent`。
- 分片与隔离：没有 battle shard、到达时间堆、path worker、persist worker；全局锁和单 ticker 是当前实现。
- 落库策略：战斗 tick 内同步写 Mongo，没有 checkpoint、dirty flush 和异常终止补偿。
- 指令可靠性：`client_seq` 未去重，缺 `client_tick`、射程、控制状态和每 tick 指令上限。
- 增援/撤退：增援不能加入进行中战斗；撤退立即结束，不是下一 tick 生效。
- 恢复与离线：无完整战斗快照恢复、离线战报/邮件、outbox 死信告警。
- 验证：缺少 2,000 并发行军、300 场活跃战斗、tick 内无 DB 写、重启恢复的压测。

### 16.3 代码落点

- 行军与战斗：`world/service/march.go`、`world/service/battle.go`、`world/service/notify.go`
- 路径与数据：`world/path/path.go`、`world/model/march.go`、`world/model/battle.go`
- outbox 与恢复：`world/service/outbox_runtime.go`、`world/service/manager.go`
- 协议与处理：`world/handler/march.go`、`world/handler/battle.go`、`proto/gate.proto`、`proto/inner.proto`
- game 集成：`game/service/world.go`、`game/handler/world.go`、`game/client/world/`
- 数据表：`data/excel/units.xlsx`、`data/excel/skills.xlsx`、`data/excel/world_objects.xlsx`

### 16.4 关联状态

大地图实现状态见 [SLG 大地图设计方案](SLG大地图设计方案.md) 第 16 节。
