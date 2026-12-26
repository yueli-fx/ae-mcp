# 架构和验收

## 两个进程，两个独立的接口

```text
本地 MCP 客户端
     │ MCP stdio
     ▼
cmd/ae-mcp ── internal/server ── Backend
                                  │
                            internal/bridge
                                  │ 同账号命名管道或 Unix 域套接字
                                  ▼
                 native/Endpoint ── Channel
                                      │ AE idle 主线程
                                  native/Host
                                      │
                   AEGP suites · 合成 / 图层 / 渲染 / 脚本
```

- 客户端通过 [MCP 标准输入输出](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports) 启动独立进程。服务端使用 [官方 Go SDK](https://github.com/modelcontextprotocol/go-sdk)，常规运行的 stdout 只传协议数据。`--doctor` 和 `--version` 是独立命令。
- `internal/server` 拥有工具名、输入 schema、权限、脚本存档和 PNG 编码。`Backend` 只负责发现与调用。`internal/bridge` 负责地址校验、操作期限、取消和帧读写。Windows 与 macOS 依靠文件名选择系统适配器。
- `native/entry.cpp` 注册生命周期。`channel.cpp` 只负责非阻塞帧收发。`windows.cpp` 和 `macos.cpp` 处理用户身份、端点、宿主版本和字符编码。原生插件只与本地服务端通信。
- `native/host.hpp` 用冻结版本号按需获取 [AEGP suites](https://ae-plugins.docsforadobe.dev/aegps/aegp-suites/)。使用功能时缺少相应接口就报告所缺接口。`host.cpp` 处理工程、合成和脚本，`layers.cpp` 处理图层属性和动画，`preview.cpp` 负责原生渲染及归还帧。所有宿主操作位于 AE 主线程。没有按产品年份分叉的脚本，也没有读写失败后自动重跑的通道。

## MCP 客户端接入

本轮服务端、原生插件与 Windows 管理器统一为 0.6.0。同包升级。带属性检查的读取、批量编辑和脚本使用新版宿主操作，旧插件会拒绝执行。客户端在每次连接后根据 `tools/list` 选择创作方式。工具集在该服务进程内固定。

- 默认只读。仅开启 `--allow-edits` 时，`ae_create_comp` 和 `ae_add_text` 提供原生创建能力。
- 同时开启 `--allow-edits --allow-scripts` 时，创作使用 `ae_execute_script`。先确认脚本授权，将相关的合成、排版和动画合并到一次调用。两个原生创建工具不注册，直接调用也会被拒绝。
- 两种编辑模式都保留 `ae_edit_layers`。修改已有图层时优先使用它的批量预检。预检失败后先核对目标和冲突，不要改用脚本绕过保护。两种模式均可独立启用工程版本和写入回执。

### 按需读取 JSX 示例

仅 `--allow-edits --allow-scripts` 注册 `ae-mcp://examples/` 下的具体资源。`internal/server/examples.go` 用 `go:embed` 逐个嵌入 `examples/*.jsx` 中选定的文件。`resources/list` 返回名称、用途和字节数，`resources/read` 返回对应的 `text/javascript` 文本。客户端提供的 URI 不参与文件路径拼接。读取不访问宿主、脚本存档或回执目录。

每个示例只定义一个可组合的 ExtendScript 函数。使用明确传入的合成、图层或回调，避免依赖活动窗口、选区、图层名和本地化的属性显示名。脚本执行仍使用 `ae_execute_script` 的权限、源码归档和回执。添加示例时同步更新资源表、访问测试和真实宿主用例。

### 工程变化查询

`ae_project` 仅在指定 `trackChanges`、`watchCompId` 或 `sinceRevision` 时走 `project_changes_v6`。原生端在一次请求中采集项目项和可选的合成图层摘要，并核对前后渲染时间戳。上限为 2000 个项目项、200 层和 4 MiB JSON。首次返回的项目项可分页，基准始终覆盖整个目录。后续请求只需传 `session` 和 `sinceRevision`，沿用原范围。每次成功查询产生新基准，进程内最多保留 16 份，单份有效期为 15 分钟。

`changes.items` 与 `changes.layers` 按持久 ID 比较。`added`、`removed` 是 ID 数组，`changed` 含 ID 和变动字段列表。关注的合成被删除时，`coverage.compPresent` 为 `false`。项目项忽略播放头时间，图层在合成 0 秒求值。关键帧细节、表达式文本和效果参数等需按目标再读 `ae_context` 的 `observe` 或 `ae_effects`。`renderStampChanged` 可提示摘要以外的变化。禁止用空差异替代写入前置条件。缺页、重复 ID、会话或工程变化、基准失效时，拒绝比较并要求重新读取。

### 连续帧检查

`ae_review_motion` 是只读工具。原生 `motion_cues_v6` 先确认区间、合成和可选图层，读取渲染戳、帧时长以及当前合成的图层时间。扫描启用视频开关的非空对象图层，最多 1024 层、8192 个不透明度关键帧、2048 条时间线事件。指定 `layerId` 时只查这一个 ID。事件归入其时间点及之后的第一个整帧，出点是第一个被排除的采样点。服务端保留与视觉线索相隔不超过一帧的事件，最多展示 48 条。检查 `cuesLimited` 判断扫描或显示是否触及上限。时间重映射、嵌套合成、遮挡和表达式仍需分别查证。

每次从 `firstFrame` 到 `lastFrame` 逐帧调用原生预览，使用与 `ae_preview` 相同的时间、尺寸、颜色和渲染戳校验。中途取消、工程变化或取样失败均不保存部分基准。上限为 96 帧、最长边 384 像素。即使每帧为正方形，原始 RGBA 缓冲区总量也不超过 54 MiB。`remember` 与其他画面工具共用 160 MiB 上限。

`internal/motion` 在预乘颜色及 Alpha 上计算每个像素的最大通道差，再对全画面取平均。变化值范围为 0–255，图表对数缩放。相邻两次变化都至少为 0.25，且前后两帧的差不超过两次变化中较小值的 15% 时，标记中间帧。静止要求可见像素完全一致。循环接缝达到 0.25 且大于区间内变化第 90 百分位的 2.5 倍时提示跳变。若首尾相同且两侧均有运动，提示重复端点。这些阈值用于挑选复核对象，无法证明动画设计有误。

拼图优先保留首尾、单帧突变及相邻画面，余下位置根据累计变化分配。棋盘格只用于显示透明度。`ae_compare_frame` 对连续帧基准逐一复采，`regions[].frameIndex` 必须精确匹配原始时刻。默认按连续帧区间汇总变化，保留高亮帧和部分复核明细。`detailsOmitted` 是省略行数，`details: true` 返回全部行。`complete` 还要求发生变化的帧完成二次复采。

### 跨合成依赖和画面验收

`ae_dependencies` 仍是素材和预合成的轻量查询。要评估一个具体修改，调用 `ae_impact`。在 AE 主线程中，`native/impact.cpp` 读取一次当前工程快照，按原生 ID 收集每个合成的图层、父级和预合成来源。用 DynamicStreamSuite 遍历属性组，记录带序号的匹配名路径和表达式开关，仅读取表达式文本，不请求属性求值。读取前后检查渲染戳。最多 512 个合成、5000 个图层。扫描达到 50000 个属性节点或表达式与路径合计 1 MiB 时标注范围受限，属性嵌套限制为 32 层，读取失败的分支单独计数。传输仍受 4 MiB 限制。

`internal/impact` 在本机使用 goja 的 JavaScript 解析器，禁用源码映射加载，不执行工程代码。只分析启用的表达式，单条最多 32 KiB。识别直接的 `comp("合成")`、`thisComp.layer("层")`、`layer(2)` 和串联调用。图层序号按本次快照解析，链接保存稳定 ID。记录字面量效果和参数选择器，不据此定位写入。重名、缺失、相对索引、部分间接调用和不支持的语法列在 `issues`。脚本别名、动态构造、第三方插件、轨道遮罩等不保证能还原。禁用的表达式只计数。原文不进入 MCP 图报告和画面基准。

从指定层或合成沿使用方向广度优先遍历，保留重复预合成实例，用访问集合终止循环。图层的输出可传给所在合成的使用者，但不会沿来源反向扩展到全部兄弟层。`inputs` 和 `links` 各返回至多 256 条，`issues` 至多 64 条，`via` 展示最多 16 跳的路径。超过显示范围时检查 `limited`。`graphChanged` 比较两次扫描返回的引用边，无法检测保留相同引用的公式修改。

传 `watch` 后按每个合成自己的帧号重复取样两次。一次最多 6 个合成、18 个采样点，全部成功后作为一组加入 `frameMemory`，与单合成基准共享容量和过期规则。`ae_compare_impact` 重新扫描，沿用 `compareSequence` 比较像素、透明度、帧时长和颜色设置。跨合成采样期间渲染戳必须一致。每个出现变化的合成最多返回一张三联图。`complete` 只表示已选采样点是否完成。检查 `needsReview`、`expectationMissed`、`unwatchedCompIds` 和图中的限制，避免将局部通过理解为所有输出安全。

### 画面与改稿

`ae_preview`、`ae_preview_frames` 和 `ae_rehearse_edit` 可用 `frameIndices` 指定 1–9 个帧号。合成起点为第 0 帧。帧号须严格递增，与 `time`、`times` 互斥。三者中只有 `ae_preview` 接受单独的 `time`。桌面客户端用 `ae_preview_frames` 携带本地 `reference` 时可以多取一个匹配基准的采样点。预演在源实例保存副本前先检查采样范围。

`internal/server/timeline.go` 把每次取样转换成播放头、秒数、帧号或已确认的精确时刻。`native/host.cpp` 通过 `AEGP_GetCompFrameDuration` 读取合成的实际帧时长，按整数比例计算采样点。帧号不受显示起始时间码影响。秒数落在帧边界时也走这条路径，其余时刻保留子帧采样。

预览返回的 `frameDuration` 和 `frames[].sampleTime` 用 `{value, scale}` 表示秒数的分子和分母。只有整帧才带 `frameIndex`。对外工具用 `frames[].time` 传秒数，重复预览和基准复采在内部使用精确时刻。插件未确认时刻时拒绝取样。比较过程中帧时长变化会令 `complete` 为 `false`。

- `ae_pick_layer` 按采样时间从上到下检查可见二维层。AV 层按合成变换反算源像素，文字与形状使用渲染区域。用实际渲染的 Alpha 和图层不透明度确认命中。无法独立解释的合成方式返回 `unsupported`。必须传入该帧的 `ifRenderStamp`。
- `ae_preview` 传入 `layerId` 后使用独立的 `preview_layer_v6` 操作，服务端校验宿主确认的图层 ID，比较时沿用基准范围。单层预览与点选共用图层渲染和坐标映射。普通二维层按自身透明度合成到透明画布，不切换独显、选区或可见性。AV 层变换采用最近邻采样，降采样时按 Alpha 加权，每个预览像素最多取 4 × 4 个样点。跨层依赖和边缘以完整合成为准。
- AE 在 `AEGP_NewFromLayer` 时按当前时间确定裁剪范围。点选和单层预览只在创建渲染选项的同步调用期间临时对齐合成时间，在正式渲染前恢复。要先取 `AEGP_GetReceiptWorld`，空层和画外层可能成功返回空世界，此时不得调用 `AEGP_GetRenderedRegion`。复验时让两层在不同时间交换位置，位移超过层宽，核对点选 ID、播放头、选区、保存状态和下一次原生撤销的对象。
- `ae_context` 可请求 `includeUsage`。`ae_dependencies` 返回上下游来源图和直接使用次数，`ae_effects` 提供效果目录和已应用参数。按 `matchName` 定位效果，区分本地名称和脚本键，属性能随时间变化时才读取关键帧和表达式。系统编码转换在平台适配文件中处理，见 [AE SDK 本地化说明](https://ae-plugins.docsforadobe.dev/intro/localization/)。
- 用 `ae_preview` 的 `remember` 保留一组原始帧。`ae_compare_frame` 按实际时间、尺寸、降采样、RGBA8 直通透明度、工程位深和工作空间说明复采。这里只核对 SDK 提供的颜色元数据，无法等同于比较完整 ICC 配置。每个有变化的时刻再请求一次渲染，捕捉不稳定输出。`bounds` 为合成像素半开区间，变化数为预览采样点数。输出最多 `diffLimit` 张差异图。自行保存图片的桌面客户端调用 `ae_preview_frames`，在 `times` 中包含引用时刻，传 `reference` 对象，其中包含 `project`、`compId`、`time`、`compWidth`、`compHeight`、`downsample` 和 `png`（原始 PNG 的 Base64）。核对几何信息和采样时间，匹配帧的 `changeFromReference` 与末尾额外返回的高亮 PNG 对应。其余图片按 `times` 排序。
- 通过 `--allow-edits --project-dir <绝对路径>` 开启版本管理。插件用 `AEGP_SaveProjectToPath` 生成独立 AEP，服务端在备份目录保留元数据、大小和 SHA-256。恢复到新文件，切换前在 AE 主线程再核验目标工程和修改状态。打开后丢弃旧工程地址、撤销记录和画面引用。

验收时准备含镂空形状、遮罩、文字、共享预合成的工程。在多个时间点点选并检查下层是否命中。只改一个预合成实例，核对另一个引用和相同采样时间的像素变化。查询已安装效果和应用实例，检查静态参数与关键帧求值。创建版本前后比较当前路径和修改标志。分别验收改动未保存时只恢复副本，以及保存后打开副本并核对原文件摘要。

`ae_context` 通过 SDK 按合成内的 ID 取图层，收集当前位置、文字、关键帧时间、表达式开关和预合成 ID。文字和形状的源矩形来自 `AEGP_GetLayerMaskedBounds`。对二维层，`AEGP_GetLayerToWorldXform` 把它投到合成坐标，取四角包围框。画面校验按合成尺寸与实际 `downsample` 区分原图像素和预览像素。`ae_preview_frames` 按顺序调用原生渲染，检查每帧的工程地址、合成、尺寸和渲染时间戳，禁止把不同渲染状态的帧拼在一起。透明像素的隐藏 RGB 不计为可见变化。相邻帧的差异不能作为改稿前后对比或审美结论。

可以按预览帧时间读取 `ae_context`。预览和读层共用同一套合成时间转换。文字、边界、位置、不透明度、锚点、缩放、旋转和二维变换在 `sampleTime` 求值，`comp.time` 始终为实际播放头。显式时间没有得到宿主确认时，服务端返回错误并提示更新插件。

验收时可用默认端到端工程的标题层，在播放头不变的情况下分别取 0、0.4、1 秒，不透明度应为 0、40、100。另用运动文字核实 `compBounds` 和位置同时变化，合成结束点和负时间应被拒绝。

只操作所选 AE 进程的当前工程。未保存状态以该实例为准，脚本交给受信任的客户端生成。离线 AEP 解析、版本转换与写出独立文件属于文件工具，不在 MCP 内重复实现，也不会在连接失败时接管写入。

### 进度、取消和采样耗时

`ae_preview`、`ae_preview_frames`、`ae_review_motion`、`ae_compare_frame`、跨合成取样与比较以及 `ae_rehearse_edit` 使用同一套 MCP 进度通知。客户端在 `tools/call` 的 `params._meta.progressToken` 传入本次调用专用的字符串或数字，读取 `notifications/progress` 中对应的 `progressToken`、`progress`、`total` 和 `message`。不传令牌时不发进度，仍可取消。

- 预览从 0 开始，每成功取帧一次加 1。总数为时刻数乘以 `profileRuns`。未指定时间时先记录 AE 返回的播放头时刻，后续轮次固定在这一时刻。每个时刻只保留第一张图，用于返回、拼图、基准和相邻帧比较。`ae_preview` 的 `output: "timings"` 仍会传输插件的像素数据，省去 PNG 编码和回传。未启用 `remember` 时，每个时刻的重复采样完成后就释放对该图的引用。
- 同一时刻取两次以上时，`repeatStable` 表示后续各轮是否与首轮图像一致。可见通道有任何差异即记录到 `unstableRuns`，轮次从 1 开始。比较沿用 `baselineUnstableRuns` 并设置 `needsReview`，即使本次 `changedPixels` 为 0 也保留提示。改稿对比的 `threshold` 不影响这项检查。
- 对比按基准时刻数计，变化帧复采前多发半步。参看 `complete`、`needsReview` 和各帧 `reasons` 判断对比结果。预演按保存副本、打开核对、逐帧采样、提交编辑计步。进度只描述处理到哪一步，最终结果以工具响应或写入回执为准。
- 客户端发送 `notifications/cancelled` 时，`params.requestId` 填原始 JSON-RPC 请求的 `id`。进度令牌和工具参数里的写入回执 `requestId` 都不能代替它。服务在帧间及预演步骤之间检查取消，已进入 AE 的操作可能继续执行。启用回执后，已发出的单次写入会等宿主确认或超时，再保存回执。预演被取消时检查 `stage`、`targets`、副本路径和目标实例，勿自动重放。

`frames[].timings[]` 逐次记录当前调用的耗时，单位为毫秒。`renderMs` 包围 SDK 的合成或图层取帧调用，`pluginMs` 覆盖插件的整段预览处理，`roundTripMs` 覆盖服务端调用宿主的往返，包含调度等待和像素传输，不含 PNG 编码。这三段时间互相包含。隐藏等直接生成透明帧的情形下 `renderMs` 为 `null`。

`performance.runs` 统计成功采样，`checkouts` 统计其中实际调用 SDK 取帧的次数。`failedRuns` 记录对比中取帧失败的次数。`slowest` 按 `renderMs` 选择，`run` 从 1 起算。未调用 SDK 时 `slowest` 为 `null`。缓存由 AE 管理，服务不清缓存，`cacheHit: "unknown"` 表示没有命中证据。首轮也可能使用现有缓存。

### 限定范围的属性比较

`ae_context`、`ae_edit_layers` 和 `ae_execute_script` 共用 `observe`。明确指定 1–32 个 `layerIds`，每层读取相同的 `properties` 和 `effects`，总计最多 128 对。每个属性最多读取 128 个关键帧，单次快照的属性行预算为 768 KiB。跳过、不支持、截断及前后身份不匹配的属性都不得列为未变。

- 属性路径包括 `name`、`visible`、`sourceText`、`opacity`、`position`、`positionX/Y/Z`、`anchorPoint`、`scale`、`rotationX/Y/Z` 和 `orientation`。可动画属性加 `.keys` 只取关键帧。缓动 `influence` 采用 SDK 的 0–1 比例，`speed` 使用属性单位每秒。文字只取纯文本。`expressionError` 为 null 表示未获得求值错误，不能排除宿主禁用表达式。表达式正文默认不读。
- 用 `ae_effects` 返回的效果、参数索引及匹配名构造 `effects`。例如 `[{"index":1,"matchName":"ADBE Slider Control","parameterIndex":1,"parameterMatchName":"ADBE Slider Control-0001"}]` 对应 `effects.1.1`。重复同类效果无法可靠区分时拒绝写入。
- `expected` 每项为 `{layerId,property,value}`。仅写入时使用。原生层在同一次主线程操作中读取目标、比较预期值、复查 `ifRenderStamp` 和写入。执行脚本后重新取得工程、合成和图层句柄，按原采样时刻读取。切换工程或删层后不能断言目标未变。区域外始终返回 `outsideScope: "unknown"`。

### 副本预演

`--allow-edits --project-dir <绝对路径>` 注册独立的 `ae_rehearse_edit`。使用单独工具名，避免旧服务忽略新参数后直接改动原工程。`project`、`blankProject` 分别来自源实例和指定的另一空白实例。两者必须为不同进程，AE 版本相同。单 PID 连接无法完成预演。工具不启动、关闭或自动选择 AE 实例，也不接受脚本。

1. 先确认目标为空，再在源实例检查 `ifRenderStamp`、图层 ID、可写性、采样时间和 `observe.expected`。使用原生编辑的同一套预检，最多 32 个目标。读取目标合成的直接引用及编辑层的共享来源。通过 `AEGP_SaveProjectToPath` 生成独立的 `Rehearsals/<随机 ID>.aep`，复查源工程地址、修改标志和渲染戳。
2. 目标实例在主线程切换前再次确认工程地址、路径、项目项数和修改标志。核对打开的文件和新工程地址，再按持久 ID 复读合成与目标图层，比较摘要和直接引用。发现差异就停止，不按名称或序号重配 ID。
3. 在副本中按请求的 `times` 或 `frameIndices` 取样，用 `maxEdge` 控制预览尺寸，默认取源合成的播放头时刻。写前复查副本文件、修改标志、渲染戳和播放头，并再次执行原生预检。属性差异属于 `copyProject`。使用该地址、`compId` 和 `referenceId` 在同一服务进程中调用 `ae_compare_frame`。
4. `copyPath` 指向改前文件，结果留在第二个实例中等待用户决定是否保存。预演不覆盖源工程或自动删除副本。`impact` 只覆盖直接引用，外部素材和表达式仍可跨越副本边界。失败时检查 `stage`、实际文件、目标实例和 `targets`。保存或打开副本后发生错误仍可能留下文件或已切换的窗口。

### 写入回执

`--allow-edits --receipt-dir <绝对路径>` 对批量编辑、副本预演和脚本都生效，脚本仍需单独授权。客户端发送前保存随机的 32 位小写十六进制 `requestId`。预演的去重范围包括生成副本、打开和编辑。回执可持久保存，画面基准仍受内存和过期时间限制。使用独立的新版回执目录。切换机器、目录或删除记录后无法跨目录去重。

- 请求在发往 AE 前落盘，记录目标工程地址、操作和规范化参数摘要。目录锁只保护短暂的元数据读写，另一个按 ID 分配的文件锁随所有者进程退出而释放。锁文件是否存在不代表进程是否存活。
- `accepted` 和 `running` 可由其他服务进程查询。持久写入调用 `bridge.Local.Commit`。建立连接时仍可取消，发送前再检查一次。开始发送后，即使客户端断开也会等到宿主确认或本次调用超时。未确认的写入通常为 `unknown`，禁止自动重放。`failed` 表示操作报错，脚本的副作用仍可能未知。原生编辑开始后中断，或报错脚本已观测到改动，返回 `partial`。
- 预演在进入每一步时先保存 `stage` 和已知的工程地址、合成 ID、副本路径。超时或服务进程退出后，`destination`、`verify`、`preview` 是读取阶段，回执可标为 `failed`。`copy` 和 `open` 可能已保存或打开副本，结果不明时标为 `unknown`。上述五个阶段的图层均归入 `targets.notExecuted`。进入 `edit` 后若无法确认结果，图层归入 `targets.unknown`。阶段只表示已进入该步骤，不保证步骤已经完成。
- 用 `ae_script_receipt` 查询上述写入。先核对 `status`，只在 `available: true` 时解码成功结果。脚本回执还须包含字符串 `result`。失败诊断与成功结果分开处理。`acknowledge: true` 只清除终态正文。保留的最小请求记录持续阻止同 ID 重放。旧版回执、归档脚本和 AE 工程均不作自动迁移。

### 客户端调用顺序

1. 客户端以子进程启动固定路径的 `ae-mcp`，通过标准输入输出调用 MCP 工具。模型、对话和用户确认由客户端管理。
2. MCP 初始化后调用 `tools/list`。通过 `ae_sessions` 明确选择用户指定的实例。`ae_project` 输入 `{"session":"<session>"}`，保存返回的 `project` 地址并从 `items` 选择合成。切换工程后重新读取，不能把旧 ID 自动套到新工程。
3. 对已有合成使用 `ae_layers` 获取图层 ID 和选择。`offset` 从 0 开始，`limit` 默认 50，上限 200。`ae_project.itemCount`、`ae_layers.comp.layerCount` 表示总量。使用 `selectedLayerIds` 判断选择，避免依赖图层面板顺序、名称或脚本版 `Layer.id`。
4. 脚本创建后重新读取工程和图层，核对新对象的 ID。用 `ae_context` 回读修改过的属性，用 `ae_preview_frames` 检查关键时刻的画面。修改结果从 `structuredContent` 读取。错误先看 `isError` 和 `content`。`ae_preview` 默认在 `content` 中附带 PNG。时间以合成起点为 0，单位秒。示意批量参数如下，两个 ID 应来自实际工程。

```json
{
  "project": "<project>",
  "compId": 1,
  "changes": [
    {
      "layerId": 13,
      "text": "晚风经过海岸",
      "fitText": true,
      "position": { "x": 960, "y": 540 },
      "opacityKeys": [{ "time": 0, "value": 0 }, { "time": 1, "value": 100 }]
    },
    { "layerId": 14, "visible": false }
  ]
}
```

脚本工具的 `source` 是完整 ExtendScript，返回最后一个表达式的字符串值和本地源码路径。客户端负责把错误、源码和原始目标带入修复，服务端不会代替用户发起新模型请求。批量编辑在写前验证，写入中发生宿主错误时没有事务回滚保证。不要无条件发起全局撤销，它可能撤销用户稍后做的编辑。

## 本机传输 v1

- 端点名带有协议版本、宿主 PID、版本号和本次启动的随机串。Windows 使用同账号 DACL 的本机命名管道，macOS 使用权限为 0700 的用户专属临时目录和 0600 的 Unix 域套接字。客户端校验对端 PID。主机的工程地址与当前实例、工程句柄、根目录句柄和工程文件路径关联。它不是文件内容版本号，不能检测所有人工编辑。
- 一次连接只有一个请求。4 字节大端长度后跟 UTF-8 JSON，正文最多 4 MiB。请求字段为 `session`、`op`、`args`。响应使用同一帧格式，`pixelBytes` 指出紧随其后的 RGBA 字节数。错误包含 `error`。最大预览 1920 × 1920 像素，图像不会经由磁盘交换。
- 同一宿主串行执行。连接有未收完或未消费的数据时，连续 5 秒无传输进展会回收该连接。该保护不限制宿主函数的执行时间。客户端取消或操作超时会关闭连接，已经进入 AE 的操作不能保证中止。没有自动重发。
- 本地系统账号是原生插件的信任边界。服务端的工具开关不能隔离同账号下的其他本地程序。安装前评估是否信任本机环境。不要把这个接口直接转发给远程客户端。

## 构建

使用 Go 1.26+、CMake 3.24+ 和 [Adobe After Effects SDK](https://developer.adobe.com/after-effects/)。SDK 参数指向含 `Headers`、`Resources` 和 `Util` 的 `Examples`。Windows 验证采用 2021 年 10 月 SDK。首次构建需要网络下载 Go 模块和有 SHA-256 校验的 nlohmann/json 3.12.0 单头文件。SDK、AE 安装和开发工具不属于成品包。

Windows x64 需要 Visual Studio 2022 的 C++ 桌面工具和 Windows SDK。从项目根目录执行下例，输出目录请用独立的新目录。`-CMake` 可传入 VS 自带的 cmake.exe 完整路径。

```powershell
$work = Join-Path 'E:\codding\ae-mcp\task-artifacts' ("windows-build-" + [guid]::NewGuid().ToString('N'))
.\scripts\build-windows.ps1 -SDK 'E:\SDK\AfterEffectsSDK\Examples' -WorkDir $work
```

Windows 的 `scripts/package-windows.ps1` 用 .NET Framework 4.x 的 x64 C# 编译器从 `manager/windows` 生成管理器，插件直接内嵌。只修改管理器时，可以将同一版已核验的 `ae-mcp.exe` 和 `YueliAEMCP.aex` 放进新的 `<WorkDir>/ae-mcp-windows-x64`，运行 `.\scripts\package-windows.ps1 -WorkDir <WorkDir>`。务必核对 CMake 版本与复用的插件一致。管理器只安装、更新和卸载 `YueliAEMCP.aex`，不扫描或迁移其他插件。服务端可独立运行。

macOS 需要包含 Rez、lipo、codesign 的 Xcode 工具链和 Adobe Mac SDK。脚本构建 arm64 与 x86_64 通用包，检查两种架构、PiPL 资源、Info.plist 和本地签名。正式分发签名及公证单独处理。

```bash
bash scripts/build-macos.sh "$HOME/SDK/AfterEffectsSDK/Examples" "$HOME/build/ae-mcp-mac"
```

## 真实宿主验收

运行 `go mod verify` 和 `go vet ./...`。使用刚构建的服务端及同包插件。先启动专用空白 AE 测试实例，再用 `ae-mcp --doctor` 确认会话。以下命令**会写入选定空白测试工程并保留为未保存状态**，不启动、不关闭、不保存 AE。`-other` 可选，仅观察第二个明确指定的空白测试会话。`-preview` 可选，只写入尚不存在的 PNG 路径。

```powershell
go test -v -count=1 ./integration -args -server "$work\ae-mcp-windows-x64\ae-mcp.exe" -session '<测试会话>' -other '<第二个空白测试会话>' -preview "$work\frame.png"
```

macOS 使用相同的 Go 命令并替换路径。未传参数时该实机用例不执行。验收覆盖默认工具权限、真实 MCP 初始化、空工程保护、两层插入后的 ID 定位、无效批次拒绝、预期原文校验、淡入关键帧差异、回执确认后去重、多帧改稿比较以及淡入前后 PNG。人工查看最后一帧，确认可辨认、完整且居中。Windows 的实测结果不能替代 Mac 或未测试 AE 版本的验收。

基础用例还会在 3 个时刻各取帧两次，检查仅耗时输出、进度顺序、最慢采样、隐藏层跳过取帧，并在 27 次采样任务的第一次完成通知后发出取消。再次读取播放头和选区，验证实例仍可访问。服务端测试用阻塞中的宿主调用验证收到取消后不会再派发下一帧。

在专用空白工程中追加 `-jsx-examples`，测试通过 MCP 从待验收的服务端读取三个示例，合并为一次脚本调用。先检查重叠和越界字幕、无效排版框及无效时间段均未新增图层，再生成两秒的 `AE MCP Examples` 合成。通过只读客户端核对字幕入出点和四帧 PNG，检查长短字幕的可见范围及描边的展开过程。`-preview` 仍导出基础验收的标题帧。

需要复验改稿时，在上述命令末尾追加 `-revision-scene`。此选项仅供专用空白工程使用，测试会另启允许脚本的服务，用固定 JSX 生成两个同名标题和一个移动标志的合成。场景使用微软雅黑字体。改稿和验证均走原生工具。

- 选中的标题由“晚风”改为“月灵”，淡入关键帧、缓动和位置保持不变。另一个同名标题是三维层，源文字受表达式控制，单层预览和文字写入都应被拒绝。
- 按 0、0.5、1、2 秒比较完整合成、选中标题和标志。故意缩小第 3 帧的允许区域时，只有该帧应提示复核。标志在移动，但同一时刻改稿前后的像素应一致。
- 同时检查工程增量、播放头、选区和标志的像素命中。`-preview` 仍导出基础用例的标题预览。测试保留现场供检查，不保存或关闭 AE。

`-revision-scene` 同时在 27、23.976 和 29.97 fps 的合成中验证第 1 帧入场、播放头重复取帧、基准复采和三枚不透明度关键帧。AE 25.1.0 在这组测试中的帧时长分别为 1/27、125/2997 和 100/2997 秒。客户端应使用 AE 返回的时长，避免把显示帧率换算成预设分数。

`-revision-scene` 还会创建 `MCP Motion` 合成，逐帧检查 23.976 fps 下的第 0–23 帧。第 8 帧应出现单帧闪白，原生读回的入点和不透明度关键帧为第 8 帧，出点为第 9 帧。关闭闪白层后，检查全部 24 帧，只有第 8 帧应改变。用 `-motion-preview "$work\motion.png"` 保存修复前的带帧号拼图，目标必须尚不存在。Windows AE 25.1.0 另行验证了单层透明帧、静止区间及把允许范围故意改到第 7 帧后的越界提示。

这组验收还会创建控制合成、表达式驱动的标题合成、重复嵌套两次的输出合成和一个独立对照。控制层的不透明度驱动 `Fade` 滑块，标题通过跨合成表达式读取该滑块。把不透明度从 100% 改到 25% 后，检查标题和两处输出都变暗、对照组不变。追加 `-impact-preview "$work\impact.png"` 可保存成片三联图供人工检查，路径必须尚不存在。Windows AE 25.1.0 实测还验证了两种异常情况，意外修改对照组会触发 `expectationMissed`，关闭跨合成表达式会触发 `graphChanged` 并更新禁用数量。

**双实例预演验收**　指定两个同版本的专用空白实例，保留 `-other` 并追加 `-rehearsal-dir "$work\rehearsal"`，目录必须是尚不存在的绝对路径。仅在传入该参数时，测试才会在第二个实例中打开和修改副本。在源实例用固定 JSX 构建两个同名标题及多次引用的预合成，用未启用脚本的服务执行预演。先检查越界帧号在保存副本前被拒绝，再核对 3 处标题合成引用、2 处共享来源引用、第 0、12、25 帧的差异和源实例状态。重复请求不得生成新文件。两个实例保留现场，关闭测试工程后再清理测试目录。

Windows x64 上用 0.6.0 的同包服务端和插件，在两个 AE 2025（25.1.0）测试实例中通过了上述用例。实测第二个实例启动时曾显示 `Crash Repair Options`，此时还不能通过 MCP 访问该实例。先在 AE 中检查启动提示，待 `--doctor` 能列出两个实例后再开始验收。预演不会自动处理启动对话框或更改 AE 偏好设置。

同一环境还验证了两种取消场景。先启动 9 个时刻、每处 5 次的预览，在第 1 次完成通知后由另一个客户端读取 `ae_context`，确认收到响应后采样仍在推进。取消预览后，原客户端可继续读取同一合成。再用独立空白实例预演两项图层修改，收到第 1 帧完成通知后取消。回执显示 `stage: "preview"`、`cancelled: true`，两个图层均在 `targets.notExecuted`。副本已打开，逐层回读与源工程一致。

## Windows 发行

Windows 包在有 Adobe SDK 和 AE 的机器上构建并验收。GitHub Actions 使用已验收的 ZIP，不接收 SDK、测试工程或脚本历史。本版标签、服务端、管理器和插件使用相同版本号。发布前确认已有提交、推送、打标签和发布授权。

1. 原生代码变化时，重新构建并实测插件。把 `git rev-parse HEAD:native` 和实测 `YueliAEMCP.aex` 的 SHA-256 一起更新到 `scripts/verify-windows-release.ps1`。只改服务端或管理器时，可复用与这两项匹配的插件。
2. 从干净的发布提交构建 Windows x64 包。复用插件时，把它放入新建的 `<WorkDir>\ae-mcp-windows-x64`，在仓库根目录用 `go build -trimpath -ldflags="-s -w" -o "<WorkDir>\ae-mcp-windows-x64\ae-mcp.exe" ./cmd/ae-mcp` 编译服务端，再运行 `scripts/package-windows.ps1`。核对实机验收记录，按改动复验。运行 `go mod verify`、`go vet ./...` 和 `go test -count=1 ./...`。普通 Go 测试覆盖 MCP 权限、写入去重与中断、属性差异、画面采样和工程恢复保护，未选择真实会话时会跳过宿主测试。
3. 在 PowerShell 中设置 `$work` 为本次构建目录，`$notes` 为仅包含用户可感知变化的发行说明文件路径。使用本次服务端版本替换示例标签。逐条运行，任一步失败都应先处理原因。

```powershell
$tag = 'v0.6.0'
$commit = git rev-parse HEAD
$zip = Join-Path $work 'ae-mcp-windows-x64.zip'
.\scripts\verify-windows-release.ps1 -Tag $tag -Archive $zip -WorkDir $work
git push origin main
gh release create $tag $zip --draft --target $commit --title "Yueli AE MCP $tag" --notes-file $notes
git tag -a $tag $commit -m "Yueli AE MCP $tag"
git push origin "refs/tags/$tag"
```

推送标签后，[发布工作流](.github/workflows/release.yml) 检查草稿指向的提交、服务端构建信息、原生插件、管理器内嵌插件、文档和安装脚本。校验通过后，工作流附上 `SHA256SUMS.txt` 并发布。核对下载文件摘要，确认用户可以从 README 进入发行页。不要移动已发布的标签。
