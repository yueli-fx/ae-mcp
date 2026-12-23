# Yueli AE MCP

Yueli AE MCP 是为 Adobe After Effects（AE）开发的本地 MCP 服务。它通过原生插件连接正在运行的 AE，让你在 Codex、YomiFX 等客户端里查看当前工程、预览动画和修改图层。

> 把「片头」里选中的标题改成「晚风经过海岸」，让文字保持居中，保留原来的淡入动画。对比修改前后第 1 秒的画面，标出有变化的地方。

改完后，标题仍是 AE 时间线上的文字层。你可以继续调整文字和关键帧，也可以直接在 AE 里撤销修改。

## 主要功能

- **检查工程**　查看图层和效果参数，查找离线素材，追踪预合成的引用关系。
- **预览动画**　不移动播放头就能查看多个时间点的画面，定位可见的二维图层，或对比改稿前后的同一帧。
- **编辑合成**　新建合成和文字层，批量修改图层名称、文字、可见性和二维位置，添加不透明度关键帧。
- **保存版本**　将工程连同未保存的修改另存为 AEP。恢复时生成新副本，保留原工程。

默认只开放读取和预览。编辑、版本管理和脚本执行需要分别启用，常规改稿无需开启脚本。

## 兼容性

- **Windows x64**　已在 AE 2020–2025 上实测工程读取、图层编辑、画面预览和版本恢复。
- **AE 2026（Windows）**　尚未实机测试。管理器会将它标为「未验证版本」，可手动勾选安装。建议先用空白工程试一下下方的改稿示例。
- **macOS**　目前需要自行构建，原生插件和安装流程尚未实机测试。

## Windows 快速开始

**使用 YomiFX** 时，保存工程并退出 AE，从连接面板打开「AE MCP 管理」安装插件。YomiFX 已内置服务端，重启 AE 后可直接连接，跳到第 3 步试用。

**使用 Codex 或其他 MCP 客户端** 时，从 [GitHub Releases](https://github.com/yueli-fx/ae-mcp/releases/latest) 下载 `ae-mcp-windows-x64.zip`，解压到固定目录，例如 `D:\Tools\ae-mcp-windows-x64`。包内已有服务端和原生插件，无需额外安装 YomiFX、Node.js、Python 或 Go。从源码构建请参考[开发文档](https://github.com/yueli-fx/ae-mcp/blob/main/DEVELOPMENT.md#构建)。

### 1. 安装 AE 插件

1. 保存工程，退出要安装插件的 AE 版本。
2. 运行 `Yueli-AE-MCP-Manager.exe`，在「安装与更新」中核对勾选的版本，点击安装。管理器只会自动勾选已实测、已退出且需要安装或更新的版本。列表中没有目标版本时，点「选择 AfterFX.exe…」手动添加。
3. 重启 AE 后，在解压目录用 PowerShell 运行 `.\ae-mcp.exe --doctor`。输出中应列出对应的 AE 版本和进程号（`pid`）。

### 2. 连接 MCP 客户端

管理器只安装 AE 插件。客户端会按配置的路径启动 `ae-mcp.exe`，请保留解压目录。

在同一个 PowerShell 窗口运行以下命令，将服务端添加到 **Codex**。示例开启了编辑权限。如果只想读取和预览，请去掉 `--allow-edits`。

```powershell
codex mcp add after-effects -- (Resolve-Path .\ae-mcp.exe).Path --allow-edits
```

<details>
<summary>其他使用 mcpServers 配置的客户端</summary>

将 `command` 换成 `ae-mcp.exe` 的实际绝对路径。只读模式下将 `args` 设为 `[]`。

```json
{
  "mcpServers": {
    "after-effects": {
      "command": "D:\\Tools\\ae-mcp-windows-x64\\ae-mcp.exe",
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
| `--allow-edits` | 创建合成、添加文字和批量编辑图层 |
| `--allow-edits --project-dir <绝对路径>` | 编辑工程，并可保存、列出和恢复工程版本 |
| `--allow-edits --allow-scripts` | 允许执行任意 ExtendScript，可访问 AE 有权操作的文件、其他工程和外部资源。仅对可信客户端开启 |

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

`ae_context` 优先返回 `layerIds` 指定的图层，其次是选中层。默认返回最多 8 层，指定更多 ID 时上限随之提高，`limit` 最大为 32。未指定 ID 时，若合成的图层数在上限内，则返回全部图层。超过上限时只返回选中层，没有选中层则取最上方的图层。检查 `missingLayerIds`，不要用同名图层替代。文字超过 512 个 UTF-8 字节时，改用 `ae_layers` 读取全文。

文字和形状层的 `sourceBounds` 使用图层坐标。二维层的 `compBounds` 是变换后源矩形在合成中的包围框，不含效果扩边，也不反映遮挡。`animation` 列出关键帧时间范围和表达式状态。预合成层的 `sourceItemId` 可作为下一次读取的 `compId`。传入 `includeUsage: true` 可同时检查来源被哪些图层使用。

</details>

<details>
<summary>预览动画、按画面位置找图层、对比修改前后</summary>

- `ae_preview` 返回带透明通道的 PNG，不移动播放头，也不写入临时图片。`time` 从合成起点开始计秒，须小于合成时长。`maxEdge` 默认为 960 像素，可设为 64–1920，实际尺寸取决于 AE 的整数降采样。
- `ae_preview_frames` 一次按递增的 `times` 取 1–9 帧，例如 `[0, 0.5, 1]`。从第二帧起，`changeFromPrevious` 给出相邻采样帧的变化像素数和范围。范围按预览像素表示，依次为左、上、右、下，不含右边和下边。两帧相同仍可能有中间动画。

**按画面位置修改图层**

1. 用 `ae_preview` 指定 `project`、`compId`、`time` 和 `remember: true`，保留返回的 `renderStamp`、`downsample` 和 `referenceId`。
2. 用 `ae_pick_layer` 传入相同的工程、合成和时间，将该帧的 `renderStamp` 作为 `ifRenderStamp`。将点击位置换算成原始 PNG 坐标，再乘以 `downsample` 并取整，得到从零开始的合成像素坐标 `x`、`y`。
3. `hit` 返回该像素处最上方可见的二维图层 ID，`empty` 表示未命中。三维层、轨道遮罩或特殊混合模式等可能返回 `unsupported`，此时请用户在 AE 中指定图层。点选不会改变 AE 选区。修改前用 `ae_context` 核对目标。
4. 修改后用 `ae_compare_frame` 传入相同的 `project`、`compId` 和原来的 `referenceId`。第一张 PNG 是新画面，第二张用粉色标出变化。每个服务进程只保留最近一次要求记住的画面，重启后失效。对比只覆盖该采样时刻。

</details>

<details>
<summary>新建合成、添加文字和批量编辑</summary>

- `ae_create_comp` 在工程根目录新建方形像素合成。`ae_add_text` 创建可编辑的点文字层，沿用 AE 的字体、字距和颜色。默认按字形边界居中，单行目标高度为合成高度的 16%，宽高最多占画面的 90%。
- `ae_edit_layers` 每批最多修改 200 层，合并为一次 AE 撤销操作。改文字时传 `fitText: true` 会重设锚点和缩放。二维位置使用父级坐标，无父级时使用合成像素。`opacityKeys` 仅在指定秒数插入或更新不透明度关键帧，取值为 0–100。
- 批量写入前会检查所有目标。编辑锁定图层、修改已分离维度的位置、写入表达式驱动的属性或用静态值覆盖动画时，工具会拒绝请求。若 AE 在写入过程中报错，可能只完成部分修改，请检查工程后再决定是否撤销。

`ae_edit_layers` 和 `ae_execute_script` 可将上次 `ae_context` 返回的 `renderStamp` 作为 `ifRenderStamp`。如果 AE 记录了影响渲染的改动，写入会停止。请重新读取目标，保留手动修改。该检查不覆盖选区、播放头和名称等所有变化。

原生工具直接调用 AE 的 AEGP 接口。缺少所需接口时会返回错误，不会自动改用脚本。

</details>

<details>
<summary>保存与恢复工程版本</summary>

客户端的启动参数示例为 `"args": ["--allow-edits", "--project-dir", "D:\\Yueli\\YueliAEMCP"]`。用 `collection` 区分工作区时，以下操作应传入相同的值。

1. `ae_checkpoint` 接收 `project` 和 1–100 字的 `label`，把当前工程另存到 `Backups`，保留未保存的改动。当前工程的路径和保存状态不变。**外部素材仍引用原文件，备份不包含素材。**
2. `ae_checkpoints` 按时间从新到旧列出版本。将版本 `id` 和当前 `project` 传给 `ae_restore_checkpoint`，服务端核对文件大小和 SHA-256 后，在 `Projects` 下生成可编辑的 AEP 副本。
3. 默认只创建副本。经用户确认且当前工程没有未保存的修改时，传 `openCopy: true` 可让 AE 打开副本。切换后重新读取工程和图层，丢弃旧的画面引用和撤销记录。

</details>

<details>
<summary>执行 ExtendScript 与找回脚本结果</summary>

`ae_execute_script` 在执行前归档完整源码。失败时可根据源码路径、AE 错误和可用行号排查。可用 `--script-dir` 指定绝对路径。

- Windows 默认保存在 `%LOCALAPPDATA%\Yueli\YueliAEMCP\Scripts`
- macOS 默认保存在 `~/Library/Application Support/Yueli/YueliAEMCP/Scripts`

需要断线后找回结果时，另传 `--receipt-dir <绝对路径>`，并为每次请求提供唯一的 `requestId`（32 位小写十六进制）。用 `ae_script_receipt` 读取结果，在客户端保存后再传 `acknowledge: true` 清理回执。没有回执也可能已经执行过脚本，请先检查工程。源码和回执可能包含敏感数据，请限制目录访问权限。

</details>

## 常见问题

**如何确认连上了正确的 AE 实例？**

运行 `.\ae-mcp.exe --doctor` 列出实例。如果找不到目标版本，请确认插件已装在该版本中，然后完全退出并重启它。

将 `.\ae-mcp.exe --doctor --pid 1234` 中的 `1234` 换成目标进程号，运行后可查看插件版本和项目项数量。要让客户端只连接这个实例，可在启动参数中指定 `--pid`，AE 重启后需要更新进程号。

**启动后没有响应？**

直接运行 `ae-mcp.exe` 时，程序会等待客户端输入。如果客户端请求超时，请检查 AE 是否有弹窗、正在渲染或执行脚本。默认等待 20 秒，可用 `--timeout 45s` 调整。**超时后写入可能仍在进行，请先检查工程再重试。** 服务端不会自动重试。

**如何更新或卸载？**

当前服务端为 `0.5.0`，配套插件为 `0.4.0`。更新时请使用同一包里的服务端和插件，检查客户端路径，再重启 AE 和客户端。

保存工程并退出对应的 AE，在管理器中选择「安装与更新」或「卸载插件」，核对版本后确认。权限不足时，以管理员身份运行管理器。卸载后所有客户端都将无法连接该版本的 AE，工程、脚本、备份和独立服务端均会保留。

<details>
<summary>Windows 插件目录与命令行安装</summary>

管理器将插件装到各版本的 `Support Files\Plug-ins\YueliAEMCP\`。不要重复复制到公共插件目录。更新或迁移旧版 YomiFX 插件时，旧文件移至 `Support Files\Yueli-AE-MCP-Backups\`。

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
