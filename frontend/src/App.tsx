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
  SubmitTask,
  ModelName,
  Stop,
  ResetConversation,
  Pause,
} from '../bindings/miniskydive-go/internal/assistant/service'
import { Preferences } from '../bindings/miniskydive-go/internal/settings/shortcuts'
import { useVoice } from './useVoice'
import type { Reply } from '../bindings/miniskydive-go/internal/assistant/models'
import ModelPanel from './ModelPanel'
import Connect, { type Selection } from './Connect'
import { Mark, Sky } from './Sky'
import './styles.css'

type Turn = {
  text: string
  reply?: Reply
  steps: string[]
  done: boolean
  failed?: boolean
  replaced?: boolean
}
const empty = { id: '', title: '', origin: '' }
type Progress = { id: string; step: string; confirm: string; ticket: number; preview?: string }

function Elapsed() {
  const [seconds, setSeconds] = useState(0)
  useEffect(() => {
    const start = performance.now()
    const timer = window.setInterval(
      () => setSeconds(Math.floor((performance.now() - start) / 1000)),
      1000,
    )
    return () => window.clearInterval(timer)
  }, [])
  return seconds >= 3 ? <small aria-hidden="true">{seconds} 秒</small> : null
}

export default function App() {
  const [settings, setSettings] = useState<false | 'scope' | 'model' | 'shortcuts'>(false)
  const sendHeld = useRef(true)
  const shortcut = useRef<(event: string) => void>(() => {})
  useEffect(() => {
    void Preferences()
      .then((v) => {
        sendHeld.current = v.send
      })
      .catch(() => {})
    return Events.On('assistant:shortcut', (e) => shortcut.current(String(e.data)))
  }, [])
  const [pinned, setPinned] = useState(true)
  const [mode, setMode] = useState<Mode>('ball')
  const [inTray, setInTray] = useState(false)
  const [model, setModel] = useState('')
  const [approval, setApproval] = useState<Progress>()
  const switching = useRef(false)
  const [source, setSource] = useState<Selection>()
  const native = source?.tab.origin === 'windows-desktop'
  const readDesktop = native && source?.tab.id === 'desktop:read'
  const [askFirst, setAskFirst] = useState(() => {
    try {
      return localStorage.getItem('MiniSkydive.confirmSteps') === 'yes'
    } catch {
      return false
    }
  })
  function changeConfirmation(value: boolean) {
    setAskFirst(value)
    try {
      localStorage.setItem('MiniSkydive.confirmSteps', value ? 'yes' : 'no')
    } catch {
      /* Keep the choice for this session. */
    }
  }
  const [pendingTask, setPendingTask] = useState('')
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
      if (!u || u.id !== job.current || replacement.current) return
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
  const editing = busy && draft.length > 0
  // Let the user finish a correction without a desktop click stealing focus.
  useEffect(() => {
    const id = job.current
    if (!id || !editing || paused) return
    let ended = false
    const applied = Pause(id, true).catch(() => false)
    return () => {
      if (ended) return
      ended = true
      void applied.then((changed) => {
        if (changed && job.current === id && !replacement.current) void Pause(id, false)
      })
    }
  }, [editing, paused])
  const preparing = useRef(false)
  const voice = useVoice(
    stop,
    (value) => void submit(value, 'voice'),
    (value) => {
      if (!value) {
        if (preparing.current && !replacement.current) stop()
        return
      }
      if (job.current || !source || !model || readDesktop || watch || settings) return
      void submit(value, 'voice_partial')
    },
    (id) => void submit('实时语音', 'realtime_voice', id),
    (text, send) => {
      if (send) void submit(text, 'text')
      else {
        setDraft((prev) => (prev + text).slice(0, 4096))
        field.current?.focus()
      }
    },
  )
  shortcut.current = (action) => {
    if (action === 'up') {
      void voice.endHold()
      return
    }
    if (action === 'cancel') {
      voice.cancelHold()
      return
    }
    if (action !== 'wake' && action !== 'down') return
    setInTray(false)
    void Change('panel').then((m) => {
      setMode(m as Mode)
      if (!settings) requestAnimationFrame(() => field.current?.focus())
    })
    if (action === 'wake' || settings) return
    setVoicePrompt(false)
    if (!voice.providers.asr) {
      if (!job.current) {
        voice.shutdown()
        setSettings('shortcuts')
      }
      return
    }
    if (job.current) stop()
    voice.beginHold(sendHeld.current)
  }
  // Native close and Alt+F4 share the same hook. Keep the webview mounted.
  useEffect(() => {
    const hide = Events.On('assistant:tray', () => {
      setInTray(true)
      stop()
      voice.shutdown()
      setVoicePrompt(false)
    })
    const show = Events.On('assistant:show', () => setInTray(false))
    return () => {
      hide()
      show()
    }
  }, [stop])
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
    if (inTray || mode !== 'panel' || busy || draft || settings || voice.enabled || voicePrompt)
      return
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
    const types = ['pointermove', 'pointerdown', 'keydown', 'wheel', 'focus']
    types.forEach((name) => window.addEventListener(name, reset))
    return () => {
      retired = true
      window.clearTimeout(timer)
      types.forEach((name) => window.removeEventListener(name, reset))
    }
  }, [mode, busy, draft, settings, collapse, voice.enabled, voicePrompt, inTray])
  useEffect(() => {
    const escape = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.isComposing) return
      if (voice.cancelHold()) return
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
  async function submit(
    value: string,
    kind = watch ? 'screen_watch' : 'text',
    voiceId?: string,
    target = source,
  ) {
    const text = value.trim()
    if (!text) return
    voice.cancelHold()
    if (!target && kind === 'text' && !job.current) {
      voice.shutdown()
      setVoicePrompt(false)
      setPendingTask(text)
      setSettings('scope')
      return
    }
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
    const id =
      voiceId ?? crypto.randomUUID?.() ?? crypto.getRandomValues(new Uint32Array(4)).join('-')
    job.current = id
    preparing.current = kind === 'voice_partial'
    if (kind !== 'voice' && !preparing.current) setDraft('')
    setPaused(false)
    setWatch(false)
    setBusy(true)
    setTurns((items) => [
      ...items.slice(-39),
      {
        text:
          (kind === 'screen_watch' ? '观察 · ' : kind === 'voice_partial' ? '语音准备 · ' : '') +
          text,
        steps: [],
        done: false,
      },
    ])
    try {
      const reply = await SubmitTask(
        id,
        text,
        target?.port ?? 0,
        target?.tab ?? empty,
        target?.vision ?? false,
        target?.archive ?? false,
        kind,
        askFirst,
      )
      if (replacement.current) return
      updateLast({ reply, done: true })
      if ((kind === 'voice' || kind === 'realtime_voice') && reply.message)
        void voice.speak(reply.message, seq)
    } catch (err) {
      if (replacement.current) return
      const message = err instanceof Error ? err.message : String(err)
      updateLast({
        failed: true,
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
      if (next) {
        updateLast({ done: true, replaced: true })
        void submit(next.text, next.kind, next.voiceId, target)
      }
    }
  }

  if (mode !== 'panel') return <Floating mode={mode} onMode={setMode} />
  const connect = () => {
    setPendingTask('')
    voice.shutdown()
    setVoicePrompt(false)
    setSettings('scope')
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
          <strong title="MiniSkydive-Go 1.0.0-rc.4">MiniSkydive-Go</strong>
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
          <button
            title="收起到托盘"
            aria-label="收起到托盘"
            className="close"
            onClick={() => Window.Close()}
          >
            <X size={17} />
          </button>
        </div>
      </header>

      {settings === 'model' || settings === 'shortcuts' ? (
        <ModelPanel
          shortcuts={settings === 'shortcuts'}
          savedKeys={(v) => {
            sendHeld.current = v.send
            void voice.refresh()
            setSettings(false)
          }}
          close={() => setSettings(false)}
          saved={(label) => {
            setModel(label)
            setTurns([])
            setWatch(false)
            setSettings(false)
          }}
        />
      ) : settings ? (
        <Connect
          task={pendingTask}
          suspended={inTray}
          askFirst={askFirst}
          changeConfirmation={changeConfirmation}
          editModel={() => setSettings('model')}
          model={model}
          current={source}
          close={() => setSettings(false)}
          select={async (item) => {
            const task = pendingTask
            const keepDraft = draft
            await reset()
            setPendingTask('')
            setSource(item)
            setSettings(false)
            if (item && task) void submit(task, 'text', undefined, item)
            else setDraft(keepDraft)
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
                  : '打开网页或使用桌面'}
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
                    ? '想让我留意屏幕上的什么变化？'
                    : askFirst
                      ? '操作前我会先问你。'
                      : '按 Esc 可以停止。'
                  : source
                    ? '告诉我你想在这个网页上做什么。'
                    : '直接输入任务，例如「帮我打开 YouTube」。'}
              </p>
              <div className="choices">
                <button
                  className="choice"
                  onClick={() => (source && !native ? submit('查看页面概况') : connect())}
                >
                  <span className="tile mint">
                    <ScanLine size={18} />
                  </span>
                  <span className="label">
                    {native ? '切换网页或桌面' : source ? '查看页面概况' : '打开网页或使用桌面'}
                    <small>
                      {native
                        ? '选择要操作的网页或屏幕'
                        : source
                          ? '只在这台电脑上查看，不发给 AI'
                          : '输入网址，或选一个已打开的网页'}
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
                      {(t.steps.length > 0 || t.replaced) && (
                        <details className="steps" key={t.done ? 'history' : 'active'}>
                          <summary>
                            {!t.done && <LoaderCircle size={14} className="spin" />}
                            <span>
                              {t.replaced
                                ? '已切换到新任务'
                                : t.done
                                  ? '执行记录'
                                  : editing || paused
                                    ? '已暂停'
                                    : t.steps[t.steps.length - 1]}
                            </span>
                            {!t.done && !editing && !paused && !approval && (
                              <Elapsed key={t.steps.length} />
                            )}
                            <ChevronRight className="more-steps" size={14} />
                          </summary>
                          {t.steps.map((step, j) => (
                            <div key={j}>
                              {!t.done && j === t.steps.length - 1 ? (
                                <LoaderCircle size={14} className="spin" />
                              ) : t.failed && j === t.steps.length - 1 ? (
                                <X size={14} className="step-error" />
                              ) : (
                                <Check size={14} />
                              )}
                              {step}
                            </div>
                          ))}
                        </details>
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
                  ? !source?.vision || readDesktop
                    ? '请先选择具备操作权限的目标并开启截图。'
                    : '说话会打断当前任务。语音和画面会发给 ' + voice.liveHost + '。'
                  : voice.providers.asr
                    ? '说话片段将发送到 ' +
                      voice.providers.asr +
                      ' 转写。说话会打断当前任务，停顿后开始执行。'
                    : '请先填写语音识别地址和模型。'}
                {(voice.providers.asr || voice.liveHost) && voice.providers.tts
                  ? '回复会发送到 ' + voice.providers.tts + ' 朗读。'
                  : ''}
              </p>
              {!voice.liveHost && !voice.providers.asr && (
                <button
                  className="primary"
                  onClick={() => {
                    setVoicePrompt(false)
                    setSettings('shortcuts')
                  }}
                >
                  设置语音识别
                </button>
              )}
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
              <strong>请确认</strong>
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
                    ? '想改主意？输入新要求，按回车发送'
                    : watch || readDesktop
                      ? '观察条件，例如「有新结果时提醒我」'
                      : '输入你想做的事'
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
                <button
                  title="设置"
                  aria-label="设置"
                  disabled={busy}
                  onClick={() => {
                    voice.shutdown()
                    setVoicePrompt(false)
                    setSettings('model')
                  }}
                >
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
                {busy && !editing && !approval && source && model && (
                  <button
                    title={paused ? '继续' : '暂停'}
                    aria-label={paused ? '继续' : '暂停'}
                    onClick={async () => {
                      const id = job.current
                      if (id && (await Pause(id, !paused)) && job.current === id) setPaused(!paused)
                    }}
                  >
                    {paused ? <Play size={17} /> : <PauseIcon size={17} />}
                  </button>
                )}
                <span className="mode">
                  <i />
                  {watch
                    ? '只读观察'
                    : busy && (paused || editing)
                      ? '已暂停'
                      : model || '未设置模型'}
                </span>
                {busy ? (
                  <>
                    {draft.trim() && (
                      <button className="replace" onClick={() => submit(draft)}>
                        发送新要求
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
