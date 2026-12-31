import { useEffect, useState } from 'react'
import {
  Preferences,
  SavePreferences,
} from '../bindings/miniskydive-go/internal/settings/shortcuts'
import type {
  ShortcutView,
  ShortcutEdit,
} from '../bindings/miniskydive-go/internal/settings/models'

type Props = { saved: (v: ShortcutView) => void }
export default function ShortcutPanel({ saved }: Props) {
  const [draft, setDraft] = useState<ShortcutEdit>()
  const [hasKey, setHasKey] = useState(false)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  useEffect(() => {
    let alive = true
    void Preferences()
      .then((v) => {
        if (!alive) return
        const { wake, talk, send, address, model } = v
        setDraft({ wake, talk, send, address, model, secret: '', clear: false })
        setHasKey(v.hasKey)
        setNotice(v.warning)
      })
      .catch(() => {
        if (alive) setNotice('快捷键设置读取失败。')
      })
    return () => {
      alive = false
    }
  }, [])
  const patch = (p: Partial<ShortcutEdit>) => {
    setDraft((d) => d && { ...d, ...p })
    setNotice('')
  }
  async function apply() {
    if (!draft || busy) return
    setBusy(true)
    try {
      saved(await SavePreferences(draft))
    } catch (e) {
      setNotice(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <form
      autoComplete="off"
      onSubmit={(e) => {
        e.preventDefault()
        void apply()
      }}
      className="shortcut-form"
    >
      {draft && (
        <fieldset disabled={busy}>
          <div className="hotkey-row">
            <label htmlFor="wake">唤醒助手</label>
            <select id="wake" value={draft.wake} onChange={(e) => patch({ wake: e.target.value })}>
              <option value="Ctrl+Shift+Space">Ctrl + Shift + 空格</option>
              <option value="Ctrl+Shift+M">Ctrl + Shift + M</option>
              <option value="Ctrl+Alt+S">Ctrl + Alt + S</option>
              <option value="Alt+Shift+M">Alt + Shift + M</option>
              <option value="off">关闭</option>
            </select>
          </div>
          <div className="hotkey-row">
            <label htmlFor="talk">按住说话</label>
            <select id="talk" value={draft.talk} onChange={(e) => patch({ talk: e.target.value })}>
              <option value="RightAlt">右 Alt</option>
              <option value="RightCtrl">右 Ctrl</option>
              <option value="F8">F8</option>
              <option value="F9">F9</option>
              <option value="off">关闭</option>
            </select>
          </div>
          {draft.talk !== 'off' && (
            <div className="hotkey-row">
              <label htmlFor="send-on-release">松开后</label>
              <select
                id="send-on-release"
                value={draft.send ? 'send' : 'draft'}
                onChange={(e) => patch({ send: e.target.value === 'send' })}
              >
                <option value="send">直接发送</option>
                <option value="draft">填入输入框</option>
              </select>
            </div>
          )}
          <div className="recognition-heading">语音识别</div>
          <label htmlFor="recognition-address">服务地址</label>
          <input
            id="recognition-address"
            type="url"
            autoComplete="off"
            spellCheck={false}
            placeholder="https://example.com/v1/audio/transcriptions"
            value={draft.address}
            onChange={(e) => patch({ address: e.target.value })}
          />
          <label htmlFor="recognition-model">模型名称</label>
          <input
            id="recognition-model"
            placeholder="填写语音识别服务的模型名"
            spellCheck={false}
            value={draft.model}
            onChange={(e) => patch({ model: e.target.value })}
          />
          <div className="secret-label">
            <label htmlFor="recognition-key">
              API Key <span>可选</span>
            </label>
            {hasKey && (
              <button type="button" onClick={() => patch({ secret: '', clear: !draft.clear })}>
                {draft.clear ? '撤销清除' : '清除原密钥'}
              </button>
            )}
          </div>
          <input
            id="recognition-key"
            type="password"
            autoComplete="new-password"
            value={draft.secret}
            placeholder={hasKey && !draft.clear ? '已保存，留空保留' : '无需密钥可留空'}
            onChange={(e) => patch({ secret: e.target.value, clear: false })}
          />
          {draft.address.startsWith('http://') && <small>此地址会明文传输语音和密钥。</small>}
        </fieldset>
      )}
      {notice && <p role="alert">{notice}</p>}
      <button type="submit" className="primary" disabled={!draft || busy}>
        {busy ? '正在保存…' : '保存并应用'}
      </button>
    </form>
  )
}
