import { useEffect, useState } from 'react'
import { LastPort, SavePort } from '../bindings/miniskydive-go/internal/settings/store'
import { ArrowLeft, Check, Globe2, LoaderCircle, RefreshCw, Unplug } from 'lucide-react'
import { Tabs } from '../bindings/miniskydive-go/internal/assistant/service'
import type { Tab } from '../bindings/miniskydive-go/internal/browser/models'

export type Selection = { port: number; tab: Tab; vision: boolean; archive: boolean }
type Props = {
  model: string
  current?: Selection
  close: () => void
  select: (value?: Selection) => void
}

export default function Connect({ model, current, close, select }: Props) {
  const desktop = current?.tab.origin === 'windows-desktop'
  const [native, setNative] = useState(desktop)
  const [drive, setDrive] = useState(false)
  const [port, setPort] = useState(current?.port ? String(current.port) : '')
  const [tabs, setTabs] = useState<Tab[]>([])
  const [notice, setNotice] = useState('')
  const [pending, setPending] = useState(false)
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
          setNotice('读取本地设置失败，仍可手动输入端口。')
        }
      }
    }
    void loadPort()
    return () => {
      active = false
    }
  }, [current])

  async function list() {
    if (pending) return
    setTabs([])
    setNotice('')
    setPending(true)
    try {
      const result = (await Tabs(Number(port))) ?? []
      setTabs(result)
      if (!result.length) setNotice('连接成功，暂无可选网页。请先打开一个 HTTP 或 HTTPS 页面。')
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err))
    } finally {
      setPending(false)
    }
  }

  return (
    <main className="settings">
      <button className="back" onClick={close}>
        <ArrowLeft size={17} /> 返回对话
      </button>
      <h2>选择操作范围</h2>
      <div className="targets">
        <button disabled={pending} aria-pressed={!native} onClick={() => setNative(false)}>
          浏览器标签页
        </button>
        <button disabled={pending} aria-pressed={native} onClick={() => setNative(true)}>
          Windows 桌面
        </button>
      </div>
      {native ? (
        <section>
          <p>
            桌面预览功能需要视觉模型。开始任务并确认后，会将所有显示器的画面发送给配置的模型。请提前移开敏感内容。
          </p>
          <div className="toggles">
            <label>
              <input type="checkbox" checked={drive} onChange={(e) => setDrive(e.target.checked)} />
              允许逐步确认桌面操作
            </label>
            <p>
              {drive
                ? '鼠标、键盘、打开网页和启动指定应用都需单独确认。Esc 可停止。'
                : '只读观察，不发送鼠标和键盘事件。'}
            </p>
          </div>
          <p>桌面画面仅在本次对话内存中保留。未配置视觉模型时可先体验离线演示。</p>
          <button
            className="primary"
            onClick={() =>
              select({
                port: 0,
                tab: {
                  id: drive ? 'desktop:drive' : 'desktop:read',
                  origin: 'windows-desktop',
                  title: drive ? 'Windows · 逐步确认' : 'Windows · 只读',
                },
                vision: true,
                archive: false,
              })
            }
          >
            {drive ? '选择桌面逐步操作' : '选择只读桌面'}
          </button>
        </section>
      ) : (
        <>
          <p>
            仅连接你指定的本机调试端口。「查看页面概况」只在本机读取，模型任务会先征求你的确认。
          </p>
          <div className="toggles">
            <label>
              <input
                type="checkbox"
                checked={vision}
                onChange={(e) => setVision(e.target.checked)}
              />
              发送网页截图
            </label>
            <p>仅供视觉模型。截图包含选中网页的可见内容，可能有敏感信息。</p>
            <label>
              <input
                type="checkbox"
                checked={archive}
                onChange={(e) => setArchive(e.target.checked)}
              />
              将操作历史存入本机 SQLite
            </label>
            <p>明文保存指令和执行后的页面记录，开启截图时也会保存画面。默认仅保留在内存。</p>
            {current && !desktop && (vision !== current.vision || archive !== current.archive) && (
              <button className="primary" onClick={() => select({ ...current, vision, archive })}>
                应用并开始新会话
              </button>
            )}
          </div>
          <form
            onSubmit={(event) => {
              event.preventDefault()
              void list()
            }}
          >
            <label htmlFor="port">本机 CDP 端口</label>
            <div className="connection">
              <div className="address">
                <span>127.0.0.1</span>
                <span>:</span>
                <input
                  id="port"
                  type="number"
                  min={1024}
                  max={65535}
                  required
                  value={port}
                  disabled={pending}
                  onChange={(e) => {
                    setPort(e.target.value)
                    setTabs([])
                    setNotice('')
                  }}
                />
              </div>
              <button className="primary" disabled={pending}>
                {pending ? <LoaderCircle className="spin" size={16} /> : <RefreshCw size={15} />}
                查找网页
              </button>
            </div>
          </form>
          {notice && (
            <div className="notice" role="status">
              {notice}
            </div>
          )}
          {!!tabs.length && (
            <div className="tablist">
              <h3>选择一个标签页</h3>
              {tabs.map((t) => (
                <button
                  key={t.id}
                  className="choice"
                  disabled={pending}
                  onClick={async () => {
                    setPending(true)
                    try {
                      await SavePort(Number(port))
                      select({ port: Number(port), tab: t, vision, archive })
                    } catch {
                      setNotice('本地设置保存失败，请检查数据库文件是否可写。')
                    } finally {
                      setPending(false)
                    }
                  }}
                >
                  <Globe2 size={18} />
                  <span className="label">
                    {t.title || '无标题'}
                    <small>{t.origin}</small>
                  </span>
                  {current?.tab.id === t.id && <Check size={17} />}
                </button>
              ))}
            </div>
          )}
        </>
      )}
      {current && (
        <button className="back disconnect" onClick={() => select()}>
          <Unplug size={16} />
          取消选择
        </button>
      )}
      {!native && (
        <>
          <div className="tip">连接须知</div>
          <p>
            支持提供 /json/list 和 /json/version 的本机 Chrome 或
            Edge。请使用专用测试配置，仅在本机开放端口。助手不会自动启动浏览器。
          </p>
        </>
      )}
      <div className="tip">模型连接</div>
      <p>
        {model
          ? '已配置 ' + model + '。任务开始前会提示发送范围。'
          : '未配置模型。离线演示和只读概况可以直接使用，接入内网服务请参考 README。'}
      </p>
    </main>
  )
}
