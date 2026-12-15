# Yueli AE MCP

用支持 MCP 的客户端操作本机 After Effects。客户端启动 `ae-mcp`，AE 启动时加载原生插件。两者直接通信，使用者无需安装 YomiFX、Node.js、Python 或 Go。

**当前版本** 服务端 0.5.0 配套原生插件 0.4.0。更新时同步更换服务端和插件，并重启对应版本的 AE。Windows 实机覆盖 AE 2020–2025。AE 2026、macOS 原生 `.plugin` 和 Mac 安装流程尚未实机验证。

## Windows 快速开始

1. 把 Windows 包解压到固定目录。保存工程，退出要处理的 AE 版本。启动 `Yueli-AE-MCP-Manager.exe`。在 YomiFX 里可以直接打开连接面板的「AE MCP 管理」。
2. 在「安装与更新」中核对版本并应用。Windows 版默认勾选 AE 2020–2025 中需处理且已退出的版本。未列出的版本可点「选择 AfterFX.exe…」。权限不足时，右键管理器选择「以管理员身份运行」。
3. 启动对应版本的 AE。在解压目录打开 PowerShell，执行 `.\ae-mcp.exe --doctor`。输出中的 `pid` 用于核对实例。
4. 给 MCP 客户端配置 `ae-mcp.exe` 的绝对路径。YomiFX 已内置服务端，可以直接连接。

同一份插件分别装进各版本的 `Support Files\Plug-ins\YueliAEMCP\`。不要再复制到公共插件目录。更新或从旧版 YomiFX 插件迁移时，原插件移到该版本的 `Support Files\Yueli-AE-MCP-Backups\`。

### 从命令行管理 Windows 插件

若要把独立服务端复制到 `%ProgramFiles%\Yueli\YueliAEMCP`，也可在解压目录执行以下命令。`-AfterFX` 可以传多个路径，`-ServerDir` 指定其他服务端目录，`-WhatIf` 只显示计划。服务端已存在且内容不同时，先退出使用它的客户端并移开旧版。

```powershell
$ae = 'C:\Program Files\Adobe\Adobe After Effects 2025\Support Files\AfterFX.exe'
.\Install-Windows.ps1 -AfterFX $ae
& "$env:ProgramFiles\Yueli\YueliAEMCP\ae-mcp.exe" --doctor
```

只操作指定版本的插件时，使用管理器的命令行模式。`--uninstall` 会直接卸载指定版本，无交互确认。命令行模式逐版输出结果，任意版本失败时退出码非零。

```powershell
& .\Yueli-AE-MCP-Manager.exe --install $ae | Out-Host
```

## 接入 Codex 和其他 MCP 客户端

默认只有读取和预览。以下配置使用独立服务端的默认安装位置，请按实际路径替换。示例启用原生编辑，保持任意脚本执行关闭。

```powershell
codex mcp add after-effects -- "$env:ProgramFiles\Yueli\YueliAEMCP\ae-mcp.exe" --allow-edits
```

使用 `mcpServers` 配置的客户端可以参考这个例子，按实际安装目录调整路径。

```json
{
  "mcpServers": {
    "after-effects": {
      "command": "C:\\Program Files\\Yueli\\YueliAEMCP\\ae-mcp.exe",
      "args": ["--allow-edits"]
    }
  }
}
```

重载客户端后试一轮创作。

> 列出可用的 AE 实例。如果有多个，先让我选。读取选中的空白工程，新建 1920×1080、25 fps、5 秒的合成，加一层居中的“晚风”。前 1 秒从透明变成完全可见。把第 1 秒预览给我。

继续改稿。

> 沿用刚才的合成和文字层，改成“晚风经过海岸”，重新适配文字大小，保留原有淡入。再给我看第 1 秒。

如果需要在时间线里编辑，新合成在 AE 项目面板中，双击即可打开。插件不会自动保存工程。普通批量编辑对应一个 AE 撤销组。

## 工具与权限

| 启动方式 | 可用工具 | 行为 |
| --- | --- | --- |
| 默认 | `ae_sessions`、`ae_project` | 列举本机实例，读取指定工程的路径、修改状态、活动项目项和分页目录 |
| 默认 | `ae_layers`、`ae_preview` | 按合成读取图层、选择、位置、文字、时间与不透明度信息，返回带透明通道的 PNG |
| 默认 | `ae_context` | 读取指定图层及选区的属性、边界、动画时段、父级和预合成来源。传入 `time` 可读取指定秒数的画面，不移动播放头 |
| 默认 | `ae_preview_frames` | 一次请求获取 1–9 张按时间排列的 PNG、相邻帧的变化像素数和范围 |
| 默认 | `ae_pick_layer` | 按合成像素和采样时间定位可见二维图层，返回图层 ID，不改变 AE 选区 |
| 默认 | `ae_dependencies` | 双向追踪合成、预合成、素材和引用它们的图层，标出共享来源与离线素材 |
| 默认 | `ae_effects` | 搜索已安装的效果，读取指定层上的效果和指定时间的参数值 |
| 默认 | `ae_compare_frame` | 将改稿后的同一帧与记住的预览对比，返回新画面和变化区域 |
| 加 `--allow-edits` | `ae_create_comp`、`ae_add_text` | 创建方形像素合成和原生点文字层 |
| 加 `--allow-edits` | `ae_edit_layers` | 批量改名、文字、可见性、静态二维位置、不透明度与不透明度关键帧 |
| 加 `--allow-edits --project-dir <绝对路径>` | `ae_checkpoint`、`ae_checkpoints`、`ae_restore_checkpoint` | 保存、列出工程版本，恢复到新的 AEP 副本 |
| 再加 `--allow-scripts` | `ae_execute_script` | 允许任意 ExtendScript。它能访问 AE 有权操作的文件、其他工程与外部资源，只给可信客户端开启 |

- 所有原生工具都直接使用 AEGP 接口。缺失的接口会报错，不会自动执行 JSX。
- 客户端取得工程地址后，再选择合成 ID 和图层 ID。`index` 只表示当前顺序。切换工程或另存为后请重新读取。多实例可以在启动参数中加 `--pid 1234`，AE 重启后需要更新 PID。
- 新文字的字体、字距和颜色取自 AE。默认按字形边界居中，单行目标高度为合成高度的 16%，宽高最多占画面的 90%。改稿时仅当设置 `fitText: true` 才重新设置锚点和缩放。二维位置使用父级坐标，无父级时用合成像素。
- 每批最多 200 层，先检查所有目标。锁定、分离位置维度、表达式以及尝试用静态值覆盖动画等情况会拒绝对应操作。`opacityKeys` 只在指定秒数插入或更新关键帧，值为 0 到 100。AE 在写入中途报错时可能留下部分修改，请先检查再撤销。
- 预览按合成秒数渲染，不移动时间指针，不写临时图片。最长边上限默认 960，可设 64–1920，实际尺寸取决于 AE 的整数降采样。
- 服务端只用标准输入输出。原生插件只接收本机同一系统用户的连接。参数限制的是该 MCP 服务端暴露的工具，同一系统账号下其他程序也能直接访问插件。不要向不可信程序开放本机账号。客户端可以把路径、文字、预览等返回值发送给其使用的模型。
- 开启脚本后，完整源码在执行前归档，失败时返回源码路径、AE 错误和可用行号。默认目录为 Windows 的 `%LOCALAPPDATA%\Yueli\YueliAEMCP\Scripts` 或 macOS 的 `~/Library/Application Support/Yueli/YueliAEMCP/Scripts`。可用 `--script-dir` 指定绝对路径。源码可能含敏感信息，请自行管理历史文件。
- 需要断线后找回脚本结果的桌面客户端可以另传 `--receipt-dir` 和专用绝对路径。给 `ae_execute_script` 提供唯一的 `requestId`（32 位小写十六进制），客户端保存结果后再调用 `ae_script_receipt` 确认清理。结果可能含工程数据，目录应仅供当前用户访问。

## 在已有工程里改稿

1. 先通过 `ae_project` 取得当前工程地址 `project` 和合成 ID。调用 `ae_context` 时传入 `project`、`compId`，可附带上次修改的 `layerIds`。指定 ID 时优先返回这些层，其次是当前选中层。未指定 ID 且层数在上限内时返回整份图层列表，超过上限时只读选区，无选区时取顶部样本。默认给出 8 层，`limit` 最多 32。`comp.layerCount` 是总数。缺失 ID 单列在 `missingLayerIds`，不要改动同名替代层。
   例如用户指着 0.4 秒的预览要求调整标题，给 `ae_context` 传入 `{"project":"<project>","compId":1,"time":0.4}`。`sampleTime` 对应采样时刻，`comp.time` 保留实际播放头时间。`time: 0` 明确表示合成第一帧，省略则读取播放头位置。以秒计，须小于合成时长。
2. 文字和形状层的 `sourceBounds` 是当前时刻图层内的边界。二维层另有 `compBounds`，按合成像素表示左、上、右、下，包围变换后的源矩形。它不含效果扩边，也不代表遮挡后的可见像素。每层的 `animation` 给出有关键帧或表达式的主要变换和源文字。`start`、`end` 是合成内首尾关键帧秒数，分离的位置按轴列出。文本超过 512 个 UTF-8 字节时标记 `textTruncated`。查看完整源文字用 `ae_layers`。`precomp` 层的 `sourceItemId` 可作为下次读取的 `compId`。
3. 需要核对画面时，向 `ae_preview_frames` 提交 `project`、`compId` 和递增的 `times`，例如 `[0,0.5,1.5]`。`compWidth` 和 `compHeight` 是合成原始尺寸，`downsample` 是每个预览像素对应的合成像素边长。例如 1920 宽的合成预览为 960 宽时，倍率为 2。每张 PNG 对应一项 `frames`。从第二张开始，`changeFromPrevious.bounds` 按预览像素表示左、上、右、下边界，不含右边和下边。像素相同只说明两个采样时刻画面相同。
4. `ae_edit_layers` 和 `ae_execute_script` 可传入上次 `ae_context` 返回的 `renderStamp` 作为 `ifRenderStamp`。如果 AE 已记录影响渲染的修改，写入会在执行前停止。重新读取目标，保留手动修改。渲染时间戳不代表选区、播放头、名称等全部状态。不要据此跳过图层身份核对。

## 只改画面中选中的对象

1. 用 `ae_preview` 读取 `project`、`compId` 指定的合成，传入 `time`（秒）和 `remember: true`。保留返回的 `renderStamp`、`downsample` 和 `referenceId`。
2. 调用 `ae_pick_layer`，传入同一 `project`、`compId`、`time`，将预览的 `renderStamp` 原样作为 `ifRenderStamp`。`x`、`y` 是从零开始的合成像素坐标。点击缩放显示的预览时，先换算到 PNG 坐标，再乘以 `downsample` 并取整。
   - `hit` 表示找到最上方有可见像素的二维层。透明镂空处可以点中下面的层。`empty` 表示没有命中。
   - 遇到三维层、调整层、轨道遮罩、折叠变换、运动模糊或特殊混合模式等无法可靠判断的情况，会返回 `unsupported` 和原因。此时请让用户指定图层。工程已变更时应重新预览。
3. 用 `ae_context` 传 `layerIds`、`time` 和 `includeUsage: true`，核对图层及其来源。用 `ae_dependencies` 追踪引用，结果按 `offset` 和 `limit` 分页，`sourceUses` 统计直接使用次数。不会解析表达式里的间接引用。若只想改一个共享预合成的实例，可让受信任的 Agent 用脚本复制预合成，再替换目标层的来源。
4. 查找第三方效果时，给 `ae_effects` 传 `project` 和 `search`，可按显示名、分类或 `matchName` 查找。传 `project`、`compId` 和 `layerId` 可列出图层已用效果，再加从 1 开始的 `effectIndex` 和 `time` 查看参数。效果和参数均可分页。优先用 `matchName` 编写脚本。专用控件只返回可识别的元数据。安装清单不代表授权状态。
5. 修改后用 `ae_compare_frame` 传入同一 `project`、`compId` 和预览返回的 `referenceId`。第一张 PNG 为改后画面，第二张用粉色标出变化。`frames[0].changeFromReference` 记录变化像素数和范围。每个服务进程只保留最近一次明确要求记住的画面，重启即失效。对比仅覆盖采样时刻。

## 保留可恢复的版本

给 MCP 客户端设置 `"args": ["--allow-edits", "--project-dir", "D:\\Yueli\\YueliAEMCP"]`。可用稳定的 `collection` 区分工作区，同一组版本的三种操作应传相同的值。

- `ae_checkpoint` 需要当前工程地址 `project` 和 1–100 字的 `label`。插件将当前内容（包括未保存的修改）另存到 `Backups`，不改变当前工程路径或保存状态。外部素材仍引用原文件。
- `ae_checkpoints` 按新到旧列出版本。调用 `ae_restore_checkpoint` 时传入版本 `id` 和当前 `project`。服务端核对文件大小和 SHA-256，在 `Projects` 下新建可编辑的 AEP，不覆盖原工程或版本文件。
- 默认只恢复副本。经用户确认且当前工程没有未保存修改时，传 `openCopy: true` 才会让 AE 切换到副本。切换后重新读取工程和图层，不要复用旧画面或撤销记录。

## 排查与卸载

- `--doctor` 只查实例。`--doctor --pid 1234` 会实际读取该实例的工程并返回插件版本及项目项数量。直接运行程序会等待 MCP 输入，这是正常状态。
- 找不到 AE 时，检查插件所在的版本与目录，再完全重启该版本。连接后无响应时检查是否有弹窗、正在渲染或执行脚本。单次操作默认等待 20 秒，可用 `--timeout 45s` 调整。超时不代表写入已取消，服务端不会自动重放修改。
- 卸载前保存工程并退出对应 AE。Windows 打开「AE MCP 管理」，切到「卸载插件」，勾选版本并确认。该版本的其他客户端也会失去连接。工程、脚本、备份和服务端均保留。确定没有其他版本或客户端共用时，再移除独立服务端及客户端配置。

## macOS 开发版

需要本机使用 Xcode 和 Adobe Mac SDK 构建。解压自己构建的包，关闭对应的 AE，在包目录运行以下命令。

```bash
bash manage-macos.sh list
bash manage-macos.sh install "/Applications/Adobe After Effects 2025/Plug-ins"
"/Applications/Yueli/YueliAEMCP/ae-mcp" --doctor
```

安装后重启 AE，再运行最后一行。`install` 也用于更新。将 `install` 改为 `uninstall` 则移除所选版本的插件，两种操作都可以明确指定多个 Plug-ins 目录。移出的插件保存在对应 AE 目录下的 `Yueli-AE-MCP-Backups`。服务端默认装到 `/Applications/Yueli/YueliAEMCP`，可用 `AE_MCP_SERVER_DIR` 指定绝对路径。本地构建使用临时签名，未做 Developer ID 分发签名或公证。

源码目录中的 `DEVELOPMENT.md` 记录架构、构建、真实会话验收和 YomiFX 接入方式。
