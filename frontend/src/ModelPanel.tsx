import { useEffect, useRef, useState } from 'react'
import { ArrowLeft, ChevronDown, Eye, EyeOff, LoaderCircle, PlugZap } from 'lucide-react'
import {
  CheckModel,
  ModelSettings,
  SaveModel,
} from '../bindings/miniskydive-go/internal/assistant/service'
import type { ModelEdit, ModelView } from '../bindings/miniskydive-go/internal/assistant/models'
import './model.css'
import ShortcutPanel from './ShortcutPanel'
import type { ShortcutView } from '../bindings/miniskydive-go/internal/settings/models'

const protocols = [
  ['chat_completions', 'OpenAI Chat Completions', '/chat/completions'],
  ['responses', 'OpenAI Responses', '/responses'],
  ['anthropic', 'Anthropic Messages', '/messages'],
]

type Props = {
  shortcuts: boolean
  savedKeys: (v: ShortcutView) => void
  close: () => void
  saved: (label: string) => void
}
const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e))

export default function ModelPanel({ close, saved, shortcuts, savedKeys }: Props) {
  const [keys, setKeys] = useState(shortcuts)
  const [initial, setInitial] = useState<ModelView>()
  const [draft, setDraft] = useState<ModelEdit>()
  const [show, setShow] = useState(false)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [status, setStatus] = useState('')
  const pending = useRef<ReturnType<typeof CheckModel>>()
  const [seconds, setSeconds] = useState(0)
  const run = useRef(0)
  function cancelTest(message = '已取消测试') {
    run.current++
    const call = pending.current
    pending.current = undefined
    setBusy('')
    setStatus(message)
    void call?.cancel()
  }
  useEffect(() => {
    if (busy !== 'check') return
    const started = Date.now()
    const tick = window.setInterval(
      () => setSeconds(Math.floor((Date.now() - started) / 1000)),
      500,
    )
    const limit = window.setTimeout(
      () => cancelTest('等了 45 秒，模型还没回复。请稍后重试。'),
      45500,
    )
    return () => {
      window.clearInterval(tick)
      window.clearTimeout(limit)
    }
  }, [busy])
  useEffect(() => {
    let active = true
    void ModelSettings()
      .then((v) => {
        if (!active) return
        setInitial(v)
        setDraft({
          protocol: v.protocol || 'chat_completions',
          baseUrl: v.baseUrl,
          name: v.name,
          reflect: v.reflect,
          fastMaxTokens: v.fastMaxTokens,
          reflectMaxTokens: v.reflectMaxTokens,
          dialect: v.dialect || 'openai',
          secret: '',
          clearKey: false,
          revision: v.revision,
        })
      })
      .catch((e) => {
        if (active) setError(errorText(e))
      })
    return () => {
      active = false
      run.current++
      void pending.current?.cancel()
    }
  }, [])
  function patch(changes: Partial<ModelEdit>) {
    setDraft((d) => d && { ...d, ...changes })
    setError('')
    setStatus('')
  }
  async function submit(test: boolean) {
    if (busy || !draft) return
    const id = ++run.current
    setSeconds(0)
    setBusy(test ? 'check' : 'save')
    setStatus('')
    setError('')
    try {
      if (test) {
        pending.current = CheckModel(draft)
        const result = await pending.current
        if (id === run.current) setStatus(result)
      } else {
        saved(await SaveModel(draft))
      }
    } catch (e) {
      if (id === run.current) setError(errorText(e))
    } finally {
      if (id !== run.current) return
      pending.current = undefined
      setBusy('')
    }
  }
  const url = draft?.baseUrl.trim().replace(/\/+$/, '') || ''
  const suffix = protocols.find(([id]) => id === draft?.protocol)?.[2] || ''
  const endpoint =
    url &&
    !url.includes('?') &&
    !url.includes('@') &&
    url.replace(/\/(chat\/completions|responses|messages)$/, '') + suffix
  const validLimit = (n: number) => Number.isSafeInteger(n) && n > 0
  const valid =
    draft?.name.trim() &&
    url &&
    !initial?.problem &&
    validLimit(draft.fastMaxTokens) &&
    validLimit(draft.reflectMaxTokens)
  return (
    <main className="settings model-panel">
      <button className="back" onClick={close} disabled={busy === 'save'}>
        <ArrowLeft size={16} /> 返回对话
      </button>
      <h2>设置</h2>
      <div className="targets settings-tabs">
        <button aria-pressed={!keys} disabled={!!busy} onClick={() => setKeys(false)}>
          模型
        </button>
        <button aria-pressed={keys} disabled={!!busy} onClick={() => setKeys(true)}>
          快捷键与语音
        </button>
      </div>
      <div hidden={keys}>
        {draft && initial && (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              if (valid) void submit(false)
            }}
            autoComplete="off"
          >
            <fieldset disabled={!!busy || !!initial.problem}>
              <label htmlFor="protocol">接口协议</label>
              <select
                id="protocol"
                value={draft.protocol}
                onChange={(e) =>
                  patch({
                    protocol: e.target.value,
                    baseUrl: url.replace(/\/(chat\/completions|responses|messages)$/, ''),
                  })
                }
              >
                {protocols.map(([v, label]) => (
                  <option key={v} value={v}>
                    {label}
                  </option>
                ))}
              </select>
              <label htmlFor="gateway">服务地址</label>
              <input
                id="gateway"
                required
                type="url"
                value={draft.baseUrl}
                placeholder="https://gateway.example.org/v1"
                spellCheck={false}
                onChange={(e) => patch({ baseUrl: e.target.value })}
              />
              {endpoint && (
                <small className="endpoint" title={endpoint}>
                  {endpoint}
                </small>
              )}
              <label htmlFor="model-name">模型 ID</label>
              <input
                required
                id="model-name"
                value={draft.name}
                placeholder="输入服务提供的模型 ID"
                spellCheck={false}
                onChange={(e) => patch({ name: e.target.value })}
              />
              <div className="secret-label">
                <label htmlFor="secret">
                  API Key <span>可选</span>
                </label>
                {initial.hasKey && !draft.secret && (
                  <button type="button" onClick={() => patch({ clearKey: !draft.clearKey })}>
                    {draft.clearKey ? '撤销移除' : '移除密钥'}
                  </button>
                )}
              </div>
              <div className="secret-edit">
                <input
                  id="secret"
                  autoComplete="new-password"
                  type={show ? 'text' : 'password'}
                  value={draft.secret}
                  spellCheck={false}
                  placeholder={
                    initial.hasKey && !draft.clearKey ? '已配置，留空保留' : '无需鉴权时留空'
                  }
                  onChange={(e) => patch({ secret: e.target.value, clearKey: false })}
                />
                <button
                  type="button"
                  aria-label={show ? '隐藏密钥' : '显示密钥'}
                  onClick={() => setShow(!show)}
                >
                  {show ? <EyeOff size={17} /> : <Eye size={17} />}
                </button>
              </div>
              <details>
                <summary>
                  高级设置
                  <ChevronDown size={15} />
                </summary>
                <div className="output-limits">
                  <label htmlFor="fast-limit">
                    快速执行上限（token）
                    <input
                      id="fast-limit"
                      type="number"
                      min="1"
                      step="1"
                      required
                      value={draft.fastMaxTokens || ''}
                      onChange={(e) => patch({ fastMaxTokens: Number(e.target.value) })}
                    />
                  </label>
                  <label htmlFor="reflect-limit">
                    深度推理上限（token）
                    <input
                      id="reflect-limit"
                      type="number"
                      min="1"
                      step="1"
                      required
                      value={draft.reflectMaxTokens || ''}
                      onChange={(e) => patch({ reflectMaxTokens: Number(e.target.value) })}
                    />
                  </label>
                </div>
                <label htmlFor="reflect">复核模型 ID</label>
                <input
                  id="reflect"
                  value={draft.reflect}
                  placeholder="默认使用同一模型"
                  onChange={(e) => patch({ reflect: e.target.value })}
                />
                {draft.protocol === 'chat_completions' && (
                  <>
                    <label htmlFor="dialect">请求参数格式</label>
                    <select
                      id="dialect"
                      value={draft.dialect}
                      onChange={(e) => patch({ dialect: e.target.value })}
                    >
                      <option value="openai">OpenAI</option>
                      <option value="deepseek">DeepSeek</option>
                      <option value="vllm">vLLM</option>
                      <option value="kimi">Kimi</option>
                      <option value="upstream">MiniSkydive 默认</option>
                      {draft.dialect === 'gemini' && <option value="gemini">Gemini</option>}
                    </select>
                  </>
                )}
                <small className="config-path">{initial.configPath}</small>
              </details>
            </fieldset>
            {initial.problem && (
              <div role="alert">
                {initial.problem}
                <br />
                {initial.configPath}
              </div>
            )}
            {busy === 'check' && <div role="status">正在等模型回复，最多等 45 秒。</div>}
            {status && <div role="status">{status}</div>}
            {error && <div role="alert">{error}</div>}
            <div className="model-actions">
              <button
                type="button"
                disabled={busy === 'save' || !valid}
                onClick={() => (busy === 'check' ? cancelTest() : void submit(true))}
              >
                {busy === 'check' ? (
                  <LoaderCircle size={16} className="spin" />
                ) : (
                  <PlugZap size={16} />
                )}
                {busy === 'check' ? `取消测试 · ${seconds}s` : '测试连接'}
              </button>
              <button className="primary" disabled={!!busy || !valid} type="submit">
                保存并应用
              </button>
            </div>
          </form>
        )}
        {!initial &&
          (error ? <div role="alert">{error}</div> : <LoaderCircle size={18} className="spin" />)}
      </div>
      {keys && <ShortcutPanel saved={savedKeys} />}
    </main>
  )
}
