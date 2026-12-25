import assert from 'node:assert/strict'
import { test } from 'node:test'
import { Store } from './store.ts'

/** A server whose answers are given by hand, so each test decides the order. */
function manual() {
  const calls: { resolve: (value: unknown) => void; reject: (error: Error) => void }[] = []
  const ask = () => new Promise<unknown>((resolve, reject) => calls.push({ resolve, reject }))
  return { calls, ask }
}
const settle = () => new Promise((resolve) => setImmediate(resolve))
type Counter = { n: number }
const setTo = (n: number) => ({ key: 'a', apply: (data: Counter) => ({ ...data, n }) })

test('a change shows at once and is replaced by the answer', async () => {
  const store = new Store(async () => ({ n: 1 }))
  await store.fetch('a')
  const server = manual()
  const change = store.mutate({
    scope: 'a',
    patches: [setTo(2)],
    send: server.ask,
    done: (result) => store.set('a', result),
  })
  assert.deepEqual(store.get('a').data, { n: 2 })
  await settle()
  server.calls[0]!.resolve({ n: 3 })
  await change
  assert.deepEqual(store.get('a').data, { n: 3 })
})

test('a refused change goes back, without losing the one after it', async () => {
  const store = new Store(async () => ({ n: 1, m: 1 }))
  await store.fetch('a')
  const server = manual()
  const first = store.mutate({ scope: 'a', patches: [setTo(2)], send: server.ask })
  const second = store.mutate({
    scope: 'a',
    patches: [{ key: 'a', apply: (data: object) => ({ ...data, m: 9 }) }],
    send: server.ask,
  })
  await settle()
  assert.equal(server.calls.length, 1, 'the second waits for the first')
  server.calls[0]!.reject(new Error('no'))
  await assert.rejects(first)
  assert.deepEqual(store.get('a').data, { n: 1, m: 9 })
  await settle()
  server.calls[1]!.resolve(null)
  await second
})

test('an answer from before a change does not overwrite it', async () => {
  const server = manual()
  const store = new Store(server.ask)
  void store.fetch('a')
  server.calls[0]!.resolve({ n: 1 })
  await settle()

  const seen: number[] = []
  store.subscribe('a', () => seen.push(store.get<Counter>('a').data!.n))
  void store.fetch('a')
  await store.mutate({
    scope: 'a',
    patches: [setTo(2)],
    send: async () => ({ n: 2 }),
    done: (result) => store.set('a', result),
  })
  server.calls[1]!.resolve({ n: 1 })
  await settle()
  assert.equal(server.calls.length, 3, 'it asks again')
  server.calls[2]!.resolve({ n: 2 })
  await settle()
  assert.deepEqual(store.get('a').data, { n: 2 })
  assert.ok(!seen.slice(1).includes(1), `never showed the old value: ${seen.join()}`)
})

test('nothing arrives after signing out', async () => {
  const server = manual()
  const store = new Store(server.ask)
  void store.fetch('a')
  store.clear()
  server.calls[0]!.resolve({ n: 1 })
  await settle()
  assert.equal(store.get('a').data, undefined)
  assert.deepEqual(store.dump(), {})
})

test('signing in again does not wait for an answer to the last session', async () => {
  const server = manual()
  const store = new Store(server.ask)
  void store.fetch('a')
  store.clear()
  void store.fetch('a')
  server.calls[1]!.resolve({ n: 2 })
  await settle()
  server.calls[0]!.resolve({ n: 1 })
  await settle()
  assert.deepEqual(store.get('a').data, { n: 2 })
})

test('an error keeps the last seen data', async () => {
  let fail = false
  const store = new Store(async () => {
    if (fail) throw new Error('down')
    return { n: 1 }
  })
  await store.fetch('a')
  fail = true
  await store.fetch('a')
  assert.deepEqual(store.get('a').data, { n: 1 })
  assert.equal(store.get('a').error?.message, 'down')
})

test('restored data is shown but still asked for again', async () => {
  const store = new Store(async () => ({ n: 2 }))
  store.restore({ a: { data: { n: 1 }, at: 5 } })
  assert.deepEqual(store.get('a').data, { n: 1 })
  assert.equal(store.get('a').at, 5)
  assert.ok(store.isStale('a'))
})
