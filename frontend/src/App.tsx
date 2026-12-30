import { useCallback, useEffect, useRef, useState } from 'react'
import { Events, Window } from '@wailsio/runtime'
import {
  ArrowUp,
  ArrowUpRight,
  Check,
  ChevronRight,
  Circle,
  Globe2,
  GripVertical,
  LoaderCircle,
  Mic,
  MicOff,
  Eye,
  Pause as PauseIcon,
  Play,
  Minus,
  Monitor,
  MousePointer2,
  Pin,
  PinOff,
  Plus,
  ScanLine,
  Settings2,
  Square,
  X,
} from 'lucide-react'
import { Floating, type Mode } from './Floating'
import { Change } from '../bindings/miniskydive-go/internal/float/controller'
import {
  Answer,
  Submit,
  ModelName,
  Stop,
  ResetConversation,
  Pause,
} from '../bindings/miniskydive-go/internal/assistant/service'
import { useVoice } from './useVoice'
import type { Reply } from '../bindings/miniskydive-go/internal/assistant/models'
import Connect, { type Selection } from './Connect'
import { Mark, Sky } from './Sky'
import './styles.css'

type Turn = { text: string; reply?: Reply; steps: string[]; done: boolean }
const empty = { id: '', title: '', origin: '' }
type Progress = { id: string; step: string; confirm: string; ticket: number; preview?: string }

export default function App() {
  const [settings, setSettings] = useState(false)
  const [pinned, setPinned] = useState(true)
  const [mode, setMode] = useState<Mode>('ball')
  const [model, setModel] = useState('')
  const [approval, setApproval] = useState<Progress>()
  const switching = useRef(false)
  const [source, setSource] = useState<Selection>()
  const native = source?.tab.origin === 'windows-desktop'
  const readDesktop = native && source?.tab.id === 'desktop:read'
  const [draft, setDraft] = useState('')
  const [turns, setTurns] = useState<Turn[]>([])
  const [busy, setBusy] = useState(false)
  const job = useRef<string>()
  const replacement = useRef<{ text: string; kind: string; voiceId?: string }>()
  const [paused, setPaused] = useState(false)
  const [voicePrompt, setVoicePrompt] = useState(false)
  const [watch, setWatch] = useState(false)
  const bottom = useRef<HTMLDivElement>(null)
  const field = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    bottom.current?.scrollIntoView({ block: 'end' })
  }, [turns, settings, mode, approval])
  function updateLast(patch: Partial<Turn>) {
    setTurns((items) =>
      items.map((item, i) => (i === items.length - 1 ? { ...item, ...patch } : item)),
    )
  }
  useEffect(() => {
    void ModelName().then(setModel)
    // Cut the native window down to the orb before the first idle timer.
    void Change('settle').then((m) => setMode(m as Mode))
    return Events.On('agent:progress', (event) => {
      const u = event.data as Progress
      if (!u || u.id !== job.current) return
      if (u.confirm) {
        setApproval(u)
        return
      }
      if (u.step)
        setTurns((items) =>
          items.map((item, i) =>
            i === items.length - 1 ? { ...item, steps: [...item.steps, u.step] } : item,
          ),
        )
    })
  }, [])
  const stop = useCallback(() => {
    replacement.current = undefined
    if (job.current) void Stop(job.current)
    setApproval(undefined)
  }, [])
  const preparing = useRef(false)
  const voice = useVoice(stop, (value) => void submit(value, 'voice'), (value) => {
    if (!value) {
      if (preparing.current && !replacement.current) stop()
      return
    }
    if (job.current || !source || !model || readDesktop || watch || settings) return
    void submit(value, 'voice_partial')
  }, (id) => void submit('实时语音', 'realtime_voice', id))
  const collapse = useCallback(async () => {
    if (switching.current || job.current) return
    switching.current = true
    try {
      setMode((await Change('ball')) as Mode)
    } finally {
      switching.current = false
    }
  }, [])
  // Avoid collapsing while a task, a draft or the settings view needs attention.
  useEffect(() => {
    if (mode !== 'panel' || busy || draft || settings || voice.enabled || voicePrompt) return
    let timer: number
    let retired = false
    const reset = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(async () => {
        const hidden = await Window.IsMinimised()
        if (retired) return
        if (hidden) {
          reset()
          return
        }
        if (document.activeElement === field.current && document.hasFocus()) {
          reset()
          return
        }
        void collapse()
      }, 20000)
    }
    reset()
    const types = ['pointermove', 'pointerdown', 'keydown', 'wheel']
    types.forEach((name) => window.addEventListener(name, reset))
    return () => {
      retired = true
      window.clearTimeout(timer)
      types.forEach((name) => window.removeEventListener(name, reset))
    }
  }, [mode, busy, draft, settings, collapse, voice.enabled, voicePrompt])
  useEffect(() => {
    const escape = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.isComposing) return
      if (voice.enabled) voice.shutdown()
      if (voicePrompt) {
        setVoicePrompt(false)
        return
      }
      if (job.current) stop()
      else if (settings) setSettings(false)
      else if (mode === 'panel') void collapse()
    }
    window.addEventListener('keydown', escape)
    return () => window.removeEventListener('keydown', escape)
  }, [mode, settings, stop, collapse, voice.enabled, voicePrompt])
  async function approve(yes: boolean) {
    if (!approval) return
    const a = approval
    setApproval(undefined)
    await Answer(a.id, a.ticket, yes)
  }
  async function submit(value: string, kind = watch ? 'screen_watch' : 'text', voiceId?: string) {
    const text = value.trim()
    if (!text) return
    voice.silence()
    const seq = voice.turn.current
    setVoicePrompt(false)
    if (job.current) {
      replacement.current = { text, kind, voiceId }
      setDraft('')
      setApproval(undefined)
      void Stop(job.current)
      return
    }
    const id = voiceId ?? crypto.randomUUID?.() ?? crypto.getRandomValues(new Uint32Array(4)).join('-')
    job.current = id
    preparing.current = kind === 'voice_partial'
    if (kind !== 'voice' && !preparing.current) setDraft('')
    setPaused(false)
    setWatch(false)
    setBusy(true)
    setTurns((items) => [
      ...items.slice(-39),
      { text: (kind === 'screen_watch' ? '观察 · ' : kind === 'voice_partial' ? '语音准备 · ' : '') + text, steps: [], done: false },
    ])
    try {
      const reply = await Submit(
        id,
        text,
        source?.port ?? 0,
        source?.tab ?? empty,
        source?.vision ?? false,
        source?.archive ?? false,
        kind,
      )
      updateLast({ reply, done: true })
      if ((kind === 'voice' || kind === 'realtime_voice') && reply.message) void voice.speak(reply.message, seq)
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err)
      updateLast({
        reply: { message: message.includes('context canceled') ? '任务已停止。' : message },
        done: true,
      })
    } finally {
      job.current = undefined
      preparing.current = false
      setBusy(false)
      setApproval(undefined)
      const next = replacement.current
      replacement.current = undefined
      if (next) void submit(next.text, next.kind, next.voiceId)
    }
  }

  if (mode !== 'panel') return <Floating mode={mode} onMode={setMode} />
  const connect = () => {
    voice.shutdown()
    setVoicePrompt(false)
    setSettings(true)
  }
  const reset = async () => {
    voice.shutdown()
    setVoicePrompt(false)
    if (!(await ResetConversation())) return
    setTurns([])
    setDraft('')
    setWatch(false)
  }
  const hide = () => {
    voice.shutdown()
    setVoicePrompt(false)
    void collapse()
  }
  return (
    <div className="shell">
      <header>
        <div className="handle" title="按住这里拖动窗口">
          <GripVertical size={16} />
          <Mark />
          <strong>MiniSkydive-Go</strong>
        </div>
        <div className="window">
          <button
            className={pinned ? 'pin active' : 'pin'}
            title={pinned ? '取消置顶' : '窗口置顶'}
            aria-label="置顶"
            aria-pressed={pinned}
            onClick={async () => {
              await Window.SetAlwaysOnTop(!pinned)
              setPinned(!pinned)
            }}
          >
            {pinned ? <Pin size={15} /> : <PinOff size={15} />}
            <span>{pinned ? '已置顶' : '置顶'}</span>
          </button>
          <button disabled={busy} title="收起为悬浮球" aria-label="收起为悬浮球" onClick={hide}>
            <Circle size={17} />
          </button>
          <button
            title="最小化"
            aria-label="最小化"
            onClick={() => {
              voice.shutdown()
              setVoicePrompt(false)
              void Window.Minimise()
            }}
          >
            <Minus size={17} />
          </button>
          <button title="关闭" aria-label="关闭" className="close" onClick={() => Window.Close()}>
            <X size={17} />
          </button>
        </div>
      </header>

      {settings ? (
        <Connect
          model={model}
          current={source}
          close={() => setSettings(false)}
          select={async (item) => {
            await reset()
            setSource(item)
            setSettings(false)
          }}
        />
      ) : (
        <>
          <div className="toolbar">
            <button
              className="switch"
              disabled={busy}
              onClick={connect}
              title={source?.tab.origin ?? '选择浏览器或桌面'}
            >
              {source && !native ? <Globe2 size={15} /> : <Monitor size={15} />}
              <span>
                {source
                  ? (source.vision ? '视觉 · ' : '') + (source.tab.title || source.tab.origin)
                  : '连接浏览器或桌面'}
              </span>
              <ChevronRight size={13} />
            </button>
            <button
              title="新对话"
              aria-label="新对话"
              disabled={busy}
              onClick={() => {
                void reset()
                field.current?.focus()
              }}
            >
              <Plus size={19} />
            </button>
          </div>

          {turns.length === 0 ? (
            <main className="home">
              <Sky />
              <h1>想让我帮你做什么？</h1>
              <p>
                {native
                  ? readDesktop
                    ? '只读桌面，输入要观察的变化。'
                    : '真实桌面操作，每步都需确认。'
                  : source
                    ? '已选中网页，可以查看概况或输入任务。'
                    : '先体验任务演示，或连接浏览器查看网页。'}
              </p>
              <div className="choices">
                <button className="choice" onClick={() => submit('演示网页检查')}>
                  <span className="tile">
                    <MousePointer2 size={18} />
                  </span>
                  <span className="label">
                    演示网页检查<small>快速执行、历史检索与结果复核</small>
                  </span>
                  <ArrowUpRight size={16} />
                </button>
                <button
                  className="choice"
                  onClick={() => (source && !native ? submit('查看页面概况') : connect())}
                >
                  <span className="tile mint">
                    <ScanLine size={18} />
                  </span>
                  <span className="label">
                    {native ? '切换操作范围' : '查看页面概况'}
                    <small>
                      {native
                        ? '选择浏览器或桌面权限'
                        : source
                          ? '只读统计当前网页的控件'
                          : '选择已授权的浏览器标签页'}
                    </small>
                  </span>
                  <ArrowUpRight size={16} />
                </button>
              </div>
            </main>
          ) : (
            <main className="thread" aria-live="polite">
              {turns.map((t, i) => (
                <article key={i}>
                  <div className="user">{t.text}</div>
                  <section className="reply">
                    <Mark />
                    <div className="body">
                      {t.steps.length > 0 && (
                        <div className="steps">
                          <strong>{t.text.startsWith('演示') ? '离线演示' : '执行记录'}</strong>
                          {t.steps.map((step, j) => (
                            <div key={j}>
                              {!t.done && j === t.steps.length - 1 ? (
                                <LoaderCircle size={14} className="spin" />
                              ) : (
                                <Check size={14} />
                              )}
                              {step}
                            </div>
                          ))}
                        </div>
                      )}
                      {!t.done && !t.steps.length && (
                        <span className="loading">
                          <LoaderCircle className="spin" size={16} />
                          正在处理…
                        </span>
                      )}
                      {t.reply && <div>{t.reply.message || '无标题'}</div>}
                      {t.reply?.summary && (
                        <div className="results">
                          <small>{t.reply.summary.origin}</small>
                          <div>
                            按钮 {t.reply.summary.buttons}　表单控件 {t.reply.summary.inputs}　链接{' '}
                            {t.reply.summary.links}
                          </div>
                        </div>
                      )}
                    </div>
                  </section>
                </article>
              ))}
              <div ref={bottom} />
            </main>
          )}
          {voicePrompt && !approval && (
            <div className="approval" role="alert">
              <strong>开启实时语音</strong>
              <p>
                {voice.liveHost
                  ? (!source?.vision || readDesktop
                      ? '请先选择具备操作权限的目标并开启截图。'
                      : '说话会打断当前任务。逐次确认后，将本次语音和连续画面发送到 ' + voice.liveHost + '。')
                  : voice.providers.asr
                  ? '说话片段将发送到 ' +
                    voice.providers.asr +
                    ' 转写。说话会打断当前任务。半句可触发准备请求，分享画面和执行动作仍需确认，停顿后提交完整指令。'
                  : '请先配置 MINISKYDIVE_ASR_URL 与 MINISKYDIVE_ASR_MODEL。'}
                {(voice.providers.asr || voice.liveHost) && voice.providers.tts
                  ? '回复会发送到 ' + voice.providers.tts + ' 朗读。'
                  : ''}
              </p>
              {(voice.liveHost ? source?.vision && !readDesktop : voice.providers.asr) && (
                <button
                  className="primary"
                  onClick={() => {
                    setVoicePrompt(false)
                    void voice.start()
                  }}
                >
                  开启麦克风
                </button>
              )}
              <button onClick={() => setVoicePrompt(false)}>取消</button>
            </div>
          )}
          {approval && (
            <div className="approval" role="alert">
              <strong>需要你的确认</strong>
              {approval.preview && (
                <img className="preview" src={approval.preview} alt="桌面画面与本次操作目标" />
              )}
              <p>{approval.confirm}</p>
              <button className="primary" onClick={() => approve(true)}>
                允许本次
              </button>
              <button onClick={() => approve(false)}>拒绝并停止</button>
            </div>
          )}
          <footer>
            {voice.notice && (
              <div className="speech" role="status">
                {voice.notice}
              </div>
            )}
            <div className="composer">
              <textarea
                ref={field}
                rows={2}
                maxLength={500}
                aria-label="任务"
                placeholder={
                  busy
                    ? '输入新任务，按 Enter 中断并替换'
                    : watch || readDesktop
                      ? '观察条件，例如「有新结果时提醒我」'
                      : '输入任务，例如「演示网页检查」'
                }
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                    e.preventDefault()
                    void submit(draft)
                  }
                }}
              />
              <div className="tools">
                <button title="连接设置" aria-label="连接设置" disabled={busy} onClick={connect}>
                  <Settings2 size={18} />
                </button>
                <button
                  title={voice.enabled ? '关闭麦克风' : '实时语音'}
                  aria-label="实时语音"
                  aria-pressed={voice.enabled}
                  disabled={!!approval && !voice.enabled}
                  onClick={() => (voice.enabled ? voice.shutdown() : setVoicePrompt(!voicePrompt))}
                >
                  {voice.enabled ? <MicOff size={17} /> : <Mic size={17} />}
                </button>
                {!busy && source && model && !readDesktop && (
                  <button
                    title="观察画面变化并提醒"
                    aria-label="只读观察"
                    aria-pressed={watch}
                    onClick={() => setWatch(!watch)}
                  >
                    <Eye size={18} />
                  </button>
                )}
                {busy &&
                  !approval &&
                  ((source && model) || turns[turns.length - 1]?.text.startsWith('演示')) && (
                    <button
                      title={paused ? '继续' : '暂停'}
                      aria-label={paused ? '继续' : '暂停'}
                      onClick={async () => {
                        const id = job.current
                        if (id && (await Pause(id, !paused)) && job.current === id)
                          setPaused(!paused)
                      }}
                    >
                      {paused ? <Play size={17} /> : <PauseIcon size={17} />}
                    </button>
                  )}
                <span className="mode">
                  <i />
                  {watch
                    ? '只读观察'
                    : busy && paused
                      ? '已暂停'
                      : model || (source ? '只读模式' : '离线演示')}
                </span>
                {busy ? (
                  <>
                    {draft.trim() && (
                      <button className="replace" onClick={() => submit(draft)}>
                        中断并替换
                      </button>
                    )}
                    <button className="send stop" onClick={stop} title="停止" aria-label="停止">
                      <Square size={14} fill="currentColor" />
                    </button>
                  </>
                ) : (
                  <button
                    className="send"
                    disabled={!draft.trim()}
                    aria-label="发送"
                    onClick={() => submit(draft)}
                  >
                    <ArrowUp size={20} />
                  </button>
                )}
              </div>
            </div>
          </footer>
        </>
      )}
    </div>
  )
}
