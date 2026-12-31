import { useEffect, useRef, useState } from 'react'
import { LastPort, SavePort } from '../bindings/miniskydive-go/internal/settings/store'
import { ArrowLeft, Check, Globe2, LoaderCircle, Unplug } from 'lucide-react'
import {
  DesktopApps,
  OpenWebsite,
  SuggestWebsite,
  Tabs,
} from '../bindings/miniskydive-go/internal/assistant/service'
import type { Tab } from '../bindings/miniskydive-go/internal/browser/models'

export type Selection = { port: number; tab: Tab; vision: boolean; archive: boolean }
type Props = {
  task: string
  suspended: boolean
  askFirst: boolean
  changeConfirmation: (askFirst: boolean) => void
  editModel: () => void
  model: string
  current?: Selection
  close: () => void
  select: (value?: Selection) => Promise<void>
}

export default function Connect({
  task,
  suspended,
  askFirst,
  changeConfirmation,
  model,
  current,
  close,
  select,
  editModel,
}: Props) {
  const desktop = current?.tab.origin === 'windows-desktop'
  const [native, setNative] = useState(desktop)
  const [apps, setApps] = useState<string[]>([])
  useEffect(() => {
    if (!native || suspended) return
    let live = true
    void DesktopApps()
      .then((names) => {
        if (live) setApps(names ?? [])
      })
      .catch(() => {})
    return () => {
      live = false
    }
  }, [native, suspended])
  const [drive, setDrive] = useState(!desktop || current?.tab.id === 'desktop:drive')
  const [port, setPort] = useState(current?.port ? String(current.port) : '')
  const [tabs, setTabs] = useState<Tab[]>([])
  const [notice, setNotice] = useState('')
  const [pending, setPending] = useState(false)
  const [browser, setBrowser] = useState('chrome')
  const [copyNote, setCopyNote] = useState('')
  const command = useRef<HTMLInputElement>(null)
  const portNumber = Number(port)
  const validPort = Number.isInteger(portNumber) && portNumber >= 1024 && portNumber <= 65535
  const startLine = validPort
    ? `${browser}.exe --remote-debugging-address=127.0.0.1 --remote-debugging-port=${portNumber} --user-data-dir="%LOCALAPPDATA%\\MiniSkydive-Go\\${browser}-${portNumber}"`
    : ''
  async function copyLine() {
    if (!startLine) return
    try {
      await navigator.clipboard.writeText(startLine)
      setCopyNote('已复制')
    } catch {
      command.current?.select()
      setCopyNote('按 Ctrl+C 复制')
    }
  }
  const [vision, setVision] = useState(!desktop && !!current?.vision)
  const [archive, setArchive] = useState(!desktop && !!current?.archive)
  useEffect(() => {
    if (current?.port) return
    let active = true
    async function loadPort() {
      try {
        const saved = await LastPort()
        if (!active) return
        setPort((p) => p || String(saved || 9222))
      } catch {
        if (active) {
          setPort((p) => p || '9222')
          setNotice('没找到上次的设置，先试试默认端口。')
        }
      }
    }
    void loadPort()
    return () => {
      active = false
    }
  }, [current])

  const live = useRef(false)
  const opening = useRef<ReturnType<typeof OpenWebsite>>()
  const [address, setAddress] = useState('')
  const [attached, setAttached] = useState(false)
  const edited = useRef(false)
  useEffect(() => {
    live.current = !suspended
    if (suspended) setPending(false)
    return () => {
      live.current = false
      opening.current?.cancel()
      opening.current = undefined
    }
  }, [suspended])

  useEffect(() => {
    if (!task || suspended) return
    let active = true
    void SuggestWebsite(task)
      .then((site) => {
        if (site && active && !edited.current) setAddress(site)
      })
      .catch(() => {})
    return () => {
      active = false
    }
  }, [task, suspended])

  useEffect(() => {
    if (native || !validPort || pending || suspended) return
    let disposed = false
    let timer: number
    let request: ReturnType<typeof Tabs> | undefined
    async function refresh() {
      if (!document.hidden) {
        try {
          request = Tabs(portNumber)
          const pages = await request
          if (disposed) return
          setAttached(true)
          setTabs(pages ?? [])
        } catch {
          if (disposed) return
          setAttached(false)
          setTabs([])
        }
      }
      if (!disposed) timer = window.setTimeout(refresh, 1800)
    }
    timer = window.setTimeout(refresh, 250)
    return () => {
      disposed = true
      window.clearTimeout(timer)
      request?.cancel() // Drop a pending refresh when the dialog closes.
    }
  }, [portNumber, validPort, native, pending, suspended])

  async function usePage(existing?: Tab) {
    if (pending || !validPort || suspended) return
    setNotice('')
    setPending(true)
    try {
      let tab = existing
      if (!tab) {
        const request = OpenWebsite(browser, portNumber, address.trim())
        opening.current = request
        tab = await request
        if (opening.current !== request) return
      }
      if (!live.current) return
      void SavePort(portNumber).catch(() => {})
      await select({ port: portNumber, tab, vision, archive })
    } catch (err) {
      if (live.current) setNotice(err instanceof Error ? err.message : String(err))
    } finally {
      opening.current = undefined
      if (live.current) setPending(false)
    }
  }

  return (
    <main className="settings">
      <small className="version-label">v1.0.0-rc.4</small>
      <button className="back" onClick={close}>
        <ArrowLeft size={17} /> 返回对话
      </button>
      <h2>{native ? '使用 Windows 桌面' : '打开哪个网页？'}</h2>
      {task && <p className="task-preview">{task}</p>}
      <div className="targets">
        <button disabled={pending} aria-pressed={!native} onClick={() => setNative(false)}>
          网页
        </button>
        <button disabled={pending} aria-pressed={native} onClick={() => setNative(true)}>
          Windows 桌面
        </button>
      </div>
      {native ? (
        <section>
          <p>任务开始后，所有屏幕的截图都会发给 AI。</p>
          <div className="toggles">
            <label>
              <input type="checkbox" checked={drive} onChange={(e) => setDrive(e.target.checked)} />
              允许助手操作电脑
            </label>
            <p>{drive ? '按 Esc 可以停止。' : '只看屏幕，不会动你的鼠标和键盘。'}</p>
          </div>
          <button
            className="primary"
            onClick={() =>
              select({
                port: 0,
                tab: {
                  id: drive ? 'desktop:drive' : 'desktop:read',
                  origin: 'windows-desktop',
                  title: drive ? 'Windows 桌面' : 'Windows · 只读',
                },
                vision: true,
                archive: false,
              })
            }
          >
            {task ? (drive ? '在桌面执行' : '开始观察') : drive ? '使用桌面' : '只看屏幕'}
          </button>
          {drive && apps.length > 0 && (
            <details className="connect-help">
              <summary>可以直接打开哪些应用？</summary>
              <p>{apps.join('、')}</p>
              <p>打开网址时使用默认浏览器，也可以指定 Chrome、Edge 或 Firefox。</p>
            </details>
          )}
        </section>
      ) : (
        <>
          <form
            className="website"
            onSubmit={(e) => {
              e.preventDefault()
              if (address.trim()) void usePage()
            }}
          >
            <label htmlFor="site">网址</label>
            <div className="site-row">
              <input
                id="site"
                type="text"
                inputMode="url"
                autoComplete="off"
                spellCheck={false}
                placeholder="输入网址，例如 www.youtube.com"
                value={address}
                maxLength={4096}
                disabled={pending}
                onChange={(e) => {
                  edited.current = true
                  setAddress(e.target.value)
                  setNotice('')
                }}
              />
              {!attached && (
                <select
                  aria-label="浏览器"
                  disabled={pending}
                  value={browser}
                  onChange={(e) => {
                    setBrowser(e.target.value)
                    setCopyNote('')
                  }}
                >
                  <option value="chrome">Chrome</option>
                  <option value="msedge">Edge</option>
                </select>
              )}
            </div>
            <button
              type="submit"
              className="primary"
              disabled={pending || !validPort || !address.trim()}
            >
              {pending ? <LoaderCircle className="spin" size={16} /> : <Globe2 size={16} />}
              {pending ? '正在打开…' : task ? '打开并执行' : '打开并使用'}
            </button>
            {notice && (
              <div role="alert" className="notice">
                {notice}
              </div>
            )}
          </form>
          {tabs.length > 0 && (
            <div className="tablist">
              <h3>{task ? '或选择已打开的网页执行' : '或选择已打开的网页'}</h3>
              <div className="page-options">
                {tabs.map((t) => (
                  <button
                    key={t.id}
                    className="choice"
                    disabled={pending}
                    onClick={() => void usePage(t)}
                  >
                    <Globe2 size={18} />
                    <span className="label">
                      {t.title || t.origin}
                      <small>{t.origin}</small>
                    </span>
                    {current?.tab.id === t.id && <Check size={17} />}
                  </button>
                ))}
              </div>
            </div>
          )}
          <p className="sharing">执行任务时，AI 会读取所选网页的内容。</p>
          <details className="connect-help">
            <summary>高级设置</summary>
            <label htmlFor="port">浏览器端口</label>
            <input
              id="port"
              type="number"
              min={1024}
              max={65535}
              required
              value={port}
              disabled={pending}
              onChange={(event) => {
                setPort(event.target.value)
                setCopyNote('')
                setTabs([])
                setAttached(false)
                setNotice('')
              }}
            />
            {!validPort && <p role="alert">请输入 1024 到 65535 之间的整数。</p>}
            <details className="manual-start">
              <summary>手动启动浏览器</summary>
              <div className="connect-copy">
                <select
                  aria-label="手动启动的浏览器"
                  disabled={pending}
                  value={browser}
                  onChange={(e) => {
                    setBrowser(e.target.value)
                    setCopyNote('')
                  }}
                >
                  <option value="chrome">Chrome</option>
                  <option value="msedge">Edge</option>
                </select>
                <button type="button" disabled={!validPort || pending} onClick={copyLine}>
                  {copyNote || '复制命令'}
                </button>
              </div>
              <input
                ref={command}
                aria-label="启动命令"
                className="start-line"
                value={startLine}
                readOnly
                onFocus={(e) => e.target.select()}
              />
              <ol>
                <li>复制命令，按 Win + R，粘贴后回车。</li>
                <li>在弹出的窗口打开网页，回到这里点网页标题。</li>
              </ol>
            </details>
          </details>
          <div className="toggles">
            <label>
              <input
                disabled={pending}
                type="checkbox"
                checked={vision}
                onChange={(e) => setVision(e.target.checked)}
              />
              把网页截图发给 AI
            </label>
            {vision && <p>截图里可能有你的个人信息。</p>}
            <label>
              <input
                disabled={pending}
                type="checkbox"
                checked={archive}
                onChange={(e) => setArchive(e.target.checked)}
              />
              在这台电脑上保存操作记录
            </label>
            {archive && <p>操作记录不会加密。{vision && '截图也会保存。'}</p>}
            {current && !desktop && (vision !== current.vision || archive !== current.archive) && (
              <button className="primary" onClick={() => select({ ...current, vision, archive })}>
                应用并新建对话
              </button>
            )}
          </div>
        </>
      )}
      <div className="toggles">
        <label>
          <input
            type="checkbox"
            checked={!askFirst}
            disabled={pending}
            onChange={(e) => changeConfirmation(!e.target.checked)}
          />
          自动执行
        </label>
        <p>{askFirst ? '操作前会先问你。' : '发出指令后直接执行。'}</p>
      </div>
      {current && (
        <button className="back disconnect" onClick={() => select()}>
          <Unplug size={16} />
          断开连接
        </button>
      )}
      <button className="choice model-link" disabled={pending} onClick={editModel}>
        设置 <small>{model || '未配置'}</small>
      </button>
    </main>
  )
}
