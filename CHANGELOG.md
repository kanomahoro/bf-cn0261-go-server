# Changelog

## v1.3.0（2026-11-29 发布）

### 竞技：自雷泡封后敌人踢爆不计分

现象：普通竞技（`mode 1`）里，玩家用手雷把自己炸成泡泡，再由敌人踢爆，踢爆者不加分；
玩家泡玩家、敌人泡玩家都正常。

日志证据（`Server.log`，2026-11-29，room 1，mode 1，1v1，同一局复现 4 次）：

```text
15:31:13.272 relay packet rejected session=2 id=32788
             error="life event was not sent by its authenticated reporter"
             hex=e0c81000e0c81000...        # victim=actor=1100000（自己）
15:31:13.273 relay packet rejected session=2 id=32787
             error="life event was not sent by its authenticated reporter"
15:31:14.838 peer life slot=1 id=32801 accepted=false
             victim=1100000 victimState=active
15:31:18.990 peer kick slot=0 kind=0 accepted=false victimState=active
15:31:19.054 peer kick slot=1 kind=2 accepted=false succeeded=true special=false
```

根因是状态机：`handlePeerLife` 一直把 `allowSelfDamage` 传成 `false`，`Apply` 在
“victim == actor 且未允许自伤”时直接返回“不是认证报告者”的错误，`32788/32787` 都被丢掉。
自伤没有把座位推进 `stunned/bubbled`，`32801` 随后也因 `victimState=active` 被拒；
敌人的 `KickStart/KickTry/KickConfirmed` 全部要求 `victim.state == bubbled`，所以整条计分链为空。
客户端泡泡和死亡表现正常，只是服务端状态没跟上。

改动：

- `BattleLife` 新增回合级 `selfDamage`，由 `bindLife` 按模式置位；`Apply` 不再接收每次调用的
  `allowSelfDamage` 参数。
- `selfDamage` 只在**普通两队且保留泡封—营救阶段**的模式打开：`1/3/12/19/20`。
  `13/14/18` 没有泡封阶段，`8/101/16` 不是这个回合族，保持拒绝。
- 自伤只改状态：`BubbleCount` 和 `PangCount` 都不加（直接死亡分支原本就有 `!selfDamage`，
  泡封计数补上同样的保护，单座模式即使以后接入也不会给自己加分）。
- 自伤之后的 `32801`、敌人 `KickStart/KickTry/KickConfirmed` 走原有路径，踢爆者 +1 Pang。

影响：只改变 `1/3/12/19/20` 中 `victim == actor` 的 `32787/32788`；其余事件、其余模式完全不变。
2026-11-29 双人局真机通过：模式 1 自雷泡封 → 敌人踢爆 +1；模式 3 自雷泡封 → 敌人踢爆 +1；
模式 12/20 自雷 → 踢爆正常；旧模式 8/13/14/16/18/101 回归无异常。
临时单测覆盖“自伤 → 敌人踢爆 +1”和“关闭时仍拒绝”通过。

### 道具战：炮塔泡封玩家后踢爆不计分

现象：道具战（`mode 3`）里，玩家被敌人放下的炮塔泡封，再由敌人踢爆，踢爆者不加分；
HUD 两边都显示泡封来源是 `npc_torrect`（炮塔）。玩家互相泡封正常。

日志证据（`Server.item.log`，第二局，room 1，mode 3，1v1，同一局复现 2 次）：

```text
15:52:06.261 relay packet rejected session=2 id=32787
             error="life event object was not initialized by this round"
             hex=e0c8100048420f00...        # victim=1100000，actor=1000008（炮塔）
15:52:07.544 peer life slot=1 id=32801 accepted=false victimState=active
15:52:08.911 peer kick slot=1 kind=2 accepted=false succeeded=true special=false
15:53:03.511 relay packet rejected session=1 id=32787
             hex=40420f00f0c81000...        # victim=1000000，actor=1100016（炮塔）
```

炮塔是客户端持有的装置，不是服务端座位；受害者本人上报 `32787`，actor 是炮塔对象
（`1000008` / `1100016`，落在玩家对象分区内、但不是绑定座位），因此 `find(actor)` 失败。
`BattleLife.npcFeed` 原来只对狙击 AI 图打开，道具战没有这个分支，`Apply` 返回
“life event object was not initialized”，座位仍是 `active`；随后的 `32801` 和踢爆链全部被拒。
炮塔主人客户端另发的 `C710 gcpGameUpdateScore` 命名的还是炮塔对象，不含主人座位，不能用来补分。

改动：

- `bindLife` 让 `npcFeed` 同时覆盖道具战：`sniperAiSetting(...) || mode == itemModeID`。
- 复用已有的 `applyNpcFeed`：非座位 actor 的 `32787` 只把受害者置成 `bubbled`（或直接死亡），
  不计分；`32801` 随后正常标记 `bubbleSettled`；NPC/装置救出玩家时清回 `active`。
- 踢爆仍按玩家自己的 `KickTry → KickConfirmed` 计分；炮塔和炮塔主人都不会得到泡封分。
- `specialKickScores` 不动：两次日志里的 `32795` 都是 `special=false`。

影响：只对 `mode 3` 生效；狙击 AI 图、海盗 101、PVE 16 和其它模式的 `npcFeed`/`npcRounds`
路径不变。2026-11-29 双人局真机通过：炮塔泡封 → 敌人踢爆 +1；炮塔泡封 → 队友救出 →
后续计分正常。临时单测覆盖“炮塔 actor → 玩家泡泡 → 敌人踢爆 +1”和“未开 `npcFeed` 时仍拒绝”通过。

### 狙击：NPC 泡封玩家后的爆裂计分

现象：`rel_pirate02_frontal` 双人局里，玩家被 NPC 泡封后，再由另一名玩家射爆/踢爆，爆裂者
不计分；普通玩家互相泡封再爆裂是正常的。

日志证据（`Server.1.log`，room 1，mode 12）：

```text
00:02:43.239 inbound id=32801
00:02:43.240 peer life slot=0 id=32801 kind=6 accepted=false
             victim=1000000 victimState=active actor=0
00:02:47.257 peer kick slot=0 kind=2 accepted=false
             victim=1000000 actor=1100000 victimState=active
             succeeded=true special=true room=1
```

`32801` 是 `gppLockInto`（进入泡泡锁定），客户端对 NPC 泡玩家只发这一条；服务端的
`LifeBubbleSettled` 分支只接受已经 `bubbled` 的玩家，`active → bubbled` 被丢掉。随后玩家
射爆时，`ApplyKick` 看到受害者仍是 `active`，`KickConfirmed special=true` 被拒，所以不计分。

作为对照，同一份日志里玩家泡玩家的链路是正常的：

```text
00:05:50.137 peer life slot=1 id=32787 kind=0 accepted=true
             victim=1100000 victimState=bubbled actor=1000000
00:05:55.822 peer kick slot=1 kind=2 accepted=true
             victim=1100000 actor=1000000 victimState=kicked special=true
```

根因是状态机，不是计分公式：NPC 泡封没有把座位置成 `bubbled`。

第二处状态缺口是 **NPC 救出玩家**。第一次爆裂正常，第二次开始不计分，`Server.log` 里爆裂者
自己仍是 `bubbled`：

```text
00:39:32.807 peer life slot=1 id=32787 kind=0 accepted=true
             victim=1100000 victimState=bubbled actor=1000021
00:39:37.725 peer life slot=0 id=32793 kind=1 accepted=false
             victim=1100000 actor=1000198
00:39:37.757 peer life slot=1 id=32903 kind=2 accepted=false
             victim=1100000 actor=1000198
00:39:37.758 peer life slot=1 id=32807 kind=3 accepted=false
             victim=1100000 actor=1000198
00:40:01.289 peer kick slot=0 kind=2 accepted=false
             victim=1000000 actor=1100000
             victimState=bubbled actorState=bubbled
             succeeded=true special=true
```

客户端已经通过 `32903 gppPopOut` / `32807 gppRescue` 把 slot 1 救出，但服务端的
`applyNpcFeed` 只处理 `LifeKnocked`，没有清掉 bubble。之后 slot 1 作为爆裂者时
`actorState=bubbled`，`ApplyKick` 要求 actor 是 `active`，所以所有 `KickConfirmed` 都被拒。

改动：

- `BattleLife` 新增 `npcFeed`，只在狙击 `rel_pirate02_frontal` 打开；它和 `npcRounds` 分开，
  因为后者会给海盗/PVE 的 NPC 击杀计分，而这张图不应该。
- `32801 gppLockInto` 在 `npcFeed` 回合里允许 `active/stunned → bubbled`，并照常标记
  `bubbleSettled`；普通模式仍要求先有 `32787`。
- NPC 作为 actor 的 `32787` 只移动玩家状态（泡泡/直接死亡），不计任何分；
  NPC 作为 victim 的 life/kick 帧返回“未计分但可转发”，不再在游戏连接路径上提前丢弃。
- `applyNpcFeed` 对 NPC 的 `32903 gppPopOut` / `32807 gppRescue` 做 `bubbled → active`，
  清除 `bubbleSettled` / 临时状态，**不给 NPC 或任何座位加营救分**；这样被救出的玩家之后
  作为爆裂者仍是 `active`。
- `ApplyKick` 对 NPC victim/actor 走 `npcForward`：只转发，不增加 Pang；玩家爆裂玩家仍走
  原有 `KickConfirmed` 路径计分。

设计判断：**玩家击杀 NPC 不计分**。Fantasy 的 `CreditKill`/`CreditAction` 只认
`ScoreMember`/`LifeActor` 的玩家座位或服务端 Bot；客户端侧 AI NPC 不是计分对象。
`RoundFlow.Life` 的 `Bubbled` 对 NPC 攻击者仍会执行 `actor.Life.Bubble()`，但
`CreditAction` 的 reporter 为 `null`，所以只改状态不加分；玩家再爆裂时 `CreditKill` 给
爆裂者计分。若把狙击也设成 `npcRounds`，玩家刷 NPC 就能刷到 40 分，和这张 PvP 图的设计冲突。

影响：`npcFeed` 只在 `mode 12 + rel_pirate02_frontal` 生效；普通狙击图、海盗 6 张图、
PVE 16 和其他模式（1/3/8/13/14/18/19/20）不变。验证：`go build` / `go vet` / 临时单测覆盖
「NPC 泡封 → NPC 救出 → 玩家再爆裂」通过。

**2026-11-29 双人真机验收（2 局）**：

1. NPC 泡封 → 玩家爆裂：+1
2. NPC 泡封 → 自我脱出 → 再被 NPC 泡封 → 玩家爆裂：+1
3. NPC 泡封 → 被同队玩家营救 → 再被泡封 → 对面玩家爆裂：+1

两局比分 `0:3` / `0:1`，对应 4 次 `kind=2 actor=1100000 accepted=true`；所有
`kind=2 accepted=false` 的 actor 都是 `1000xxx` 的 NPC，没有出现玩家 `actor=1100000`
却失败的情况。PVE 16 回归一局无异常；`C710/C2023` 仍未消费，作为后续独立项。

### 狙击：海盗船正面突破的 NPC 同步

现象：`rel_pirate02_frontal`（海盗船正面突破，狙击 12）双人局里，双方都能看到红蓝两边的
NPC，但非房主一侧的 NPC 不移动、不攻击，攻击敌对 NPC 没有反应，右上角也没有 NPC 相互击杀
记录；房主一侧正常，玩家仍会被敌对 NPC 泡封和击爆。

根因：这张图是狙击模式唯一带 `AIScriptFileName` 的地图（`rel_pirate02_frontal_sniper.ini`），
`_sniper.ini` 里有 16 个 `CHR_SPAWNER`（pirate/navy gatekeeper 与普通兵）。开局时房主在
**游戏连接**上发出这 16 个 `32892 gppCreateAIObject`，而上一版的海盗兜底只认
`room.PirateRound()`，这 16 帧全部落到 `unhandled packet`；非房主只有自己地图里的静态 NPC，
后续中继转发来的 `32891/32893` 移动帧指向它从未创建的对象 ID，所以 NPC 不动、攻击无效、
HUD 也没有击杀记录。

证据（2026-11-28 `Server.log`，room 1，mode 12）：

- 23:15:18.747–.752：session 1（房主）游戏连接连续 16 条 `inbound id=32892`，每条紧跟
  `unhandled packet id=32892`；与 `_sniper.ini` 的 `CHR_SPAWNER_COUNT=16` 完全对应
- 23:15:21 起：`32891` / `32893` 等移动帧全部在 `[Relay] inbound`，中继本来就在转发
- 23:15:23.763：`[Round] started mode=12`，即 16 个创建帧发生在开局前的加载/倒计时阶段

改动：

- 新增 `Room.SniperAiRound()`：`mode == 12` 且当前地图是 `rel_pirate02_frontal`
- `server.go` 的游戏连接兜底从 `room.PirateRound()` 扩展到
  `room.PirateRound() || room.SniperAiRound()`，仍只认房主、只转发未认领的 `>= 0x8000`、
  排除 `32857/32904/32840`，并保留 `StartedReport()` 以覆盖加载/倒计时
- `forwardPiratePeerFrame` 改名为中性的 `forwardHostPeerFrame`，日志改为
  `[Round] host peer frame forwarded`；转发策略不变（优先中继、无中继回退游戏连接、不回发送者）

影响：游戏侧透传只多覆盖 `mode 12` 的 `rel_pirate02_frontal`；普通狙击图、海盗 6 张图和其他
模式（1/3/8/13/14/18/19/20）不变。本次日志没有 `32920`/`32841`/`32852-32862`，所以不动
`npcRounds` 和血量处理。验证：`go build` / `go vet` / 临时单测通过；**2026-11-29 双人真机通过**：
`Server.1.log` 23:59:38.649 起开局前 16 条 `32892` 全部记录为
`[Round] host peer frame forwarded ... viaRelay=1`，23:59:43.693 正常开局；随后
`Server.log` 的下一局也正常。非房主 NPC 移动、攻击与 HUD 击杀记录均恢复。

### 海盗：营救公主 / 皮蛋小屋的 NPC 同步

现象：`npc_pirate03_prison01-03`（营救公主）和 `npc_village08_daohouse01-03`（皮蛋小屋）
双人局里，房主正常，队友看到的 NPC 缺失、不移动，或血量/泡封/救援状态对不上；其他海盗图正常。

根因：这两组是仅有的带 `AIScriptFileName` 的海盗图（`rel_pirate03_prison_horde.ini`、
`rel_village08_daohouse_horde.ini`）。固定 `CHR_SPAWNER`（guardian / angel）和 AI 脚本的 gpp 帧走
**游戏连接**，而参考实现的 `round_feed_passthrough` 对游戏连接和中继连接都透传；Go 版只做了中继那一半，
游戏连接上的 `32841`、`32842-32849`、`32852/32853`、`32865`、`32862`、`32892`、`32920` 等帧
被 `unhandled packet` 或海盗分支丢弃，队友自然收不到。

改动：

- `handlePiratePacket` 对 `32862/32866/32873/32892/32920` 补游戏连接转发；
- `server.go` 对海盗房主未认领的 `>= 0x8000` 帧做兜底透传（排除 `32857/32904/32840`），
  覆盖 AI 脚本的 ini、固定刷怪器、mob 动作与 mob 救援帧；
- 新增 `forwardHostPeerFrame`：优先中继、没有中继连接时回退游戏连接，只发其他座位，不回发送者；
- `relayForwardable` 不再转发 `32857`：房主本地队列已经展开刷怪组，中继再发会让每只怪出现两次；
- 只认房主上报；非房主的 NPC 帧忽略。

模式隔离：游戏侧透传只在 `mode 101` 生效；老模式（1/3/8/12/13/14/18/19/20）一行未改。`32857` 的
中继例外只影响 NPC 回合，僵尸 BOSS 战（16）同样是房主本地展开，属于对齐参考实现。验证：
`go build` / `go vet` / 临时单测通过；**2026-11-28 双人局真机通过**，营救公主与皮蛋小屋两个系列
共 6 张图（`npc_pirate03_prison01-03`、`npc_village08_daohouse01-03`）NPC 出现、移动、血量与
泡封/救援状态均同步正常。

### 教程模式：关卡内死亡可以复活了

教程不自建房间，`handleRespawn` 第一道判断就是 `if session.room == nil { return nil }`，所以关卡里的
死亡请求全被静默丢弃（包号被 `switch` 认领，连 `unhandled packet` 都不打）。真机表现：
**prologue 能复活，编号关卡躺地上起不来**。

日志抓到客户端有两条死亡链路，都要在教程态里自己回答：

- **prologue（mode 103）**：`C713` 死亡报告（`actor` + 死亡时长 7000ms）→ 7 秒后客户端**自己**发
  `C704`（`index=1`），不问服务器
- **编号关卡（mode 15）**：`C713` → 7 秒后发 `C705 gcpRequestRespawnIdx` 要重生点 → 服务端回
  `S708`（`actor` + `marker 11` + 请求标志 1）→ 客户端 33 ms 后回 `C704`（`index=11`）

改动：`server.go` 在 `switch` 之前加一道教程闸门（与 14/16/710 同一位置），`tutorial.go` 新增
`handleTutorialRespawn`，`704 → S707` 原样回显、`705 → S708` 给起始点；只在 `tutorialStagePlaying`
时认领，其余会话照旧走房间路径。不绑定 `BattleLife`、不加定时器、不动计分。

要点：`C705` 不在 `ReadRespawnRequest` 接受的四号里（713/704/32904/32925），所以在教程侧按
「两个 u32」单独解；`marker 11` 是 `block*10 + point` 编码里第 1 块的第 1 个点，也是房间
「无队伍座位」的既有回落值。真机 2026-11-24 验证：prologue 原地复活（客户端自选 `index=1`），
编号关卡回到起始点——两条都按客户端原生语义走，未做统一。

## v1.2.0（2026-11-19 发布）

### 普通模式扩到十二座（含比分上限 40、僵尸结算、数据库约束）

2014 年 Nexon 把游戏强行扩到 12 人，但地图描述数据（MapMeta 的 `MaxUser`）没跟着改，那些
8/6/4 只是没更新的旧描述；客户端本身就是十二人的版本。本次按客户端真实能力放开：

- **容量**：普通模式 **12 座**（竞技 1 / 道具 3 / 僵尸 8 / 狙击 12 / 热血个人 13 / 热血团队 14 /
  热血狙击 18 / 爆破 19 / 队长战 20），**海盗（101）与僵尸 BOSS 战（16）保持 4 座**——后者是
  这两个 NPC 模式自身的设计，不是过期数据。建房时由 `roomSeatLimit` 一处决定
- **`protocol.PlayerSlots` 8 → 12**：座位数组、`closed` 表、relay 每房连接数与扇出、
  `pingMembers`、结算行数全部随之派生；新增 `PlayerObjectLimit`（`1000000 + 12×100000`）
  统一表达「玩家对象区间的右边界」
- **四处 `>= 1800000` 硬上限改掉**（不改则 9~12 号座一上报就 `ErrInvalidPacket` → 断线）：
  C16 回血、C14 生命重置、S5 防御种子、S6 取消位图
- **协议里的 `>= 8` 换成 `PlayerSlots`**：C32777 命中目标、C32776/C32923 爆炸目标、
  C32811 近战来源、C32840 延迟探针、C32920 生命点、复活请求（C713/C32904）
- **开关座位（C509）** 的边界从 0..7 变成 0..11；海盗/僵尸BOSS 仍只能关 0..3
- 出生点每队仍然 8 个（MapMeta 的 `TeamSpawnCount`），6v6 够用；对象号不冲突（盒子 0x62000000、
  道具 0x63000000）。（旧结论「`RoomStagePosition.ini` 有 red01..red16」在现有 client-data 归档与
  Fantasy 参考实现里都找不到该文件，无法复核，待重新取证——出生点的实际依据只有 `TeamSpawnCount`）
- **数据库**：`game_result_players` 的 `chk_game_result_players_slot` 从 `slot < 8` 放宽到
  **`slot < 12`**。不改的话，9 号及以后的座位一结算就违约 → 整笔事务回滚（经验/金币/战绩
  全部不入库）→ 服务端重试 3 次后 `cancelRound`，玩家没有结算画面
  ——注意 8 人局也可能坐到 9 号：房主离场腾空低号位后，补位的人会落到高号位。
  **老库需要手动执行**（启动只比对表/列结构，不会自动发现 CHECK 变了）：
  ```sql
  ALTER TABLE game_result_players
    DROP CONSTRAINT chk_game_result_players_slot,
    ADD CONSTRAINT chk_game_result_players_slot CHECK (slot < 12);
  ```
  （MariaDB 用 `DROP CONSTRAINT`；只支持 10.2.22+。或用 `database/migrate.sh --force` 重建，
  但会清库）
- **比分上限 20 → 40**：以前服务端把客户端建房时写的 `Values128[0]`（MapMeta 的
  `DeathMatchKillLimit`，全表 20）原样回显，靠它结束对局。十二人房里 40 个队内泡封才够把一局
  拉开，所以现在**击杀上限是服务端自己的规则**（`matchScoreLimit = 40`，见
  `internal/game/channels.go`）：队员总泡封到 40 结束，个人热血（13）按单座自己的计数到 40
  结束；海盗（101）与僵尸BOSS（16）仍不带击杀上限。**建房/改设置时客户端发来的 20 会被覆盖**，
  时间上限、地图与其它规则字一律不动
- **僵尸局不再被击杀上限提前结算**：以前人类侧的泡封总数到上限（原先 20）就会把一局僵尸打进
  结算，而且僵尸是 team 14、不参与队分，所以它只会变成「人类提前胜」。现在结束只认模式自己的
  四条：王倒下 / 王离房 / 全员转化 / 180 秒到（队分仍照常统计下发，只作展示）。两处判定
  （生命事件、踢击事件）都加了 `!room.ZombieRound()`
- **已知未做**：个人热血（13）的出生点只有第一块 8 个点，12 人必然复用
- **待真机确认**：S110 会发 12 条座位记录（客户端等待室能否画出 12 格）、C509 的 slot
  客户端能不能发到 8 以上

### 广场里换装备其他人也能立刻看到

`internal/game/plaza.go` 的 `updatePlazaPresence` 有两个叠在一起的毛病：

- **写回丢失**：`Plaza.Members` 是 `[16]plazaMember` 值数组，原代码用 `for _, member := range`
  遍历，改的是循环副本，目录里的缓存**根本没更新**——连之后新进广场的人也从 `snapshot()`
  读到旧外观
- **不广播**：广场靠 `S503 gspRoomSlot` 播报成员外观（进广场时就是这么发的），这个函数却一个包
  都不发，所以广场里已经在的其他人永远停在旧形象上，只有换装备的人自己（收到 S801/S805）变了

现在按索引写回成员行，并**在释放目录锁之后**给同广场其他成员广播该座位的 S503（`Team: 1`，与
进场名单一致，并排除自己）——持锁广播会与 `broadcastTargets` 的同一把锁死锁。

现象修复：在广场切换装备后，其他人立刻看到新外观，不再需要退出广场再进。房间内换装备本来就
是好的（`Room.SetProfile` + 座位卡重播），不受影响。

### 爆破：中继宽限对齐到 60 秒

`bombRelayGraceWait` 由 **20 秒 → 60 秒**。

爆破小局切换时，客户端在切场景的一瞬（实测切场景后 49 ms）就拆掉 relay，要等地图加载完才用同一个
key 重新注册。原来的 20 秒把「场景重载 + 地图加载 + 重连注册」全压在一个偏紧的窗口里：慢盘/
机器繁忙时加载超过 20 秒，座位会被释放，队员这一小局直接掉线。

现在与中继自己的注册窗口（`internal/net.relayRegistrationTimeout = 60 s`，原版实测值）对齐：
同一个等待从服务端另一侧看就是 60 秒。代价只是真掉线的人多占 25 秒座位（爆破本来要人齐才能继续），
远小于加载闸的 90 秒（`loadingTimeout`）。

### 一键安装脚本：更新安装修复

v1.1.0 发布后测出的两个安装器问题，只改 `tools/bfserver-install.sh`，不动服务端代码与版本号。

- **重跑脚本不再必失败**：旧流程第 6 步直接调 `migrate.sh`（不带 `--force`），而 v1.1.0 的
  `migrate.sh` 对非空库是拒绝的——老用户重跑“更新”会在换完二进制、清完配置之后死在这里，
  留下半装的现场。现在先判库：空库 → 导入基线；已是本版基线（23 表齐全）→ 跳过导入、数据保留；
  旧结构 → **在动任何文件之前**停下并说明原因
- **新增 `--rebuild-db`**：确认重建时先用 `mysqldump` 备份到 `/opt/bf-backup-<库名>-<时间>.sql.gz`
  （备份为空或失败就不往下走），再 `migrate.sh --force` 重建
- **更新不再抹掉手改过的配置**：不再 `rm -rf config/`——旧目录整份备份到 `config.bak.<时间>/`，
  `server.json` 与证书沿用（`network`/`relay`/`authentication`/`logging` 只补缺失字段，端口与日志级别
  保持用户设置），只覆盖 `config/game_*.json`、`progression.json` 这类随版本走的文件；证书已存在就不再重签
- **执行顺序**：数据库确认无误后才换二进制、动配置；旧二进制留一份 `bfserver.prev` 方便回退
- **修掉一个 locale 陷阱**：表集合比对用 `LC_ALL=C comm`，否则 UTF-8 locale 下会报
  `comm: file 1 is not in sorted order`
- 文档：README 的一键安装段与 `docs/manual-install.md` 补上更新/重建行为（`--rebuild-db`）

同一轮的其余修补（仍然是只改脚本）：

- **`--uninstall --dry-run` 不再真删**：卸载分支以前根本不看 `DRY_RUN`，想先看看会删什么，
  结果直接把安装删了；现在只列计划
- **`--help` 在 `curl … | bash -s -- --help` 下不再崩**：帮助文本从 `$0` 抠改成了内嵌 `usage()`
  （管道执行时 `$0` 是 `bash`，读不到文件，以前会报 `awk: cannot open 'bash'` 并“第 0 步中断”）
- **`--rebuild-db` 在库已是基线时也重建**（相当于重置成干净库；以前静默跳过）
- **旧配置坏 JSON 早退**：以前要到第 7 步 `json.load` 才炸，那时二进制和配置已经换过了
- **旧配置里的数据库密码带引号/反斜杠时自动重新生成**（拼进 SQL 会语法错，而且要到第 5 步才发现）
- **非交互 + 探测到内网 IP 直接停下**，要求 `--ip <公网IP>`（新增参数）；交互模式仍然只提醒
- 下载改为在终端上显示进度（以前进度条被重定向进日志，屏幕上像卡死）
- dry-run 结语改为“干跑完成，未改动系统”；非 root 跑 dry-run 不再打印日志权限错误
- 依赖清单补上 `iproute2`（脚本用 `ip` 和 `ss`）
- 卸载额外清掉安装日志、`bfserver` 系统用户与 `/usr/local/bin/mysql` 软链
- 加并发锁：两个安装进程同时跑会互相覆盖配置与库
- **依赖安装改用检测到的缺失清单**：以前 apt 那一行写死了包名，新加的 `iproute2` 在检测里却不在安装里
- **显式 `--ip` 给内网地址时不再拦**（局域网部署合法），只提醒；只有“自动探测到的私网”才停
- 更新时提示“数据库密码沿用已有配置”，不再说“已随机生成”
- 提示里的脚本名改用 `BASH_SOURCE`：`curl | bash` 时不会再给出 `bash bash --rebuild-db` 这种命令
- 下载失败、内存读不到、服务启动失败时的报错与回退更直白（带 URL / 改用 journalctl）
- **离线安装的源码包先验版本**：指向旧版源码（`database/` 里只有 `migrations/`、没有基线）时，
  在第 4 步就停下并说明原因，不再等到第 6 步才报“没有 CREATE TABLE”（那时库和账号已经建过了）
- 公网 IP 校验从正则改成逐段判断：`999.1.1.1` 这类不再放过
- 并发锁改放 `/run/bfserver-install.lock`：`/tmp` 里别人建的同名文件在开了
  `fs.protected_regular` 的机器上连 root 都打不开（锁会被默默跳过）；拿不到锁时也改成明确警告

## v1.1.0（2026-11-17 发布）

- **中继改为参考实现的透传策略**：`relayForwardable` 不再是白名单——`≥0x8000` 的对局内帧一律原样
  转发（对齐 cn-717 的 `round_feed_passthrough`），只保留两个服务端自己应答的例外（`C32904` 复活请求、
  `C32840` 延迟探针）；`<0x8000` 仍全部由服务端消费。此前竞技等非道具模式里，贴墙、被电、传送、
  表情、目标锁定、怪物与 AI 帧都被丢掉，对端看不到；顺带修好 `32877 gppMobDropBombOnDead`
  （旧注释声称由中继转发，实际任何模式都不转）
- **道具族不再二次转发**：中继已经把这些帧发出去，`handleItemPeerPacket` 只保留信封校验与箱子记账；
  代价是非法箱子帧也会被其他玩家看到（幽灵箱，捡取时服务端拒绝），与参考实现一致
- **数据库可以直接改名了**：删掉 `AllowedDatabaseNames` 白名单，`databaseName` 只要非空即可
  （驱动通过 `mysql.NewConnector` 拿 Config 字段，不走 DSN 字符串，无需转义）
- **清掉 revision 残留**：删除零引用的 `SchemaRevision` 常量与 `DB.Revision()`，修正文档注释
  （启动只比表结构，不比 revision）
- **`database/migrate.sh` 重写**：目标库非空就拒绝（不再只看 `schema_version`，老版本库同样拦，
  之前会静默覆盖账号）；`--force` 逐表 `DROP` 后重建（库级授权也能用）；导入后校验基线里每张表都在，
  多余表只提示；库名/端口做格式校验；密码走 `MYSQL_PWD` 不进命令行
- **文档同步**：中继策略、`databaseName` 说明、日志表、发布流程与版本记录全部对齐到本版

- **删除 `shop-patches/` 目录**：14 份历史补丁/回退脚本的内容早已并入数据库基线，
  现在没有任何流程需要它；需要查旧文件看 git 历史
- **启动校验从「版本号」改为「表结构」**：服务端不再比对 `schema_version.revision`，改为比对编译进去的
  结构清单（`internal/store/schema_expected.go`，由 `tools/db-schema-expected.sh` 生成）——
  只改数据（上架/改价/发卡/玩家数据）不再需要任何操作；缺表/缺列/类型变化会被明确报出，
  **多出来的表和列不算错**。`revision` 降级为纯标签，只用于后台展示与排障；
  另新增 `tools/db-schema-expected.sh` 用于改结构后重新生成清单
- **数据库改为单一基线 + revision 校验**：14 份历史迁移、5 个商店补丁与功能饰品合并成
  `database/baseline.sql`（schema revision 1），服务端只校验 `schema_version.revision`
  （不再钉 14 行 `schema_migrations`）。项目尚未上线，**不保留升级路径**：版本不匹配就用
  `database/migrate.sh --force` 重建。服务端启动**不再改表结构**：
  `EnsureShopUnits` 及其内嵌的 90 条数量类清单已删除，`duration_type` 与数量标记由基线/升级脚本负责
- **功能饰品 14 件**：视野眼镜 / 臂章护腕 / 头饰 / 腰饰 / 尾饰 / 复活腕饰，货币统一
  `lucci`（运营决定，不跟客户端 `cashCN`），掩码 `274175`（客户端 `allowChr=all`），定价与 2060
  上架期按运营设定
- **预览商品清理进基线**：38 件「只展示不售卖」的商品及其商店行/档位都不再进基线
- **不加「愤怒的僵尸王头盔HC」(100611)**：客户端 `SetItem` 有「愤怒的僵尸斯坦HC」这个变体套装（4 件身体 + 该头盔），
  但该头盔在客户端**从未有过在售档位**（全部 999999/9999 占位、isOnSale=0），属国服未投放的稀有件；
  按运营决定不上架，库里保持僵尸斯坦HC 5/5、愤怒变体 4/5（只有共享的 4 件身体）
- **修复 4 件「在售但已过期」的武器**：202332 猛兽步枪L3 MC、203226 猛兽散弹枪L3 MC、204126 猛兽狙击枪L3 MC、
  201122 猛兽手枪L3 MC —— 客户端上架期停在 2014 年，`is_on_sale=1` 却买不到；现统一延长到 2060-01-01
- **功能饰品下架 7 件**（运营要求）：100257 甜蜜的巧克力宝箱、100142 快速复活手表、101161 浣碧桃心手环、
  100423 闪闪五星护腕、100182 香蕉腰带、100063 幸运道具挂饰、100046 水弹储备弹匣500ml ——
  定义/规则/商店行/档位一并从基线移除；基线现有 308 条定义与 308 条规则一一对应
- **武器切换扩张卡（500001）下架**：客户端本就不在售，且它没有装备规则、原先是全库唯一「在售但无规则」的商品；
  基线里已删除其定义/商店行/档位/永久档，`shop_permanent_stocks` 因此为空（第三武器预设槽暂无可获得途径）
- **数量类商品购买修复**：客户端 `ShopItem.durationType = count` 的 90 件商品以前按天卖——买「50 个」只到手
  1 个还带 50 天过期。现在 `shop_items.duration_type` 由数据库基线/升级脚本建好并回填，
  购买路径按个数累加到 `character_items.quantity`、不写过期行；超过商品上限（`max_duration_days`）
  返回 `PurchaseCapacityLimit(22)`，不扣钱
- **投掷物改为商店商品**：`shop-patches/grenades-patch.sql` 上架 7 件（205003 / 205004 / 205005 / 205009 /
  205015 / 205017 / 205054，子类 307、槽位 21、20 条库存档，按个数卖）；服务端启动时不再注入手雷定义，
  `EnsureGrenadeItems` 删除
- **新建角色不再赠送手雷**：三件各 100 颗的预置全部移除（投掷物改为商城购买）
- **32810 武器槽校验修正**：`ReadPeerActionObject` 原先把扁平的 `DefinitionIDs()` 当槽位索引查（恒假，
  一旦走游戏连接就会断），改成 `Weapons.BySlot()` 的槽位内成员判断。全 relay 模式下该包只转发不解析，
  线上行为不变
- **`config/game_weapons.json` 精简**：删掉后加的 5004 / 5009 两条定义，回到 466 条（与参考实现一致）
- **僵尸 PVE 通关判胜修正**：合作模式里被转成僵尸的座位在结算舞台上显示「失败」。根因是结算行
  沿用了回合内的队伍（转换后是 15 队）而头部 winner 是人类队 2；现在 mode 16 的结算行一律报人类队，
  通关时全员胜利、失败时全员失败。僵尸 PVP（mode 8）保持「转了就是输」，未改
- **建号同时发放两张角色卡**：不管是注册还是创建角色、选皮蛋还是黑妞，背包里都会同时有
  300001 皮蛋 与 300002 黑妞（选中的那张穿在 63 槽，另一张不穿），都不写过期行 = 真永久。
  老角色需要补的仍用 `shop-patches/grant-starter-cards.sql`
- **配置补齐**：`config/game_characters.json` 加回 type 7（葱头，hp +10）与 type 19（乖小爷，hp +5，
  取自客户端 `FighterConfig` 的 `hp` 行）；`config/game_weapons.json` 补上商店在售的 6 个投掷物武器定义
  （5004/5005/5009/5015/5017/5054，全为 slot 3），条目数 466 → 472，与商店内容一致
- **`config/game_respawn.json`** 的 `characters` 补上 type 7 / 19（与其余角色同为 7000ms），
  使复活表覆盖全部 13 种身体
- **`shop-patches/preview-cleanup.sql`**：把 38 件「只展示不售卖」的预览商品从商店整批清掉（不删道具定义，
  玩家持有不受影响）
- **新库导入的装备掩码补修（2026-11-17）**：迁移种子与部分补丁里写的是 `11967`（旧版 11 种身体全开放），
  不含新角色 type 7 / 19，从零导入的库上新角色一读背包就会被 `NormalizeAppearance` 把武器饰品全脱。
  现已把「全开放」常量统一成 `274175`（补丁 + 4 份迁移），并在 `characters-patch.sql` 末尾加一条
  `UPDATE ... WHERE character_mask = 11967` 兜底；`grenades-patch.sql` 的掩码不再按 `character_appearances`
  现算（那写法会因导入顺序得到不同结果），`characters-patch.sql` 也自带 `duration_type` 的 `ALTER`
  可以单独先导。实测空库（14 迁移 + 5 补丁）与旧库升级两条路结果一致，`11967` 归零

## v1.0.0（2026-11-15，第一个正式版本）

客户端 11 个可选模式全部实现并在真机验收，另含单人教程（25 关）。本版把 v0.9.19 之后累积的
修复与收尾归并进来（逐条的根因与真机日志见下面 r1x 段）：

- **僵尸袭击 BOSS 战（16）定版**：救援任务闹钟、PVE 点数/排行、三格计数道具、感染转队、
  僵尸座位复活、通关/判负、双人不发奖励结算（`v0.9.19-r10`）
- **计数道具拾取**：计数类发 `S712 + S713(slot 0)`、即时类发 `S712 + S715`——只发 712 会「消失不计数」，
  计数类发 715 会「一捡就自动放」（`v0.9.19-r9`）
- **双人死亡的两种信号**：人类座位 0 血的空 `C925` 也要转队；已转队座位的复活请求重发 team-15 通知，
  不再走会给 team 15 发战斗出生点的通用复活（`v0.9.19-r10`）
- **地图传送点**：`C948 gcpPortalMove` → `S958 gspPortalMove`，广播全房（`v0.9.19-r14`）
- **管理后台**：模式名与筛选补齐 19/20/16/101，合作模式胜方显示「通关 / 失败」，CSV 增加 `mode_name`
  （`v0.9.19-r12`）
- **日志分级**：7 条过程细节从 Info 降到 Debug，一局 Info 由 80 余条降到约 25 条（`v0.9.19-r13`）

## v0.9.19-r14（2026-11-15，地图传送点）

客户端踩到地图传送区时发的 `C948 gcpPortalMove`（14 字节：坐标 + 区域号）以前被当成未知包丢掉，
所以传送点没反应。现在按 cn-717 的参考实现补上：

- 回 `S958 gspPortalMove`（10 字节：0 / 区域号 / 座位），**广播给全房**（含发起者）
- 只校验对局中、座位属于该 session、坐标有限；**不校验区域号、不接管位置权威**
- 中继伴生帧 `26 rcpPortalMove` / `27 rcpPortalMoveAfter` 不授予移动，只认游戏连接那条

## v0.9.19-r13（2026-11-14，Info 级别收敛）

真实两局日志里 Info 有 80 余条，其中 70 多条是过程细节。把 7 条降到 Debug，**不新增任何开关**：

- `[PveBoss] unclaimed room packet`（该局 60 条）
- `[PveBoss] score unit accepted` / `score unit ignored`
- `[PveBoss] loot box created`
- `[PveBoss] the raid starts`（与 `the round starts` 重复）
- `[PveBoss] a zombie seat came back`
- `[Pirate] spawn group from the host`

保留 Info 的仍是一局个位数的里程碑（回合开始/结束、任务、转队、通关、波次、地图上报）。
移走后同一局 Info 约 25 条。行为零改动。

## v0.9.19-r12（2026-11-14，管理后台补齐全部模式）

游玩逻辑零改动，只修管理后台：

- 模式名表补 **19 爆破 / 20 队长战**（原来显示「模式 19/20」），16 改名「僵尸BOSS」
- 战绩筛选下拉补 **16 / 19 / 20 / 101**（原来这四类对局根本筛不出来）
- 合作模式的「胜方」按模式显示「通关 / 失败」（海盗 `1`、僵尸BOSS `2` 是玩家通关，两套约定相反）
- CSV 增加 `mode_name` 列
- 新增 `internal/admin/modes_test.go`：模式表 / 页面 / 筛选下拉三者必须一致

## v0.9.19（2026-11-14，僵尸袭击 BOSS 战 mode 16）

客户端 11 个可选模式的最后一个。老模式一行未改：新代码集中在 `internal/game/pveboss.go`、
`internal/world/pvemaps.go`、`internal/protocol/pve.go`，共享路径只加了 `mode == 16` 分支。

### 1. 结构：打怪全在客户端，服务端只管「全房一致」的部分

和海盗同构。房主客户端按地图自带的 `<dir>_ZombiePve.ini` 跑整段脚本（市民/守护者开场刷、
僵尸波次、6 组任务刷怪点、**BOSS 在 185000 ms 出场**），NPC 帧走中继转给队友。
服务端做四件事：救援任务闹钟、PVE 点数与排行、三格计数道具、感染转队；结算认房主的 `C724`。

这样做是因为客户端 `NpcMode/Scripts/Maps/` 下**没有** `rel_zombie*` 的 lua（只有海盗 12 个
`rel_*` + 教程两个），模式 16 的关卡逻辑只能来自地图片段的 ini —— 也就是客户端自己跑。

### 2. 协议（cn-717 房间分发器逐号核对，不按名字猜）

- S2C `930` `gspPveItemInfo`（槽 0 保留 + 3 格）、`924` `gspMapMissionInfo`、`925` `gspResMissionStart`、
  `926` `gspResMissionTimeOut`、`927` `gspResMissionOK`、`928` `gspNotifyGamePoint`、`929` `gspNotifyRankInfo`、
  `715` `gspPveItemUsed`（只回使用者）
- C2S `921` `gcpPveUseCountItem`、`923` `gcpPvePangUnit`、`925` `gcpPveUseRevival`（空）、
  `927` `gcpMissionProcess`、`724` 舞台结果、`515` **死亡上报**（同僵尸模式 8）

`930`/`924` 在 `S510` 之前按座位下发；`928/929` 在 `S704` 之后立刻发一次初始排行。

### 3. 规则

- 地图池 7 张 `rel_zombie*`；1–4 人；**600 s**（`TimeAttackTimeLimit`，不是 240 s 的 DeathMatch）；
  座位统一 **team 2**，僵尸/BOSS 是 **team 15**。
- 救援任务：6 个位，`20/45/70/95/120/145 s` 开始、每个 25 s、失败冷却 25 s、原生时钟 185 s 后停发。
  任务表 start_time 加上倒计时 4000 ms（客户端时钟含倒计时）。敌人数按图、按位取自地图 `[MISSIONINFO]`。
- PVE 点数：`C923` 的 unit 查 16 项价值表，只给 team 2；每次加分广播 `928` + `929`。分数上限不参与胜负。
- 计数道具：`930` 下发 229/146/136；`C921` 后只给使用者回 `715`，队友靠中继的 `gpp` 帧看效果。
- 感染：死亡 → team 15 + 全房 `S504` + 生命跟踪器转队；最后一名人类转队即失败；僵尸空 `C925` 复活。
- 结算：房主 `C724`（1 通关 / 0 失败）、时钟到 600 s 或人类全灭即失败；`S729 → S705`，**不发 `S732`**，
  赢的一边分数表 `[0,1]`/`[1,0]`；**不发奖励**（同海盗 2026-11-12 的决定）。

### 4. 共享路径上只加的必要分支

- `BattleLife.npcRounds` 对 16 打开：模式里的僵尸/守护者/BOSS/任务 NPC 都是 `mob`，不打开时
  NPC 当受害者或加害者的生命事件会被当协议错误，**直接断线**（海盗踩过的同一个坑）。
- `broadcastScores` 的「分数到上限就结束」对 16 关掉：合作局所有人同一边，pang 数很早就过 20。
- `32920`（mob 血量）在 16 里由模式消费、不回声；中继仍转发给队友。
- `32904` 复活请求在中继侧对 16 也接进 `handleRespawn`（纯 relay 部署下 gpp 帧走中继）。
- 中继白名单没有新增：NPC 帧用的 `32862/32892/32866/32873/32920` 原本就在。

### 5. 复核补的两处（自审发现）

- **中途离人**：`roundAfterDeparture` 的两队测试对合作局没有意义（所有座位都在 team 2，
  `seats[1]==0 && seats[2]>0` 会把幸存者判成「赢」）。16 现在和海盗一样：任何人中途离开，
  本局取消回房间（脚本由房主客户端驱动，房主走了没人接）。
- **转换座位的复活确认**：`32925` 会走 `AdoptSpawnIndex` 的「marker 必须在自己的队伍块」校验，
  僵尸座位（team 15）没有对应的块，校验失败会**直接断线**。现在只对 raid 里已转队的座位
  放宽：记一条 debug 并丢包，不动其它模式的校验。人类座位（team 2）仍严格校验。

### 6. 第二轮复核：逐条对 Fantasy（cn-717）

- **开局队伍通知**：参考实现对转换模式（16）是「全员置 team 2 **并**给全房发 `S504`」，我们原来只写了
  座位记录。现在补上通知（和僵尸模式 8 的做法一致；这款客户端的模式管理器读的是原生转队通知）。
- **`S510` 的 room state 别照抄 101**：参考实现的 `IsMission` 只对**难度模式（101/102/103）**为真，
  16 走的是普通值 3。核对后确认我们发 3 是对的（差点这里「看叉」）。
- **确认对上的**：924/925/926(index+1)/927(0,index) 的字段；每次任务开始重发 924 并刷新该条 start；
  时钟基准 = 4000+配置时刻；敌人数表；点数只给 team 2、unit=-1 不计；930 槽 0 保留 + 3 格；
  计数道具确认只回使用者（cn-717 的确认包是 **715 `gspPveItemUsed`**，不是 714 `gspItemUsed`）；
  感染 team 2→15 且生命状态转 active；全灭/超时=失败。
- **两处有意偏差**（写进 `PVEBOSS.md` §5.5）：① 结算队总分强制 `[0,1]/[1,0]`（参考实现的
  `cooperative_score_outcome_modes` 只含 101，16 走真实 pang 总分，但那样「赢家字」会和总分矛盾；
  海盗真机验证过强制形状）；② 计数道具不记账、一律确认（服务端不持有道具权威，符合本项目的零反作弊策略）。

### 7. 第三轮：master 指出的三处补齐（道具 / 弹药 / 三计数）

1. **道具 id 用客户端自己的表核对过了**。`Config/ItemSpec4.xml` 的 `ItemSpecZombiePve` 表
   （isEnabled=1）里，带掉率的是 **229 shieldMedipack（权重 30） / 17 grenadeSupplies（20） /
   101 booster（15） / 146 bazookaPVE（15） / 136 airBomb（15）**，另有 102 shield / 220 booster /
   147 aquamine 权重 0（非掉落）。结论：**三格计数槽 = 229 / 146 / 136**（与参考实现一致），
   101 / 17 是即时生效类。和道具模式的 120 医疗包 / 138 火箭筒 **不同 id**，实现本来就是对的。
2. **弹药补给接上了**：模式 16 加入 `ammoSupplyMode`。地图自己的定时补给由房主 `C702` 上报，
   服务端建箱（`S711`）、按间隔刷新、拾取广播（`S712` + 拾取者 `715`，kind 为上表的 PvE id）。
   之前这个模式不在 ammo 名单里，`C702` 被直接忽略 → **地图上的弹药箱不会刷**。
3. **结算三计数（泡封 / 击爆 / 营救）确认可用**：`npcRounds` 已对本模式打开，怪的泡封/击爆与
   「怪泡玩家→队友救出」都走 `applyNpcVictim` / `ApplyKick` / `applyNpcActor`。
   新增单测把三条路径逐条跑了一遍（营救是 `TryRescue`→`PopOut`→`Rescue` 三段，且 PopOut/Rescue
   必须由被泡者自己的客户端上报）。
   - 注意区分：**排行榜的 PVE 点数是「打死的 NPC 的分数单位」（C923 → 928/929）**，
     三个计数是**结算面板**的列；两者不是同一套数据源。

### 8. 第四轮：用客户端数据交叉核对 + 上机前收口

- **任务敌人数改用客户端数据核对**：直接解 7 张图的 `<dir>_ZombiePve.ini`，读 `[MISSIONINFO]` 的
  `CHR_MS_RAND_SPAWNER_G_n.ChrCount` 与 `MAXINGAMEMISSIONCNT`，与参考实现的表**完全一致**；
  `rel_zombie04_1_Oneway` 的 `MAXINGAMEMISSIONCNT = 0`（文件里有模板但客户端不建刷怪点）→ 本图不发任务表。
- **任务 id 与市民名对齐**：客户端 `Config/MissionInfo_Clt.xml` 是 24 行 = 8 角色 × 3 等级，
  `[1,4,7,10,13,16,19,22]` 正是 8 个**初级**行，与 `ms_citizen..ms_citizen7` 的 8 个市民一一对应
  （同一个下标取 id 和名字，任务文本与刷出来的市民是同一个角色）。
- **`S704` 第三字改 0**：与海盗同理（脚本模式发 0；海盗当初发非 0 导致整波怪 1 秒全出）。
  16 也发 0，避免同一类时钟基准问题在真机上重现。
- 新增 2 个回归用例：道具/点数表常量、`ammoSupplyMode(16)` 必须为真（防止弹药那条再次被漏掉）。

### 9. 第一轮真机反馈（2026-11-14 17:1x）

master 实测：死亡转僵尸 ✓、单人结算 ✓、市民血量归零判负 ✓、救援任务能刷 ✓。三处要改：

1. **无限子弹 ⇒ 没有弹药补给**：这个模式客户端自带无限弹药，地图不产补给点位（没有 `C702`）。
   撤回上一版加的 `ammoSupplyMode(16)`（那条是照「地图会刷弹药」的猜测加的）。
2. **PVE 兑换积分一直是 0**：个人计分（泡封/击爆/营救）正常，说明 `npcRounds` 那条链没问题；
   0 的是排行榜/兑换积分，即 `C923 → S928/S929` 这条。两种可能：客户端不发 `C923`，或发的 opcode
   不是 923（cn-717 的 923 在参考实现里只是 **inferred**）。先加诊断，一次跑就能定性：
   - `[PveBoss] score unit accepted/ignored`（前 5 条 Info，之后 Debug）
   - 结算时打 `score_unit_reports` / `score_units_scored`
   - **未被认领的房级包**（`id < 1000`）在 raid 局里以 Info 打出来（每局最多 30 条）——
     如果客户端用别的号发分数单位，这里会直接看到。
3. **地图设置只显示 2 张图**：与爆破同因 —— 卡片里的主题槽写成了「所选地图的主题」，对话框就停在那一个
   主题页。修正：16 和爆破/海盗一样保留**请求时的主题**（通常是 All），一次点开就是全部 7 张。

### 10. 第二轮：日志分析 → 对局内计分表没回（HUD 全 0 的根因）

master 给的 `Server (8).log`（v0.9.19，两局单人）逐条读出来的结论：

- **积分链路本身是通的**：`C923` 收到 88 次（unit 0/1/2/4/8，amount 3~15），回了 `S928`×88 + `S929`×90，
  无断线。任务 `index=0` 清掉（2/2）、`index=1` 超时 25 s；死亡 → team 15 → 人类全灭 → 判负；
  第二局房主 `C724 completed=false` 也正常结算。
- **真正缺的是实时计分表**：客户端在对局中发 **140 次 `C710`**（gcpGameUpdateScore，16 字节，
  kind 3/26，带对象 id 1000000），我们全部当未知包丢了。教程关卡对同一报文的做法是**回一张 `S729`**
  （`gspGameBroadcastPlayerScoreData`）——不回，客户端 HUD 的泡封/击爆/营救与点数就一直是 0，
  而结算面板（我们主动发的那张 S729）却是对的。这正好解释了 master 看到的「个人计分正常、兑换积分 0」。
- 修法：`pveBossScoreReport` —— 收到 `C710`/`C2023` 用 `BattleLife` 的实时计数拼行并广播 `S729`。
  计数仍只从生命事件走一次，不回写，不双计。

顺手记下**还没处理**的客户端报文（单人无影响，多人前要补）：`939 gcpResClientDamageData`（532B，每 4 s）、
`924 gcpPveCombo`（连杀 1/2/3）、`950`（按地图名请求信息）、`103`（结算后的战绩明细）、
`805`（按 id 请求道具信息）、`522`（按 key 请求本地化字符串）。

### 11. 第三轮：道具掉落（C728 → S711 → C707 → S712 + 715）

master 纠正：PVE 点数与排行是**对的**，缺的是「僵尸被打死不掉道具」；道具 HUB 是**计次**的，
拾取后次数增加（参考实现的 `counted_item_kinds` 也是拾取累计）。

日志里对得上：一局 **`C728 gcpReqCreateItem` 44 次**（约一半击杀，36 字节带坐标+kind+class）、
**`C707` 0 次**（因为盒子从来没被创建，客户端自然无从拾取）、`C702` 上报 `points=0`（无限弹药，无地图点位）。

修法：
- `supplyMode(16)` 打开（建箱/拾取/转发都可用），但**不**进 `ammoSupplyMode`（地图点位对它无意义）。
- `handleCreateItem` 允许 raid：把客户端请求的盒子按原样建出来并广播 `S711`（不走「击倒随机箱」那条
  仅限道具模式的规则）；前 5 个掉落在 Info 打 `[PveBoss] loot box created`。
- `handleEatItem` 对 raid 走 `takeAmmoBox`：广播 `S712` + 只给拾取者 `715`（kind 照转）。

### 12. 撤回计分表回显（r3 的 S729 是我的误判）

master 指出：**海盗模式的分数一直是同步正常的**，而我在 r3 给 `C710` 回了 `S729`，属于多余。

- 查日志确认：实时计数走的是**每帧生命事件后广播的个人/队伍分数行 `S986`**（一局 78 条），
  和海盗/竞技/僵尸同一条路；结算再由 `S729` 补一遍。
- 所以 `C710`/`C2023` **不需要任何回包**。r5 已把回显删掉，两个号只保留「认领 + Debug 记录」，
  避免它们占满 `unclaimed room packet` 的 30 条配额。

### 13. r10：双人局的死亡与复活

| 现象 | 根因（日志证据） | 修法 |
| --- | --- | --- |
| 非房主 0 血不死、继续行动 | `slot=1` 发了 207 次 `C925`（0 血要复活），但**死亡事件一条都没到**；我们只认死亡事件，`C925` 从人类座位被忽略 | raid 里人类座位的 `C925` 按死亡处理（转僵尸） |
| 房主变僵尸后站起来又躺下、读人类复活条、卡死 | 房主 0 血时先发 `C925`，148 ms 后发 `32904`；我们对 `32904` 走了通用复活（延迟后发「战点复活」offer），僵尸座位在 raid 里没有战斗出生点 | raid 里 team 15 座位的复活请求改为**重发 team-15 通知**（僵尸靠重复通知自己站起） |

两处都在 `PveBossRound()` 守卫内；新增 2 个用例（共 18 个）。

### 14. r9：计数道具要发 S713 才进 HUB

r8 真机：捡到 229/146/136 不再自动使用，但**道具消失、HUB 不 +1**。

参考实现（`RoundFlow.Supplies.cs` `HandleSupplyPickupAsync` + `SupplyBinding.SendAsync`）一次拾取发两个包：

| 包 | 内容 | 何时 |
| --- | --- | --- |
| `S712 gspItemEaten` | seat, object_id | 总是（所有客户端删箱子） |
| `S713 gspAddItemToSlot` | seat, kind, item_slot | `ItemKind > 0` 时；**计数类 item_slot = 0** |
| `S715 gspPveItemUsed` | seat, kind, 0 | 即时类（`ItemKind = 0`） |

计数类在参考实现里不进原生槽（`slotted && !counted` 才分配槽位），所以 slot 发 0，只让 HUB 计数 +1。
r8 只掐了 715、没补 713 → 箱子被删掉但没人告诉客户端「拿到了」。

修法：`takeAmmoBox` 计数类改为 `room.Broadcast(protocol.CreateSupplyGranted(seat, kind, 0))`；
即时类与非 raid 模式保持 715。新增用例 `TestPveBossCountedLootIsGranted`（5 个 kind 全覆盖）。

### 14. r8：只保留修复（master 2026-11-14 18:15 决定）

从 r5 起只留**真正修复问题**的改动，其余全部回退。相对 r5 的全部差异只有一处：

```go
// internal/game/supplies.go — takeAmmoBox
if !room.PveBossRound() || !pveCountedKind(boxKind) {
	_ = session.Send(protocol.CreatePveItemUsedReply(uint32(seat), boxKind))
}
```

raid 房拾到 **229/146/136**（HUB 三槽）只广播 `S712`，客户端自己计次 +1，玩家按键使用；
**101/17 与所有非 raid 模式照旧回 `715`**。

回退掉的非修复项（曾在 r6/r7 出现）：`loot taken` 诊断日志与计数器、`knownCarriedKind` 的 PvE 白名单、
中继 `32773` 解析器改动、raid 里 `32813` 外部对象忽略。

### 14. 验证

- `go build` / `go vet` / `gofmt` 全过；共 14 个 `_test.go` 用例（开局队伍通知、下发顺序、任务成功/失败、
  点数、道具只回使用者、转队、僵尸复活恢复生命状态、三条计分路径、道具/点数表、弹药开关、
  调度器起第一跳、掉落建箱与拾取），`go test ./internal/game` 与 `-race` 全绿。
- **未做真机**：BOSS 出场、任务条、点数面板、感染横幅都要 master 上真机看。

## v0.9.18（2026-11-14，海盗多人结算与计分）

本次把海盗（mode 101）从「单人能跑」推到「多人能打、结算正确、按面板计分」。
老模式一行未改：新逻辑全部在 `mode == 101` 分支、`pirate*` 函数或 `BattleLife` 的 `npcRounds` 分支里。

### 1. 双人结算：房主成功、队友失败（现象）

**现象**：双人海盗清完波次，房主横幅+结算=成功，队友横幅+结算=挑战失败；更早两版甚至两边都显示挑战失败。

**根因**：`905 gcpReqEndAllWave` 只有房主发，而我们把 `906` 应答**只回给了房主**。队友的波次管理器
一直停在「这一局没清完」，于是它用**本地状态**画横幅和结算页——服务端发的字再对也没用。

**修法**：`906` 改为广播给所有座位。参考实现注释里写着 "Only the host's handling of the all-waves reply
is proven; a peer's is not."——他们只验过单人局，多人局对端是必须收到的。

### 2. 结算序列对齐参考实现

参考 capture（`/opt/bff` 2026-11-14 那份 7970 包）里 cn-717 的结算顺序是：

```
C724 → S729 → S705 → …3s… → S729（重发，内容相同）→ S733 → S110 gspGotoRoom
```

**不发 S732**。我们改成：海盗局不再发 S732，并在 S733 之前重发一次 S729。回房间仍走 `736+501+503`
（S110 那条没改，观察后再定）。

这条重发**只对 101 生效**。真机测过 队长(20)/爆破(19)/僵尸(8) 多发一次没有影响，但 1/3/12/13/14/18
没测过，而且参考实现真正的做法是**两次内容不同的 S729**（第一次不带奖励），我们只是重复同一条；
所以老模式的结算序列保持原样，一分没动。

### 3. 结束字语义：cn-717 是 3=成功 / 2=失败

同一份 capture 里失败局的 `S705` 是 `00000000 02000000`（第二字=2），据此确认 cn-717 走**朴素语义**；
`npc_team_outcome`（2=蓝方赢）只对 kr-812 生效。期间按 kr-812 的语义改过一版（r25），
结果两台机器全变失败——反向证伪后已回滚。

### 4. 海盗计分：泡封 / 击爆 / 营救

**现象**：结算面板这三列一直是 0。

**根因**：`BattleLife` 只认**玩家座位对象**（`1000000 + slot*100000`），而海盗的泡泡在**怪**身上。
日志里 296 条 `life event object was not initialized by this round` 就是这些报文（32787 泡封、32795 击爆、
32793 营救…）被记录器挡在门外。

**修法**：新增 `BattleLife.npcRounds`（只有 101 置位），把两类「非座位对象」的报文接进来：

| 事件 | 报文 | 记分 |
| --- | --- | --- |
| 泡封 | `32787 knocked`，受害者=怪、actor=玩家、`DirectDeath=0` | actor +1 泡封 |
| 击爆（踢爆泡泡） | `32795 kicked` 确认成功，受害者=怪、actor=玩家 | actor +1 击爆 |
| 击爆（射爆泡泡） | 同上（不要求先有踢击请求） | actor +1 击爆 |
| 击爆（superpang） | `32787 knocked` 且 `DirectDeath=1`（最后一击直接打死） | actor +1 击爆 |
| 营救 | `32793` 发起 → pop out → `32903` 完成，玩家救玩家 | 救援者 +1 营救 |
| 怪泡玩家 | `32787`，受害者=玩家座位、actor=怪 | 只把该座位置为泡泡中，**不记分**（营救能计分的前提） |

怪救怪、救怪一律不记。海盗局也**不再因个人分数到 20 提前结束**（`PirateRound()` 挡住分数上限判定，
回合只由波次决定）。

### 5. 随机图打完回房间点地图设置闪退（`afd07ba` 引入的回归）

`restorePirateMap()` 把 `Random_Hot_Dif1` 写回房间卡片，而模式 101 的房间场景会用 `current_map`
去解析 `rel_*` 场景，解析不到就空指针（客户端崩溃报告：`C0000005`，`0x71DFE6`，房间场景仍在）。
四种卡片形状真机实测后定版：**卡片保留本局打的地图**（`rel_*` + `npc_*`），随机状态由服务端
`pirateRandom`/`pirateMarker` 记着，下一局照样重新抽图。代价是回房间那一刻卡片显示的是上一局的图，
玩家进一次设置再确认即可纠正。

### 6. 日志分级与输出整理

- 所有 `Info`/`Warn`/`Error` 统一带 `[子系统]` 前缀（`[Round]`/`[Pirate]`/`[Bomb]`/`[Supplies]`/`[Defense]`/`[Session]`/`[Login]`/`[Shop]`/`[Authentication]`…）
- 降级：`[Pirate] round start packet`、`[Tutorial] wave` → Debug（逐局/逐波的过程细节）
- 升级：`[Defense] seeds forced without every character report`、`[Defense] countdown ended without every seed confirmation` → Warn（都是「有东西没到」的降级路径）
- 约定与分类表见 [`docs/logging.md`](docs/logging.md)

## v0.9.1（2026-11-12，海盗模式首发）

> **本段是首发时的设计稿，其中若干结论已被 v0.9.17 修正**：座位队伍 1→**2**、`906` 从「只回房主」改为
> **广播全房**、结算不再发 S732 并重发 S729、`SetPeerFrameAllowance` 钩子已并进中继白名单、
> 回合时长从 240 s 改成任务表里的 time-attack 300 s。保留原文只为记录当时的判断。

方案与待审项见 [`PIRATE.md`](PIRATE.md)。海盗是「房间版的教学 prologue」：房主的客户端跑波次管理器与刷怪，
服务端放行房间、按规则把请求回给全房、结算并记一次战绩。老模式一行未改（新逻辑全部在 `mode == 101` 分支或
`pirate*` 函数里）。

- **地图池硬编码**（`internal/world/hordemaps.go`）：客户端 `MapMeta.xml` 的 `isHordeModeMap` 共 33 行
  （11 张图 × 难度 1/2/3），键是 `npc_*`、资源目录是 `rel_*`；1–4 人、300 s、`ItemEnable=0`。四张
  `npc_Zombie_*` 是 102 万圣节遗留行，不进池
- **建房**：`normalizeGameSetting` 放行 101（SubMode 放宽到 0..15 与僵尸/爆破一致）；池外图**替换**成海盗图
  （建房对话框默认停在启动图）；`Random`/`Random_Hot`/`Random_Hot_Dif1..3` 按难度过滤；时限强制 300 s、无击杀上限；
  房间上限 4 席，所有座位固定在 1 队（合作），换队请求忽略
- **开局**：新增 C2025 `gcpUserHostStart`（空包）→ 与 C503 共用一条 `enterGame`；单人可开局（`MinUser=1`）、
  跳过两队平衡校验；加载门仍是 90 s（`WaitForLoading=90000`）
- **波次**（只认房主、`Started` 之后）：903→904、904→905 广播全房；908→空 908 + 909 广播全房；
  905→只回房主 906 并结算为胜利
- **NPC 帧**：32862/32892/32866/32873 转发给**除房主外**的座位（房主客户端本地已应用，回显会让怪翻倍）；
  **32857 刷怪组不转发**（房主客户端自己展开，转发会让怪翻倍）；32920 血量仍走中继
- **relay-only 部署**：客户端没有 P2P 直连时把 gpp 帧发在中继连接上（kr-812 `sub_80D4C0`、cn-324 `sub_6F7F10`，
  Fantasy `RoundFeedBinding` 的 `AcceptRelayFrames = SelectMatchRelay`）。新增
  `Relay.SetPeerFrameAllowance` + `Server.RelayPeerFrameAllowed`，只对海盗房已开局的 32862/32892/32866/32873 放行，
  否则这些帧会在中继被当成控制流量吞掉，其他座位一只怪也看不到。刷怪帧转发时**优先走中继**、无中继才回退游戏连接；
  复活请求 32904 同样在中继侧接进 `handleRespawn`（它是 0x8088 的 gpp 帧）
- **结算**：C724 `gcpReqEndStage`（1 通关 / 0 失败）或时钟到 300 s 判失败；S729 + 逐人 S705（3 胜 / 2 负）+
  S732/S733/S736 照常；**落库照旧**（`game_results`，`team` 1/2 与 `winner<=2` 约束不变，无迁移）
- **不发奖励**：经验/Lucci 一律 0；C736/C2021/C735/C519 的掉落与翻牌请求只记 debug 日志，不生成 S720、不发奖
- **弹药箱**：101 加入 `ammoSupplyMode`，房主 C702 点位照常刷箱、拾取广播
- **老模式隔离**：C2025 与中继侧 32904 都只在 `mode == 101` 生效（老模式保持「未处理」与「游戏连接 C713」原样）；
  C519 回 S744 让客户端自行关闭翻牌框
- **与教程/Fantasy 对齐的三处**：32857 在普通回合**既不回显也不转发**（教程才回显，因为教程绕过了本地队列）；
  合作结算把胜方总分抬到 (1,0)/(0,1)，避免 0:0 被客户端显示成失败；中继已放行的 peer 帧不再被游戏侧二次转发
- 用例：`internal/game/pirate_test.go`（波次广播、表 echo、刷怪不回显发送者、非房主拒绝、模式闸门、
  难度标记、地图池形状、池外图替换、老模式下这批号全不被认领、C2025 不启动竞技房）

## v0.9.0（2026-11-12，单人教程入版 + 爆破/狙击收尾）

本次把 v0.8.5 之后累积的改动一起出号：新增**单人教程**（25 关，落地页入口、不建房、不落库），
修掉爆破整场结算掉线、爆破地图没有弹药箱、狙击射爆泡封不计分三处真机问题，
日志级别按 [`docs/logging.md`](docs/logging.md) 重新梳理。仓库侧配套：单元测试不再纳入版本库
（`*_test.go` 进 `.gitignore`，回归时从历史取回）。

### 修复与收尾

- `4e93ade` **狙击模式：武器射爆被泡封的敌人计分**（此前完全不计分）。客户端把「射爆泡泡」上报为
  `C32795` 的 `special=true` 确认，我们一律拒绝（既要求 `pending` 又拒绝 special）。现按模式放行：
  只有狙击 12 接受，且只要求「受害者被泡封 + 对手 + 成功」；接受后置 `kicked`，后续 `GotKicked` 不会重复计分。
  其他模式收到 special 仍照旧拒绝。
- `fa9f70f` 诊断日志（debug 级）：`peer life` 打 kind / victimState / direct，`peer kick` 加 special 与 style。
- `803e41e` **爆破：弹药箱**。爆破地图有补给点，4 个座位每个小局都会上报 `C702`（一局共 12 次），
  但爆破不在 `ammoSupplyMode` 里，上报被丢弃、箱子从未生成。现与其他弹药模式同链路；
  另外 `startSupplies` 每轮重置 `ActiveID`，否则上一小局残留的箱子 id 会让该点下一小局整局不刷。
- `405db4a` **爆破：整场结算不发 S732**。第三局结束后 `endAnnouncement` 阶段广播 S732，而爆破的
  `teamScores` 恒为 0:0，胜利方非房主在 2.84 s 后掉线（真机日志 `bomb-2v2-3rd-round-crash-2218.log`）。
  现 `sendsWinnerAnnouncement(mode)` 让爆破跳过；S729 结果屏 / S733 / S736 链条不变。
- **爆破定稿**：小局结果横幅与 HUD 队伍比分不再尝试（见 `BOMB.md` 的验收结论）。

### 教程模式（单人，真机已通过）

首次实现教程模式（设计稿 `TUTORIAL.md`），全部为新增代码，老模式一行未改：

- 入口：落地页 `405`（必须空包）→ `S110 Kind 5` 选关（mode 0、三个图串全空、单座位）
- 关卡列表：`920` → `922`，恒回 25 关全通关（stageNum 0/1–8/11–18/21–28，记录填 0）
- 开一关：`107`（13 字 + 6 flag + 3 wstr + difficulty）→ 校验 25 关表 / difficulty>0 / TimeAttack>0
  → `S110 Kind 2`（prologue=103，编号关卡=15）+ `S505` + `S503` + `S522` + `S510`（状态 4）
- 载入：`C701` → `S701` + `S702` + `S703(4000ms)` → 4 秒后 `S704(TimeAttackMs, 0, TimeAttackMs)`
- 结束：`724` → `S705`（3 通关 / 2 失败）；编号关卡 3 秒后 `S732`、再 5 秒回选关；
  prologue 直接回落地页（`S110 Kind 1` + `S108`）
- prologue 的 NPC 链路全部 gate 在教程态：`32857/32862/32892` 回显、`903→904`、`904→905`、
  `908` → 空 `908` + `909` 回显、`905` 当通关处理；现有 32xxx 转发一行未改
- 不建表、不发奖励、不发首登自动教程（S2C 11）、不建 Room、不进 `finishRound/cancelRound/S729`
- 用例：`internal/{game,protocol,world}/tutorial_test.go`（405 非空包、922 25 行、107 校验、
  103/15 信封、载入→开赛、结算 tick、prologue 回落地页、非教程态 724 无副作用、NPC 回显、离开、generation 令牌）
- **2026-11-11 真机验收通过**（prologue + 编号关卡全流程）；随后修掉三处：计数回发包号 711→**729**、
  `S732` 改裸 ScoreData、入场删掉 `S522`、prologue 结束不再多发 `S108`
- **明确不做**：弹药补给与「按关卡限定武器」（Fantasy 同样不做；客户端自己处理，不影响通关）

## v0.8.5（2026-11-11，relay 改动收敛到爆破）

复查「对远程 main 老模式的影响」后，把两条共享的 relay 改动收窄成只在爆破生效：

- **预留存活期回到 2 分钟**（所有模式保持 v0.5.0 的行为）；只有爆破通过 `Extend` 把它推到 10 分钟，
  并且只在小局入场时推
- **同 key 重复注册的「接管」只对标记过 reusable 的 key 生效**（只有爆破标记）；
  其它模式仍然是「一条预留只能一个连接」，重复注册照旧被拒绝
- 接口相应改为 `MarkReusable(key)` + `Extend(key, ttl)`（原来的 `Refresh` 去掉）
- 用例：`TestRelayRegistrationTakesOverARebuiltTransport`（reusable 才接管）、
  `TestRelayExtendKeepsTheReservationUsable`、`TestRelayDuplicateRegistrationStaysRejected`（普通 key 仍拒绝）

## v0.8.4（未采用，已撤回）

试过用 `gspUpdateScoreData`（S2C 986）在小局之间播系列胜场，真机反馈**这套也有问题**（master：好像之前试过），
已整段撤回；`CHANGELOG` 保留本条仅作记录。当前有效版本是 v0.8.3。

## v0.8.3（2026-11-10，小局之间不再发 S732）

按 master 的判断直接收敛：**爆破小局之间只发回合结束包（S705，字 = 1），不发 S732**。
这一版对应稳定形态（横幅在小局之间不显示，但不会崩），把精力留给后面真正的 HUD 比分（入场包内嵌 ScoreData）。

- 删除小局结束的 S732（含 0:1 / 1:0 / 1:1 三种情况）
- 保留：r21 relay 预留 10 分钟 + 每局刷新、r23 普通回合结束包（字 1）、r26 中途退出改取消回合
- 用例改为「小局判出只能出现 S705，不得出现 S729 / S732」

## v0.8.2（2026-11-10，平局小局不发 S732）

v0.8.1（S732 放本小局胜负 `[1,0]/[0,1]`）真机结果：**1:1 那一次仍然崩**，
只是从「两边一起崩」变成「赢的那一方崩」——日志里会话 2（slot 1）在判出后 **2.57 秒** 被强制关闭。

三次对照足够说明问题不在字节内容：

| 版本 | 1:1 时发的 S732 | 结果 |
| --- | --- | --- |
| v0.7.4（完全不发） | — | 稳定，进第三局，只是没横幅 |
| v0.7.9 | `[1,1]` | 两边闪退 |
| v0.8.1 | `[0,1]` | 赢的一方闪退 |

- 现在：**系列打平（wins 相等）时跳过 S732**；其余小局照发（0:1 / 1:0 横幅已验证正常）
- 代价：1:1 那一小局的结束横幅看不到（屏幕本来就显示 1:1，不画也不缺信息）
- 用例：`TestBombTiedSeriesSkipsTheTally`

## v0.8.1（2026-11-10，S732 改成「本小局谁赢」）

v0.8.0 用「相等就跳过」临时规避了 1:1 崩溃。按参考实现把这两个字节的含义确认清楚后改成更根本的写法：

- `RoundTimeOverTotals` = `red_total: u8` + `blue_total: u8`（两队总分，饱和 255）；
  参考实现在爆破里用 `RoundWins` 填这两个字节
- **本小局有赢家，所以这两个字节放「本小局胜负」**：1 队赢 → `[1, 0]`，2 队赢 → `[0, 1]`
  —— 永远不可能相等，客户端崩溃的那个“无赢家”分支从根上不会出现
- 累计胜场（真正的系列比分）不应从这一包出，它属于入场包内嵌的 ScoreData（尚未实现）
- 用例：`TestBombSubRoundsSendTheOrdinaryRoundEnd`（1 队赢 → `[1 0]`）、
  `TestBombTallyStatesTheSubRoundWinner`（2 队赢 → `[0 1]`）

## v0.8.0（2026-11-10，1:1 时不发 S732）

真机 v0.7.9：小局横幅回来了（S732 确实是横幅来源），但 **1:1 时双方又闪退**。
前一次 1:0 的 S732（`[1,0]`）没事，1:1 的 `[1,1]` 崩 —— 两个字节相等就是触发条件。

- **S732 只在两个值不相等时发**：1:1 那一次跳过（屏幕上本来就显示 1:1，不需要它画什么），
  以避免这个崩溃；其余小局（0:1、1:0、0:2、1:2 等）照常发，横幅正常
- 用例：`TestBombEqualSeriesScoreSkipsTheTally`

## v0.7.9（2026-11-10，找回小局横幅：回到 S732）

把历史捋了一遍：**r16/r17（0.6.8/0.6.9）那两轮，master 的反馈是「小局结算是对的」**，
那时发的正是 **逐人 S705 + S732**；从 v0.7.1 起为了别的修复把 S732 删掉，横幅就再也没出现过。
v0.7.8 用「延迟 S729」也没能唤回横幅（客户端不吃这一套）。

所以这一版把组合收敛成：

- **S705 广播普通回合结束包（字 = 1）** —— 解决「一边战斗结束、一边时间结束」（word 2 = 时间到）
- **紧跟一条 S732（两个字节 = 当前系列胜场）** —— 这是横幅的来源，也是 r16/r17 时横幅正常的原因

不再发小局 S729（它会顶掉横幅），也不再需要延迟定时器。`bombRoundPause` 保持 8 s。

## v0.7.8（2026-11-10，小局结果横幅 + 中途退出的容错）

真机 v0.7.7（间隔拉到 15 s）仍然看不到小局结果横幅 → 排除「时间不够」，确认**客户端是在等结果包**。

- **恢复小局记分板，但延迟发送**：小局判出时先发回合结束包（客户端播「战斗结束」），
  **5 秒后**再发 S729 记分板（带当前胜场，`bombScoreboardDelay`）——这一次客户端才会播小局结果横幅；
  **8 秒后**才推下一小局入场（`bombRoundPause` 15 s → 8 s）。决胜局仍由结算那一拍发记分板
- 行内容与结算那套一致（座位/账号/昵称/队伍/等级段/经验段，奖励字段留空）
- **修「中途退出把对面搞崩」**：第二小局里进攻方中途退出后，我们按两队制走「弃权结算」，
  给剩下的人发了一整套结算（S729 + S705 + 511 + 502 + 732），爆破客户端在系列中途收到这个会崩。
  现在爆破模式遇到「一侧清空」改为**取消回合回房间**（和掉线取消同一条路径），不再中途结算

## v0.7.7（2026-11-10，小局间隔 8 s 仍不够，试 15 s）

- v0.7.6 把 `bombRoundPause` 从 5 s 提到 8 s，真机反馈**仍然看不到小局结果横幅** → 再提到 **15 s**，
  继续测量客户端到底需要多久（或确认光等不够、需要发结果包）

## v0.7.6（2026-11-10，小局之间留出横幅时间）

真机 v0.7.5 反馈：两边文案一致了（都是「战斗结束」），但**立刻**就进了下一小局，只有决胜局能看到小局结果横幅。
对照原版视频：零售版是「战斗结束 → 小局结果 → 下一局」三段，我们只有「战斗结束 → 下一局」。

- 只改一个常量：`bombRoundPause` 5 s → **8 s**（小局判出到下一局入场之间的等待），
  给客户端播完「战斗结束」再播小局结果的时间；决胜局本来就在 +5 s 走结算，不受影响
- 这轮是**测量实验**：如果 8 秒能看到横幅，我再把时间往回收，取最短可用值

## v0.7.5（2026-11-10，小局结束改成普通回合结束包）

真机 v0.7.4 反馈：前两小局没有结果横幅，而且**一边显示「战斗结束」、一边显示「时间结束」**。

- **根因**：我们照抄僵尸模式，小局判出后逐个座位发 `gspGameEndGame` 的 outcome 字（赢 3 / 输 2）。
  在这个客户端里 **2 就是「时间到」**（我们自己的 `CreateGameEndReply(true)` 用的也是它），
  所以输方被显示成“时间结束”
- **改法**：小局判出后**广播普通回合结束包** `CreateGameEndReply(false)`（字 = 1，正常结束），
  和所有其它模式的回合结束完全一致；输赢与炸弹横幅由客户端按炸弹状态自己渲染
- 仍然**不在小局之间发 S729**（实测客户端把任何 S729 当最终结果，横幅会被顶掉）；决胜局的横幅来自
  结算时那一次 S729
- 用例改为 `TestBombSubRoundsSendTheOrdinaryRoundEnd`：必须发 S705、字必须是 1（不能是 2/3），
  且不得出现 S729/S732

## v0.7.4（2026-11-10，撤回小局记分板，横幅恢复）

v0.7.2 真机反馈：小局结束的横幅不再显示「已引爆 / 你赢了 / 你输了」，变成通用的「时间到 / 结束」，
并且第二小局的 HUD 仍然没有比分。

- **撤回小局记分板**：v0.7.1 起每个小局判出后都发一块 S729 记分板（照参考实现）。实测这个客户端
  把任何 S729 都当成「比赛结果」处理，于是炸弹横幅被结果面板顶掉。现在**小局之间只发逐人 S705**
  （横幅恢复），积分板只在**整场结算**时由结算流程那一次发送
- 同时删掉 v0.7.1 引入的 `CreateGameResultReplyWithWins` 与 `bombScoreRows`（不再使用）
- HUD 比分（`team_wins`）**仍未实现**：按参考实现它来自**入场包 S510 内嵌的整块 ScoreData**，
  需要单独一轮实现（包体约 6.5KB，风险最高）
- 用例改写：`TestBombSubRoundsSendOnlyTheOutcome`（小局判出只能出现 S705，不得出现 S729/S732）

## v0.7.3（2026-11-10，第三小局 relay 预留过期）

真机 v0.7.2 的第三小局卡在倒计时（客户端提示「频道移动失败」），日志给出了确切原因：

```
23:04:01  [Bomb] series started
23:06:38  [Bomb] next sub-round round=2
23:06:38  [Relay] unknown relay key  slot=0 / slot=1      ← 关键
23:06:42  defense seeds forced without every character report
23:06:42  [Round] cancelled (phase=6 倒计时)
```

- **根因**：relay 预留的存活期只有 **2 分钟**（`Register` 里 `expiresAt = now + 2min`），
  而一个系列是三小局、每小局最长 240 秒，第三小局入口时预留早已过期 →
  客户端用同一个 key 重新注册被判「未知 key」→ 没有 relay → 角色上报到不了 →
  防御种子只能走兜底 → 客户端加载/切场景失败（提示「频道移动失败」）→ 掉线并取消回合
- **修法**：① 预留存活期改为 **10 分钟**（`relayReservationTTL`）
  ② 每个小局入口**刷新**该座位的预留（新增 `Relay.Refresh`，只续期、不动绑定关系）
- 用例：`TestRelayRefreshKeepsTheReservationUsable`

## v0.7.2（2026-11-10，崩溃后的重新登录）

- **修「重启后第一次登录提示服务器断开」**：客户端上一局崩过之后，会先发一个
  **`gcpReportLastCrash`（C2S 19）**再发 FirstConnect（cn-717 `sub_89B820` 构包，原版服务器
  「记录但不回应」）。我们把它当成「首包不是 FirstConnect」直接断开，于是客户端提示服务器断开，
  再登一次（客户端不再带崩溃报告）就好了
- 现在：握手前的 19 号包**记录一行日志并吞掉**，连接保留、继续等 FirstConnect；
  其他未知首包仍然按原样拒绝
- 用例：`TestCrashReportBeforeHandshakeKeepsTheConnection`

## v0.7.1（2026-11-10，小局记分板按参考实现补上）

对比 Fantasy 的小局结束序列后改正：

- 参考实现（`RoundFlow.Result.cs` → `RoundResultSender`）在 **2011 上报结束**的小局里发的是
  **完整记分板**（cn-717 上就是 `gspGameBroadcastPlayerScoreData` = **S729**，body 为整块 ScoreData），
  再发逐座位结局；**两字节的 `gspGameTimeOverEnd`（S732）只在时间到（TimeLimit）时用**，
  而且放的是队伍总分不是胜场
- 我们此前发的是「S705 逐人 + S732 两字节」，**从来没有发过记分板** → 客户端 HUD 没有系列比分，
  1:1 要继续第三局时还挂了（日志：decided 后 2.1 秒双方连接被强制关闭，客户端连 C103 都没发出来）
- 现在：小局判出 → **先广播 S729 记分板**（每座位一行 + 每个队伍第 4 个字写当前胜场
  `ScoreTeam.unknown_228`）→ 再发逐人 S705（胜负横幅）→ **删掉 S732**
- `protocol.CreateGameResultReplyWithWins` 是新增的写包入口，原 `CreateGameResultReply` 行为不变（胜场传 0）
- 用例改写：小局判出必须发出 S729、team1 胜场 = 1、team2 = 0，且**不得**再出现 S732

## v0.7.0（2026-11-10，系列结束的容错与诊断）

真机 v0.6.9 的现象：第 2 小局判出后 **进攻组客户端闪退**，房主转给防御组，防御组被踢回房间等待画面，
系列没有结算。日志显示决定性的一拍：

```
22:27:39 [Bomb] sub-round decided ... wins="[0 2]" match_over=true
22:27:42 [Round] cancelled caller=rooms.go:1743 phase=5   ← 有人离开 → 整系列取消
```

- **修容错**：`roundAfterDeparture` 里，**已决定的爆破系列**（`BombSeriesDecided`）不再被掉线取消；
  保留 `phase=settling`，由结算定时器照常收尾（`finishBombMatch`）。以前这里会把整场比赛作废，
  幸存者被送回房间等待画面，成绩也不落库
- **诊断日志**（临时，定位客户端闪退用）：
  - `[Bomb] sub-round results sent`：小局判出后发了什么（S705 逐人 + S732 胜场）、wins、match_over
  - `[Bomb] settling the decided match` / `[Bomb] the match settlement was dropped`（后者带 generation / phase / started / series_winner，能看出结算为什么没跑）
  - `[Bomb] a seat left with the series decided; the match still settles`
- 用例：`TestBombDecidedSeriesSurvivesADeparture`

## v0.6.9（2026-11-10，按零售客户端纠正：爆破不换边）

- **撤回换边**：这个客户端（国服 2015）的爆破**三小局都是 1 队攻、2 队守**，换边是后续版本的机制
  （master 2026-11-10 实测确认）。`bombSeries.attackingTeam()` 现在恒定返回 1，`defendingTeam()` 恒为 2
- **撤回 v0.6.7 的 S505 重述**：那条是按「客户端没换边」猜的修法，而真实原因是客户端本来就不换边；
  `broadcastRoundEntry` 恢复只发 S501
- 保留 v0.6.8 的 `S732`（小局判出后带系列胜场），HUD 比分仍走这条
- 测试：`TestBombSeriesNeverSwapsSides`（三小局都是 1 攻 2 守）、`TestBombSubRoundPublishesTheSeriesScore`

## v0.6.8（2026-11-10，爆破 HUD 比分）

- **补发系列比分（S732）**：小局结束后除逐人 `S705` 胜/负外，再广播一次 `gspGameTimeOverEnd`
  （S732，两字节）。参考实现里这两个字节在爆破模式放的是 **RoundWins**（`RoundResultSender` 里
  `WriteTimeOverTotals(message.RoundWins ?? message.TeamTotals)`），客户端正是用它显示上方的「1:0」。
  我们此前从不发 S732，所以 HUD 一直是 0:0
- 新增用例：小局判出后 S732 必须携带 `[1 0]`

## v0.6.7（2026-11-10，真机第 1 轮反馈，续 4）

真机 v0.6.6 的现象：第二小局能开局，但**攻守没轮换**、**进攻方装不上弹**、**清掉对面后卡在最后画面**。
三者是一条链，根因在第一条。

- **小局入场重述 GameSetting**：客户端在房间里一直用建房时缓存的那份设置，而 `+172` 的首局标志
  在第 0 局是置位的。参考实现 kr-812 `sub_7FE410` 是「入场前应用 flags」，所以每个小局入场都要发
  `gspRoomChangeGameSetting`（S505）。我们此前只在房主改设置时发 S505，小局入场只发了 S501（房间设置）
  → 客户端永远认为进攻方是 team 1 → 不轮换，且它的装机上报被服务端（第 1 局进攻方是 team 2）拒掉。
  现在 series 入场在 S501 之后、座位包之前补发 S505（带当前小局号、首局标志已清），顺序与参考实现一致
- **装不上弹 / 卡在最后画面**是上述问题的连锁现象：客户端按自己的（错误的）攻守判定装机、
  全灭后发出 `2011 (winner=1, planter=1, defuser=-1)`，而服务端处于 `reset` 且要求 `planter=-1` → 拒绝。
  先按根因修，若这两条仍复现再单独处理（需要新日志确认）
- 新增用例：小局入场的 S505 存在、`+176` 为当前小局号、首局标志已清，且普通入场不发 S505

## v0.6.6（2026-11-10，撤回）

- **撤回 `handleChannelMove` 的改动**：v0.6.4 里把「房间内重选当前频道」从回失败改成回成功，
  当时**没有任何日志证据**，属于自作主张的兜底。r13 的日志证明第二小局真正的卡点是
  relay 重复注册（已由 v0.6.5 修）。频道行为回到原样（房间内一律回失败，拒绝日志保持 Debug）
- 保留：relay 接管（v0.6.5）、爆破图池校验（v0.6.2）、复活每小回合 2 次与 relay 宽限（v0.6.1）、
  模式专属图（v0.6.3）、以及爆破房保留请求主题（v0.6.4 的地图对话框修复）

## v0.6.5（2026-11-10，真机第 1 轮反馈，续 3）

- **修「第二小局没有 relay」**：客户端重建场景后会用**同一个 relay key** 重新注册，
  而 `join` 只允许一个连接绑定预留（`reservation.bound`）→ 直接 `[Relay] duplicate registration rejected`
  → 第二小局双方都没有 relay 传输，角色上报到不了服务端（日志里紧接着就是
  `defense seeds forced without every character report` 与回合取消）。
  现在**接管**旧预留：把被替换的连接标记为「服务端主动关闭」（不算掉线）并关闭，再绑定新连接，
  一个座位始终只挂一条传输。日志 `[Relay] registration took over a rebuilt transport`
- 新增 `internal/net/relay_test.go`：同一个 key 二次注册必须接管而不是被拒

## v0.6.4（2026-11-10，真机第 1 轮反馈，续 2）

- **地图对话框只显示 3 张**：建房时我们把 theme 槽改写成「选中的地图自己的主题」（`rel_Village03_CityHall`
  → Village），客户端的地图对话框就停在该主题页 —— 爆破池里 Village 只有 3 张，点「全部」才刷出 6 张。
  现在**爆破房保留客户端请求的主题**（通常是 `All`），其它模式仍然写解析到的地图主题（有测试分别钉住）
- ~~频道移动~~（**已撤回**：当时没有日志证据，属自作主张。r13 的日志证明真正的卡点是 relay 重复注册）

## v0.6.3（2026-11-10，真机第 1 轮反馈，图池补齐）

- **补齐三个模式的专属图**：客户端 `MapMeta.xml` 里模式 8（僵尸）/ 12（狙击）/ 13（热血个人）的图列表是 **58 张**，
  而竞技/道具/队长/热血狙击是 **57 张**（= 我们 `game_maps.json` 的 57）。多出来的是两张只属于单一模式的图：
  `rel_Stadium03_StardustArena`（僵尸 + 热血个人）与 `rel_pirate02_frontal`（狙击）——
  两者 `isNotemTeamModeMap` / `isItemTeamModeMap` 都是 0，所以之前的 catalog 直接漏掉了它们，
  房主在这三个模式里选到会被拒（`map does not support the normal mode`），随机池也永远抽不到
- 实现：`world.modeExtraMaps`（8/12/13）+ `Maps.HasModeMap`，`Find` 与 `Candidates` 接入；
  `normalizeGameSetting` 的 ordinary-map 校验只对这三组放宽
- **对老模式零影响**：模式 1/3/14/18/20 的候选池、校验结果完全不变（有测试钉住：模式 1 仍是 57 张，
  且拒绝 `rel_Stadium03_StardustArena` / `rel_pirate02_frontal`）
- 测试：模式池数量 1→57 / 8→58 / 12→58 / 13→58 / 20→57；两张图在各自模式可建房、在竞技模式被拒

## v0.6.2（2026-11-10，真机第 1 轮反馈，续）

- **修「爆破开局闪退」**：客户端的建房对话框默认停在启动图（一张普通竞技图），
  `normalizeGameSetting` 的爆破分支原先**不做任何图池校验**（注释写了「以爆破池为准」但没实现），
  于是房间会带着竞技图开局 → 爆破模式加载一张没有爆破回合数据的图 → 客户端硬崩（无提示）。
  现在：①建房/改设置时，池外地图**替换**成爆破池里的同主题候选（不是拒绝，避免默认图把建房整体挡掉）
  ②开局前再校验一次，池外图直接拒绝开局（`StartUnavailable`），并在日志打 `[Bomb] the room's map is not part of the mission; refusing the start`
  ③开局成功打 `[Bomb] the round starts  map=...`，以后闪退一眼就能定位是哪张图
- 新增 `world.Maps.IsBombMap`，2 个用例钉住「池外被替换 / 池内保持不变」

## v0.6.1（2026-11-10，真机第 1 轮反馈）

r8 真机测出的两个问题，改动全部落在 `mode == 19` 内，老模式行为不变。

- **复活改为「每小回合 2 次」**（master 2026-11-10 更正：官方那句「最多复活两次」是**每小局**，不是整场）：
  `bombRevives` 按座位计数，**小局重开清零**；额度内走普通复活路径（`S708` 延迟照 `game_respawn.json`），
  额度用完才广播 `S974` 观察者
- **修「小局推不进下一局」**：客户端重载下一小局时会拆掉 relay 传输，`RelayDisconnected` 立刻释放座位，
  `roundAfterDeparture` 又因 `phase != playing` 直接 `cancelRound`，客户端停在「准备 / 禁止退出」界面。
  现在爆破系列进行中（`BombSeriesActive`）先**保留座位**并起 20 秒宽限（`bombRelayGraceWait`），
  客户端用同一个 relay key 重新注册即可接上；宽限到点仍无 relay 且游戏连接还在，才按原逻辑释放
  （该宽限后于 **v1.2.0** 改为 60 秒，与中继注册窗口对齐）
- **诊断日志**：`[Bomb] series started` / `[Bomb] next sub-round` 带 `map`；复活打 `[Bomb] revive used`；
  relay 宽限打 `[Bomb] relay transport dropped during the series; holding the seat` / `came back` /
  `did not come back`

## v0.6.0（2026-11-10，待真机验收）

爆破模式（`mode 19`）落地：整场三局两胜、每小局攻守互换、小局之间只重载场景、整场只结算一次。
既有模式（1/3/8/12/13/14/18/20）的行为不变：新增行为全部位于 `mode == 19` 分支或状态判空之后。

- **爆破（`mode 19`）**：白名单放行、独立图池（`MapMeta.xml` 的 `isBombmode` 六张，含只属于爆破的
  `rel_zombie_01_bomb` / `rel_Sudden06_Tank`）、系列数据写进 S510 尾部三 word 与 GameSetting `+172/+176`、
  炸弹状态机 0..6（`C2012` → 校验 → 广播 `S973`）、小局结果只认房主上报的 `C2011`、
  局号 0 基且 `attacking = 局号 % 2 + 1`
- **小局之间重载场景**：小局结束逐人发 `S705`（3 胜 / 2 负）→ 停表 → 5 s 横幅 → 局号 +1、攻守互换、
  `generation++`、重新 `bindLife` → 重发入场包（**沿用同一个 relay key**）→ 重新武装加载门等客户端上报 `C701`
- **整场结算一次**：`finishRound` 的判定链新增 `seriesWinner`，优先于比分比较；小局结束不发 S729、不落库、不发奖励
- **无复活**：爆破局的复活请求改为向全房广播 `S974`（场景对象号），本小局内不再复活
- **时间到**：未装弹 → 防守方赢下本小局；已装弹 → 本小局不结束，由炸弹自己的 60 s 决定
- **操作权**：装机限进攻方、拆弹限防守方、只有操作者能完成或中断自己的操作、只有房主能报爆炸；
  坐标只在装机时写入，之后每条上报必须与之一致；操作者离房会广播取消（装机 → 0，拆弹 → 5）
- **比分上限不结束小局**：爆破由目标决定胜负，杀人数不判负
- **兜底**：子局重开后 15 秒没人上报加载 → 服务端自己驱动倒计时并开局；已装弹 70 秒没人上报爆炸 →
  服务端自行判定爆炸；`2012`/`2011` 容许尾部多余字节（严格解析会直接断游戏连接，整场报废）；
  同一小局只广播一次观察者
- **建房校验**：mode 19 以爆破池本身为准，池内那两张 `normalMode=0` 的图不再被固定选图规则拒掉

## v0.5.0（2026-11-09）

队长战（`mode 20`）落地并**真机验收通过**；Relay 注册窗口放宽到 60 秒；管理后台修复翻页与钱包提示。
协议版本不变（717），既有模式（1/3/8/12/13/14/18）的行为不变。

- **队长战（`mode 20`）**：白名单与图池放行（图池就是无道具那批，客户端 `isCaptainModeMap` 与
  `isNotemTeamModeMap` 同一集合）、开局每队点名一名队长（S982）、队长阵亡/离房后转交或清空并在复活后
  重新下发、队长 ULTRA 用 C707（无对象 + kind 104）由 S715 只回本人。开局点名与开局包同一批次立即下发（与参考实现一致），
  之后的转交全部事件驱动。规则与真机记录见 `CAPTAIN.md`
- **队长战日志收敛**：INFO 只留每次任命的 `[Captain] announced`，开局武装、C2018、ULTRA 请求/被拒
  全部降到 DEBUG；建房被拒的日志也回到 DEBUG（保留 `mode`/`subMode` 字段便于排查）
- **队长战点名不再有延迟**：开局点名与开局包同一批次下发（原先 1 秒保险），
  `config/server.json` 与配置文档里的 `captain` 段同步删除
- **Relay 注册窗口 30 秒 → 60 秒**：客户端要等场景加载完才发 `ReqJoinRelaySession`，
  原版窗口是一分钟；注册被砍的后果是该成员整局没有 relay，别人看他站着不动
- **队长战：泡封中的队友不再接任队长。** 真机上出现「两人都是队长、只有一人能放大招」：`gspCreateCaptain`
  给角色打标记且协议没有清除标记的包，客户端自己的转交又跳过被泡封的队友，而服务端把泡封算作可接任 →
  广播了一个客户端不会选的座位。转交资格从 `Standing`（含泡封）收紧为 `Active`，没人合格就空着，
  泡封解除后再给。见 `CAPTAIN.md`
- **管理后台：翻页修好了。** 日志与对局记录两个列表的分页容器 id 写成了 `log-pager` / `res-pager`，
  而 `pager()` 按列表键去找 `logs-pager` / `results-pager`，找不到就静默返回 —— 这两个列表因此**从来没有
  分页控件**（`internal/admin/index_test.go` 现在盯着这个不变量）。同时修「每页条数」输入框在日志页不生效
  （查询用的是上一次服务端回显的值，不是输入框的值）
- **管理后台：钱包输入负数现在给人话。** 两个金额字段原来是 `uint32`，负数会让整个请求体解析失败，
  提示变成 JSON 类型错误；改成有符号读入并单独校验，返回「金币和点券不能是负数」

- **一键安装脚本补上管理后台提示**：装完的汇总里会说明后台默认关闭、怎么打开（`admin.enabled`
  与 `admin.token`）、面板地址是 `http://127.0.0.1:26110/`，以及远程请用 SSH 隧道而不是把
  `listenAddress` 改成 `0.0.0.0`
- README 新增「管理后台（可选）」章节（开启四步 + token 规则 + 拒绝启动的阈值），端口表补上
  `26110`，常见问题新增「管理后台打不开」
- **发布规则变更：Release 不再上传 `bfserver-install.sh`**，只放五个二进制包 + `SHA256SUMS`；
  脚本一律从仓库取（raw 的 `main` 或某个 tag），避免 Release 与仓库两份脚本不一致
- README 的「一键安装」改成 GitHub 惯例的写法：`apt update && apt upgrade` → 装 `wget`/`curl` →
  从 **main 分支**取最新脚本 → 运行；并说明脚本里锁着版本与 sha256，所以从 main 拿到的仍是
  「当前发布版」的安装器，想装旧版本把 `main` 换成对应 tag

## v0.4.0（2026-11-07）

管理后台完善 + 四种新模式（狙击 12、热血个人 13、热血团队 14、热血狙击 18）+ 补给与复活点修正 +
广场幽灵座位修复。协议版本不变（717），既有模式的行为不变。

### Added

- **狙击模式（`mode 12`）可以开局。** 它就是竞技模式的逻辑：两队、房间创建时报的时钟与分数上限、
  不放道具箱，服务端没有任何专属规则；狙击武器的限制在客户端自己做（Fantasy 的 opcode 目录里
  也没有任何狙击专用包）。服务端这一侧只做了三件事：建房白名单放行 12、
  `world.Maps.Candidates` 让 12 走 no-item 图池（客户端 `MapMeta.isSniperModeMap` 覆盖全部竞技图）、
  管理后台的模式名与战绩筛选补上「狙击」
- 地图池不需要新配置：`config/game_maps.json` 里的 57 张图全部落在客户端 59 张狙击图集合内
- **热血团队 / 热血狙击（`mode 14` / `mode 18`）可以开局。** 这两种是去掉「泡封—营救」阶段的竞技模式：
  命中最后一击直接死亡，客户端把击倒上报的 `32787` 里的「直接死亡」标志置真，服务端据此给击杀者
  记 pang（队伍总分同加）——这条规则在 v0.1.0 做竞技模式时就补上了。服务端只多做了两件事：
  建房白名单放行 14/18、`world.Maps.Candidates` 让两者走 no-item 图池
  （客户端 `isNotemTeamModeMap` / `isSurvivalSniperModeMap` 覆盖的正是这批图）。武器限制在客户端
- **热血模式有复活读条**：被击杀后照常走服务端的复活握手（`S708` 延时发点 + 客户端确认），
  不是僵尸模式那种自行复活；死亡上报照常处理
- **热血个人（`mode 13`）的出生点与复活点都由客户端决定**：开局服务端从不下发任何坐标（只发地图名与
  座位），入场位置一直是客户端自己决定的；复活时客户端确认的点也不再按队伍校验，报什么用什么。
  服务端只在客户端没报点时给一个兜底点（整张地图随机、不重复上一个）。热血团队/狙击（14/18）
  不受影响，仍按队伍分组校验
- **热血个人（`mode 13`）可以开局。** 它同样是去掉「泡封—营救」阶段的竞技模式，但没有队伍：
  每个座位自成一方，比分上限按**单人**击杀算。结算按参考实现（Fantasy 的 `SinglePvp`）走**全员平局**
  ——名次由客户端自己按比分排序，服务端只负责每人的统计数据与奖励。为了它参数化了四处写死的两队假设：
  `BattleLife` 的对手判定、开局队伍平衡校验、中途退人不判负、出生点归属（客户端权威）

### Fixed

- **被眩晕的座位吃不下击杀**：手雷或道具效果先把人眩晕，紧跟着那一击来的时候，击倒校验只接受
  `active` 状态，于是这一下被丢弃 —— 人既没被泡封也没死，击杀数与队伍分自然不涨。这就是
  「被手雷打过的角色踢爆不加分」。现在 `hittable()` 把 `active` / `stunned` / `recovering` 三种
  状态都算可被击倒，直接死亡也不再要求先有泡封（真机已复测通过）
- **广场幽灵座位（中继先报的那条路）**：杀进程时游戏连接与中继连接由两个协程分别发现。游戏连接先被
  处理时 `Disconnect` 已经收走座位和账号，中继处理器随后又把角色送回广场 —— 而那条 socket 已经关了，
  再没人会删这个座位。现在中继处理器发现会话已在退出就直接清理，不再送回广场
- **广场幽灵座位（清理窗口那条路）**：`Disconnect` 先清广场、最后才摘账号，中继处理器在这中间通过了
  「账号还在线」的判断，等它跑完 `leaveRoom`（里有同步结算）回来入座时，`Disconnect` 已经结束 ——
  座位又被建出来。现在 `Disconnect` 第一行就置 `closing` 标志，`enterPlaza` 入座前拒绝这种会话。
  广场入座全仓库只有这一个入口，所以管理台解散房间、踢人这些并发路径一并覆盖。
  道具模式杀进程 100% 复现的那个残留就是这条

- **感应地雷的物品 id 用错了**：客户端物品表里 205005 是 **「液态地雷 M01」**（国服没给中文名，等于没上架），
  真正的感应地雷是 **205009「液态地雷SF01」**（slogan「自动感应地雷」）。以前把 M01 当成 SF01 用，
  所以道具能出来但表现不对。粘稠手雷 E01-S 的 205004 本来就是对的。现在物品、武器定义（5009）、
  预置逻辑都改过来了

- **狙击（12）/ 热血狙击（18）没有强制狙击枪**：客户端不会自己限制武器，所以带步枪进房就拿步枪打。现在开局广播座位包之前，
  把每个座位的**主武器槽（18）**换成新手狙击枪（204001 练习狙击枪）——**只改这一局的座位数据**，不写数据库、
  不动背包、不碰外观槽；下一局会从玩家真实背包重新生成。204 段共 18 件物品全部是狙击枪（名称逐一核对过），
  其它段没有狙击枪，所以判定用 `itemID/1000 == 204`

- **热血个人只剩一个人时不结算**：这个模式没有两队可以判负，所以退人时原本只处理「全退光」的情况，
  剩一个玩家时回合会一直挂到时间结束。现在剩最后一人就直接结算——**结算内容和正常打完完全一样**
  （全员平局那一套），不为这种情况另造一个判胜结果

- **热血个人的出生点只用一组（11-18）**：真机实测发现第二组（21-28）**和第一组指向同一批位置**
  （复活在 26 号的人正好站在 18 号上），所以混用两组会让两个人落到同一处。现在只用第一组的 8 个点
  （这 8 个点已实测互不相同，够 8 人房用），标记发放后保留 6 秒，同时复活的人一定拿到不同的点
- **热血个人复活时几个人挤在同一个出生点**：服务端选点时只避开了「自己上一次用过的点」，没有避开别人刚用过的。
  真机日志里出现过三个座位在 6 秒内先后拿到同一个标记（26 号）。现在每个标记发出后会保留 6 秒不再派发，
  同时复活的座位一定落在不同点上；点池用完时退回「最早解冻」的那个

- **狙击（12）、热血狙击（18）、热血个人（13）没有弹药箱**：这三个模式的弹药箱在客户端，服务端只负责
  摆放和广播拾取（和僵尸模式同一套）。现在把这三个模式接进补给线路：房主的点位报告会被接受、
  箱子按间隔刷新、拾取会广播给全场并单独告诉拾取者箱子的种类。热血团队（14）暂不接入

- **「随机地图」其实不随机**：`world.Maps.Candidates` 按配置顺序返回，建房和开局两处都取 `candidates[0]`，
  所以只要模式和主题相同就永远是同一张图；而且开局解析出的图名会被钉回房间设置，同一房间连打也一直用
  同一张。现在改成**每局开局重新抽一张**，随机房打完回房间时把钉住的名字清掉，房间卡恢复显示「随机」
- **「随机热门」会让建房失败**：以前只认 `""` 和 `Random`，客户端发来的 `Random_Hot` / `Random_Hot_Dif1`
  被当成具体地图名去查，找不到就报 `unknown map resource`。现在按 `Random` 前缀识别随机族，并把客户端
  发来的标记原样存进设置第四个字符串——它只影响显示，「随机热门」按等概率抽（原版的权重表没有搬过来）

- **空服务器上报错**：`ListResults` / `ResultPlayers` 用 `var out []T` 声明，没有记录时 Go 把 nil slice 编码成 `null`，
  「战绩」「日志」「已封禁」三个列表一 `map` 就抛异常（新服第一次打开必现）。服务端改成返回 `[]`，
  前端也加了 `listOf()` 兜底
- **「原因」列永远显示「比分」**：`game_results.end_reason` 以前写死 1。现在按 `timeExpired` 写
  `2`（时间到）/ `1`（比分）；表的 `CHECK (end_reason IN (1,2))` 本来就允许两个值
- **房间「阶段」显示「未知」**：新建但还没开局的房间内部 phase 还是 0，`phaseName()` 没有这个分支。
  现在建房时就置为 `phaseOpen`，并且 0 也归为「等待」
- **房间「锁」列看不懂**：这一列原本是 `PasswordRequired`（房主有没有给房间设密码，客户端列表里
  就是那把锁），值和房间是否开局无关。标题改成「密码」，值改成「有密码 / 无密码」并带 tooltip；
  同一张表补上房主（显示昵称，悬停看座位号）
- **战绩详情要滚到页底才看得见**：改成左右两栏，点表格任意一行直接在右侧展开结算数据（窄屏自动
  上下堆叠并滚动到详情）；选中行高亮
- **导出 CSV 的鉴权头写错了**（`Authorization: ***<token>`），导出一律 401；改成 `Bearer <token>`
- **管理后台根路径是 catch-all**：`/favicon.ico` 这类请求也会拿到整页 HTML 加 200，现在除 `/` 外一律 404
- **按钮点了没反应**：任一请求失败时内联 `onclick` 的 Promise 没人接，现在统一挂
  `unhandledrejection` → 右下角 toast 显示错误
- **文档写错了 CSV 的鉴权方式**：`docs/admin.md` 说导出走 `?token=` 查询参数，实际服务端
  **从不接受 URL 上的 token**（那会把 token 写进浏览器历史和日志）
- **对着已经消失的行操作时，界面会留一行幽灵**：踢人 / 封号 / 解散的目标可能在你点之前就没了
  （玩家下线、别的管理员解散了房间）。服务端本来就回 404/400，但前端只在成功时才刷新列表，
  那行会一直挂在屏幕上。现在无论成败都重载列表（失败时 toast 说明原因），并且请求在途时按钮置灰，
  连点不会发两次

### Added

- **六个列表都能翻页**（在线玩家 / 房间 / 战绩 / 日志 / 查玩家 / 已封禁）：以前只看得到最新 N 条，更早的根本看不到。
  服务端 `players` / `rooms` / `logs` / `search` / `bans` / `results` 统一返回 `{total, offset, limit, items}` 并接受
  `limit` + `offset`；页面统一渲染「上一页 / 第 x / y 页 · 共 N 条 / 下一页」
  - 日志翻页时自动关掉「自动刷新」（否则 5 秒后窗口又滑回最新），翻回第一页再勾上即可
  - 列表变短（比如最后一页唯一的账号被解封）时自动退回最后一页，不会停在空白页
  - 每页条数可调：战绩 10~200、日志 10~500

### Changed

- **管理后台默认关闭，token 清空**：仓里的 `config/server.json` 现在带 `"enabled": false` 与
  `"token": ""`。后台本来只绑 `127.0.0.1`，但“开箱即开 + 仓库里公开的示例 token”这个组合
  不该是默认值。开启方式见 `docs/admin.md`（启用时 token 必须自己填，否则服务端直接拒绝启动）。
  旧的示例 token 已进入公开提交历史，**不要再用**
- **「操作」页改金币会写错人**：原界面没说要填角色 ID，填反了（昵称/账号名）或只填一个金额时，
  另一种货币会被写成 0。现在明确标注要填**数字角色 ID**，并强制先点「核实」——核实后显示昵称
  与当前金币/点券，金额框自动预填，未核实时「写入钱包」禁用；从「查玩家」点「改钱包」进来会
  自动核实
- **「查玩家」「在线玩家」两个表都加上了角色 ID 列**（等宽字体、点一下复制），这是改钱包需要的值
- 「查玩家」和日志过滤框**回车即查**
- 布局整理：表格统一包滚动容器（窄屏不撑破页面）、抽出的 `.panel` / `.split` 双栏、页签加一句
  说明、按钮分 primary / danger、数据库异常时把错误文本显示出来

### 日志

- **被丢弃的命中现在说明原因**：`[Life] event dropped` 带上事件类型、来源座位与双方状态，
  「这一下为什么不记分」不用再猜
- **踢击日志同时给出双方状态**：`peer kick` 增加 `victimState` / `actorState`，
  泡封—踢爆链路出问题时能直接看出卡在谁的状态上
- **复活点下发是 debug**：`[Respawn] offered` 记录服务端每次给出的标记，排查「几个人叠在同一个点」时用
- **狙击装配也是 debug**：`[Sniper] loadout forced` 每个座位一行，`info` 级别下不进日志——
  一局 INFO 仍然是 3 行骨架（僵尸局 4 行），只有出现夹断时才会多出 `[Round] settlement clamped`
- 日志约定与关键事件速查补进 README（子系统前缀、级别含义、以及该 grep 哪几句）

## v0.3.2（2026-11-06）

真机验收通过。这一版加了**管理控制台**，并修掉四类实战问题：广场幽灵座位、同一会话重复退房、
复活装备判断错误、点券上限缺失。

### Added

- **管理控制台**（独立端口，默认 `127.0.0.1:26110`，与游戏进程共用但互不拖累）：概览、在线玩家、
  房间、日志、查玩家（含已封禁列表）、战绩、操作、配置八个页签。可踢人、解散房间、封禁账号、
  改金币/点券、发全服公告、在线改白名单字段的配置（校验 → `.bak` → 原子替换，失败不落盘）。
  鉴权用 `Authorization: Bearer <admin.token>`；弱 token 拒绝启动；连续 10 次失败封 60 秒；
  响应头带 CSP、`X-Frame-Options`、`nosniff`；页面内不出现 token。详见 `docs/admin.md`
- **房间密码**：C402 携带的密码文本写入 `room.password`，加入时比对（不匹配回错误码 4），
  空文本即开放房；房间列表带房主昵称
- **新手手雷补齐**：205003（手雷）、205004（黏性雷）、205009（感应雷）三件都预置，新角色背包内
  各 100 个，手雷仍穿在槽位 21
- **重复登录接管（kick_old）**：同账号第二次登录踢掉旧会话，不再让两条连接共用一个账号
- **TCP keepalive**：空闲 15 秒开始探活、间隔 15 秒、4 次未应答判死（约 75 秒发现断线），能穿透
  连接里的 `*tls.Conn` 包装；`network` 与 `relay` 的空闲超时允许为 0（默认 0，不因空闲踢人）

### Fixed

- **广场幽灵座位**（真机报障）：退对局回广场时座位已登记进目录，但入座的首个包发不出去就直接
  返回，`inPlaza` 没置上 —— 座位永久占用（别人列表里一直有这个人），重登被拒
  （`character is already present on another connection`）。现在：座位一登记就置标志；任何后续
  失败回滚座位并广播离开；断线**无条件**清座位；登录时清掉残留座位（不用重启即可自愈）
- **同一会话重复退房**：管理员踢人与玩家自己退房（或断线）并发时，两个 goroutine 各跑一遍退房，
  出现重复的离房广播和两次房主移交；`session.transitionMu` 让退房串行化
- **点券上限缺失**：后台写点券只受列宽限制（`2147483647`），现与金币统一为 1 亿
  （`store.MaxCash`），HTTP 层与游戏层各夹一次
- **管理后台三处安全问题**：空 token 时 `ConstantTimeCompare("","")` 恒为真（现在拒绝启动）；
  绕过 `New()` 构造时限流器缺失；写余额只在 HTTP 层夹紧（现在游戏侧再夹一次）
- **复活装备判断**：只有「已装备且数量非零」的装备才缩短复活等待，空槽位不再参与计算
- **对局中途退房不再取消整局**：只有某队一个座位都不剩才判负；loading/countdown 阶段仍取消；
  中继掉线立即释放座位。离开通知不再依赖离房者的死连接
- **金币上限提到 1 亿**，新角色初始 1000 万（原 100 万）
- 管理控制台端口被占用时只记错误日志，不再拖死游戏进程；控制台 panic 有 recover

### Docs

- 新增 `docs/admin.md`；`docs/database.md` 补手工改余额的 SQL；`docs/configuration.md` 补
  `admin` 段与「空闲超时为 0」的语义；README 补控制台入口与已知限制

### Note

- 发布树不含 `_test.go`：本轮的回归测试（广场座位 4 例、后台 8 例、配置 token、重复登录）
  随提交历史保留，需要时从历史取回

## v0.3.1（2026-11-04）

**无协议与玩法改动**：行为与 v0.3.0 完全一致，只做仓库与日志的整理。

### Changed

- **仓库合并**：僵尸模式自 v0.2.0（提交 `46e6033`）起在 `feature/zombie-mode` 分支开发，
  以 `d7c2b4b` 为定稿快进合入 `main`。原先独立的 `bf-go-server-zombie` 目录不再存在，
  此后一个仓库、一条 main，同时含模式 1（竞技）、3（道具）、8（僵尸）
- **日志级别收敛**：按 README 既有约定（INFO = 一局的骨架，DEBUG = 单个包的故事）把僵尸与道具
  模式里「每发生一次写一行」的输出降到 DEBUG —— `seat turned`、`conversion announced`、
  `the king fell/left`、`ultra`、`respawn request`、`box taken`、`item packet forwarded`、
  `[Supplies] pickup/item used/slot switched/box created`。INFO 现在一局竞技/道具局 3 行、
  僵尸局 4 行
- **日志前缀统一**，便于按 token grep：`[Round] cancelled`、`[Round] settlement clamped`、
  `[Room] creation rejected`、`[Supplies] map report`（每个补给点的明细降为
  `[Supplies] map report detail`，DEBUG）
- 文档与默认版本号对齐到 v0.3.1（`cmd/bfserver/main.go` 的默认 `Version`、README badge 与示例）
- **单元测试移出发布树**：`go build` 本来就不把 `_test.go` 编进二进制（带与不带测试文件的构建产物
  逐字节相同），按发布口径只保留发布代码；回归测试需要时从历史取回
  （`git checkout f80a083 -- internal/`）。README 新增「发布流程」小节，写明版本号、产物、
  `BIN_SHA256` 与 Release 资产四处必须同时更新

## v0.3.0（2026-11-03，僵尸模式）

v0.2.0（道具战）之上移植僵尸模式（mode 8），真机验收通过后的定稿版本（提交 `d7c2b4b`，
标签 `v0.3.0-zombie-r13`）。规则、限制与验收清单见 `ZOMBIE.md`。

### Added

- **僵尸模式（`mode 8`）现在可以开局。** 2015 客户端不自带这个模式的规则（kr-812
  `ZombieModeMgr`，`sub_53AB30`），只对服务端下发的原生换队通知（S504）作反应，所以
  服务端主持整局：开局全员人类（team 1）；开局 5 秒后随机一名人类变僵尸王（team 14，
  客户端把第一个进入该队的座位显示成王）；人类死亡上报（C2S 515，客户端在死亡时发空
  换队请求）转成小僵尸并走正常复活流程，小僵尸再死继续复活且不限次数；僵尸王不复活，
  它倒下或离房即判人类胜；没有人类时判僵尸胜；180 秒到判人类胜；客户端自己的结束上报
  被忽略。
- **地图沿用竞技/道具的普通图池**：原版把僵尸大战开在所有无道具地图上（2018 万圣节
  活动原文 "모든 노템전 맵"，韩服最常见的僵尸图「서든어택 제3보급창고」就是
  `rel_Sudden01_Warehouse`）。`Random` 也从普通图池抽；`rel_zombie*` 属于模式 16 的
  PVE BOSS，与本模式无关。人数当时维持 8 席（4v4 上限，后于 **v1.2.0** 的「普通模式扩到
  十二座」改为 12 席），与世界服的房间宽度无关。
- 结算支持服务端裁决的胜方：S729 写入真实队伍（含 team 14）与 winner=14，僵尸局改用
  逐人 S705 胜负字（3 胜 / 2 负），因为两队比分表达不了 team 14；回到等待房时把
  team 14 复位成 1。落库仍按两队的 CHECK 约束映射（team 14 → 2），**不需要数据库迁移**。
- 复活点使用 team 14 的编号组（141~148），沿用道具战那套队内分段算法。

- **僵尸王大招**：能量满时僵尸王按 SHIFT 发 C707（对象字 -1、种类 104），服务端只校验
  发送者是本回合的僵尸王，并只给它回 S715 `gspPveItemUsed`（三个 u32：seat / kind /
  无意义字），效果由王的客户端自己广播。包体取 cn-717 `sub_7F4370` 的三个 u32。
- **复活按参考实现走**：转换后的座位靠客户端收到重复的 S504 自己复活，服务端默认
  不发复活包（`zombie.serverRespawn: false`）。若实测我们的客户端像竞技/道具那样等
  S708，把这个开关置 true 即可，服务端会用 team 14 的 141~148 出生点组派复活点。

### Changed（静态分析第二轮）

- **复活改为按需应答**：默认仍不主动发复活包（参考实现的路线），但只要僵尸座位自己发
  C713/C32904 请求复活，服务端就标死并按 team 14 的编号组（141~148）下发 S708，
  "客户端等服务端复活"的版本也能跑；`zombie.serverRespawn: true` 保留为主动方案。
- **模式 8 接受 0~15 的子模式**：该模式客户端没有规则，子模式只做回显，避免建房被
  `unsupported room sub mode` 拒掉。
- 结算行的队伍映射下移到 store（线上仍带 team 14）；S504 放开 team 14/15；
  修复转化座位留在 death 状态、战斗流兜底认错人、超时胜的 S705 胜负字等问题
  （详见提交 `0522ad6`）。

- **C515 的包体不再校验**：僵尸局里玩家死亡就是这张包（参考实现 kr-812 `sub_76C090`），
  如果某个构建在包里带上 seat/team 两个字，原来的"必须空包"校验会把死亡上报直接拒掉；
  现在僵尸局不读包体，只认发送者自己的座位（等待房的换队请求仍然要求空包）。

- **僵尸模式的弹药补给已实现**：房主 C702 报点位，服务端按间隔刷箱；双方都能捡，捡到广播
  S712 让箱子对所有人消失，不发放道具（弹药在客户端），也不做队伍限制（僵尸捡=抢走）。
  客户端自建的箱子在僵尸局同样转发登记。日志 `[Zombie] box taken` / `[Supplies] map report`。

- **复活读条修正**：转换通知（S504）不再在死亡瞬间广播，而是延后到复活等待结束（`game_respawn.json`，默认 7s，道具可减）；服务端内部仍立刻改队伍，保证敌我判定和胜负判定即时。这样人类/小僵尸都会先走完读条再变身、复活。
- **真机第二轮**：弹药箱拾取补发 S715（客户端据此生效）已验真机通过；超时判人类胜、选王候选、僵尸局道具转发、复活请求都加了 info 级诊断。

- **复活交给客户端，读条时长按机型实测配**：僵尸模式不再下发复活点（`serverRespawn` 开关已删除），死亡上报后服务端只改队伍并按 `zombie.humanTurnMs`（默认 12000）/ `zombie.zombiniTurnMs`（默认 18000）延时广播变身通知；数字是从死亡到通知的绝对时间，已含基础等待与死亡动画。

### Known limitations

- 普通地图是否带 team 14 的出生点组未实测（只在 `serverRespawn: true` 时才用到）。
- 僵尸模式的结算**没有比分横幅**（原版只显示"人类胜利/僵尸胜利"），所以团队总分不参与显示；
  待真机确认的是"客户端是否认 team 14 这个胜方"（S729 winner=14）。
- 死亡上报假设：客户端在模式 8 死亡时发 C2S 515；若它只发普通死亡上报，
  `LifeDead` 那条兜底会接住。

## v0.2.0

### Added

- **道具战（`mode 3`）现在可以开局。** 2015 客户端自己保有这个模式的规则
  （kr-812 `sub_53AB30` 为它建的是普通 `ModeMgr`），所以服务端只补上原版由
  服务端负责的那几件事，箱子本身仍由客户端表现：
  - **箱子来自客户端，不由服务端刷**：2015 客户端自己生成箱子并通过
    `32832 gppCreateMapItem` 通报（这张包在客户端表里是**双向**的，所以既可能
    走中继也可能走游戏连接，两条都接），转发时服务端登记编号、种类和**颜色**
    （0 任意 / 1 红 / 2 蓝），拾取仍然是服务端广播 `S712`/`S713`，其他玩家才会
    看到箱子消失。地图点位开局就有箱子、复活后玩家身边刷一个自己颜色的箱子，
    都是客户端这一侧生成的。
  - **地图报告只做记录与校验**：房主的 `C702 gcpGameReportMapData` 仍会被解析
    （点位、种类、队伍、刷新上下限），但**默认不据此刷箱子**。
    这里要分清两件事：箱子的刷新本身是正常的，**由客户端负责**（房主客户端按
    地图资源自己生成、按自己的间隔补）。
    参考实现的代码里确实挂着一条服务端刷箱路径（`SupplyBinding` →
    `RoundSuppliesReported` → `StartSupplies`，2015 版也会挂载，它只被
    `modern_rooms` 之外的公共分支排除在外），但那条路径**必须先收到房主的 C702
    才有位置可刷**；作者反馈它在他的实现里刷不出箱子（最可能是 2015 客户端的
    道具战根本不发 C702），所以实测表现就是“服务端不生成、只记账转发”。
    实测（2026-11-02 真机日志）修正了这个判断：房主的 C702 **确实会到**
    （`points=4 refused=0 intervals=true`，种类和队伍全部通过校验，说明十五个向量的
    顺序猜对了），而 2015 客户端**并不会自己放地图点位的箱子**——一局里桌子上一
    个都没有。所以服务端刷箱现在是**默认开启**的：开局立刻在每个点位放一个箱子，
    之后按各自间隔补。
  - **未知箱子也认**：既然箱子由客户端创建，服务端没登记过编号的拾取请求同样
    成立（种类要在 `ItemSpecItem` 清单内，两个道具槽仍然限制持有量），否则一旦
    客户端换了创建包的时机，整局道具就全捡不起来。
  - **颜色规则**：红/蓝跟队伍**固定绑定**，别队的箱子客户端自己就不让捡
    （kr-812 `sub_6378A0`）。服务端对客户端自建的箱子只按 `32832` 里的颜色字
    记一条 WARN 后放行——颜色字编号尚未在真机确认，映射错了会让玩家连自己的箱子
    都捡不起来；地图点位箱（颜色来自房主报告）仍然硬拒别队的。
  - **拾取与发放**：`C707 gcpEatItem` 通过后广播 `S712 gspItemEaten` +
    `S713 gspAddItemToSlot`。会被拒的只有三种：种类不在 `ItemSpecItem` 清单内、
    箱子是本局**已知点位**上的别队箱子、以及**两个道具槽都占满**（此时箱子留在
    原地给别人）。2015 客户端是**两个**道具槽（参考实现
    `native_item_slot_count: 2`），拾取先填第一个空槽。
  - **死亡不清道具**：手上的道具在死亡后保留（只要没用掉就一直在槽里），所以
    重生流程不碰道具槽状态。
  - **使用与切槽**：`C708 gcpUseItem` 花掉**当前选中槽**并广播 `S714`；
    `C744 gcpSwitchItemSlot` 在另一个槽有道具时切换选中并广播 `S747`（`result=0`），
    没有可切的目标时只回给请求者（`result=1`，客户端保持原选择）。客户端把
    这个操作叫“按 Alt 交换两个道具的顺序”，只有两槽都有道具时才成立。
  - **丢弃/投掷**：`C728 gcpReqCreateItem` 由服务端分配箱子编号并广播 `S711`，
    之后拾取同样走上面的校验。
  - **道具包按原连接回转发**：客户端对同一个 opcode 在游戏连接与中继连接上是
    分开分派的，所以从哪条连接来就必须往哪条连接回。此前一律优先走中继，导致
    使用方的效果包收到了、其他玩家那条连接上却没有——场上表现就是"香蕉／炮台／
    隐身／空袭／变身只有自己看得见，对面毫无反应"。
  - **扔出的道具会清槽**：`C728` 如果是把手上的道具扔出去，服务端必须同时清掉
    该道具占的槽位，否则服务端一直认为两个槽都满着，之后所有拾取都被拒
    （日志里的 `every item slot is taken`），而客户端那边实际只有一个道具。
  - **击倒不再凭空掉问号箱，复活箱保留**：`kind=0` 的随机箱请求有两种来源——
    击倒时和复活后几秒。2015 原版只有后者。真机日志显示复活箱在复活请求之后约
    4.7 秒由**同一个座位**发出，于是现在按"复活窗口"区分：复活后 12 秒内的
    `kind=0` 请求被接受，并且带上该座位的队伍颜色（客户端据此画成红/蓝箱）；
    窗口之外的随机箱请求拒绝。
    真正把手持道具扔出去（`kind` 非 0）始终允许，并且会清掉对应槽位。
  - **4 种"拾取即生效"的道具**（10/11/15/16）不占槽位，单独处理。
  - **`S714` 必须照发**：曾经推断"客户端自己会通知其他人，服务端不必发"，结果是
    一整局道具全都按不出来——使用方客户端要靠这个包才应用效果。已改回始终广播。
  - **内容物种类不再做白名单**：客户端自己决定箱子里是什么，而且它拣起箱子时本地
    就把箱子删了，服务端按种类拒绝只会让"箱子消失、手里什么都没有"。现在任何种类
    都放行，只在遇到本服务端不认识的种类时记一条日志。
  - **发放补两次**（350ms 与 1.2 秒各一次），都只在"该槽仍持有同种道具"时才补：
    真机里客户端偶尔会丢掉第一次发放，一次重发不一定够。
  - **死亡不清空道具槽**（原版行为）：死亡后手上道具保留。
  - **复活时强制清空道具槽**（成品决定）：客户端复活后道具栏是空的，而重发
    `S713` 它并不接受（试过，HUD 依然是空的），于是服务端保留道具只会制造
    "看不见却还能被用掉"的幽灵。现在复活时把该座位的两个槽一起清空，两边一致，
    复活箱可以立刻拾取。
  - **失配自愈改为只覆盖 slot 0**：不再整表清空，避免把玩家真持有的另一个道具抹掉。
  - **补发不发往倒地的座位**：重发的 `S713` 只在座位处于活动状态时发出，避免道具
    在客户端正在走死亡/复活流程时送达（那可能正是"复活后道具栏被清空"的诱因）。
  - **发放补一次**：真机日志里有一次 `S713` 没在客户端生效（那个变形的道具服务端认为
    已持有、客户端根本没显示），于是服务端的两槽记账整局都是"满"的。现在同一次
    发放会在 350ms 后再补一次——**只有在那个槽仍然持有同一种道具时**才补，用掉的
    不会补回来，所以是安全的幂等重发。
  - **拾取不再被服务端的槽位判断挡住**：客户端只会在它认为自己能拿的时候请求拾取，
    而服务端那套两槽记账只要和客户端失配一次（例如某个道具客户端没显示出来），
    之后整局都捡不了。现在拾取一律接受；如果服务端认为两槽都满，就替换 slot 0 并
    记一条 WARN，把状态自愈回来。
  - **未知编号的箱子不再发放**：以前为了让"服务端没见过创建过程的箱子"也能捡，
    对未知编号一律放行；结果重复/过期的拾取请求会多进一个道具，占住槽位、之后
    什么都捡不了（所谓"幽灵槽位"）。现在未知编号只记日志不发放。
  - **槽位：选中的槽空了就取另一个**：客户端保有自己的一套"当前选中槽"，用它
    指定的那个道具用掉之后，下一次使用请求常常指向另一个槽里的道具。服务端原来
    只认"当前选中槽"，于是这次请求被当成"没有道具"丢弃——场上表现就是"槽里明明
    有道具却按不出来"。现在选中槽为空时自动取另一个有道具的槽
    （真机日志里 5 次连续失败就是这条）。
  - **中继上没建模的 32xxx 一律转发**：炮台状态（`32895`）、道具改变角色外观后的
    复位（`32812`）、角色表现数据（`32889`）这些原来都被服务端吃掉了，于是
    "炮台只有自己看得见""金刚变身对面看不到"。现在道具战里凡是中继自己不会转
    发的 32xxx，都由服务端转给其他玩家；中继本来就会转的（移动、伤害等）跳过，
    避免重复。
  - **小地图物件不是箱子信封**：`32832` 除了 40 字节的箱子创建，还会承载客户端
    的小物件（扔出的香蕉是三个字：object / kind / owner）。这类包原样转发、不按
    箱子登记，也不再刷 WARN。
  - **中继侧的道具包**：`32832`/`32824`/`32829`/`32888`/`32894`/`32909`/`32929`
    不在中继白名单里，以前会被静默吞掉。现在只在道具战房间里转发，并且补上了
    成对的效果包：`32830 gppEndMagnet`、`32831 gppEndFreezeCannon`、
    `32833 gppStepOnBanana`、`32882 gppGhost`、`32818 gppStickGrenadeTo`、
    `32899 gppStormDamager`、`32914 gppEndDarkCircle`、`32915
    gppDeleteStormDamagerAOE` —— 缺了"开始"对面看不到效果，缺了"结束"效果永不
    解除（冰冻整局不解就是这条）。转发时从哪条连接来
    就从哪条转发，对端没连中继时退回游戏连接），游戏连接上收到的同样处理。
    `32832` 会顺带解析创建信封：
    能解出但种类不在清单内、或队伍号越界的**不转发**；解不出来的原样转发（布局
    猜错不该让箱子从对端视野里消失）。
- 箱子编号从 `0x62000000` 起分配：避开角色对象（`1000000 + 100000×座位`），并
  把 `0x63000000` 留给参考实现分配给 NPC 击杀 Lucci 掉落的那一段。
- 道具战的箱子种类固定为 cn-717 的 `ItemSpecItem` 十五项（101/102/108/109/115/
  120/123/127/128/130/136/137/138/139/141），`0` 表示随机箱。
- 走中继的那条路也补齐了闭环：客户端自己创建的道具箱会被按自己的编号登记，
  之后对该编号的拾取仍会广播 `S712`/`S713`，不会因为“不是服务端建的箱子”而被丢掉。

### Changed

- `normalizeGameSetting` 现在放行 `mode 1` 与 `mode 3`；换成道具战后地图按
  `itemMode` 标志校验，竞技模式仍按 `normalMode` 校验。其他模式（8/13/16/101
  等）继续拒绝，直到各自的回合逻辑移植完成。
- 版本号升到 `0.2.0`，安装脚本同步到 `v0.2.0` 的发布资产。

### Sanity checks

- 地图报告里的坐标必须落在 `±100000` 内、种类必须小于 `65536`，否则整份报告按
  布局不匹配处理（记 WARN、不生效），避免解析错位时在地图外刷出箱子。
- 宿主给的刷新间隔超过 10 分钟或上下限颠倒时，按默认 15–30 秒处理。
- `C707`/`C728`/创建信封的尾部多余字段只记不报错：布局猜错时不应连带把整局
  拾取功能关掉。
- 拾取/使用/切槽/投掷都只在**对局进行中**生效，并且先确认会话仍持有它所在的
  座位；等待房间、加载阶段和已离开的会话都改不动道具槽状态。地图报告是全流程里
  唯一允许在加载阶段到达的包（房主在地图加载完就发）。

### Verified on a real client (2026-11-03)

All fifteen item kinds of the 2015 item sheet were exercised on real clients and
behave correctly: booster, shield, ghost, needle, freezeCannon, medipack,
camouflage, polymorph, banana, teamAngel, airBomb, turret, bazooka, machinegun and
shieldField. Also verified: the map-point boxes spawn and refresh, the respawn box
appears in the seat's team colour, a knock-down no longer drops a box, a full item
bar does not take a box it cannot hold onto (known caveat below), the two slots
and the Alt switch work, and the item bar is empty after a respawn.

Known caveat: the air strike (kind 136) shows its effect on both clients but deals
no damage. The log shows the client sends no area-effect packet for it (only the
direct-use packet and the object deletions), which this server forwards verbatim,
so the damage path is inside the client; nothing on the server side is missing.

### The itemMode configuration block is gone (2026-11-03)

The four switches only ever described how the item battle was being figured out, and
every one of them is now settled: point boxes are always spawned from the host's map
report, a client-made box with the other team's colour is logged and allowed, the
server always grants the picked item, and only the respawn box is honoured. They are
removed from `config/server.json` and from the `Config` type, and the behaviour is
stated where it is used. A configuration file from an older build has to lose the
`itemMode` block: the loader refuses unknown keys, and the shipped
`config/server.json` matches what this build expects.

### The item grant is sent once (2026-11-03)

A grant used to be repeated at 350ms and 1.2s in case the client dropped it. The
logs show that the client sometimes ignores the grant of the second slot even
though both copies were delivered, so the repeats were removed: the cause is a
client-side acceptance condition, not a lost packet, and extra copies only risk a
phantom item in a slot the client never filled. `supplies.go` documents what to
look for if this is ever chased.

### Known limits

- 这一版的道具战**尚未在真机上验收**。包布局取自 2015 客户端的读取函数
  （报告 `kr-812 sub_5312F0`、创建信封 `kr-812 sub_530570` / `cn-717 sub_5677F0`、
  拾取 `cn-324 sub_4672B0`、丢弃请求、`gspAddItemToSlot` 三字组），其中
  `C702` 的十五个向量按对象布局顺序解出，若真机报告的形状不同，日志里会出现
  `map supply report rejected`，此时箱子由客户端经中继自行同步，模式仍可玩。
- 道具战没有服务端反作弊：命中、伤害与效果判定和竞技模式一样来自客户端上报。


## Unreleased

### Added

- **`tools/bfserver-install.sh`** - a one-shot installer for Debian 12+ amd64
  cloud hosts, aimed at people who have never administered a Linux server. It
  installs MariaDB, creates the database and account, downloads the v0.1.3
  release binary and the matching source tree, applies the fourteen migrations
  in version order, writes `config/server.json` (including
  `relay.advertisedAddress`, which defaults to loopback and would otherwise
  break every remote client's relay connection), generates the 26102
  self-signed certificate, and registers a hardened systemd unit. Verified end
  to end on a clean Debian 12 host: install, restart, re-run as an update, and
  uninstall. The database password is generated, written to
  `config/server.json` (600) and `/root/.bfserver-secrets` (600), and never
  printed or logged - the banner only says where to find it.


## v0.1.3

### Fixed

- **`P32925` (respawn complete over the relay) is now handled.** A client whose
  `C704` was rejected used to stay in the confirmed state for the rest of the
  round, and every later knockdown/stun of that player was refused, silently
  dropping the score for each kill. The completion now arrives on either path.

- **A respawn confirmation could be rejected**, which skipped the `S707` broadcast
  that tells every observer the respawn finished. The client answers `C704` with
  the marker it actually used; when that differed from `S708` the server refused
  it (three times in one session). A marker inside the team block is now adopted
  instead of rejected, so observers stay in sync; anything outside the block is
  still refused.

- **A character could store more experience than the level table allows**, which
  then made `S105` impossible to build at login (`user stat identity or value`).
  Settlement now clamps the total to the last threshold, exactly like the
  reference's `Advance` (`min(experience + gain, thresholds.back())`).

  The result screen (`S729`) is built from the same clamped value, so it can no
  longer show more experience than the database keeps, and both the result row
  and the packet report the gain that was actually applied (zero at the cap). A
  stored value above the table no longer underflows the unsigned subtraction.

### Changed

- **Settlement clamps experience and Lucci through one shared helper**
  (`store.ClampGain`), so the database row, the result screen and the stored
  balance cannot drift. The stored baseline is pinned to the cap with
  `store.NormalizeTotal` before the gain is applied, because
  `game_result_players` enforces `before + gain = after` - a clamped total with
  the old over-cap baseline would fail the insert and abort the whole
  settlement. The sum is computed in 64 bits (a stored total near the uint32
  ceiling would wrap when no cap is configured), and the reported level is
  pinned to the table's 1..200 range.

- **The wallet is capped at 10,000,000 Lucci.** Settlement stores the clamped
  total and both the result row and `S729` report the gain actually applied, so
  the interface never promises coins the database did not keep.


- **Logging follows one rule: INFO tells the story of a match, DEBUG tells the
  story of a packet.** A respawn now emits a single INFO line carrying the
  offered marker, the marker the client confirmed, whether the client's value
  was adopted and whether the state machine moved. The repeated `C704` a client
  sends after it is already active is DEBUG only, the single per-respawn line is
  DEBUG as well (dozens per match is noise for whoever runs the server), and the
  raw-body dump used while chasing the marker mismatch is gone. A match now
  announces itself with
  `[Round] started` (team sizes, duration) and `[Round] ended` (winner, both
  scores, why it ended), so a log file can be read as a sequence of matches
  instead of a list of respawns. Four cases that used to hide in the debug
  stream are now WARN because the player notices them: a rejected `S729` result
  packet, a failed character reload after settlement, a failed `S105` refresh,
  and three events that cancel a running round (`loading timed out`,
  `relay transport lost`, `registration timeout`).

- **Relay registration timeout is now 30 seconds** (was 20). A client only sends
  `ReqJoinRelaySession` after its scene finished loading, and machines running
  several clients can exceed the old budget.

### Fixed

- **A player could stand still on everybody else's screen while still taking
  damage.** Every outbound frame was written synchronously under the connection
  lock. The relay forwards one member's packet to the other members in a single
  loop, so a single peer that briefly stopped reading blocked that loop and every
  stream queued behind it. That peer kept sending its own position (its read side
  was fine) and kept applying its own damage and bubble state, but nobody
  received its position.

  The reference never writes inline: `TcpListener::Send` appends each frame to a
  per-session queue and stops the session when the queue would exceed 8 MiB, so
  one slow reader never stalls the server. Both transports now queue frames and
  a writer goroutine drains them; exceeding 8 MiB or 8192 frames closes that one
  connection with a warning instead of blocking the caller.

- **Every respawn used the first spawn marker**, so teammates in a four player
  room were placed on the exact same spot and consecutive respawns always
  repeated it.

  Each teammate now owns a private slice of the team's markers and rotates
  inside it:

      stride      = team_spawn_count / members_of_that_team
      spawn_index = team*10 + teammate_ordinal*stride + respawn_count % stride + 1

  `team_spawn_count` comes from the map catalog and the per-slot counter resets
  every round. Two teammates with eight markers therefore use 1-4 and 5-8 and
  can never land on each other, whatever their death counts are.

  The reference walks one ring for the whole team (`slot/2 + respawn_count`, one
  step per respawn), so two teammates stay one step apart and after a few deaths
  respawn onto the marker the other one is standing on. Two field reports
  followed: first that `slot/2` also collapses for the 0/1 and 2/3 seatings this
  server allows, then that the ring still collided. The private slice fixes both.

- **Newcomers were not balanced onto the smaller team.** `ChooseTeam` equivalent
  now counts both teams and puts the joining player on the one with fewer
  members, so a four player room is `1,2,1,2` instead of `1,2,2,2` - which the
  teammate spawn markers rely on.


## v0.1.1

### Fixed

- **A player could freeze for tens of seconds in the middle of a round.** The
  relay forwarded every packet a member sent to the rest of the room, including
  the control packets the server is supposed to consume. `C8`/`C9`
  (*RelayPeerRequest*) announce that a peer is reachable directly: relaying them
  made the receiving client believe a direct peer link existed, so it started a
  P2P attempt that cannot succeed in a relay-only deployment and **blocked the
  client for tens of seconds**. The match then resumed by itself.

  The relay now forwards an explicit whitelist of in-match peer state
  (`relayForwardable` in `internal/net/relay.go`) and drops `C1`, `C3`, `C8`,
  `C9`, `C14`, `C18`, `C20006`, `C32840` and `C32904` after the game layer has
  seen them. `C32840` matters on its own: the reference echoes it to its sender
  only and never broadcasts it. The whitelist mirrors
  `GameRoundCoordinator::HandleRelayPacket` in the C++ reference.

### Documentation

- README: new "中继转发策略" section listing the whitelist, the consumed packets
  and why `C8`/`C9` must never be relayed, plus a troubleshooting entry for the
  frozen-peer symptom.

## v0.1.0

- First release: login → plaza → room → match → settlement → back to the room.
