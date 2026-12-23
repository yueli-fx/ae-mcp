# 架构和验收

## 两个进程，两个独立的接口

```text
YomiFX / Codex / 其他本地 MCP 客户端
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
- `native/entry.cpp` 注册生命周期。`channel.cpp` 只负责非阻塞帧收发。`windows.cpp` 和 `macos.cpp` 处理用户身份、端点、宿主版本和字符编码。插件不连接模型，不需要 YomiFX 的会话、项目数据库或运行时。
- `native/host.hpp` 用冻结版本号按需获取 [AEGP suites](https://ae-plugins.docsforadobe.dev/aegps/aegp-suites/)。使用功能时缺少相应接口就报告所缺接口。`host.cpp` 处理工程、合成和脚本，`layers.cpp` 处理图层属性和动画，`preview.cpp` 负责原生渲染及归还帧。所有宿主操作位于 AE 主线程。没有按产品年份分叉的脚本，也没有读写失败后自动重跑的通道。

## YomiFX 如何接入

服务端 0.5.0 与插件 0.4.0 为改稿提供以下能力。

- `ae_pick_layer` 按采样时间从上到下检查可见二维层。AV 层按合成变换反算源像素，文字与形状使用渲染区域。用实际渲染的 Alpha 和图层不透明度确认命中。无法独立解释的合成方式返回 `unsupported`。必须传入该帧的 `ifRenderStamp`。
- AE 在 `AEGP_NewFromLayer` 时按当前时间确定裁剪范围。异时点选只在创建渲染选项的同步调用期间临时对齐合成时间，在正式渲染前恢复。要先取 `AEGP_GetReceiptWorld`，空层和画外层可能成功返回空世界，此时不得调用 `AEGP_GetRenderedRegion`。复验时让两层在不同时间交换位置，位移超过层宽，核对点选 ID、播放头、选区、保存状态和下一次原生撤销的对象。
- `ae_context` 可请求 `includeUsage`。`ae_dependencies` 返回上下游来源图和直接使用次数，`ae_effects` 提供效果目录和已应用参数。按 `matchName` 定位效果，区分本地名称和脚本键，属性能随时间变化时才读取关键帧和表达式。系统编码转换在平台适配文件中处理，见 [AE SDK 本地化说明](https://ae-plugins.docsforadobe.dev/intro/localization/)。
- Agent 通过 `ae_preview` 的 `remember` 记住一张画面，交给 `ae_compare_frame` 对比。自行保存图片的桌面客户端调用 `ae_preview_frames`，在 `times` 中包含引用时刻，传 `reference` 对象，其中包含 `project`、`compId`、`time`、`compWidth`、`compHeight`、`downsample` 和 `png`（原始 PNG 的 Base64）。核对几何信息和采样时间，匹配帧的 `changeFromReference` 与末尾额外返回的高亮 PNG 对应。其余图片按 `times` 排序。
- 通过 `--allow-edits --project-dir <绝对路径>` 开启版本管理。插件用 `AEGP_SaveProjectToPath` 生成独立 AEP，服务端在备份目录保留元数据、大小和 SHA-256。恢复到新文件，切换前在 AE 主线程再核验目标工程和修改状态。打开后丢弃旧工程地址、撤销记录和画面引用。

验收时准备含镂空形状、遮罩、文字、共享预合成的工程。在多个时间点点选并检查下层是否命中。只改一个预合成实例，核对另一个引用和相同采样时间的像素变化。查询已安装效果和应用实例，检查静态参数与关键帧求值。创建版本前后比较当前路径和修改标志。分别验收改动未保存时只恢复副本，以及保存后打开副本并核对原文件摘要。

服务端 0.3.0 与原生插件 0.2.0 增加两条只读路径。`ae_context` 通过 SDK 按合成内的 ID 取图层，收集当前位置、文字、关键帧时间、表达式开关和预合成 ID。文字和形状的源矩形来自 `AEGP_GetLayerMaskedBounds`。对二维层，`AEGP_GetLayerToWorldXform` 把它投到合成坐标，取四角包围框。画面校验按合成尺寸与实际 `downsample` 区分原图像素和预览像素。`ae_preview_frames` 按顺序调用原生渲染，检查每帧的工程地址、合成、尺寸和渲染时间戳，禁止把不同渲染状态的帧拼在一起。透明像素的隐藏 RGB 不计为可见变化。相邻帧的差异不能作为改稿前后对比或审美结论。

服务端 0.4.0 与原生插件 0.3.0 支持按预览帧时间读取 `ae_context`。预览和读层共用同一套合成时间转换。文字、边界、位置、不透明度、锚点、缩放、旋转和二维变换在 `sampleTime` 求值，`comp.time` 始终为实际播放头。显式时间没有得到宿主确认时，服务端返回错误并提示更新插件。

验收时可用默认端到端工程的标题层，在播放头不变的情况下分别取 0、0.4、1 秒，不透明度应为 0、40、100。另用运动文字核实 `compBounds` 和位置同时变化，合成结束点和负时间应被拒绝。

只操作所选 AE 进程的当前工程。未保存状态以该实例为准，脚本交给受信任的客户端生成。离线 AEP 解析、版本转换与写出独立文件属于文件工具，不在 MCP 内重复实现，也不会在连接失败时接管写入。

服务端 0.2.0 新增可选的本地脚本回执。启用 `--allow-edits --allow-scripts --script-dir <绝对路径> --receipt-dir <绝对路径>` 后，在提交写操作前保存随机 `requestId`（32 位小写十六进制）。服务端独占创建同名脚本，防止重复发送，取得脚本返回值后先原子发布回执再应答。连接中断后用相同目录重新启动服务，调用 `ae_script_receipt`，参数为 `{"requestId":"…"}`。`available=true` 时读取 `result`，本地保存成功后再带上 `"acknowledge":true` 清理该回执。回执尚未生成、宿主超时、进程异常退出或回执已被清理时均可能返回 `available=false`，不能据此判断脚本未执行，更不能自动重发。只读操作不传请求标识。原生插件协议和版本保持 0.1.0。

1. 以子进程启动固定路径的 `ae-mcp`。普通创作传 `--allow-edits`，只查工程时省略。需要旧有自由脚本创作能力的受信任会话额外传 `--allow-scripts`。YomiFX 自己管理模型、提示词、对话与用户确认。不要解析插件内部协议。
2. MCP 初始化后调用 `tools/list`。通过 `ae_sessions` 明确选择用户指定的实例。`ae_project` 输入 `{"session":"<session>"}`，保存返回的 `project` 地址并从 `items` 选择合成。切换工程后重新读取，不能把旧 ID 自动套到新工程。
3. 对已有合成使用 `ae_layers` 获取图层 ID 和选择。`offset` 从 0 开始，`limit` 默认 50，上限 200。`ae_project.itemCount`、`ae_layers.comp.layerCount` 表示总量。使用 `selectedLayerIds` 判断选择，避免依赖图层面板顺序、名称或脚本版 `Layer.id`。
4. 首选原生工具，修改结果从 `structuredContent` 读取。错误先看 `isError` 和 `content`。`ae_preview` 的 `content` 还包含 PNG。时间以合成起点为 0，单位秒。示意批量参数如下，两个 ID 应来自实际工程。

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
.\scripts\build-windows.ps1 -SDK 'D:\SDK\AfterEffectsSDK\Examples' -WorkDir 'D:\coding\ae-mcp\task-artifacts\windows-build'
```

Windows 的 `scripts/package-windows.ps1` 用 .NET Framework 4.x 的 x64 C# 编译器从 `manager/windows` 生成管理器，插件直接内嵌。只修改管理器时，可以将同一版已核验的 `ae-mcp.exe` 和 `YueliAEMCP.aex` 放进新的 `<WorkDir>/ae-mcp-windows-x64`，运行 `.\scripts\package-windows.ps1 -WorkDir <WorkDir>`。务必核对 CMake 版本与复用的插件一致。接入方同时固定服务端、管理器、插件和声明文件的摘要。管理器只调整宿主目录，服务端与 MCP 协议不依赖管理器。

macOS 需要包含 Rez、lipo、codesign 的 Xcode 工具链和 Adobe Mac SDK。脚本构建 arm64 与 x86_64 通用包，检查两种架构、PiPL 资源、Info.plist 和本地签名。正式分发签名及公证单独处理。

```bash
bash scripts/build-macos.sh "$HOME/SDK/AfterEffectsSDK/Examples" "$HOME/build/ae-mcp-mac"
```

## 真实宿主验收

运行 `go mod verify` 和 `go vet ./...`。使用刚构建的服务端及同包插件。先启动专用空白 AE 测试实例，再用 `ae-mcp --doctor` 确认会话。以下命令**会写入选定空白测试工程并保留为未保存状态**，不启动、不关闭、不保存 AE。`-other` 可选，仅观察第二个明确指定的空白测试会话。`-preview` 可选，只写入尚不存在的 PNG 路径。

```powershell
go test -v -count=1 ./integration -args -server 'D:\path\ae-mcp.exe' -session '<测试会话>' -other '<第二个空白测试会话>' -preview 'D:\path\frame.png'
```

macOS 使用相同的 Go 命令并替换路径。未传参数时该实机用例不执行。验收覆盖默认工具权限、真实 MCP 初始化、空工程保护、两层插入后的 ID 定位、无效批次拒绝、多轮改稿、保留关键帧以及淡入前后 PNG。人工查看最后一帧，确认可辨认、完整且居中。Windows 的实测结果不能替代 Mac 或未测试 AE 版本的验收。

## Windows 发行

Windows 包在有 Adobe SDK 和 AE 的机器上构建并验收。GitHub Actions 使用已验收的 ZIP，不接收 SDK、测试工程或脚本历史。标签跟随服务端版本，插件独立编号。发布前确认已有提交、推送、打标签和发布授权。

1. 原生代码变化时，重新构建并实测插件。把 `git rev-parse HEAD:native` 和实测 `YueliAEMCP.aex` 的 SHA-256 一起更新到 `scripts/verify-windows-release.ps1`。只改服务端或管理器时，可复用与这两项匹配的插件。
2. 从干净的发布提交构建 Windows x64 包。复用插件时，把它放入新建的 `<WorkDir>\ae-mcp-windows-x64`，在仓库根目录用 `go build -trimpath -ldflags="-s -w" -o "<WorkDir>\ae-mcp-windows-x64\ae-mcp.exe" ./cmd/ae-mcp` 编译服务端，再运行 `scripts/package-windows.ps1`。核对实机验收记录，按改动复验。运行 `go mod verify`、`go vet ./...` 和 `go test -count=1 ./...`。普通 Go 测试覆盖 MCP 权限和工程恢复保护，未选择真实会话时会跳过宿主测试。
3. 在 PowerShell 中设置 `$work` 为本次构建目录，`$notes` 为仅包含用户可感知变化的发行说明文件路径。使用本次服务端版本替换示例标签。逐条运行，任一步失败都应先处理原因。

```powershell
$tag = 'v0.5.0'
$commit = git rev-parse HEAD
$zip = Join-Path $work 'ae-mcp-windows-x64.zip'
.\scripts\verify-windows-release.ps1 -Tag $tag -Archive $zip -WorkDir $work
git push origin main
gh release create $tag $zip --draft --target $commit --title "Yueli AE MCP $tag" --notes-file $notes
git tag -a $tag $commit -m "Yueli AE MCP $tag"
git push origin "refs/tags/$tag"
```

推送标签后，[发布工作流](.github/workflows/release.yml) 检查草稿指向的提交、服务端构建信息、原生插件、管理器内嵌插件、文档和安装脚本。校验通过后，工作流附上 `SHA256SUMS.txt` 并发布。核对下载文件摘要，确认用户可以从 README 进入发行页。不要移动已发布的标签。
