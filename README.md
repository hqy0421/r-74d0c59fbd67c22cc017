# RelayClock

RelayClock 是游泳接力试采的 HTTP 复盘服务。导入参考计时钟的发令读数、触板计数和摄像机帧号，校对每条设备时基，再检查各泳道棒次的触壁用时与触壁至下一棒离台的间隔。样本完全合成，服务不接实物设备。

## 从空目录开始

需要 Go 1.23 或后续兼容版本，无第三方依赖。请由一个服务实例独占一个数据目录。

```bash
go run ./cmd/relayclock -listen 127.0.0.1:8080 -data ./trials
```

在另一终端执行下面的操作。首次用新的数据目录导入，重复提交同一试采 ID 会返回 409。

```bash
base=http://127.0.0.1:8080
curl -fsS -H 'Content-Type: application/json' --data-binary @examples/dock.json "$base/trials"
curl -fsS "$base/trials/dock-practice/replay"
curl -fsS -X PUT -H 'Content-Type: application/json' --data-binary @examples/camera-shift.json "$base/trials/dock-practice/marks"
curl -fsS -H 'Content-Type: application/json' --data-binary @examples/late-frame.json "$base/trials/dock-practice/signals"
curl -fsS "$base/trials/dock-practice/splits.csv"
```

首次回放里 L4 的第 1 次交接为 38 至 122 ms。L5 第 1 次触壁有两条候选，离台暂缺，备用摄像机的原始帧仍可查看。改标后 L4 交接为 78 至 162 ms。补帧后 L5 的第 1 次触壁仍有歧义，第 2 棒游程已可计为 30598 至 30682 ms。最终 CSV 可与 `examples/dock-r3.csv` 对照。

## 操作和时间合同

| 方法与地址 | 功能 |
| --- | --- |
| POST /trials | 写入完整试采，服务分配版本 1 |
| GET /trials/{id} | 查看当前试采的来源、原始信号、窗口、标记和换算链 |
| PUT /trials/{id}/marks | 以 `revision` 和完整 `marks` 数组替换标记。空数组清空标记 |
| POST /trials/{id}/signals | 以 `revision` 和非空 `signals` 数组追加未见过的信号 ID |
| PUT /trials/{id}/chains | 以 `revision` 和完整 `chains` 数组替换跨机换算链。空数组清空 |
| GET /trials/{id}/replay | 查看投影、标记身份、两跳换算痕迹、对时争议、触壁与离台候选及棒次测量 |
| GET /trials/{id}/splits.csv | 下载当前快照的分段时间、端点状态与信号身份（12 列契约不变） |
| GET /trials/{id}/chains （别名 /trials/{id}/links） | 查看每条换算链及参与换算的两组原标记 |
| GET /trials/{id}/chains.csv | 长表导出重叠闪光配对、近机参考标记与远机直接标记 |
| GET /trials/{id}/disputes | 查看全部对时争议、两个不相容区间和三组标记 ID |
| GET /trials/{id}/disputes.csv | 导出争议行，含链上区间、直接区间与全部标记身份 |
| GET /trials/{id}/workshop/chains.csv、/disputes.csv | 工作台同款导出，带 `?revision=` 过期守卫 |

一次修改使用当前版本，成功后递增。错误字段、无效引用、重复信号或无效标记返回 400，整次修改无效。找不到试采返回 404，试采 ID 已存在或版本已过期返回 409。JSON 回放和 CSV 各自使用单次读取的快照，可用返回的版本核对是否对应。重启后读取当前快照。

参考钟以毫秒表示，触板读数是设备计数，录像读数是帧号。设备的 `raw_radius` 以对应原生坐标计。触板与录像各用两个标记作有界线性校准。标记中的参考区间包含两端，先按原生区间传播误差，然后向外取整到毫秒。标记不足或原生误差区间越出标记，保留原始观测及原因。在零点附近，参考钟发令的不确定区间可伸到零点以前。

每条泳道用预登记的互不重叠窗口指定预期到壁时段，含起点、排除终点。投影区间碰到窗口即可成为候选，只有唯一且完全落入窗口时才选定。第一棒游程从发令开始，后续棒从本泳道上一次离台开始，游程终点为该棒触壁。末棒没有后续离台要求。交接间隔为离台减触壁，允许负值。缺失或歧义时不给出点估计。端点可观测但顺序不确定时，游程只给出与非负时长相容的范围及状态。原始数据与不确定性均独立于比赛成绩判定。

## 多机位共用参考钟：两跳换算与对时争议

多个台位共用参考钟时，近机能够直接看到参考闪光，远机只拍到与近机重叠的两次闪光。一条远机离台信号因此经这台近机完成两跳换算，再参加与普通信号完全相同的分段：

- **第 1 跳：远机原生帧 → 近机原生帧。** 试采顶层 `chains` 数组中每条链对应一个远机视频来源，含恰好两个 `ChainMark`；每个标记给出同一道重叠闪光在远机的帧号 `far_raw` 和在近机的帧号 `near_raw`（另有 `id`）。两个配对按远机坐标排序后，远机坐标必须不同、近机坐标必须严格递增，链 ID 与标记 ID 全局唯一，每个远机来源至多一条链。
- **第 2 跳：近机原生帧 → 参考毫秒。** 使用近机来源自己的两个普通 `marks`（其中一个可以就是近机拍到的参考闪光），复用同一套双锚点有界线性校准、原生半径传播与向外取整。
- **两段覆盖闸门。** 远机信号的原生不确定区间为 `[raw - raw_radius, raw + raw_radius]`，第 1 跳要求它完整落在两个重叠配对的远机坐标跨度内；传播出的近机区间在第 2 跳又必须完整落在近机两个普通标记的原生跨度内（端点包含，与既有越界判定一致）。任一跳缺两个标记或越界，该信号没有参考时刻，状态为 `uncalibrated` 或 `outside_calibration`，因而不会进入任何泳道候选（离台拣选保持 missing），但原始观测、失败跳的痕迹和原因仍在 API 与观测页可见。
- **正常分段不变。** 两跳都成功时，链上参考区间就是该远机离台信号的时刻；窗口相交测试、唯一完全落入窗口才 `observed`、棒次时长与区间运算全部沿用既有规则。

### 对时争议（time_sync_dispute）

如果远机来源还登记了自己的两个普通直接标记（远机原生帧 → 参考毫秒），系统对同一信号再做一次直接投影。当经近机链得到的闭区间与远机直接区间互不相交（`chain.Hi < direct.Lo` 或 `direct.Hi < chain.Lo`；端点相接视为相容）时，在该信号参与的边界拣选和受影响棒次的分段行上注明 `time_sync_dispute`，中文标签为“对时争议”。争议载荷同时保留链上区间、直接区间、原因以及三组原标记 ID（两个重叠闪光配对、近机两个参考标记、远机两个直接标记）。

争议是**标注而非抑制**：链上结果照常驱动候选与回放，争议挂在边界的 `disputes` 数组和分段的 `disputed/dispute/disputes` 字段上，并传播到使用该离台端点的交接行与下一棒游程行。同一场里没有争议的其他泳道（包括直接使用近机校准的泳道）回放结果与以前完全一致；经典 `splits.csv` 的 12 列格式和 golden 文件不受影响，争议内容只出现在新的 `disputes.csv` 与工作台标记中。

### 溯源查询与示例

`GET /trials/{id}/chains`（`/links` 为同义别名，响应同时带 `chains` 与 `links` 两个键）返回每条链的 `marks`（重叠闪光配对）、`near_marks`（第 2 跳原标记）、`far_direct_marks`（远机直接标记，如有）和 `mark_groups`（带 `role`/`stage` 的两组记录）。每个链上观测的 `conversion.hops` 记录两跳各自的 `mark_ids`、输入/输出区间、`covered` 与状态，`conversion.direct` 记录直接核对是否相容。`PUT /trials/{id}/chains` 与 marks 一样使用乐观修订：`revision` 不符返回 409，`chains` 为 `null` 返回 400，几何或引用不合法返回 400 且快照不变；写入随数据目录持久化，重启后仍可查询。

`examples/chain-flash.json` 是完整合成示例。远机 `far` 的离台 `l1-far-leave`（原生 1520、半径 1）经重叠配对 `(far 500 → near 200)`、`(far 2500 → near 1200)` 与近机标记 `(raw 0 → 0 ms)`、`(raw 4000 → 80000 ms)`，两跳后得到 **[14180, 14220] ms**；远机直接标记 `(raw 300 → 9000)`、`(raw 2700 → 33000)` 对同一信号给出 **[21190, 21210] ms**，两区间不相交，于是 L1 第 1 棒交接 **[180, 220]** 与 L1 第 2 棒游程 **[43780, 43820]** 都注明对时争议。同场 L2 的离台 `l2-near-leave` 直接走近机校准得到 **[30180, 30220] ms**，L2 交接 **[180, 220]**、第 2 棒游程 **[30780, 30820]** 均无争议，照常回放。

```bash
bash scripts/verify-chain.sh
```

该脚本构建服务、导入 `examples/chain-flash.json`，核对上述全部数值、`/chains` 与 `/disputes` JSON、两份新 CSV 的关键行、工作台 sheet 的修订守卫、`PUT /chains` 的 200/409/400 以及重启持久化。可用 `RELAYCLOCK_CHAIN_PORT` 指定端口（默认 18143），需要 Bash、curl、grep。

## 场边浏览器工作台

启动服务后访问 http://127.0.0.1:8080/workshop/。可以导入 `examples/dock.json`，也可以用试采 ID 打开已有试采。总览使用原生回放结果标记计划窗口、时刻范围和分段，并保留对原信号的直接入口；存在换算链时，总览顶部显示对时争议计数，泳道表有“Sync disputes”列，分段表新增“Sync”标记（点击对时争议徽章跳到 Clock links 页）。校准页显示设备原坐标、标记参考范围和覆盖统计。**Clock links** 页按链展示两跳路线、两组原标记表（重叠闪光配对与近机参考标记，以及远机直接标记）和每张对时争议卡（两个不相容区间、三组标记 ID 与原因）。观测页可按泳道、设备、映射状态和信号 ID 筛选，表只导出匹配的记录；选中链上信号时，详情额外展示两跳换算痕迹、直接核对结果和争议框。

校准、泳道、读数、marker groups（chains）和 disputes CSV 都附有试采修订号，从工作台下载时如果试采刚被更新，服务会要求先刷新。原来的分段 CSV 入口照常使用。每条现场检查记录连同当时的试采修订保存，处理后可另记结论，且不会修改原始观测或自动配对。试采或检查记录被别人修改后，过期的检查表单不能覆盖现有记录。

`go test ./...` 包括工作台读写、版本判定、导出检查以及两跳链、覆盖闸门、争议传播和新端点的测试。浏览器走查使用系统上的 Chromium 或 Edge。设置环境变量 `CHROMIUM_BIN` 为浏览器可执行文件后，在仓库根目录运行 `node checks/browser.mjs`；所有前端模块可用 `node --check internal/api/web/*.mjs` 做语法检查。


## 公开检查

```bash
go test ./...
go vet ./...
go build ./cmd/relayclock
bash scripts/verify.sh
bash scripts/verify-chain.sh
node --check internal/api/web/*.mjs
```

`verify.sh` 使用临时数据目录和本地回环 HTTP，检查校准修改、过期修改被拒、补帧、CSV 与重开，需要 Bash、curl 和 diff，可用 `RELAYCLOCK_VERIFY_PORT` 设置空闲端口（默认 18142）。`verify-chain.sh` 以同样方式核对两跳换算链、覆盖闸门行为的结果、对时争议、两组原标记溯源、新 CSV、修订守卫与持久化，端口由 `RELAYCLOCK_CHAIN_PORT` 覆盖（默认 18143）。环境装有 Chromium 或 Edge 时，还可运行 `node checks/browser.mjs` 走查工作台（设置 `CHROMIUM_BIN` 指定浏览器）。
