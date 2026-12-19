import { beforeEach, describe, expect, it, vi } from 'vitest'

async function fresh() {
  vi.resetModules()
  return (await import('./kontorDock')).useKontorDock()
}

describe('useKontorDock', () => {
  let dock: Awaited<ReturnType<typeof fresh>>
  beforeEach(async () => {
    dock = await fresh()
  })

  it('starts closed and toggles, shows and hides', () => {
    expect(dock.open.value).toBe(false)
    dock.toggle()
    expect(dock.open.value).toBe(true)
    dock.toggle()
    expect(dock.open.value).toBe(false)
    dock.show()
    dock.show()
    expect(dock.open.value).toBe(true)
    dock.hide()
    expect(dock.open.value).toBe(false)
  })

  it('is one dock for every caller', async () => {
    const { useKontorDock } = await import('./kontorDock')
    useKontorDock().show()
    expect(dock.open.value).toBe(true)
  })

  it('attaches a ref once, keeps the order and leaves the dock closed unless asked', () => {
    dock.attach({ kind: 'note', id: 'a.md', label: 'A' })
    dock.attach({ kind: 'agent', id: 's1', label: 'Agent' })
    dock.attach({ kind: 'note', id: 'a.md', label: 'A again' })
    expect(dock.context.value.map(r => r.id)).toEqual(['a.md', 's1'])
    expect(dock.open.value).toBe(false)

    dock.attach({ kind: 'page', id: 'github', label: 'GitHub' }, { open: true })
    expect(dock.open.value).toBe(true)
    expect(dock.context.value).toHaveLength(3)
  })

  it('detaches by id', () => {
    dock.attach({ kind: 'note', id: 'a.md', label: 'A' })
    dock.attach({ kind: 'agent', id: 's1', label: 'Agent' })
    dock.detach('a.md')
    expect(dock.context.value.map(r => r.id)).toEqual(['s1'])
    dock.detach('missing')
    expect(dock.context.value).toHaveLength(1)
  })

  it('hands a prefill out once, the latest one winning', () => {
    expect(dock.takePrefill()).toBeNull()
    dock.prefill('first')
    dock.prefill('Write a new note about ')
    expect(dock.takePrefill()).toBe('Write a new note about ')
    expect(dock.takePrefill()).toBeNull()
  })

  it('hands queued messages out once, in order', () => {
    expect(dock.takeQueued()).toEqual([])
    dock.queue('one')
    dock.queue('two')
    expect(dock.takeQueued()).toEqual(['one', 'two'])
    expect(dock.takeQueued()).toEqual([])
  })

  // Queueing must never send by itself (Review Focus 3): it only stores text.
  it('neither opens the dock on a prefill or a queued message', () => {
    dock.prefill('x')
    dock.queue('y')
    expect(dock.open.value).toBe(false)
  })

  it('ignores blank queued text', () => {
    dock.queue('   ')
    expect(dock.takeQueued()).toEqual([])
  })
})
