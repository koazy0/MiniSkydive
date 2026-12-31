# 模型配置

Windows 悬浮助手、命令行客户端和独立会话服务共用 `config.yaml`。在 Windows 上，直接打开 **设置 → 模型** 即可填写。只用文字时，语音识别服务可以留空。

## 连接模型

先确认服务商或局域网网关提供的接口。以 `https://gateway.example.org/v1` 为例，客户端会根据所选协议补全请求路径。

| 设置中的协议 | `protocol` | 请求路径 |
| --- | --- | --- |
| OpenAI Chat Completions | `chat_completions` | `/v1/chat/completions` |
| OpenAI Responses | `responses` | `/v1/responses` |
| Anthropic Messages | `anthropic` | `/v1/messages` |

服务地址可以填到版本号，也可以粘贴对应协议的完整请求地址。模型 ID 填网关实际提供的名称。API Key 单独填写，避免放在网址里。

**测试连接** 会发送一条简短的文字请求，最多等待 45 秒。测试成功只说明模型能回复文字。要使用桌面模式或网页截图，请确认模型支持图片输入。

**保存并应用** 会清空当前对话，新配置立即生效。

## 配置文件

| 系统 | 默认路径 |
| --- | --- |
| Windows | `%APPDATA%\MiniSkydive-Go\config.yaml` |
| macOS | `~/Library/Application Support/MiniSkydive-Go/config.yaml` |
| Linux | `$XDG_CONFIG_HOME/MiniSkydive-Go/config.yaml`，未设置时用 `~/.config/MiniSkydive-Go/config.yaml` |

可以用 `MINISKYDIVE_CONFIG` 指定其他路径。手动修改后，需要重启正在使用的客户端或会话服务。Windows 上请右键单击托盘图标，选择 **退出**，再启动助手。

```yaml
model:
  protocol: chat_completions
  base_url: https://gateway.example.org/v1
  name: your-model
  fast_max_tokens: 4096
  reflect_max_tokens: 16384
  # reflect_model: your-review-model
  # api_key: your-key
  # dialect: openai
```

- `name` 指定主模型。留空或省略 `reflect_model` 时，主模型也负责复核。单独配置复核模型时，两个模型共用服务地址、协议和密钥。
- `dialect` 只用于 Chat Completions，控制思考模式等附加参数。配置文件默认使用 `openai`，还支持 `deepseek`、`vllm`、`kimi`、`gemini` 和 `upstream`。
- Windows 设置页使用系统的 [DPAPI](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata) 加密密钥，保存为 `api_key_dpapi`。更换电脑、用户或服务地址时请重新填写。手写的 `api_key` 是明文，两种密钥字段只能保留一个。

文件存在时，客户端只读取这份模型配置。找不到文件时，才会读取 `MINISKYDIVE_BASE_URL`、`MINISKYDIVE_MODEL`、`MINISKYDIVE_PROTOCOL`、`MINISKYDIVE_API_KEY`、`MINISKYDIVE_REFLECT_MODEL` 和 `MINISKYDIVE_DIALECT`。

## 输出上限

在 **设置 → 模型 → 高级设置** 中修改，或在 `config.yaml` 的 `model` 下填写正整数。旧配置省略这些字段时会使用默认值。

| 设置项 | YAML 字段 | 默认值 |
| --- | --- | ---: |
| 快速执行上限 | `fast_max_tokens` | 4096 |
| 深度推理上限 | `reflect_max_tokens` | 16384 |

上限按单次请求计算，单位为 token。模型可以提前结束，网关也可能设置更低的上限。

### 回复被截断怎么办

`finish_reason=length` 表示模型还没说完就达到了输出上限。先看执行记录里最后一步在做什么。

- 生成点击、输入等动作时被截断，调高 **快速执行上限**。
- 检查任务结果或重新规划时被截断，调高 **深度推理上限**。

调高后仍在同一位置中断，请检查模型和网关允许的最大输出长度。

如果回复在第一条完整动作指令之前被截断，助手会重新观察页面，要求模型用更短的回复再试一次。若点击、输入或按键已经发出，助手会先复核操作结果，避免把同一步再做一遍。

## 网页与桌面

第一次使用网页模式，可以直接发送「打开 YouTube」，再点 **打开并执行**。已知网址时，也可以点 **打开网页或使用桌面**，输入地址后点 **打开并使用**。

**找不到平时打开的标签页？** 助手新开的 Chrome 或 Edge 窗口使用独立配置。先在这个窗口打开目标网站，再回到助手点网页标题。手动连接时，在 **网页 → 高级设置** 中核对浏览器端口，默认是 `9222`。

| 选项 | 开启后的行为 |
| --- | --- |
| 把网页截图发给 AI | 除网页标题、文本和控件外，还会发送当前标签页可见区域的截图，需要视觉模型 |
| 在这台电脑上保存操作记录 | 将网页操作记录写入本机 SQLite 数据库。开启网页截图时也会保存截图，记录和截图均未加密 |
| 允许助手操作电脑 | 在 Windows 桌面模式下允许助手操作鼠标和键盘。取消勾选后仍会发送所有显示器的截图 |
| 自动执行 | Windows 客户端默认开启。关闭后，助手会在操作前等待确认 |

网页模式默认不发送截图。桌面模式始终需要视觉模型。使用前请检查其他显示器上是否有不想发给模型的内容。

## 快捷键与语音

在 **设置 → 快捷键与语音** 中填写语音识别服务的地址、模型名和可选的 API Key。识别服务需要兼容 OpenAI 音频转写接口。

- 填写 `https://example.com/v1` 会自动补全为 `https://example.com/v1/audio/transcriptions`。自定义接口请填写完整地址。
- 客户端用 multipart 表单发送 `model` 和 `file`。录音是 16 kHz 单声道 WAV，服务应返回含 `text` 字段的 JSON 对象。
- 按住右 Alt 开始录音，松开后发送给识别服务。单次最长 30 秒。短按、静音、超时和按 Esc 取消的录音不会发送。
- 默认直接发送识别结果。把 **松开后** 改成 **填入输入框**，即可先编辑再发送。右 Alt 与输入法冲突时，可改用右 Ctrl、F8 或 F9。

快捷键和语音设置保存在 `%LOCALAPPDATA%\MiniSkydive-Go\settings.db`，密钥由 Windows 加密。首次设置前可读取 `MINISKYDIVE_ASR_URL`、`MINISKYDIVE_ASR_MODEL` 和 `MINISKYDIVE_ASR_API_KEY`。卸载会保留用户设置。

## 命令行客户端

在 macOS 或 Linux 上解压对应架构的压缩包。已有模型配置时可以直接运行 `./miniskydive -check`。首次配置可在解压目录执行以下命令。

```sh
umask 077
cp -n config.example.yaml config.yaml
export MINISKYDIVE_CONFIG="$PWD/config.yaml"
```

编辑 `config.yaml`，填入服务地址、模型 ID 和所需的密钥。`export` 只对当前终端生效，重新打开终端后需要再次指定配置文件路径。

在同一终端检查模型能否流式返回动作，并按 JSON 格式回复复核请求。

```sh
./miniskydive -check
```

接下来启动一个仅接受本机连接的浏览器。下面的示例使用 Chrome，选对应系统的一条即可。

**macOS**

```sh
open -na "Google Chrome" --args --remote-debugging-address=127.0.0.1 \
  --remote-debugging-port=9222 --user-data-dir="$HOME/Library/Application Support/MiniSkydive-Go/chrome-9222"
```

**Linux**

```sh
google-chrome --remote-debugging-address=127.0.0.1 \
  --remote-debugging-port=9222 --user-data-dir="$HOME/.local/share/MiniSkydive-Go/chrome-9222" &
```

在这个窗口打开目标网页，再回到终端执行以下命令。

```sh
./miniskydive -port 9222
```

选择标签页编号，输入任务。每次提示时输入 `yes` 确认，输入其他内容取消。需要截图时用 `./miniskydive -port 9222 -vision` 启动。按 Ctrl+C 退出。
