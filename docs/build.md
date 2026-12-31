# 从源码构建

Windows 悬浮助手使用 Go、Wails 和 React。只编译命令行客户端或独立会话服务时，安装 Go 1.26 或更高版本即可。

## 获取源码

```sh
git clone https://github.com/koazy0/MiniSkydive.git
cd MiniSkydive
```

以下命令均在仓库根目录执行。

## Windows 悬浮助手

需要 Windows x64、Go 1.26+、Node.js 22.12+、npm 和 [WebView2](https://developer.microsoft.com/en-us/microsoft-edge/webview2/)。首次构建先安装项目使用的 Wails 版本。

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
.\build.cmd
.\bin\MiniSkydive-Go.exe
```

构建脚本会安装前端依赖、生成 Wails 绑定并打包客户端。开发时运行 `.\dev.cmd`。如果系统找不到 `wails3`，请将 `go env GOBIN` 指向的目录加入 `PATH`。该值为空时，默认目录是 `go env GOPATH` 输出路径下的 `bin`。

### 生成安装包

先完成上面的构建，再在 PowerShell 中执行以下命令。

```powershell
.\build\windows\installer.ps1
```

安装包生成在 `bin` 目录，默认安装到当前用户的 `%LOCALAPPDATA%\Programs\MiniSkydive-Go`。模型设置和密钥保存在用户配置目录，不随安装包分发。

## 命令行客户端

在 macOS 或 Linux 上编译。运行 `-check` 前先填写[模型配置](configuration.md)。

```sh
go build -o miniskydive ./cmd/miniskydive
./miniskydive -check
```

检查通过后，按[命令行指南](configuration.md#命令行客户端)连接本机浏览器。

## 独立会话服务

Windows 悬浮助手直接调用 Go 会话引擎。接入其他客户端时，可以单独构建 WebSocket 服务。

启动前配置模型，并将环境变量 `MINISKYDIVE_SESSION_TOKEN` 设为至少 24 个字符的随机令牌。在 macOS 或 Linux 上执行以下命令。

```sh
go build -o brain ./cmd/brain
./brain
```

服务只监听 `127.0.0.1:8790`，默认禁止下发操作。消息格式、授权和画面回传见[本机协议入口](../ARCHITECTURE.md#本机协议入口)。

## 验证

```sh
go test ./...
node --test frontend/src/vad.test.mjs frontend/src/hold.test.mjs
```

第二条命令需要 Node.js。涉及真实浏览器或鼠标键盘的检查单独运行，详见 [Chrome 集成测试](../CDP-TEST.md) 和 [Windows 输入测试](../WINDOWS-TEST.md)。
