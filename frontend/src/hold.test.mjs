import test from 'node:test'
import assert from 'node:assert/strict'
import {HeldSegment} from './hold.ts'
test('one press keeps speech across pauses and releases only once',()=>{
 const take=new HeldSegment()
 for(let i=0;i<100;i++)assert.equal(take.add(new Int16Array(480).fill(i<5||i>95?2000:0)),true)
 const data=take.finish()
 assert.equal(data.length,48000)
 assert.equal(data[0],2000)
 assert.equal(data[47000],2000)
 assert.equal(take.finish(),undefined)
})
test('silence, accidental taps, invalid and oversized blocks',()=>{
 const take=new HeldSegment()
 assert.equal(take.add(new Int16Array(100)),false)
 for(let i=0;i<1000;i++)assert.ok(take.add(new Int16Array(480)))
 assert.equal(take.add(new Int16Array(480)),false)
 assert.equal(take.finish(),undefined)
})
