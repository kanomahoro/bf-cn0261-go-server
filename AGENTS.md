# AGENTS.md — BubbleFighter CN0261 (cn-717) Go Server

OpenCode 会自动读取本文件。**新会话先读这里，再按下面的文档地图跳转**；不要把整个仓库重新猜一遍。
面向学习/研究，不用于商业运营；协议与数据库结构对齐 2015 国服 cn-717。

## 1. 先读什么

| 场景 | 文档 |
| --- | --- |
| 项目总览、11 个模式状态、端口、已知限制 | [`README.md`](README.md) |
| 文档索引与写作约定 | [`docs/README.md`](docs/README.md) |
| **并发、发送队列、复活、传送、结算、中继、断线清理** | [`docs/design.md`](docs/design.md) |
| 日志级别与 `[子系统]` 前缀 | [`docs/logging.md`](docs/logging.md) |
| `config/server.json` 每个字段 | [`docs/configuration.md`](docs/configuration.md) |
| 23 张表、迁移、结算落库 | [`docs/database.md`](docs/database.md) |
| 管理后台（默认关闭） | [`docs/admin.md`](docs/admin.md) |
| 安装 / 发布 / 历史交付 | [`docs/manual-install.md`](docs/manual-install.md)、[`docs/release.md`](docs/release.md)、[`docs/releases.md`](docs/releases.md) |
| 每个模式的现象、协议号、踩坑 | [`ZOMBIE.md`](ZOMBIE.md)、[`CAPTAIN.md`](CAPTAIN.md)、[`BOMB.md`](BOMB.md)、[`TUTORIAL.md`](TUTORIAL.md)、[`PIRATE.md`](PIRATE.md)、[`PVEBOSS.md`](PVEBOSS.md) |
| 每个版本改了什么、为什么 | [`CHANGELOG.md`](CHANGELOG.md)（最新在最上面，未发布段也是） |

模式 1/3/12/13/14/18 没有独立文档，规则在 README 的「模式一览」和 CHANGELOG 对应版本里。

## 2. 构建与验证

```bash
go build ./...
go vet ./...
go test ./...          # 仓库不带 *_test.go；本地临时测试验证后删掉，不要提交
go run ./cmd/bfserver --check-config   # 不连库，只校验配置与 6 个数据表
```

发布构建（顺序与 flag 不能改；Release 共五个资产，逐平台命令见 `docs/release.md` 第 2 步）：

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w" -o bfserver ./cmd/bfserver
```

运行需要 MariaDB 10.11、`config/*.pem`（`./gen-cert.sh`）和数据库基线（`database/migrate.sh`）。
没有登录器时用 `--create-account` / `--issue-ticket` 造号取票。端口：26100 游戏、26102 认证、
26104 中继、26110 管理后台（可选）。

## 3. 代码地图

| 路径 | 内容 |
| --- | --- |
| `cmd/bfserver/main.go` | 入口、参数、启动 4 个监听器、schema 校验、账号工具 |
| `internal/protocol/` | Lambda 加解密、字段编解码、各模式封包（S2C/C2S 都在这里） |
| `internal/net/` | `server.go` 游戏连接、`auth.go` 登录器 TLS、`relay.go` 对局中继 |
| `internal/game/` | 会话、广场、房间、回合、生命状态机、补给、各模式（`rooms.go` 最大） |
| `internal/store/` | MariaDB 持久化、结算事务、`schema_expected.go` 结构清单 |
| `internal/world/` | 地图 / 武器 / 防具 / 角色 / 复活 / 成长目录，含各模式图池 |
| `internal/admin/` | HTTP 管理后台 |
| `internal/features/` | 账号、票据、商店、角色、结算服务 |
| `config/`、`database/` | 默认配置与数据表；唯一数据库基线 + 导入脚本 |

## 4. 核心流程

```text
登录器 26102 取票 -> C3 到 26100 -> C102 初始化 -> 广场
-> C402 建房 / C403 进房 -> C505 准备
-> 房主 C503 enterGame -> 广播设置/座位/S510 + relay key
-> 各端 C701 -> S702 everybody-loaded + S703 倒计时 4s -> startRound
-> 生命/踢击/复活事件 + 计分 -> 比分 40 / 时间到 / 模式目标
-> finishRound -> 同一事务写三张结果表 -> S729 -> S705/S732 -> S733 -> 回房
```

关键位置：总分发 `internal/game/server.go` 的 `Handle`；进图 `rooms.go:enterGame`；
倒计时 `rooms.go:handleMapLoaded/startRound`；结算 `rooms.go:finishRound`；落库
`internal/store/store.go:SaveResult`。教程、海盗、PVE 的专属闸门在 `switch` **之前**。

## 5. 不能破坏的约束

- **发送永不阻塞**：`Session.Send` / relay `send` 只编码入队，每连接一个 writer goroutine；
  8 MiB / 8192 帧上限只断开该连接。改转发逻辑前读 `docs/design.md` 的「发送队列与背压」。
- **断线顺序**：先置 `session.closing`，再 `leavePlaza` / `leaveRoom`，最后摘 `s.online`；
  新的「放回广场」路径必须走 `enterPlaza`。
- **单频道**：只运行 `60/0`；第二频道请求回失败，不重连。
- **座位**：普通模式 12 座，海盗 101 / 僵尸 BOSS 16 是 4 座；击杀上限是服务端 `matchScoreLimit = 40`。
- **结算**：先归一化基值再夹紧（经验末级 4500、Lucci 1000 万）；三张结果表 + 经验 + 金币同一事务；
  失败重试 3 次后取消回合。
- **数据库**：启动只比对表结构；`CHECK` 不在比对范围（例如 `chk_game_result_players_slot CHECK (slot < 12)`），
  老库放宽约束必须手工 `ALTER`。
- **中继**：按 key + 源 IP 绑定，一个预约一条连接；`relay.advertisedAddress` 必须是客户端可达的公网 IP。

## 6. 协议约定

- 包号一律以**我们的客户端 cn-717** 为准。只信 `profiles/cn-717` 的 verified 表；cn-774 / tw-454 同号可能不同义。
- 统一写 `C2S` / `S2C`；同一号双向时显式写方向。`S729` 是计分板，`S711` 是道具包，别混。
- 客户端对局内 peer 帧有**两条入口**：中继连接和游戏连接。参考实现是 `round_feed_passthrough`
  （≥ `0x8000` 未认领帧两条都透传）。Go 版中继按 ≥ `0x8000` 全量转发（`32840`/`32904`/`32857`
  例外），游戏连接的房主 NPC 帧由 `forwardHostPeerFrame` 兜底（海盗 101 的天使救援图 +
  狙击 12 的 `rel_pirate02_frontal`）；`32857` 两条都不转（房主本地展开）。
- 服务端不算伤害，只校验客户端上报的击倒/泡封/救援/踢击并计分；这是 2015 原版行为，不是遗漏。

## 7. 调试入口

1. `config/server.json` 的 `logging.level` 改 `debug`，日志在 `Logs/Server.log`（5 MB × 3）。
2. 常用 grep：`\[Round\]`、`\[Relay\] registration timeout`、`game result packet rejected`、
   `\[Session\] handle failure`、`\[Round\] host peer frame forwarded`、`\[Zombie\]`、`\[PveBoss\]`。
3. `[Round] cancelled` 会带调用点 `caller`；`settlement clamped` 带经验/金币前后值。
4. 管理后台默认关闭；开启需自填 token（≥16 字符），只绑 `127.0.0.1`。
5. 无登录器测试：`--create-account`、`--issue-ticket`；`--check-config` 不连库。

## 8. 文档与提交约定

- 改功能时**三处一起改**：README 模式表、CHANGELOG（未发布段或对应版本）、对应 `<MODE>.md`。
- 修 bug 一律进 CHANGELOG：写「现象 / 根因 / 证据 / 改动 / 影响」，不要只写「修好了」。
- 出号时才改版本号：`cmd/bfserver/main.go` 的 `Version`、README badge/正文、
  `tools/bfserver-install.sh` 的 `VERSION`，以及 `docs/release.md` 的「当前已出到」和
  `docs/releases.md` 的版本表/新版本章节；清单以 `docs/release.md` 第 1 步为准。
- 提交前跑 `go build ./...` 与 `go vet ./...`；没有明确要求**不要 push**。
- 仓库不收录 `*_test.go`（`.gitignore`），临时测试验证完删掉。

## 9. 当前版本状态（2026-11）

版本 **v1.3.0**（2026-11-29 发布），`CHANGELOG.md` 顶部「v1.3.0」段有六条：

1. 教程关卡内复活（prologue 客户端自选 `index=1`，编号关卡服务端回 `marker 11`）。
2. 海盗营救公主 / 皮蛋小屋的 NPC 同步：游戏连接上的 AI / 固定刷怪器帧现在也会透传；
   `32857` 不再从中继转发。2026-11-28 双人局 6 张图真机通过。
3. 狙击海盗船正面突破（`rel_pirate02_frontal`）的 NPC 同步：开局 16 个 `32892` 创建帧走
   游戏连接，已纳入 `SniperAiRound` 的兜底；2026-11-29 双人局真机通过，NPC 移动/攻击/HUD 正常。
4. 狙击 NPC 泡封玩家后的爆裂计分：`BattleLife.npcFeed` 只在这张图打开，允许 `32801` 把
   `active → bubbled`，NPC 的 life/kick 帧只转发不计分；NPC 的 `32903/32807` 救出玩家时
   也要清回 `active`，否则该玩家之后爆裂会被判成 `actorState=bubbled`。玩家爆裂仍按
   `KickConfirmed` 计分。2026-11-29 双人局三项真机通过（含自我脱出、同队营救后再泡封），
   PVE 16 回归无异常；普通狙击图和其它模式不变。
5. 竞技自雷泡封后踢爆计分：`BattleLife.selfDamage` 只在普通两队且保留泡封—营救阶段的
   `1/3/12/19/20` 打开，接受 `victim == actor` 的 `32787/32788`，只改状态、不给投掷者
   加 `BubbleCount/PangCount`；敌人随后的 `KickConfirmed` 正常 +1。`13/14/18` 无泡封阶段，
   `8/101/16` 保持拒绝。2026-11-29 `mode 1` 日志复现 4 次；同日双人局真机通过
   （模式 1/3 自雷 → 敌人踢爆 +1，模式 12/20 自雷 → 踢爆正常，8/13/14/16/18/101 回归
   无异常），临时单测通过。
6. 道具战炮塔泡封后踢爆计分：`npcFeed` 增加 `mode 3`；炮塔以非座位 actor（`1000008` /
   `1100016`）上报 `32787`，复用 `applyNpcFeed` 只把受害者置成 `bubbled`、不计分，随后
   玩家踢爆按原路径 +1。`specialKickScores` 不改（日志里 `32795 special=false`）。只影响
   道具战，狙击/海盗/PVE 不变。2026-11-29 第二局 `mode 3` 日志复现 2 次；同日双人局真机
   通过（炮塔泡封 → 敌人踢爆 +1、炮塔泡封 → 队友救出 → 后续计分正常），临时单测通过。

## 10. 常见坑

| 现象 | 先查 |
| --- | --- |
| 能登录、进对局转圈 / 位置不同步 | 26104 是否放行，`relay.advertisedAddress` 是否公网 IP，搜 `registration timeout` |
| 打完没有结算界面 | 搜 `game result packet rejected` / `settlement failed`；老库 `slot < 12` 约束是否放宽 |
| 启动报 `database structure does not match this build` | 库结构与二进制不一致；按报错补结构或 `migrate.sh --force`（先备份） |
| 广场留下幽灵座位 | 断线顺序：`closing` 是否先置，是否所有回流都走 `enterPlaza` |
| 某模式包被错误处理器接走 | 教程 / 海盗 / PVE 闸门必须在 `switch` 之前；看 `[Session] handle failure` |
| 只有天使救援图 / 狙击正面突破的 NPC 不动、不同步，或 NPC 泡封后爆裂不计分 | 游戏连接 gpp 帧是否透传；`32857` 是否被误转发；`32801` 是否进入 `bubbled`；见 `PIRATE.md` §3.2、`docs/design.md` 的「NPC / 装置泡封与计分」 |
| 自雷或道具战炮塔泡封后，敌人踢爆不计分 | 搜 `peer life ... accepted=false` / `peer kick kind=2 accepted=false`；确认该模式 `BattleLife.selfDamage` / `npcFeed` 是否覆盖；`32801` 是否把 `active` 置成 `bubbled`；见 `docs/design.md` 的「自伤泡封与计分」「NPC / 装置泡封与计分」 |
