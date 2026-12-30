# MiniSkydive-Go

Windows 悬浮助手与可独立使用的 Go 会话引擎。项目参考 [MiG-NJU/MiniSkydive](https://github.com/MiG-NJU/MiniSkydive) 和 [论文](https://arxiv.org/abs/2612.35593)，按「持续感知、快速动作、慢速复核、历史回忆」的设计重写。

**0.9.0 · 开发预览**　保留悬浮球、右侧白条和 SQLite。可选 CDP 单标签页或 Windows 全桌面。桌面输入为实验功能，默认只读。另有独立的 Go WebSocket 服务供本机客户端接入。两种入口共用 [agent.Session](agent/session.go)。已实现的路径、与原版的差异、协议及测试入口见 [架构对照](ARCHITECTURE.md)。

[本版清单和后续验收](CHECKLIST.md) · [画面采样和模型唤醒](ARCHITECTURE.md#调度规则)

## 本机 Chrome 自检

在 Windows 包解压目录运行 `.\MiniSkydive-CDPLab.exe`，或在源码根目录执行 `.\test-cdp.cmd`。每次启动临时 Chrome，默认不显示窗口。真实测试工单由本机模拟模型驱动，独立于日常浏览器、内网模型和悬浮球。手动体验和显式接入模型见 [本机测试指南](CDP-TEST.md)。

## 先跑一次离线演示

解压 Windows 压缩包后只需启动 `MiniSkydive-Go.exe`。悬浮助手不依赖另一个服务进程。

1. 球可自由拖动。拖到工作区右边缘 24 个逻辑像素以内，松手约半秒后缩成白色竖条。悬停恢复，向左拖出解除吸附，点击展开对话。右键点击悬浮球可以直接贴边。球或白条获得焦点时，按 `Home` 回到当前屏幕中央，按 `End` 贴到右边。这两个快捷键仅在悬浮助手内生效。
2. 点 **演示网页检查**。模拟模型会分段返回动作，先点击「检查连接」，看到新状态后再点「查看结果」。快模型交给慢模型复核，后者检索前两步再给出答复。运行时与真实任务相同，页面、动作和模型都在内存中模拟。
3. 可暂停，或按 Esc 停止。输入新指令按 Enter 会中断并替换当前任务。停止无法撤销已发生的操作。
4. 空心圆按钮收回悬浮球。空闲约 20 秒自动收起，执行任务、编辑草稿、设置、最小化和开启麦克风期间除外。标题栏支持拖动、置顶、最小化和退出。

## 从源码构建

面向 Windows x64，需 WebView2 Runtime。开发构建环境为 Go 1.27.5、Node.js 26.15.1、npm 和 Wails CLI 3.2.0。Go 最低版本见 [go.mod](go.mod)。首次构建需要下载依赖。

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
go mod download
go vet ./...
go test ./...
node --test frontend/src/vad.test.mjs
wails3 build
```

`build.cmd` 构建桌面客户端，输出 `bin\MiniSkydive-Go.exe`。`dev.cmd` 或 `wails3 dev` 可启动开发调试。Wails 自动生成前端绑定。一般只需修改 Go 和 React 源文件。

独立服务可单独编译。它只在手动运行后监听本机，见 [协议说明](ARCHITECTURE.md)。

```powershell
go build -o bin/MiniSkydive-Brain.exe ./cmd/brain
```

## 接入局域网模型

客户端不加载模型权重。进程启动时读取环境变量。把以下示例替换成内网网关和实际模型 ID，令牌通过环境变量提供。

```powershell
$env:MINISKYDIVE_BASE_URL = 'https://llm.example.internal/v1'
$env:MINISKYDIVE_MODEL = 'your-fast-model'
.\bin\MiniSkydive-Go.exe
```

| 变量 | 用途 |
|---|---|
| `MINISKYDIVE_BASE_URL` | 客户端在此地址后追加 `/chat/completions` |
| `MINISKYDIVE_MODEL`、`MINISKYDIVE_API_KEY` | 模型 ID 和可选的 Bearer 令牌 |
| `MINISKYDIVE_REFLECT_MODEL` | 可选。同一网关上负责复核的另一个模型 ID，默认复用快模型 |
| `MINISKYDIVE_DIALECT` | 按上游默认发送模板参数。局域网 DeepSeek 可选 `deepseek`，严格兼容接口选 `openai`，另支持 `vllm` 和 `kimi` |
| `MINISKYDIVE_REFLECT_MODE` | 桌面默认每组动作后复核。`smart` 允许跳过纯问答复核 |
| `MINISKYDIVE_INPUT_TOKENS` | 会话的近似输入预算，范围 2048 至 262144。默认 126976，完整系统提示计入预算，预算不足会明确停止 |
| `MINISKYDIVE_COORD_SPACE` | 默认 `pixel`，`normalized` 使用 0 到 1000 的坐标 |
| `MINISKYDIVE_PIN_PREFIX_TOKENS`、`MINISKYDIVE_KEEP_INITIAL_FRAME` | 默认均为 0。后者设为 1 会保留首轮 |
| `MINISKYDIVE_PREFILL` | 默认压缩后预热。设为 0 禁用额外请求 |

快模型使用 SSE，慢模型需支持 JSON 对象输出。快、慢请求的输出上限分别为 768 和 6144 个 token。请按模型上下文容量设置输入预算。协议兼容性与特定模型的任务成功率需要分别验证。

## 对真实页面操作

1. 在专用测试配置中授权 Chrome 或 Edge 本机调试。确保提供 `/json/list`、`/json/version`。客户端只连接 `127.0.0.1`，不会自动拉起浏览器。
2. 在连接设置中选择 **浏览器标签页**，查找网页并选择授权的 HTTP(S) 标签页。先试 **查看页面概况**，这项功能不调用模型。
3. 文本小模型建议保持截图关闭，模型会收到可见控件的编号和名称。视觉模型可以勾选 **发送网页截图**，增加识别画布、坐标点击、拖动和临时圈注的能力。只对该标签页采集视口。原生单选下拉框可以使用可见的唯一选项名称。
4. 输入任务。开始前确认数据发送范围，每个网页输入动作都要另行确认。可用眼睛按钮切换到只读观察，输入「出现检查通过时提醒我」。提醒后会复核还剩哪些条件，全部完成后结束，最长 4 分钟。
5. 确认点击后，网页会显示短暂的蓝色虚拟指针。CDP 负责真实网页事件，系统鼠标保持原位。页面变化会触发重新定位。跨站跳转需要重新选择。

## Windows 桌面（实验功能）

在连接设置选择 **Windows 桌面**，默认只读。确认发送范围后，客户端才会采集所有显示器的画面，将选中的截图和任务发给所配置的视觉模型。桌面模式只用内存历史，助手所在矩形会被遮挡。桌面上其他内容可能全部可见，请在专用测试环境使用。纯文本模型请用浏览器控件模式并关闭截图。

需要真实输入时，另行勾选允许逐步确认，再核对预览中的动作和位置。原生执行器还可逐次确认后打开 HTTP(S) 网页，或尝试启动固定名单中的应用。名单包括记事本、计算器、画图、资源管理器、设置，以及安装在系统程序目录的 Chrome、Edge、Firefox、VS Code、微信和飞书。应用启动受本机安装情况影响。文字输入需要先在同一次任务中点击目标控件。发送按键前会检查前台窗口、进程和原生焦点控件。切换输入框后请重新点击。执行中的 Esc 或面板停止可以中断任务，已执行的动作无法撤销。多屏、混合缩放和实际焦点恢复待实机验证。不要在敏感页面试验。

默认采用论文桌面档。可在启动前设置环境变量 `MINISKYDIVE_PROFILE`，取值 `desktop`、`windows`、`arena` 或 `omni`。采样档位决定观察节奏。模型由画面变化和连续静默次数另行调度。只有开启观察或正在处理任务时才会采集。

### Windows 输入自检

[Windows 验收说明](WINDOWS-TEST.md) 包括受限的实机输入测试和悬浮窗口验收步骤。常规测试和 CDP 测试均不会触发系统输入自检。只有在电脑空闲时才可运行 `.\test-windows.cmd fixture-only`。该项会短暂移动系统指针、点击并输入固定的虚构文字。

## 对照上游的实时接口

先配置上文的 HTTP 对话模型，保留慢复核和只读观察。只有内网网关确实提供兼容的多模态 WebSocket 时才开启以下配置。普通文本模型可以继续走控件编号和下方的分段语音路径。

```powershell
$env:MINISKYDIVE_REALTIME_PROVIDER = 'openai_realtime'
$env:MINISKYDIVE_REALTIME_URL = 'wss://gateway.example.internal/v1/realtime'
$env:MINISKYDIVE_REALTIME_MODEL = 'your-live-model'
$env:MINISKYDIVE_REALTIME_DESKTOP = '1'
.\MiniSkydive-Go.exe
```

地址和模型名均为占位示例。另支持 `gemini_live`，需要提供对应的 WebSocket 入口。URL 只写协议、主机和路径。OpenAI 风格适配器自动附加 model 参数。令牌按需通过 `MINISKYDIVE_REALTIME_API_KEY` 配置。禁止把实际密钥写入仓库。生产环境请使用可信证书的 wss 服务。

桌面端须设 `MINISKYDIVE_REALTIME_DESKTOP=1` 并启用截图。启动前核对分享确认框列出的地址。麦克风仍由用户单独开启，实时语音通过本机缓冲当前发言，取得授权后才向模型传输。每个任务使用一条连接，操作后取新图续步。断开后停止，下一次任务重新连接。独立服务的接入方式见 [协议说明](ARCHITECTURE.md#实时模型和客户端能力)。

带样式的 `circle 100 100 20 color=sky` 会显示临时标注。无样式的 `circle 100 100 20`、`ellipse` 和 `stroke` 会在目标窗口执行真实笔划。每次仍需确认。鼠标按下、移动和松开必须在一次模型回复中配对完成。

## 分段语音

可选。地址使用完整的 API 路径。只有主动点击麦克风并确认才会申请权限。内网 ASR 接收 16 kHz 单声道 WAV，返回带 `text` 字段的 JSON。TTS 接收 JSON，返回 MP3 数据。未配置 TTS 时只显示文字。

```powershell
$env:MINISKYDIVE_ASR_URL = 'https://speech.example.internal/v1/audio/transcriptions'
$env:MINISKYDIVE_ASR_MODEL = 'your-asr-model'
$env:MINISKYDIVE_TTS_URL = 'https://speech.example.internal/v1/audio/speech'
$env:MINISKYDIVE_TTS_MODEL = 'your-tts-model'
$env:MINISKYDIVE_TTS_VOICE = 'your-voice'
```

鉴权分别使用 `MINISKYDIVE_ASR_API_KEY` 和 `MINISKYDIVE_TTS_API_KEY`。语音开启后会分段发送说话片段，半句可提出一步准备请求，完整指令在停顿后提交。检测到新语音会停止朗读并中断旧任务。背景噪音可能引起误判。关闭麦克风、收球或使用面板的最小化按钮可以结束采集。

## 隐私和限制

- 建议只用无敏感信息的测试页面。模型可能收到任务、站点来源、标题、控件、状态提示、动作记录、同会话历史。可选截图可能包含私人信息。把网页文字当作不可信输入，逐步核对动作和目标。
- 默认使用内存历史。SQLite 偏好文件 `%LOCALAPPDATA%\MiniSkydive-Go\settings.db` 仅保留端口。浏览器模式勾选历史落盘后，`history.db` 明文保存指令、动作、复核和快照。启用截图时会保存过程帧。开库和写入期间清理超过 7 天的记录。图片达到 4000 张或 1 GiB 后按超出的维度回落到 85%，优先保留最近 64 张。清图片时保留事件文字。不会保存麦克风原始音频。
- 默认隔离会话。可选 `MINISKYDIVE_HISTORY_KEY` 指定记忆名称，同时勾选落盘并确认后，可以恢复同一名称、端口、站点、截图模式和模型配置下之前的事件。请给不同账户分配不同名称。新建对话会解除当前关联，数据库仍按保留期清理。
- 只支持有限的按键与桌面动作。没有任意命令行执行、其他系统的原生驱动或全部上游协议。实时接口仅用模拟服务验证，论文基准尚未实跑。
- 默认 Go 测试包含回环 WebSocket 和模拟动作。执行 `.\test-cdp.cmd` 才会主动运行 Chrome 集成测试。

## 离线验证

`go test ./...` 运行基础测试。`go test -run '^$' -bench . -benchmem ./agent/vision` 测量网格计算和触发判断。`go run ./cmd/arena-report report.json` 可读取 [Arena 0.5 导出文件](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/skydive-arena/README.zh-CN.md)，也可以使用 Windows 包内的 `MiniSkydive-ArenaReport.exe`。工具只汇总已有结果，详见 [清单](CHECKLIST.md)。

## 提示词对照

原版提示词的来源、导入命令、运行时差异、回归测试和待验证项见 [移植记录](PORTING.md)。系统模板使用固定提交中的原文。每轮会额外说明执行器能力与权限，浏览器还会附加当前页控件和下拉选项。

## 来源与许可

基于 [MiniSkydive 固定源码版本](https://github.com/MiG-NJU/MiniSkydive/tree/f64c0325d63e551028caa061f39ce9ee43fbe7ef) 的独立 Go 移植。感谢 MiG-NJU 团队。上游的 Apache 2.0 许可文本见 [UPSTREAM-LICENSE](UPSTREAM-LICENSE)。Go 移植采用 [Apache-2.0](LICENSE)。[NOTICE](NOTICE) 记录作者、固定提交和改动。[第三方声明](THIRD-PARTY-NOTICES.txt) 收录随包依赖的许可文本。
