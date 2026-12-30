import { useEffect, useState, useRef } from 'react'
import { Info, Recognize, Speak } from '../bindings/miniskydive-go/internal/audio/service'
import { RealtimeHost, VoicePacket } from '../bindings/miniskydive-go/internal/assistant/service'
import { Detector } from './vad'

function encode(pcm: Int16Array) {
  const b = new Uint8Array(pcm.buffer, pcm.byteOffset, pcm.byteLength)
  let raw = ''
  for (let i = 0; i < b.length; i += 8192) raw += String.fromCharCode(...b.subarray(i, i + 8192))
  return btoa(raw)
}

export function useVoice(interrupt: () => void, submit: (value: string) => void, prepare: (value?: string) => void, liveTurn: (id: string) => void) {
  const [liveHost, setLiveHost] = useState('')
  const liveId = useRef('')
  const [providers, setProviders] = useState({ asr: '', tts: '' })
  const [enabled, setEnabled] = useState(false)
  const [notice, setNotice] = useState('')
  const callbacks = useRef({ interrupt, submit, prepare, liveTurn })
  callbacks.current = { interrupt, submit, prepare, liveTurn }
  const active = useRef<{ stream: MediaStream; ctx: AudioContext; node?: AudioWorkletNode }>()
  const player = useRef<HTMLAudioElement>()
  const generation = useRef(0)
  const turn = useRef(0)
  const partial = useRef<ReturnType<typeof Recognize>>()
  const final = useRef<ReturnType<typeof Recognize>>()
  const speaking = useRef<ReturnType<typeof Speak>>()
  function silence() {
    player.current?.pause()
    player.current = undefined
    speaking.current?.cancel()
    speaking.current = undefined
  }
  function shutdown() {
    callbacks.current.prepare()
    if (liveId.current) {
      void VoicePacket(liveId.current, '', 'abort')
      liveId.current = ''
    }
    generation.current++
    turn.current++
    silence()
    partial.current?.cancel()
    final.current?.cancel()
    const a = active.current
    active.current = undefined
    if (a) {
      a.stream.getTracks().forEach((t) => t.stop())
      a.node?.port.close()
      a.node?.disconnect()
      void a.ctx.close()
    }
    setEnabled(false)
    setNotice('')
  }
  useEffect(() => {
    void Info().then(setProviders)
    void RealtimeHost().then(setLiveHost)
    return shutdown
  }, [])
  async function read(pcm: Int16Array, end: boolean, seq: number) {
    if (end) {
      callbacks.current.prepare()
      partial.current?.cancel()
      partial.current = undefined
    } else if (partial.current) return
    const req = Recognize(encode(pcm))
    if (end) final.current = req
    else partial.current = req
    try {
      const text = (await req).trim()
      if (seq !== turn.current || !active.current || (!end && partial.current !== req)) return
      if (!end) {
        if (text) setNotice(text + '…')
        if (Array.from(text).length >= 3) callbacks.current.prepare(text)
        return
      }
      setNotice('正在聆听')
      if (!text || /^(嗯+|呃+|啊+|哦+)[。！! ]*$/.test(text)) return
      if (/^(停|停止|停下|取消|stop)[。！! ]*$/i.test(text)) {
        callbacks.current.interrupt()
        return
      }
      callbacks.current.submit(text)
    } catch (err) {
      if (end && turn.current === seq) {
        shutdown()
        setNotice('语音识别失败，麦克风已关闭。' + String(err))
      }
    } finally {
      if (partial.current === req) partial.current = undefined
      if (final.current === req) final.current = undefined
    }
  }
  async function start() {
    if (!providers.asr && !liveHost) {
      setNotice('请先配置内网 ASR 地址和模型，详见 README。')
      return
    }
    const session = ++generation.current
    setEnabled(true)
    setNotice('正在请求麦克风权限…')
    let stream: MediaStream | undefined
    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, channelCount: 1 },
        video: false,
      })
      if (generation.current !== session) {
        stream.getTracks().forEach((t) => t.stop())
        return
      }
      const ctx = new AudioContext()
      active.current = { stream, ctx }
      await ctx.audioWorklet.addModule('/pcm16.js')
      if (generation.current !== session) return
      const node = new AudioWorkletNode(ctx, 'miniskydive-pcm')
      active.current.node = node
      const vad = new Detector()
      let chain = Promise.resolve()
      function push(pcm: Int16Array, phase: string) {
        const id = liveId.current
        chain = chain.then(async () => {
          if (generation.current !== session || id !== liveId.current) return
          const ok = await VoicePacket(id, encode(pcm), phase)
          if (generation.current !== session || id !== liveId.current) return
          if (!ok) {
            liveId.current = ''
            void VoicePacket(id, '', 'abort')
            setNotice('本次语音已停止')
            return
          }
          if (phase === 'start') callbacks.current.liveTurn(id)
          if (phase === 'final') setNotice('正在聆听')
        }).catch(() => {
          if (id !== liveId.current || generation.current !== session) return
          shutdown()
          setNotice('音频传递失败，麦克风已关闭。')
        })
      }
      node.port.onmessage = (event: MessageEvent<Int16Array>) => {
        if (generation.current !== session) return
        const v = vad.feed(event.data, !!liveHost)
        if (!v) return
        if (v.type === 'start') {
          turn.current++
          partial.current?.cancel()
          final.current?.cancel()
          silence()
          callbacks.current.interrupt()
          if (liveHost) liveId.current = crypto.getRandomValues(new Uint32Array(4)).join('-')
          setNotice(liveHost ? '正在接收语音…' : '正在识别…')
        }
        if (v.pcm && liveHost && liveId.current) push(v.pcm, v.type)
        else if (v.pcm && !liveHost) void read(v.pcm, v.type === 'final', turn.current)
      }
      node.onprocessorerror = () => {
        if (session === generation.current) {
          shutdown()
          setNotice('音频处理器停止，麦克风已关闭。')
        }
      }
      stream.getAudioTracks()[0].onended = () => {
        if (generation.current === session) shutdown()
      }
      ctx.createMediaStreamSource(stream).connect(node).connect(ctx.destination)
      await ctx.resume()
      if (generation.current === session) setNotice('正在聆听')
    } catch (e) {
      stream?.getTracks().forEach((t) => t.stop())
      if (session === generation.current) {
        shutdown()
        setNotice('无法启用语音。' + String(e))
      }
    }
  }
  async function speak(text: string, seq: number) {
    if (!providers.tts || !active.current || text.length === 0 || turn.current !== seq) return
    silence()
    const req = Speak(text)
    speaking.current = req
    try {
      const clip = await req
      if (!active.current || turn.current !== seq || speaking.current !== req) return
      const audio = new Audio('data:audio/mpeg;base64,' + clip)
      player.current = audio
      await audio.play()
    } catch {
      if (active.current && speaking.current === req) setNotice('朗读失败，仍在聆听')
    }
  }
  return { liveHost, enabled, providers, notice, start, shutdown, speak, silence, turn }
}
