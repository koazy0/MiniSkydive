# MiniSkydive-Go 0.9.0 架构对照

上游定位到 [MiG-NJU/MiniSkydive · f64c032](https://github.com/MiG-NJU/MiniSkydive/tree/f64c0325d63e551028caa061f39ce9ee43fbe7ef/src/skydive_agent)。当前实现对齐核心任务循环，并提供 Windows 原生与 CDP 浏览器适配和可单独使用的本机会话协议。下面的“已实现”指源码路径和可运行的离线测试，CDP 已用独立 Chrome 测试，Windows 原生输入已用自有测试框验证，上游客户端仍需互联测试。

更多对照与测试命令见 [移植记录](PORTING.md)。

## 一次任务怎样运行

```mermaid
flowchart LR
    UI[悬浮助手] --> A[Wails 会话适配器]
    W[本机协议客户端] --> B[WebSocket 会话适配器]
    A --> S[agent.Session]
    B --> S
    S --> O[读取页面或画面]
    O --> F[System 1 流式动作]
    F --> P[增量解析与参数检查]
    P --> G[动作授权与版本复查]
    G --> X[CDP、Win32 或客户端回执]
    X --> N[更新观察结果]
    N -->|继续执行| F
    N -->|完成、循环、升级或步数上限| R[System 2 复核]
    R -->|历史检索| H[内存或 SQLite]
    H --> R
    R -->|新计划| O
    R -->|完成或停止| E[返回结果]
    M[共享消息前缀] --- F
    M --- R
```

从 [agent/demo.go](agent/demo.go) 开始最容易。演示的第一条 `click 1` 刻意分成两段发送。解析器等整行到齐才执行。第二次快推理能看到点击后的新页面，再选第二个按钮。第三步 `escalate` 请求复核。慢模型先查询 `recall_history turns 1-2`，再检查两个页面是否依次出现预期状态。

## 上游模块与 Go 落点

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

## Go 设计选择

- **策略模式**。`FastModel` 与 `Reflector` 可以各自替换。`Gateway` 把两个策略组合成运行时需要的 `Model`。默认复用同一实例，避免小模型网关额外部署。
- **适配器模式**。观察和输入分别由 `FrameProvider`、`Executor` 定义。浏览器、Windows 桌面、协议对端和内存演示都实现 `Target`。接入新设备时实现两个方法即可，模型循环不依赖 Wails 或 CDP。
- **命令模式**。文本先变成 `Action`，再经过语法检查、当前帧校验、用户确认与执行前复查。同一轮只允许一个实体输入，避免盲目连点。多个标注可连续输出。
- **观察者模式**。`Hooks.Event` 发布任务、动作、复核、检索等事件，`Hooks.Step` 提供人可读的进度。只有 `Approve` 有权放行动作，缺省拒绝。
- **存储接口**。`Archive` 负责长期记录与查询，`memory` 只管理下一次模型调用所用的前缀。默认不落盘。切换页面、设置或新会话会隔离旧记录。

## Windows 窗口和输入

悬浮球、右侧白条与面板共用一个 HWND。`internal/float` 计算当前工作区内的逻辑坐标。球为 64×64，白条热区为 14×72。球和白条采用 WS_POPUP 以避开系统默认跟踪宽度。展开后恢复之前保存的窗口装饰位，保留置顶和其他实时状态。最小化期间不更新还原坐标。`Home` 和 `End` 只绑定于悬浮模式的 WebView。

`internal/desktop` 把采集、坐标映射、输入与预览分开。GDI 转换函数支持从已授权的桌面或测试框的设备上下文读取像素。原生执行前校验用户修饰键、鼠标占用、显示几何和目标窗口。点击后短暂等待焦点稳定，保存目标 HWND、PID 和焦点子窗口。键盘发送前通过 GetGUIThreadInfo 核对焦点，无法验证时停止输入。部分网页或绘制式控件会共享 HWND，不能单靠该检查区分其中每一个文本框。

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

可独立编译 `go build -o bin/MiniSkydive-Brain.exe ./cmd/brain`。只在需要外部客户端时手动运行，依赖相同的模型环境变量。必须另设 `MINISKYDIVE_SESSION_TOKEN`，长度至少 24 个字符。客户端请求 `ws://127.0.0.1:8790/v1/session` 时使用 Bearer 令牌。服务限定 Host 且拒绝带 Origin 的请求。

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
go test -v ./agent -run 'TestBurst|TestTaskReplacement|TestWatch|TestCommit|TestDemo'
go test -count=15 ./internal/wire
go test -v ./agent/vision ./internal/desktop ./cmd/arena-report
go test -run '^$' -bench . -benchmem ./agent/vision
node --test frontend/src/vad.test.mjs
.\test-cdp.cmd
```

测试脚本使用独立的真实 Chrome、模拟模型服务和本机 WebSocket。语音使用合成 PCM 和模拟响应。0.7.0 的 [窗口与原生输入验证](WINDOWS-TEST.md) 已覆盖 Wails UI 与原生测试控件。跨应用、多屏、麦克风、扬声器、内网模型和上游客户端仍需联调。
