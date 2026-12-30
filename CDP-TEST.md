# MiniSkydive-Go 0.6.0 本机 CDP 测试

测试工具直接通过 CDP 连接新启动的 Chrome。它给每次测试分配临时用户目录和随机回环端口，只使用该目录里的 DevToolsActivePort。不会读取日常浏览器的标签页、扩展或登录状态。正常退出时关闭该测试实例，清理临时配置。无需安装 ChromeDriver、插件或另一套浏览器。

## 先跑默认自检

在 Windows 压缩包的解压目录，或源码仓库的 `bin` 目录打开 PowerShell。

```powershell
.\MiniSkydive-CDPLab.exe
```

默认无界面运行，不读取模型环境变量。程序会启动本机工单页面和模拟模型接口，然后执行四项检查。

1. 两次连接同一个测试标签页，确认断开连接没有关闭它。
2. 通过生产客户端读取 SSE 分片，在真实网页上输入「打印机缺纸」，选择「紧急」，保存一次。模拟接口根据页面实际状态给出下一条指令，最后以 JSON 返回复核结果。记录首个动作请求与总耗时。
3. 从网页重新读取「已保存 · 打印机缺纸 · 紧急」，核对纯文本流程没有携带图片。
4. 另行采集一次测试页 JPEG，验证最长边不超过 1280 像素。图片只在内存中处理。

成功退出码为 0。该检查能验证浏览器、动作解析、审批路径、模型接口和复核流程。模拟耗时不能代表局域网模型速度。

## 用悬浮球手动体验

```powershell
.\MiniSkydive-CDPLab.exe -visible
```

这会显示一扇独立 Chrome 窗口，终端打印本次随机端口。保持终端开启，启动 `MiniSkydive-Go.exe`，进入连接设置，选择浏览器标签页，填入端口，选择「MiniSkydive · 本机测试工单」。先点「查看页面概况」，不需要模型。接好模型后，可让助手填写测试单并逐步确认。

该模式不会自动操作网页。仅在测试窗口中填写虚构数据，关闭窗口或按 Ctrl+C 结束。调试端口应保留在本机。不要把日常账号登录到该测试窗口。

## 用内网模型验证固定任务

显式传入 `-model` 才会调用已有的模型配置。模型地址、名称和可选鉴权从当前进程的 `MINISKYDIVE_BASE_URL`、`MINISKYDIVE_MODEL`、`MINISKYDIVE_API_KEY` 读取。可选 `MINISKYDIVE_DIALECT` 和 `MINISKYDIVE_REFLECT_MODEL`。服务应支持流式 chat completions 和 JSON 复核响应。工具不会保存密钥。

```powershell
.\MiniSkydive-CDPLab.exe -model
```

该模式仅向模型发送测试任务、测试页控件和状态等文本。允许的网页输入限定为三步，依次是输入测试标题、选择指定优先级和保存工单。目标、顺序或参数不匹配就拒绝，不会在其他页面尝试。严格顺序可能拒绝可以完成任务的另一种做法。这里测试的是固定流程的可重复性，不代表通用成功率。`-model` 和 `-visible` 不能组合。

## 从源码回归

在仓库根目录运行 `.\test-cdp.cmd`。脚本会查找 Chrome 的常见安装位置，非标准安装可把 `MINI_CHROME` 设置为 chrome.exe 的完整路径。Go 测试使用临时浏览器、本机 HTTP 和 WebSocket 测试端点，无需模型服务。

```powershell
go build -trimpath -o bin/MiniSkydive-CDPLab.exe ./cmd/cdp-lab
.\test-cdp.cmd
```

| 测试 | 覆盖范围 |
|---|---|
| TestIsolatedChrome | 控件读取、过期画面拦截、静态跳过、DOM 变化、心跳、双击、右键、拖动、标注、滚动、悬停替换 |
| TestChromeSession | 真实 Chrome 与模拟推理接口串联，测试结束检查临时目录已清理 |
| TestConfiguredModelUsingLocalStandIn | 配置入口指向临时回环接口，验证 4 次快速推理和 1 次慢复核 |
| TestLoopbackProtocol | WebSocket 握手、客户端审批、命令回执、新帧配对、任务切换、重连隔离 |
| TestDisconnectCancelsModel | 客户端断线后，正在执行的模拟推理被取消 |

CDP 点击、滚动和键盘输入留在测试标签页内。原生单选下拉框通过页面脚本设置 selectedIndex 并发送 input 和 change 事件。依赖可信硬件事件的组件、自绘下拉框、跨域 iframe 和真实业务系统需要另行验证。WebSocket 测试使用模拟动作回执，未连接上游 Windows 客户端。
