import test from 'node:test'
import assert from 'node:assert/strict'
import { Detector } from './vad.ts'

test('short background noise never starts an utterance', () => {
  const d = new Detector()
  for (let n = 0; n < 30; n++)
    assert.equal(d.feed(new Int16Array(480).fill(n % 3 === 2 ? 0 : 2000)), undefined)
})
test('barge-in, partial text, final silence and reset', () => {
  const d = new Detector()
  for (let run = 0; run < 2; run++) {
    const events = []
    for (let n = 0; n < 80; n++) {
      const e = d.feed(new Int16Array(480).fill(n < 70 ? 2000 : 0))
      if (e) events.push([n, e.type, e.pcm?.length])
    }
    assert.deepEqual(events[0], [2, 'start', undefined])
    assert.equal(events.filter((e) => e[1] === 'partial').length, 5)
    assert.deepEqual(events.at(-1), [79, 'final', 38400])
  }
})

test('realtime sends pre-roll once and closes on the last block', () => {
  const d = new Detector()
  const pcm = []
  const kinds = []
  for (let n = 0; n < 20; n++) {
    const data = new Int16Array(480).fill(n < 2 || n >= 10 ? n : 2000 + n)
    const e = d.feed(data, true)
    if (!e) continue
    kinds.push(e.type)
    for (let i = 0; i < e.pcm.length; i += 480) pcm.push(e.pcm[i] % 100)
  }
  assert.deepEqual(pcm, Array.from({ length: 20 }, (_, i) => i))
  assert.equal(kinds[0], 'start')
  assert.equal(kinds.at(-1), 'final')
  assert.ok(!kinds.includes('partial'))
})
