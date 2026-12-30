# MiniSkydive-Go 0.9.0 移植记录

以 [MiG-NJU/MiniSkydive 的 f64c0325 版本](https://github.com/MiG-NJU/MiniSkydive/tree/f64c0325d63e551028caa061f39ce9ee43fbe7ef) 为对照。行为差异及未验证项单列。保留 Windows 悬浮球、Wails、CDP 和可选 SQLite。

## 从哪里读代码

1. 从 `agent/session.go` 的 `Submit` 进入。`agent/runtime.go` 的 `run` 在同一任务内切换快动作和慢复核。每次实际操作前检查授权、目标以及画面变化。
2. `internal/prompts/system.txt` 是上游共享系统模板。`templates.json` 包含平台、坐标、触发条件和复核的文本片段。`internal/prompts/prompts.go` 在 Go 中替换模板变量，用户输入不会被当作新模板二次替换。
3. `agent/prompts.go` 决定每轮用什么提示词和图片。Windows 发布包使用 Windows 平台描述。快慢请求的第一个 system 消息相同。每轮在上游正文后补充当前执行器能力和权限，CDP 另附当前页的公开数据。截图编号、时间、存储位置和控件数据按本次 Go 会话填充。
4. `model/prompt.go` 生成网关请求。`model/reflection.go` 处理慢模型 JSON、空回复恢复及预热。`agent/history.go` 负责历史查询和工具结果回传。`agent/watch.go` 在提醒后用慢模型清理已经满足的条件。
5. `internal/prompts/instant.json` 保存上游四个平台的 47 条应用匹配规则和 6 条站点匹配规则。匹配结果还需经过执行器能力判断及用户确认。

## 已接入的行为

| 路径 | 行为 | 验证方法 |
|---|---|---|
| 快动作 | 区分首轮、新请求、动作续步、慢模型交回计划、半句语音和主动观察。保留运动序列、上一动作、状态注释和时间戳 | `TestDynamic`、`TestReviewThenRecallThenResume` |
| 视觉反馈 | 操作后给模型的画面副本显示红色准星。对比及授权使用原图。像素和 0 到 1000 坐标在执行前转换，控件 ID 不变 | `TestMarkerAndCoordinates` |
| 连续等待 | 静态等待上限 8 次，运动中可延长到 16 次。任务总上限仍然生效 | `TestMotionWaitCap` |
| 实时语音 | WebSocket 和 Wails 可处理三个字符起的半句。限制为一次准备或回复，拒绝提前输入、按键或结束。完整指令优先。WebSocket 合并待处理的半句 | `TestPartialSafetyAndSilence`、`TestInstantLaunchAndDedup` |
| 嵌套提醒 | 先通知用户，再调用 LOW_THINK_STATE_CLEANUP，保留尚未完成的条件。无动作的探测不写入对话。清理请求失败会保留原条件 | `TestNestedWatchCleanup`、`TestCleanupAliasesAndRejectAmbiguous` |
| 回忆和恢复 | 慢模型可先查询历史，再将计划交回快模型。空回复会在原末条用户消息中追加恢复要求，最多重试一次。恢复请求关闭思考，输出限额为 512 | `TestReviewThenRecallThenResume`、`TestRescueKeepsUserImageAndRoleOrder` |
| 工具 | 只有嵌入方提供 `Hooks.Tool`，才会处理慢模型的 `run_bash` 指令并回传结果。由接入方实现审批和受限执行。应用和独立服务均未接入 Shell | `TestSlowToolNeedsExplicitHost` |
| 上下文 | 按字符和图像尺寸估算。以 90% 和空闲 85% 作为高水位，向 50% 压缩中段，保留最近问答和时间摘要。按上游配置默认不固定首帧，可另行启用 | `TestRetainInitialAndEstimate` |
| 网关 | 首次推理前尝试读取模型上下文上限。首次使用视觉输入时检查图片去重能力。支持同会话缓存引用及 HTTP 409 后一次重传。压缩后以单 token 请求预热，DeepSeek 内网模式预热两种模板 | `TestImageProxyRetryAndIsolation`、`TestDualPrefill`、`TestRolloverPrefillCancelled` |
| 实时模型 | 直接加载上游 Realtime 系统模板，适配两类模型的会话建立、音频、截图、文本增量、续步与取消 | `TestLiveProviderProtocol`、`TestLiveInterruptClosesPendingRead`、`TestVoiceToChrome` |
| 交互协议 | 配置式语音播放、打断、光标和临时标注。前端语音缓冲按任务隔离 | `TestSpeechAcknowledgementAndInterruption`、`TestInkProtocol`、`TestWailsLiveAudioIsolation` |
| 动作 | 解析 DSML、笔划及其别名、旋转椭圆、中键。将同一回复中的按下与松开合并为一条完整笔划 | `TestStreamedDSML`、`TestAtomicStroke`、`TestOffscreenInk`、`TestIsolatedChrome/visual` |
| 时间与存储 | 以最新事件为相对时间基准。查找最近有匹配的日期，支持跨日、绝对时间、历史恢复和图片清理 | `TestRecordedClockWindows`、`TestPrunePreservesTimelineAndFloor`、`TestExplicitRestartScopeAndDetach` |
| 图片会话 | 切换网关或结束会话时等待预热停止，尝试删除远端会话。普通任务打断保留缓存 | `TestCacheLifecycle`、`TestProxyCleanup` |

## 重现校验

在源码根目录执行以下命令。Go 测试使用已提交的模板，不依赖 Python 或另一个仓库。最后一条命令用于把本地模板同固定版本的上游源码重新比对。

```powershell
go test -count=1 ./...
go vet ./...
node --test frontend/src/vad.test.mjs
.\test-cdp.cmd
node tools/import-prompts.mjs <上游源码目录> --check
```

校验器先核对上游 Python 文件的 Git blob ID，再从源码文本提取字面量。没有执行 Python。Go 端通过 SHA-256 校验 16 种系统提示词组合及 1 份 Realtime 模板。动态消息有分支与内容断言。这个校验只覆盖文本和本地行为，无法推断模型任务成功率。省略 `--check` 将重新生成模板和测试摘要，更新上游版本时需要一起审查源码差异和对应测试。

## 行为差异与未验证项

- 系统模板沿用原文，包含上游的 history.txt、全量截图和 Shell 描述。Go 请求另行注明本地实际能力。记录受内存或 SQLite 保留策略限制，按范围抽样回忆，未实现与上游等价的全量媒体档案。可选恢复同名 SQLite 会话，不导入上游旧目录。未实现所有媒体文件的互转。
- CDP 操作限已选标签页。原生执行器只允许固定应用和 HTTP(S) 网页。鼠标配对动作必须在同一回复内完成，不跨模型等待持键。Windows 图层只有离屏测试。其他平台的原生执行器尚未移植。
- 桌面任务上限 4 分钟。能量检测保留，本地不加载 Silero ONNX。实时模型链路按任务连接，尚缺跨任务复用、自动重连、会话恢复与部分供应商兼容分支。设备热切换、辅助功能及原版客户端仍须对照。
- 网关、缓存、语音及多任务提醒用测试替身验证。Chrome 使用临时浏览器和本地工单。内网模型、真实 ASR/TTS、第三方客户端、Windows 跨应用操作、模型服务的 KV 命中率和 Arena 成绩仍需实测。

## 分发材料

本移植采用 Apache-2.0。项目的 LICENSE 和上游 UPSTREAM-LICENSE 均保留全文。NOTICE 记录上游项目、论文作者、版本与修改。THIRD-PARTY-NOTICES.txt 收录 Go 标准库、go.mod 的 20 个模块以及锁文件中 7 个前端生产依赖的声明。Wails 的 npm 运行时包未单独附带许可文件，随包收录同版本 Wails 的 MIT 文本并标注来源。npm 构建工具及未分发的 Arena 资产不在清单内。

依赖更新后，先准备完整的 Go 模块缓存及 npm 依赖，再运行 `node tools/licenses.mjs` 更新第三方声明。运行 `node tools/licenses.mjs --check` 检查差异。Wails 构建会把四份分发材料复制到 bin。
