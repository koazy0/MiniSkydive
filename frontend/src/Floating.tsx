import { useEffect, useRef, type PointerEvent } from 'react'
import { Window } from '@wailsio/runtime'
import { Change } from '../bindings/miniskydive-go/internal/float/controller'
import './floating.css'

export type Mode = 'panel' | 'ball' | 'edge'
type Props = { mode: Mode; onMode: (mode: Mode) => void }
type Drag = {
  id: number
  x: number
  y: number
  position: ReturnType<typeof Window.Position>
  dx: number
  dy: number
  moved: boolean
  syncing?: Promise<void>
}

// Only one position RPC is in flight. Intermediate pointer samples can be dropped,
// but the final sample must be applied before deciding which monitor edge to use.
async function flush(d: Drag) {
  if (d.syncing) return d.syncing
  d.syncing = (async () => {
    const pos = await d.position
    let x: number, y: number
    do {
      x = d.dx
      y = d.dy
      await Window.SetPosition(Math.round(pos.x + x), Math.round(pos.y + y))
    } while (x !== d.dx || y !== d.dy)
  })()
  try {
    await d.syncing
  } finally {
    d.syncing = undefined
  }
}

export function Floating({ mode, onMode }: Props) {
  const timer = useRef<number>()
  const drag = useRef<Drag>()
  const pending = useRef(false)
  const hovering = useRef(false)
  const clear = () => window.clearTimeout(timer.current)
  async function change(to: 'ball' | 'panel' | 'settle' | 'dock' | 'center') {
    clear()
    if (pending.current || drag.current) return
    pending.current = true
    try {
      onMode((await Change(to)) as Mode)
    } finally {
      pending.current = false
    }
  }
  function settle(ms = 750) {
    clear()
    timer.current = window.setTimeout(() => {
      if (!drag.current) void change('settle')
    }, ms)
  }
  useEffect(() => {
    if (mode === 'ball' && !hovering.current) settle()
    const key = (e: KeyboardEvent) => {
      if (e.repeat || e.altKey || e.ctrlKey || e.shiftKey || e.metaKey || drag.current) return
      if (e.key !== 'Home' && e.key !== 'End') return
      e.preventDefault()
      hovering.current = false
      void change(e.key === 'End' ? 'dock' : 'center')
    }
    window.addEventListener('keydown', key)
    return () => {
      clear()
      window.removeEventListener('keydown', key)
    }
  }, [mode])
  function down(e: PointerEvent<HTMLButtonElement>) {
    if (e.button !== 0 || drag.current || pending.current) return
    clear()
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = {
      id: e.pointerId,
      x: e.screenX,
      y: e.screenY,
      dx: 0,
      dy: 0,
      moved: false,
      position: Window.Position(),
    }
  }
  function move(e: PointerEvent<HTMLButtonElement>) {
    const d = drag.current
    if (!d) {
      if (mode === 'edge' && !pending.current) {
        clear()
        timer.current = window.setTimeout(() => {
          hovering.current = true
          void change('ball')
        }, 140)
      }
      return
    }
    if (d.id !== e.pointerId) return
    d.dx = e.screenX - d.x
    d.dy = e.screenY - d.y
    if (!d.moved && Math.hypot(d.dx, d.dy) < 4) return
    d.moved = true
    void flush(d)
  }
  async function up(e: PointerEvent<HTMLButtonElement>, cancel = false) {
    const d = drag.current
    if (!d || d.id !== e.pointerId) return
    if (!cancel) move(e)
    if (e.currentTarget.hasPointerCapture(e.pointerId))
      e.currentTarget.releasePointerCapture(e.pointerId)
    if (d.moved) await flush(d)
    drag.current = undefined
    if (d.moved || cancel) {
      hovering.current = false
      if (mode === 'edge') await change('ball')
      settle(480)
    } else await change('panel')
  }
  return (
    <button
      className={mode === 'edge' ? 'edge-tab' : 'orb'}
      title={
        mode === 'edge'
          ? '移入恢复悬浮球，点击打开，Home 回到中央'
          : '拖动定位，点击打开，右键贴边，Home 回到中央'
      }
      onContextMenu={(e) => {
        e.preventDefault()
        hovering.current = false
        void change(mode === 'ball' ? 'dock' : 'center')
      }}
      aria-label="打开 MiniSkydive-Go"
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={(e) => void up(e)}
      onPointerCancel={(e) => void up(e, true)}
      onPointerLeave={() => {
        clear()
        if (!drag.current && mode === 'ball') {
          hovering.current = false
          settle()
        }
      }}
      onClick={(e) => {
        if (e.detail === 0) void change('panel')
      }}
    >
      {mode === 'edge' ? (
        <span />
      ) : (
        <>
          <span className="orb-core">
            <svg width="36" height="36" viewBox="0 0 36 36" aria-hidden="true">
              <path fill="white" d="M3 15.6 33 4 22.8 31l-6.6-9 11.9-12.7L13 18.8Z" />
              <path fill="#b7ecff" d="M13 18.8 28.1 9.3 16.2 22 13 28Z" />
            </svg>
          </span>
          <span className="orb-light" />
        </>
      )}
    </button>
  )
}
