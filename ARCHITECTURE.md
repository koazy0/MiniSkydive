# MiniSkydive-Go 架构

`agent.Session` 负责一段对话里的任务调度、执行和复核。Windows 悬浮助手通过 Wails 直接调用它，命令行客户端复用网页执行器。需要让其他客户端提供画面、接收指令时，再单独启动 [WebSocket 服务](#本机协议入口)。

| 入口 | 读取和操作的对象 | 代码 |
| --- | --- | --- |
| Windows 悬浮助手 | Chrome、Edge 的标签页或 Windows 桌面 | [main.go](main.go) · [会话适配器](internal/assistant/session.go) |
| 命令行客户端 | 通过 CDP 连接的单个标签页 | [cmd/miniskydive](cmd/miniskydive/main.go) |
| WebSocket 服务 | 客户端上传的画面和音频，操作结果由客户端回传 | [cmd/brain](cmd/brain/main.go) · [会话协议](internal/wire) |

Go 移植所用的上游版本为 [MiG-NJU/MiniSkydive · f64c032](https://github.com/MiG-NJU/MiniSkydive/tree/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent)。历史对照见 [0.9 移植记录](PORTING.md)。

## 任务执行流程

会话同时处理观察和执行。等待模型回复或用户确认时，助手仍会观察页面变化。执行动作前，它会重新检查目标，避免把点击落在已经变化的页面上。

```mermaid
flowchart TD
    S[agent.Session] --> O[读取页面或桌面]
    O --> F[System 1 · 生成下一步动作]
    F --> G[校验目标、参数和执行权限]
    G --> X[执行动作并读取结果]
    X -->|继续| F
    X -->|可能完成或需要调整| R[System 2 · 复核]
    R <-->|按需检索| H[内存或 SQLite]
    R -->|调整计划| O
    R -->|完成或停止| E[返回结果]
```

1. [会话](agent/session.go)接收任务并启动[持续观察](agent/perception.go)。快速执行和深度复核共用系统提示与近期对话。
2. [执行器](agent/runtime.go)逐条解析流式回复，检查参数、执行权限和画面版本，再通过 CDP、Win32 或已连接的客户端执行动作。
3. 模型报告完成、反复执行相同动作、主动请求重新规划或达到步数上限时，进入[复核](agent/history.go)。复核结果决定是返回答案，还是带着新计划继续执行。

### 中途修改任务

在悬浮助手中输入新要求时，前端会暂停当前任务。清空草稿后恢复执行，按回车则取消旧任务，等待它退出，再把新要求发到同一个操作目标。前端按任务 ID 过滤迟到的进度消息，避免旧任务的输出出现在新对话里。

会话保留已执行的动作。新一轮会重新观察当前页面，并提示模型以最新要求为准。中断不会撤销已经发出的输入或提交。相关逻辑见 [App.tsx](frontend/src/App.tsx)、[session.go](agent/session.go) 和 [prompts.go](agent/prompts.go)。

### 模型输出被截断时

快速执行与深度复核有各自的[输出上限](docs/configuration.md#输出上限)。[协议适配器](model/protocol.go)会把 Chat Completions、Responses 和 Messages 的截断信号转换成同一类错误。

- 如果还没收到完整动作，助手会丢弃不完整的指令。对于普通任务，助手会重新观察页面，再请求一次简短回复。
- 如果动作已经发出，助手会记录这次操作，读取最新画面并交给模型复核，避免重复执行。
- 如果复核结果被截断，助手会再次请求完整的 JSON。第二次仍被截断时，本次任务结束并报告错误。

对应测试见 [执行与重试](agent/output_limit_test.go) 和 [三种协议的输出上限](model/limits_test.go)。

## 上游模块与 Go 实现

| 上游文件 | Go 文件 | 行为与边界 |
|---|---|---|
| [agent/runtime.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/agent/runtime.py) | `agent/session.go`、`runtime.go`、`perception.go` | 单会话串行写入。新指令取消旧任务并等待其观察协程退出。推理和等待授权时，观察独立运行 |
| [actions/parser.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/actions/parser.py) | `agent/action.go`、`command.go`、`overlay.go` | 逐行指令、坐标和控件 ID、有限按键、临时标注。解析器拒绝未知动词。`agent/dsml.go` 解析分片 DSML 调用。`agent/stroke.go` 处理画布操作。部分快捷键与别名受限制 |
| [agent/reflector.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/agent/reflector.py) | `agent/history.go` 的 `reflect`、`model/chat.go` | 三字段 JSON，历史查询结果返回慢模型，最多 12 次检索。默认不开放 shell |
| [llm/client.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/llm/client.py) | `model/gateway.go`、`prompt.go`、`chat.go` | 快模型 SSE，慢模型 JSON。共享系统提示和消息前缀。支持同网关不同模型。已接入压缩后预热、上下文上限探测和可选图片去重。切换端点或关闭会话时尝试释放缓存。未自动切换供应商 |
| [context/memory.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/context/memory.py) | `agent/memory.go` | 以完整问答对追加。近似预算达到 90% 或空闲时达到 85%，按目标 50% 压缩。可固定首轮和早期对话。压缩中段，保留带时间戳的问答摘要和近期对话。实际缓存命中取决于模型服务 |
| [context/history_store.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/context/history_store.py) | `agent/history.go`、`internal/history/sqlite.go` | 默认有界内存，可切换 SQLite。按轮次、条目、帧号、时刻、相对时间和关键词找执行后快照，等距采样至多四条。可选写入过程帧与操作事件，按键名和站点恢复历史，不保存原始麦克风录音 |
| [api/skydive_session.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/api/skydive_session.py) | `internal/assistant`、`internal/wire`、`cmd/brain` | Wails 直连和独立 WebSocket 两种入口。支持媒体、任务、确认、回执、新画面请求等协议子集 |
| [audio](https://github.com/MiG-NJU/MiniSkydive/tree/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/audio) | `internal/audio`、`frontend/src/vad.ts`、`useVoice.ts`、`internal/wire/media.go` | 能量检测、语音打断、分段转写，桌面可选朗读。两种入口均可在最终转写前进行半句准备。没有内置 ASR 权重和 Silero |
| [actions/windows_executor.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/actions/windows_executor.py) | `internal/desktop`、`internal/browser`、`internal/wire/target.go` | GDI 采集虚拟桌面，SendInput 执行有限动作。独立服务只向协议客户端委托操作。网页标注使用画布，Windows 临时标注走独立图层 |

## 扩展会话引擎

- **替换模型**　实现 `FastModel` 和 `Reflector`，分别提供流式动作和结构化复核结果。[Gateway](model/gateway.go) 默认让两者共用模型和 HTTP 连接池。
- **接入设备**　实现 `Target` 的观察和执行方法。运行时只依赖页面状态与动作接口，网页和 Windows 桌面的实现分别位于 [internal/browser](internal/browser) 和 [internal/desktop](internal/desktop)。
- **控制执行**　`Hooks.Approve` 决定动作是否放行，未提供时默认拒绝。Windows 客户端的自动执行和逐步确认共用同一套参数、目标和页面状态检查。
- **记录进度**　`Hooks.Event` 发布任务、动作与复核事件，`Hooks.Step` 提供界面显示的进度文字。`Archive` 负责历史检索，`memory` 管理下一次请求携带的上下文。默认使用内存，网页模式可以选择保存到 SQLite。

## Windows 窗口和输入

悬浮球、右侧白条与面板共用一个 HWND。`internal/float` 计算当前工作区内的逻辑坐标。球为 64×64，白条热区为 14×72。球和白条采用 WS_POPUP 以避开系统默认跟踪宽度。展开后恢复之前保存的窗口装饰位，保留置顶和其他实时状态。最小化期间不更新还原坐标。`Home` 和 `End` 只绑定于悬浮模式的 WebView。

`internal/desktop` 把采集、坐标映射、输入与预览分开。GDI 转换函数支持从已授权的桌面或测试框的设备上下文读取像素。原生执行前校验用户修饰键、鼠标占用、显示几何和目标窗口。点击后短暂等待焦点稳定，保存目标 HWND、PID 和焦点子窗口。键盘发送前通过 GetGUIThreadInfo 核对焦点。焦点不稳定时，普通任务可重新观察并尝试在原窗口内定位一次。窗口或进程已变化时停止输入。部分网页或绘制式控件会共享 HWND，不能单靠该检查区分其中每一个文本框。

## 浏览器采集与动作

文本模式的被动采样先读取轻量变化标记。`MutationObserver` 监听 DOM，滚动、窗口变化、输入、焦点和动画等事件也会标记变化。无变化时避免重复遍历控件，每两秒强制复查。断开时释放监听，异常断线时由页面计时清理。该优化仅用于被动文本观察，推理前、授权后和真正执行前仍重新读取控件和来源，视觉模式继续检查像素。

原生单选下拉框额外提供 `options`，每个控件至多 20 个可用且名称唯一的选项，每页最多 80 个。不传底层值。`select ID "名称"` 会检查控件类型、候选列表、悬停后的版本和焦点，再按精确名称触发网页 input 和 change。自定义列表仍需逐步点击。工具用法见 [本机 CDP 测试](CDP-TEST.md)。

## 调度规则

- 默认单任务最多 36 步，单次快速连续执行上限 12 步。每轮观察后收到第一条完整操作就可以请求授权。落地后默认等待 180 毫秒并重新观察。
- 遇到 `done`、`noop`、`escalate`、重复周期、无动作或快速步数上限会转慢模型。长度为 1、2、3 的动作序列连续重复两次就会触发循环检测。等待可被画面变化提前唤醒。
- 慢模型必须返回 `task_completed`、`should_continue` 和 `next_action_plan`。也兼容上游的 `need_continue` 和 `next_step` 别名。前两项同时为真、缺字段或多字段都拒绝。检索指令回到慢模型，普通计划进入下一组快动作。
- [感知循环](agent/perception.go) 与 [采样策略](agent/vision/policy.go) 分开。任务中会在首次推理、动作前和动作后主动取图。定时采样只负责捕获过程，等待可被显著变化提前唤醒。默认最多缓存 24 个变化帧，动作续步时等距选取最多 5 帧，较早的画面最长边缩至 640。慢思考结束后最多保留 5 个变化帧到历史。
- [论文第 9 页](https://arxiv.org/pdf/2612.35593#page=9)和[上游 Windows 循环](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/windows/miniskydive_win.py#L2164-L2211)使用不同节奏。桌面默认目标间隔为活跃 120 ms、空闲观察 600 ms、慢思考 220 ms。后者按示例配置取值。`windows` 档活跃与空闲均为 240 ms，`arena` 为 85 ms，`omni` 为 1 秒。定时器扣除采样耗时，实际速率受设备和网络影响。WebSocket 客户端自行控制发帧频率。
- [采集筛选](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/windows/miniskydive_win.py#L140-L177)用 64×36 网格对上一次发出的图做差。Windows 忽略任务栏和底部中央区域，亮度差至少 14 计作变化。小于 0.5% 时跳过被动发帧，满 2 秒后允许心跳。Go 使用区域平均，和 Python 图像库插值可能有小偏差。网页保留整个视口，CDP 已先编码 JPEG。无视觉时根据页面版本变化判断。
- 活跃任务默认变化阈值 1.2%，思考中 1.5%。Arena 与 Omni 的 0.35% 和 2% 是 Go 为比较论文区间设的值。它们不会覆盖下表的空闲唤醒规则。静帧筛选和运动判断依次生效，低于 0.5% 的变化可能先被合并。
- [上游空闲触发](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/api/skydive_session.py#L1661-L1749)以画面变化占比、上次检查时间和连续静默次数共同决策。新任务重置静默计数。主动观察需手动开启，Wails 提醒后由慢模型保留未完成的条件，整次任务限时 4 分钟。WS Live 可以持续接收实时画面。活动任务、语音识别或说话期间不并发启动另一轮视觉检查，动作结束后冷却 800 ms。

| 连续静默 | 最小变化 | 最小间隔 | 处理 |
|---|---:|---:|---|
| 0–2 次 | 3% | 600 ms | 只读检查 |
| 3–5 次 | 15% | 6 秒 | 只读检查 |
| 至少 6 次 | 18% | 5 秒 | 仅归档，不调模型 |

初次开启本地观察会做一次初检。静止时心跳仅刷新画面，不会靠时间凑出六次静默。`noop` 不进入对话。动作后等待新时间戳，上限 400 ms，旧帧按 40 ms 退避重试。超时会终止本轮，避免重复操作。动作前的防漂移校验使用全图，和用于降噪的区域屏蔽分开。

## 本机协议入口

可独立编译 `go build -o bin/MiniSkydive-Brain.exe ./cmd/brain`。只在需要外部客户端时手动运行，读取相同的模型配置。必须另设 `MINISKYDIVE_SESSION_TOKEN`，长度至少 24 个字符。客户端请求 `ws://127.0.0.1:8790/v1/session` 时使用 Bearer 令牌。服务限定 Host 且拒绝带 Origin 的请求。

| 方向 | 消息及作用 |
|---|---|
| 客户端 → Go | `session.create` 初始化。`input.text.append` 提交文字，`input.watch` 发起只读观察 |
| 客户端 → Go | 二进制头按大端顺序为 1 字节类型、8 字节浮点时间戳、4 字节帧序号。类型 1 为 JPEG，类型 2 为 24 kHz 单声道小端 PCM16 |
| 双向 | `live.start` 与 `live.stop` 开关实时音频和主动视觉观察，按键录音使用 `input.audio.end`。`live.transcript` 返回转写 |
| 双向 | `confirm.request` 等待同一 `confirm_id` 的 `confirm.reply`。`computer.commands` 等待同一 `cmd_id` 的 `computer.command.results`。每次等待最多 30 秒 |
| 双向 | 动作后 `media.frame.request` 请求新画面。仅更高序号的 JPEG 可更新画面。`media.frame.meta` 先读 `change_ratio`，缺省再以 `changed_rect` 估算。支持 `display_bounds` |
| 客户端 → Go | `task.pause`、`task.resume`、`computer.input.nack` 分别暂停、恢复和中断 |

客户端在 `session.create.data` 中声明 `capabilities: ["fresh_frame"]` 后，按需取图必须先发更高序号的 JPEG，再发包含同一 `request_id`、`seq` 和 `ok: true` 的 `media.frame.result`。保留等待期间最近四张图供配对。普通心跳无法单独完成请求。若未声明能力，仍支持递增帧号的简化客户端。`live: true` 或 `live.start` 才允许画面主动触发只读推理，`live.stop` 停止。

默认禁止下发操作。实际委托客户端执行需同时满足手动启动时指定 `-allow-drive`、建会话请求 `drive`、随后 `client.state` 包含 `mode=drive` 和 `drive_consent=true`、以及每条命令得到明确批准。Go 服务自身不会注入操作系统输入。协议客户端需实现确认界面、执行器、帧序号与回执。原版客户端未做互联实测。

`task.activate` 重新执行本会话最近 32 条显式任务中的一条，保留原始只读限制，重新取得授权。`task.dismiss` 与 `task.finish` 按任务号结束。客户端通过 `tts.state` 标明正在朗读时会抑制空闲观察，打断会发出 `tts.stop`。`computer.input.nack` 撤回操作许可，scope 为 escape 时同时退出 Live。重新连接后没有旧任务和操作许可。

## 实时模型和客户端能力

`internal/wire/realtime.go` 对照 [llm/realtime_bridge.py](https://github.com/MiG-NJU/MiniSkydive/blob/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent/llm/realtime_bridge.py)。两条入口共用流式解析、坐标转换和确认。Wails 通过进程内适配器直接连接内网服务。独立服务通过握手选择实时模式。握手示例只读。

```json
{"type":"session.create","data":{"mode":"dry-run","live":true,"capabilities":["realtime","fresh_frame","cursor.move","ink.draw","tts"]}}
```

| 能力 | 数据流 |
|---|---|
| `realtime` | 需要服务端显式配置。文字或语音任务走原始实时模板，坐标范围 0 到 1000。观察与需要升级处理的复杂任务仍需 HTTP 网关。原始音频不支持重放激活 |
| `cursor.move` | 客户端收到像素坐标、归一化位置、动作名及显示器编号 |
| `ink.draw` | 发送标注类型、颜色、时长和像素与归一化坐标。真实绘图通过 `computer.commands` 下发 |
| `tts` | 分段语音模式发送 `tts.speak`。HTTP 合成可返回 Base64 MP3，未配置或服务不可用时请求客户端原生朗读。打断时停止合成并通知客户端 |

OpenAI 风格会话以 24 kHz PCM16 输入，由服务端 VAD 判断发言边界。Gemini 风格使用 16 kHz PCM16 和独立视频流。视频变化比例达到 1.5% 时两帧至少间隔 750 毫秒，静止时每 3 秒发心跳帧。这组数值只控制向实时模型上传视频，与桌面采样和主动唤醒分别计时。

每个前台任务独占一条连接，沿用到多步动作完成。新语音取消旧任务。网络错误不会重放未核验的指令。尚未实现上游跨任务连接复用、自动重连或 resume handle 恢复。保留按动作授权的差异。接收 `ax.result` 时忽略无对应请求的消息，当前没有发起原生辅助功能查询。

## 验证路径

```powershell
go test -count=1 ./...
go test -v ./agent -run 'TestTaskReplacement|TestChangeSubject|TestWatch|TestCommit|TestFocus|TestOutputLimit'
go test -count=15 ./internal/wire
go test -v ./agent/vision ./internal/desktop ./cmd/arena-report
go test -run '^$' -bench . -benchmem ./agent/vision
node --test frontend/src/vad.test.mjs frontend/src/hold.test.mjs
.\test-cdp.cmd
```

测试脚本使用独立的真实 Chrome、模拟模型服务和本机 WebSocket。语音使用合成 PCM 和模拟响应。0.7.0 的 [窗口与原生输入验证](WINDOWS-TEST.md) 已覆盖 Wails UI 与原生测试控件。跨应用、多屏、麦克风、扬声器、内网模型和上游客户端仍需联调。
