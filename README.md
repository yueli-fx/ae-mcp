# Yueli AE MCP

Yueli AE MCP 是一个独立的本地 MCP 服务，通过原生插件连接正在运行的 Adobe After Effects（AE）。你可以在支持 MCP 的客户端里查看当前工程、预览动画和修改图层。

> 把「片头」里选中的标题改成「晚风经过海岸」，让文字保持居中，保留原来的淡入动画。检查原有的淡入关键帧和缓动，再对比修改前后第 0、0.5、1 秒的画面。

改完后，标题仍是 AE 时间线上的文字层。你可以继续调整文字和关键帧，也可以直接在 AE 里撤销修改。

## 主要功能

- **检查工程**　查看图层和效果参数，查找离线素材，追踪预合成的引用关系，或查看上次检查后改了哪些图层。
- **追踪改动影响**　从控制层出发，沿父子层、预合成和表达式找到可能受影响的成片。一起检查应该改变的版本和应该保持原样的版本。
- **预览动画**　按帧号或秒数查看整个合成或单个二维图层，按画面位置找图层，对比改稿前后的同一帧。
- **排查闪帧和停顿**　逐帧检查一小段动画，查看带帧号的拼图、图层入出点和不透明度关键帧。修复后可复查这段动画的每一帧。
- **查找慢帧**　在几个关键时刻重复取帧，区分 AE 取帧、插件处理和请求往返耗时。支持进度和取消的客户端可以中途停止后续采样。
- **编辑合成**　新建合成和文字层，批量修改图层名称、文字、可见性和二维位置，添加不透明度关键帧。
- **组合脚本**　在脚本模式下按需读取字幕、文字排版和形状动画示例，一次生成可编辑的图层。
- **在副本上试改**　先看改动会影响哪些合成，再在另一个 AE 实例里检查修改后的画面。原工程保持打开。
- **核对改动**　对比选定属性的值、关键帧和缓动，标出预期区域外的画面变化。启用写入回执后，断线也能查到请求状态。
- **保存版本**　将工程连同未保存的修改另存为 AEP。恢复时生成新副本，保留原工程。

默认只开放读取和预览。给现有标题改字或做淡入，开启原生编辑就够了。需要一次完成排版、动效和缓动时，可为可信客户端开启脚本模式。

## 兼容性

- **Windows x64**　0.6.0 已在 AE 2025（25.1.0）实测写入回执、属性差异、单层预览、逐帧检查、表达式关联、跨合成画面对比、工程变化查询和双实例副本预演。此前版本在 AE 2020–2025 上验证过工程读取、图层编辑、预览和版本恢复。
- **AE 2026（Windows）**　尚未实机测试。管理器会将它标为「未验证版本」，可手动勾选安装。建议先用空白工程试一下下方的改稿示例。
- **macOS**　目前需要自行构建，原生插件和安装流程尚未实机测试。

## Windows 快速开始

从 [GitHub Releases](https://github.com/yueli-fx/ae-mcp/releases/latest) 下载 `ae-mcp-windows-x64.zip`，解压到固定目录，例如 `E:\Tools\ae-mcp-windows-x64`。压缩包包含服务端、AE 原生插件和插件管理器，无需安装 Node.js、Python 或 Go。从源码构建请参考[开发文档](https://github.com/yueli-fx/ae-mcp/blob/main/DEVELOPMENT.md#构建)。

### 1. 安装 AE 插件

1. 保存工程，退出要安装插件的 AE 版本。
2. 运行 `Yueli-AE-MCP-Manager.exe`，在「安装与更新」中核对勾选的版本，点击安装。管理器只会自动勾选已实测、已退出且需要安装或更新的版本。列表中没有目标版本时，点「选择 AfterFX.exe…」手动添加。
3. 重启 AE 后，在解压目录用 PowerShell 运行 `.\ae-mcp.exe --doctor`。输出中应列出对应的 AE 版本和进程号（`pid`）。

更新时请使用同一压缩包里的服务端和插件。即使都显示 0.6.0，早期插件也可能缺少逐帧检查或依赖分析等接口。遇到 `missing AE time base` 或 `Unknown AE operation` 时，请退出 AE，用同包管理器更新插件后重新启动，并刷新客户端工具列表。

### 2. 连接 MCP 客户端

管理器只安装 AE 插件。客户端会按配置的路径启动 `ae-mcp.exe`，请保留解压目录。

在同一个 PowerShell 窗口运行以下命令，将服务端添加到 **Codex**。示例开启原生编辑。如果只想读取和预览，请去掉 `--allow-edits`。

```powershell
codex mcp add after-effects -- (Resolve-Path .\ae-mcp.exe).Path --allow-edits
```

如果希望 Codex 用 JSX 完成整段创作，在命令末尾追加 `--allow-scripts`。脚本可以读写 AE 有权访问的文件，只对可信客户端启用。

<details>
<summary>其他使用 mcpServers 配置的客户端</summary>

将 `command` 换成 `ae-mcp.exe` 的实际绝对路径。只读模式下将 `args` 设为 `[]`。

```json
{
  "mcpServers": {
    "after-effects": {
      "command": "E:\\Tools\\ae-mcp-windows-x64\\ae-mcp.exe",
      "args": ["--allow-edits"]
    }
  }
}
```

</details>

### 3. 试一次改稿

重新加载客户端，先确认连接的是哪个工程。

> 列出正在运行的 AE 实例。如果有多个，先让我选。告诉我当前打开的工程叫什么，里面有哪些合成。

开启编辑后，可以在空白工程里试做一段片头。

> 新建一个 1920 × 1080、25 fps、时长 5 秒的合成，命名为「片头」。加一行居中的文字「晚风」，让它在前 1 秒从完全透明淡入。给我看 0 秒、0.5 秒和 1 秒的画面。

在 AE 的项目面板里双击「片头」打开时间线。选中文字层，就可以用开头的例子继续改稿。原生编辑不会自动保存工程。

## 权限与隐私

| 服务端启动参数 | 可用操作 |
| --- | --- |
| 无 | 读取工程、定位图层、渲染预览和对比画面 |
| `--allow-edits` | 用 `ae_create_comp` 创建合成、`ae_add_text` 添加文字，或用 `ae_edit_layers` 批量改稿 |
| `--allow-edits --allow-scripts` | 用 `ae_execute_script` 执行任意 ExtendScript，可在一次调用中完成合成、文字和动画。保留 `ae_edit_layers` 的批量预检 |

两种编辑模式都可添加 `--project-dir <绝对路径>` 启用工程版本和副本预演，或添加 `--receipt-dir <绝对路径>` 为批量编辑、预演和脚本保存写入回执。

**从 0.5.0 升级**　请同时更新服务端和原生插件到 0.6.0。升级前先用旧版读完待处理回执，为新版选择独立回执目录。脚本模式不再提供 `ae_create_comp` 和 `ae_add_text`。重启客户端并刷新工具清单。需要继续调用这两个工具时，保留 `--allow-edits` 并移除 `--allow-scripts`。

客户端启动本地服务端，通过标准输入输出（stdio）与它通信。启动参数只限制该服务端提供的工具。原生插件只接受本机同一系统账号的连接，该账号下的其他程序也能直接访问插件。

**处理保密工程前，请确认客户端的数据设置。** 客户端可能会把工程路径、图层文字和预览图发送给它使用的模型。

## 工具参考

<details>
<summary>读取工程、图层、素材引用和效果</summary>

- `ae_sessions` 列出本机实例。将选定的 `session` 传给 `ae_project`，获取工程地址 `project`、修改状态、活动项目项和分页目录。切换工程或另存为后要重新读取。
- `ae_layers` 按 `project` 和 `compId` 分页列出图层、选区、源文字及变换信息。用图层 ID 定位目标，`index` 仅表示当前顺序。
- `ae_context` 查看选中或指定图层的属性、父级、边界和动画时段。默认读取播放头所在时刻，也可传 `time` 指定合成内的秒数。`sampleTime` 是采样时刻，`comp.time` 是实际播放头位置。
- `ae_dependencies` 双向追踪素材、预合成和引用它们的图层，标出共享来源与离线素材。`sourceUses` 统计直接引用次数，不解析表达式中的间接引用。
- `ae_effects` 可按名称、分类或 `matchName` 搜索已安装的效果。传入 `compId` 和 `layerId` 可列出图层效果，再加从 1 开始的 `effectIndex` 和 `time` 可读取参数值。安装清单不代表授权状态。

**查看上次检查后改了什么**

1. 用 `ae_project` 传入 `session` 和 `trackChanges: true`，保存返回的 `revision`。要同时检查某个合成的图层，可直接传 `watchCompId` 指定合成 ID。
2. 下次用同一个 `session` 调用 `ae_project`，把上次的 `revision` 传给 `sinceRevision`，省略分页参数。`changes.items` 和可选的 `changes.layers` 分别列出新增和删除的 ID，以及发生变化的 ID 和字段名。继续查询时使用这次返回的新 `revision`。
3. 按需用 `ae_context` 复读变化的图层。查询覆盖全部项目项的摘要，忽略播放头移动。图层摘要固定在 0 秒采样，可能漏掉其他时间的关键帧或效果参数变化。即使列表为空，也应留意 `changes.renderStampChanged`。

只有发起查询时才读取工程。一次最多检查 2000 个项目项和一个合成的 200 层。每个服务进程最多保留 16 次记录，每次有效 15 分钟。记录失效、切换工程或更换关注的合成后，重新执行第 1 步。大工程可用普通分页读取。

`ae_context` 优先返回 `layerIds` 指定的图层，其次是选中层。默认返回最多 8 层，指定更多 ID 时上限随之提高，`limit` 最大为 32。未指定 ID 时，若合成的图层数在上限内，则返回全部图层。超过上限时只返回选中层，没有选中层则取最上方的图层。检查 `missingLayerIds`，不要用同名图层替代。文字超过 512 个 UTF-8 字节时，改用 `ae_layers` 读取全文。

文字和形状层的 `sourceBounds` 使用图层坐标。二维层的 `compBounds` 是变换后源矩形在合成中的包围框，不含效果扩边，也不反映遮挡。`animation` 列出关键帧时间范围和表达式状态。预合成层的 `sourceItemId` 可作为下一次读取的 `compId`。传入 `includeUsage: true` 可同时检查来源被哪些图层使用。

</details>

<details>
<summary>动画中间闪了一下，怎么定位到具体帧？</summary>

> 从第 0 帧到第 23 帧逐帧看一遍，找出闪白的位置。看一下附近有哪些图层入场或离场，先让我看画面，保留原始帧供修复后核对。

调用 `ae_review_motion`。帧号从合成起点的 0 开始，首尾都计入，一次检查连续 3–96 帧。以下请求会让 AE 实际渲染 24 帧。

```json
{
  "project": "<project>",
  "compId": 127,
  "firstFrame": 0,
  "lastFrame": 23,
  "maxEdge": 320,
  "remember": true
}
```

- **先看拼图。** 顶部每根柱子表示该帧相对上一帧的画面变化。`motion.frameIndices` 列出拼图中的帧号，最多 9 个。`motion.singleFrameReturns` 标出画面突然变化、下一帧又接近原样的帧。`motion.runs` 列出完全透明、纯黑、纯白和连续静止的区间。静止默认从 4 帧起算，可调 `holdFrames`。
- **再查时间线。** 例如第 8 帧闪白，`nearbyCues` 中同一图层在第 8 帧有 `in` 和 `opacityKey`，第 9 帧有 `out`。可以拿这个 `layerId` 用 `ae_context` 复读，或单独检查该二维层。附近的事件只能提供线索，图层可能被遮挡，闪白和停顿也可能是有意设计。
- **按需检查循环。** 加上 `loop: true` 后，`motion.loop` 会对比末帧到首帧的变化与区间内通常的变化，提示接缝跳变或首尾重复。检查完整循环时，末帧应选实际播放的最后一帧。
- **修复后复查整个区间。** 把原来的 `project`、`compId`、`referenceId` 交给 `ae_compare_frame`。`changedRanges` 是发生变化的区间，`reviewRanges` 是需要复核的区间，`uncomparedRanges` 是没有完成首轮像素对比的区间。先确认 `complete` 和 `needsReview`。每张差异图从左到右展示改前、改后和高亮区域。传 `details: true` 可读每一帧的明细。

`maxEdge` 可设为 128–384，默认 256。细线、小字和轻微抖动可能在降采样时消失，请用 `ae_preview` 放大复核。`remember: true` 保留区间内的**全部预览帧**。整段合成检查还会给出一个 `watch` 条目，可加入 `ae_impact` 的 `watch` 数组，跨合成核对拼图所选的时刻。

</details>

<details>
<summary>改动一个控制层，哪些成片会受影响？</summary>

> 看一下「总控」里的淡入滑块都被谁引用。改之前记录横版、竖版和已定稿版本的画面。改完检查横竖版是否都生效，已定稿版本要保持原样。

1. 先用 `ae_impact` 传入 `project`、起点 `compId` 和可选的 `layerId`。省略图层时从整个合成出发。`graph.inputs` 是起点依赖的来源，`graph.links` 从来源指向使用者，`graph.compositions[].via` 给出到达各合成的一条引用路径。同一个预合成在成片中用了两次，会列出两个不同的图层 ID。
2. 确认需要核对的版本后，给 `ae_impact` 加上 `watch`。每个合成用**自己的时间线**选帧，允许加入依赖图以外的对照合成。下例中的 ID 需要换成工程里的实际值。

```json
{
  "project": "<project>",
  "compId": 70,
  "layerId": 118,
  "watch": [
    {"compId": 82, "frameIndices": [1, 12], "expect": "changed"},
    {"compId": 94, "frameIndices": [0, 15], "expect": "changed"},
    {"compId": 106, "frameIndices": [10], "expect": "unchanged"}
  ]
}
```

3. 保存返回的 `referenceId`，检查改前画面是否稳定。完成编辑后，在同一个服务进程中调用 `ae_compare_impact`，传入原来的 `project`、起点 `compId` 和 `referenceId`。这两个检查工具只读，编辑仍需单独授权。
4. `complete` 表示选定的采样点是否都完成了比较。先看 `needsReview` 和各合成的 `verdict`。`changed` 要求至少一个采样点有变化，`unchanged` 要求全部不变，默认 `inspect` 只报告差异。未达预期时会标出 `expectationMissed`。每个有变化的合成返回一张变化最大的采样帧，按 `imageCompIds` 排列，图中从左到右是改前、改后和粉色差异高亮。

一次最多检查 6 个合成，每个合成 1–9 帧，合计最多 18 帧。`maxEdge` 默认 480，可设为 64–960。改前每帧取两次。比较可传 `threshold` 设置 0–255 的通道差值容差。画面基准与 `ae_preview` 共用内存和 15 分钟有效期。

**如何判断检查范围**　`unwatchedCompIds` 列出图中尚未取样的合成。`graphChanged` 提示引用关系变化。请检查 `graph.issues` 和 `graph.limited`，尤其是重名图层、动态名称和轨道遮罩。`effect`、`parameter` 表示表达式中写下的名称或序号，修改前仍需用 `ae_effects` 确认实例。表达式在本地静态解析，报告不含源码。动态代码、插件内部依赖和未采样时刻仍可能影响输出。

</details>

<details>
<summary>预览动画、按画面位置找图层、对比修改前后</summary>

**检查图层入场的准确帧**　假设标题应该在第 12 帧出现，给 `ae_preview` 传入 `project`、`compId` 和以下参数。拼图的左上、右上、左下分别对应入场前、入场时和入场后一帧。

```json
{"frameIndices": [11, 12, 13], "output": "sheet", "profileRuns": 2, "remember": true}
```

- `frameIndices` 接受 1–9 个严格递增的非负整数。合成起点是第 0 帧，即使时间码从 1 小时开始也一样。也可用 `times` 传入 1–9 个递增的秒数，或给 `ae_preview` 用 `time` 指定一个秒数。三种参数只能选一种，采样须早于合成结束。`ae_preview` 省略时间时取当前播放头。
- 用 `frames[].frameIndex` 核对帧号。落在两帧之间的采样没有帧号。要在同一时刻读取图层、定位像素或设置关键帧，直接用 `frames[].time` 返回的秒数，避免按显示帧率自行换算。
- `ae_preview` 返回带透明通道的 PNG，不移动播放头，也不写入临时图片。默认逐帧返回，`output: "sheet"` 按从左到右、从上到下的顺序拼图。`maxEdge` 默认为 960 像素，可设为 64–1920，实际尺寸取决于 AE 的整数降采样。
- 给 `ae_preview` 加上 `layerId` 可单独看普通二维层。透明画布保留图层在合成中的位置、蒙版和不透明度。隐藏或尚未入场的图层会显示为全透明。使用 `remember: true` 后，`ae_compare_frame` 会自动复查同一层。涉及三维、轨道遮罩、调整层、折叠变换、运动模糊或特殊混合模式时，请省略 `layerId` 查看完整合成。跨层效果和最终边缘也请用完整合成核对。
- `ae_preview_frames` 接受 `frameIndices` 或 `times`。从第二帧起，`changeFromPrevious` 给出相邻采样帧的变化像素数和范围。范围按预览像素表示，依次为左、上、右、下，不含右边和下边。两帧相同仍可能有中间动画。

**定位预览卡顿**

> 在片头第 0、0.5、1 秒各取三次预览，只返回耗时。哪一帧最慢？重复取帧有没有变快？

给 `ae_preview` 传入 `project`、`compId` 和 `"times": [0, 0.5, 1], "profileRuns": 3, "output": "timings"`。这样会实际取帧 9 次，省去 PNG 编码和回传。`profileRuns` 可设为 1–5，默认 1。`ae_preview_frames` 也可重复取帧。保留图片或比较画面时，每个时刻都用第一次的结果。

- `performance.slowest` 标出 AE 取帧最慢的时刻、轮次和毫秒数。`frames[].timings` 按采样顺序列出每次耗时。
- 重复取帧时，`frames[].repeatStable` 表示每轮画面是否与第一轮一致。若有差异，`unstableRuns` 列出不同的轮次（从 1 开始），`needsReview` 提醒复核。完全透明像素的 RGB 差异会被忽略。
- `renderMs` 是 AE 取帧耗时。`pluginMs` 还包括插件处理，`roundTripMs` 进一步包含等待 AE 响应及本机传输。三者不能相加。若隐藏图层直接返回透明画面，`renderMs` 为 `null`。
- 采样保留 AE 现有缓存。服务无法确认每次是否命中缓存，`cacheHit` 固定为 `unknown`。重复取帧变快也不能证明某个效果是瓶颈。

客户端可在预览、改稿对比和副本预演时显示进度。服务收到取消请求后会停止提交后续步骤。AE 可能仍在处理已提交的那一帧或写入。取消预演后请检查副本和写入回执，已完成的操作不会自动撤销。

**按画面位置修改图层**

1. 用 `ae_preview` 指定 `project`、`compId`、`time` 和 `remember: true`，保留返回的 `renderStamp`、`downsample` 和 `referenceId`。
2. 用 `ae_pick_layer` 传入相同的工程、合成和时间，将该帧的 `renderStamp` 作为 `ifRenderStamp`。将点击位置换算成原始 PNG 坐标，再乘以 `downsample` 并取整，得到从零开始的合成像素坐标 `x`、`y`。
3. `hit` 返回该像素处最上方可见的二维图层 ID，`empty` 表示未命中。三维层、轨道遮罩或特殊混合模式等可能返回 `unsupported`，此时请用户在 AE 中指定图层。点选不会改变 AE 选区。修改前用 `ae_context` 核对目标。
4. 修改后用 `ae_compare_frame` 传入相同的 `project`、`compId` 和原来的 `referenceId`。服务端自动按基准的采样条件重绘。默认只返回变化像素最多的 3 张差异图，按 `highlightTimes` 顺序用粉色标注。`diffLimit: 0` 只返回数据。

**一次检查多个时间点**

修改前用 `times: [0, 0.5, 1]` 和 `remember: true` 取样。每个 `referenceId` 对应一组原始采样帧，拼图只供查看。每个服务进程最多保留 16 组、共 160 MiB。基准 15 分钟后过期，超出容量会先淘汰最早的一组，重启后全部失效。

修改后可在 `ae_compare_frame` 加上 `regions: [{"frameIndex":8,"bounds":[180,210,780,340]}]`。坐标使用**合成原始像素**，左上包含，右下不包含。请为阴影、发光、运动模糊和降采样留边。每个矩形可指定 `frameIndex` 或 `time`，省略两者则适用于全部采样点。提供区域后，没有适用矩形的帧预期保持不变。

- `frames[].changeFromReference` 给出变化的采样像素数、比例和合成像素边界。`outsidePixels` 统计未被该时刻所有预期矩形的并集完全覆盖的变化采样像素。两个相邻矩形可以共同覆盖一个降采样像素。
- `threshold` 为 0–255 的通道差值容差，默认 0。两个像素都全透明时忽略 RGB。没有变化只说明所检帧在该阈值下相同。
- 先检查 `complete`，确认所有采样都已完成。`needsReview` 提醒你复核，帧内的 `reasons` 会列出全部原因，包括采样失败、区域外变化和复采不稳定。缓存可能掩盖随机粒子或噪声，请结合画面判断。
- 如果改前重复取帧就有差异，`baselineUnstableRuns` 会保留当时的轮次。即使改后差异没有超过阈值，仍需复核。如果修改了合成帧率，旧基准无法完成比较，请重新取样。

</details>

<details>
<summary>新建合成、添加文字和批量编辑</summary>

- 在原生编辑模式下，`ae_create_comp` 在工程根目录新建方形像素合成。`ae_add_text` 创建可编辑的点文字层，沿用 AE 的字体、字距和颜色。默认按字形边界居中，单行目标高度为合成高度的 16%，宽高最多占画面的 90%。
- 在脚本模式下，用 `ae_execute_script` 一次完成创建和动画。执行后用 `ae_project`、`ae_layers` 重新获取合成和图层 ID，再用 `ae_preview_frames` 检查动画。
- `ae_edit_layers` 每批最多修改 200 层，合并为一次 AE 撤销操作。改文字时传 `fitText: true` 会重设锚点和缩放。二维位置使用父级坐标，无父级时使用合成像素。`opacityKeys` 仅在指定秒数插入或更新不透明度关键帧，取值为 0–100。
- 批量写入前会检查所有目标。编辑锁定图层、修改已分离维度的位置、写入表达式驱动的属性或用静态值覆盖动画时，工具会拒绝请求。若 AE 在写入过程中报错，可能只完成部分修改，请检查工程后再决定是否撤销。

`ae_edit_layers` 和 `ae_execute_script` 可将上次 `ae_context` 返回的 `renderStamp` 作为 `ifRenderStamp`。如果 AE 记录了影响渲染的改动，写入会停止。请重新读取目标，保留手动修改。该检查不覆盖选区、播放头和名称等所有变化。

**只改标题，保留缓动**

先用 `ae_context` 读取 `observe` 中的 `layerIds` 和 `properties`，从 `snapshot.rows` 核对图层和原文。写入时再加上 `expected`。例如，下面的 `ae_edit_layers` 请求仅在原文仍为「晚风」时执行。请换成当前工程的地址和 ID。

```json
{
  "project": "<project>",
  "compId": 7,
  "changes": [{"layerId": 42, "text": "月灵"}],
  "observe": {
    "layerIds": [42],
    "properties": ["sourceText", "opacity.keys"],
    "expected": [{"layerId": 42, "property": "sourceText", "value": "晚风"}]
  }
}
```

- `changes` 给出发生变化的属性及前后快照。`unchanged` 只列出实际比对过且一致的属性。`coverage` 说明读取、跳过、不支持和截断的范围。`sourceText` 只比较文字内容。`.keys` 只看关键帧，包括插值、缓动和适用的空间切线。
- 脚本也可传 `observe`，需在里面指定 `compId`。`includeExpressions: true` 可读取表达式正文。插件只能报告宿主返回的求值错误。未报告错误时，表达式仍可能已被 AE 禁用。脚本对其他合成或文件的影响始终在检查范围外。
- 批量编辑的 `targets` 分列已应用、失败、未执行和结果未知的图层 ID。中途失败时请检查未知项，同一图层的部分属性可能已经写入。

原生工具直接调用 AE 的 AEGP 接口。缺少所需接口时会返回错误，不会自动改用脚本。

</details>

<details>
<summary>先在副本里试改，检查共享预合成</summary>

> 片头和片尾都用了这个标题。先在副本里把「晚风」改成「月灵」，告诉我哪些合成引用了它，再对比淡入前后的画面。保留原工程。

用 `--allow-edits --project-dir <绝对路径>` 启用 `ae_rehearse_edit`。需要两个相同版本的 AE 实例，两个实例都要加载同包插件。用 `ae_sessions` 确认两者都可见，指定了 `--pid` 的服务只能访问一个实例。第二个实例必须是未保存、未修改、没有项目项的空白工程。

1. 分别用 `ae_project` 读取工程地址。原工程的地址传给 `project`，第二个实例的地址传给 `blankProject`。从原工程的 `ae_context` 获取 `ifRenderStamp` 所需的渲染戳和目标图层 ID。
2. 调用 `ae_rehearse_edit`，传入上述参数、`compId` 和 `changes`。沿用 `ae_edit_layers` 的改动格式和 `observe`，一次最多改 32 层。用 `frameIndices: [0, 12, 25]` 或 `times: [0, 0.5, 1]` 指定改前采样点，默认取播放头所在时刻。采样越界会在保存副本前被拒绝。
3. `impact.compUsage` 统计目标合成被直接引用的次数，`impact.sharedSources` 列出目标图层共用的来源。每项最多展示 3 个引用位置。需要完整引用链时用 `ae_dependencies`。表达式间接引用不在统计范围内。
4. 将 `copyProject` 作为 `project`，和 `compId`、`referenceId` 一起传给 `ae_compare_frame`。如需查看片头、片尾，在副本中分别调用 `ae_preview`。基准只在当前服务进程内有效。

**试改结果留在第二个实例中，尚未保存。** `copyPath` 指向 `Rehearsals` 目录里的改前 AEP，包含原工程当时未保存的内容。满意后可在第二个实例手动保存。工具不会把改动写回原工程。中途失败时查看 `stage`、`copyPath` 和 `targets`，核对第二个实例后再决定如何处理。

传入 `requestId` 并保留回执后，服务重启也能查到预演最后进入的阶段。`targets.notExecuted` 表示尚未执行这些图层的修改，副本可能已经生成或打开。若 `stage` 是 `edit` 且结果为 `unknown`，先检查副本中的图层，切勿自动重试。

预演只接受原生图层编辑，外部素材仍指向原文件。任意脚本可访问工程和外部文件，不能把副本当作脚本沙箱。

</details>

<details>
<summary>保存与恢复工程版本</summary>

客户端的启动参数示例为 `"args": ["--allow-edits", "--project-dir", "E:\\Yueli\\YueliAEMCP"]`。用 `collection` 区分工作区时，以下操作应传入相同的值。

1. `ae_checkpoint` 接收 `project` 和 1–100 字的 `label`，把当前工程另存到 `Backups`，保留未保存的改动。当前工程的路径和保存状态不变。**外部素材仍引用原文件，备份不包含素材。**
2. `ae_checkpoints` 按时间从新到旧列出版本。将版本 `id` 和当前 `project` 传给 `ae_restore_checkpoint`，服务端核对文件大小和 SHA-256 后，在 `Projects` 下生成可编辑的 AEP 副本。
3. 默认只创建副本。经用户确认且当前工程没有未保存的修改时，传 `openCopy: true` 可让 AE 打开副本。切换后重新读取工程和图层，丢弃旧的画面引用和撤销记录。

</details>

<details>
<summary>用 JSX 示例制作带字幕的片头</summary>

> 新建一个两秒的片头。标题用「晚风」，下方画一条青色横线，在前 16 帧从左向右展开。第一秒字幕为「风从海上来」，第二秒换成「吹过远处的灯塔」。用本机已安装的中文字体，长句也要留出左右边距。完成后给我看四个时刻的拼图。

开启 `--allow-edits --allow-scripts` 后，支持 MCP 资源的客户端可用 `resources/list` 查看目录，再用 `resources/read` 按 URI 读取所需函数。读取不会启动 AE 或执行脚本。

| 资源 URI | 用途 |
| --- | --- |
| `ae-mcp://examples/captions.jsx` | `aeCaptions` 先检查整批字幕的顺序、重叠和越界，再逐条创建文字层。帧号从 0 开始，结束帧不包含在内。 |
| `ae-mcp://examples/box-text.jsx` | `aeBoxText` 创建点文本，测量文字边界，在给定矩形内居中。超出时等比缩小，换行需显式指定。 |
| `ae-mcp://examples/draw-line.jsx` | `aeDrawLine` 创建带描边的形状层，用「修剪路径」和缓动关键帧画出线条。 |

将读到的函数定义放进下方注释位置，检查合成、文案和时间后，经授权将完整脚本一次交给 `ae_execute_script`。示例新建合成，不依赖当前选区。需要固定字体时，在 `aeBoxText` 中设置 `style.font` 后再测量。

```javascript
(function () {
    // 在这里插入所需的三个函数定义
    var c = app.project.items.addComp("片头", 960, 540, 1, 2, 25);
    aeBoxText(c, "晚风", [120, 140, 720, 120], 96);
    aeCaptions(c, [[0, 25, "风从海上来"], [25, 50, "吹过远处的灯塔"]], function (text) {
        return aeBoxText(c, text, [200, 328, 560, 64], 42);
    });
    aeDrawLine(c, [180, 285], [780, 285], 0, 16, 6, [0.1, 0.8, 1]);
    return String(c.id);
})()
```

用 `ae_project` 和 `ae_context` 核对新增合成与图层。用 `ae_preview` 传 `times: [0, 0.32, 0.64, 1.2]` 和 `output: "sheet"` 检查线条展开和字幕切换。字幕预检只检查时间与文本，脚本执行出错仍可能留下部分图层。

</details>

<details>
<summary>执行 ExtendScript 与查询写入回执</summary>

`ae_execute_script` 在执行前归档完整源码。失败时可根据源码路径、AE 错误和可用行号排查。可用 `--script-dir` 指定绝对路径。

- Windows 默认保存在 `%LOCALAPPDATA%\Yueli\YueliAEMCP\Scripts`
- macOS 默认保存在 `~/Library/Application Support/Yueli/YueliAEMCP/Scripts`

为 `ae_edit_layers`、`ae_rehearse_edit` 或 `ae_execute_script` 启用 `--receipt-dir <绝对路径>` 后，客户端应在发送前生成并保存唯一的 `requestId`（32 位小写十六进制）。断线后用相同目录启动服务，调用 `ae_script_receipt` 查询该 ID。

| 状态 | 如何处理 |
| --- | --- |
| `accepted`、`running` | 请求已登记或正在执行。继续查原 ID。 |
| `succeeded` | 已收到成功回复。保存结果，按需核对属性和画面。 |
| `failed`、`partial` | 检查错误、已改动的属性和目标。脚本抛错后可能留有副作用。 |
| `unknown` | 无法确认执行结果。核对工程和相关文件，禁止自动重发。 |

`available: true` 表示成功结果仍可读取。遇到 `false` 时先看 `status` 和错误详情。保存结果后可传 `acknowledge: true` 删除回执正文。只要同一目录内的最小记录仍在，原 ID 和相同内容只返回已有状态，内容不同则拒绝请求。源码归档独立保留。请限制这些目录的访问权限。

不带 ID 时返回 `durable: false`，没有持久回执或去重保护。未设置回执目录时传 ID 会被拒绝。服务进程崩溃时，无法保证请求恰好执行一次。

</details>

## 常见问题

**如何确认连上了正确的 AE 实例？**

运行 `.\ae-mcp.exe --doctor` 列出实例。如果找不到目标版本，请确认插件已装在该版本中，然后完全退出并重启它。

将 `.\ae-mcp.exe --doctor --pid 1234` 中的 `1234` 换成目标进程号，运行后可查看插件版本和项目项数量。要让客户端只连接这个实例，可在启动参数中指定 `--pid`，AE 重启后需要更新进程号。

**启动后没有响应？**

直接运行 `ae-mcp.exe` 时，程序会等待客户端输入。如果客户端请求超时，请检查 AE 是否有弹窗、正在渲染或执行脚本。默认等待 20 秒，可用 `--timeout 45s` 调整。**超时后写入可能仍在进行，请先检查工程再重试。** 服务端不会自动重试。

**如何更新或卸载？**

服务端、原生插件和 Windows 管理器的版本均为 `0.6.0`。更新时请使用同一包里的服务端和插件，检查客户端路径，再重启 AE 和客户端。

保存工程并退出对应的 AE，在管理器中选择「安装与更新」或「卸载插件」，核对版本后确认。权限不足时，以管理员身份运行管理器。卸载后所有客户端都将无法连接该版本的 AE，工程、脚本、备份和独立服务端均会保留。

<details>
<summary>Windows 插件目录与命令行安装</summary>

管理器只管理各版本的 `Support Files\Plug-ins\YueliAEMCP\YueliAEMCP.aex`。更新时，旧版插件会备份到 `Support Files\Yueli-AE-MCP-Backups\`。请勿将插件重复复制到公共插件目录。

退出目标版本的 AE 后，在解压目录用 PowerShell 运行以下命令。脚本会安装插件，并将服务端复制到 `%ProgramFiles%\Yueli\YueliAEMCP`。

```powershell
$ae = 'C:\Program Files\Adobe\Adobe After Effects 2025\Support Files\AfterFX.exe'
.\Install-Windows.ps1 -AfterFX $ae
```

`-AfterFX` 可传多个路径，`-ServerDir` 可指定其他服务端目录，`-WhatIf` 只显示计划。如果已有的服务端文件内容不同，先退出使用它的客户端并移开旧版。安装后重启 AE，运行 `& "$env:ProgramFiles\Yueli\YueliAEMCP\ae-mcp.exe" --doctor`，并将客户端配置指向安装后的服务端。

只管理插件时，可使用 `& .\Yueli-AE-MCP-Manager.exe --install $ae | Out-Host`。命令行模式逐版输出结果，任一版本失败时返回非零退出码。**将 `--install` 改为 `--uninstall` 会直接卸载指定版本的插件，不再询问。**

</details>

<details>
<summary>macOS 开发版安装与卸载</summary>

macOS 版需使用 Xcode 和 Adobe Mac SDK 在本机构建。目前使用临时签名，未做 Developer ID 分发签名或公证。退出对应版本的 AE 后，在解压目录运行以下命令来查看已安装的版本并为 AE 2025 安装插件。

```bash
bash manage-macos.sh list
bash manage-macos.sh install "/Applications/Adobe After Effects 2025/Plug-ins"
```

重启 AE 后运行 `"/Applications/Yueli/YueliAEMCP/ae-mcp" --doctor`。通过 `AE_MCP_SERVER_DIR` 可指定其他绝对路径。`install` 也用于更新，`uninstall` 移除插件。两者均可指定多个 Plug-ins 目录，移出的插件保存在对应 AE 目录下的 `Yueli-AE-MCP-Backups`。

</details>

## 许可证

Yueli AE MCP 采用 [GNU Affero General Public License 第 3 版](LICENSE)（`AGPL-3.0-only`）。第三方组件的许可声明见 [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt)。
