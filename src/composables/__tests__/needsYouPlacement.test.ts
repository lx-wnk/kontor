import type { NextThing } from '@/features/mission'
import type { Agent } from '@/types'
import { describe, expect, it } from 'vitest'
import { DOCKED_KINDS, KIND_RANK } from '@/features/mission/composables/useNextThing'
import { bandAgents, needsYouPlacement, triageKeysActive, triageListFor } from '../needsYouPlacement'

describe('needsYouPlacement', () => {
  it('docks into the hub on a workspace page that holds one, without finished turns', () => {
    expect(needsYouPlacement({ view: 'page:zentrale', pageHasHub: true, error: false })).toEqual({ strip: false, kinds: DOCKED_KINDS })
    expect(needsYouPlacement({ view: 'page:p-morning', pageHasHub: true, error: false })).toEqual({ strip: false, kinds: DOCKED_KINDS })
  })

  it('on the Zentrale is no strip: its own Needs you card lists every kind', () => {
    expect(needsYouPlacement({ view: 'zentrale', pageHasHub: false, error: false })).toEqual({ strip: false })
  })

  it('lists every kind but finished as docked', () => {
    expect(DOCKED_KINDS).not.toContain('finished')
    expect([...DOCKED_KINDS].sort()).toEqual(Object.keys(KIND_RANK).filter(k => k !== 'finished').sort())
  })

  it('is a strip on a workspace page without a hub', () => {
    expect(needsYouPlacement({ view: 'page:p-morning', pageHasHub: false, error: false })).toEqual({ strip: true })
  })

  it('on the fleet is a strip of the pipeline tasks its triage band lacks', () => {
    expect(needsYouPlacement({ view: 'fleet', pageHasHub: false, error: false })).toEqual({ strip: true, kinds: ['task_waiting', 'plan', 'task_failed'] })
  })

  it('is a full strip when the error line replaces the page, hub or triage band alike', () => {
    expect(needsYouPlacement({ view: 'zentrale', pageHasHub: true, error: true })).toEqual({ strip: true })
    expect(needsYouPlacement({ view: 'fleet', pageHasHub: false, error: true })).toEqual({ strip: true })
  })

  it('is a strip on every other core view', () => {
    for (const view of ['knowhow', 'github', 'history', 'insights', 'pipeline', 'schedules'] as const)
      expect(needsYouPlacement({ view, pageHasHub: false, error: false })).toEqual({ strip: true })
  })
})

const things = (['permission', 'plan', 'finished', 'failed', 'task_failed'] as const).map(kind => ({ kind, key: `${kind}:s` }) as NextThing)

describe('triageListFor', () => {
  it('drops finished turns under the hub placement', () => {
    expect(triageListFor(things, needsYouPlacement({ view: 'page:zentrale', pageHasHub: true, error: false })).map(t => t.kind)).toEqual(['permission', 'plan', 'failed', 'task_failed'])
  })

  it('keeps only pipeline tasks under the fleet placement', () => {
    expect(triageListFor(things, needsYouPlacement({ view: 'fleet', pageHasHub: false, error: false })).map(t => t.kind)).toEqual(['plan', 'task_failed'])
  })

  it('keeps every item under the error placement', () => {
    expect(triageListFor(things, needsYouPlacement({ view: 'zentrale', pageHasHub: true, error: true }))).toEqual(things)
  })
})

describe('bandAgents', () => {
  const agent = (over: object) => ({ sessionId: 's', status: 'active', working: true, pipelineTaskId: 't1', ...over }) as unknown as Agent
  const failed = [{ kind: 'task_failed', key: 'task:t1', taskId: 't1' }] as NextThing[]

  it('drops the failed agent of a listed task and keeps every other one', () => {
    const own = agent({ errorState: 'rate_limited' })
    const free = agent({ errorState: 'rate_limited', pipelineTaskId: undefined })
    expect(bandAgents([own, free], failed)).toEqual([free])
    expect(bandAgents([own, free], [])).toEqual([own, free])
  })

  it('keeps an agent whose permission can only be answered in the band', () => {
    const held = agent({ heldPermissions: [{ id: 'h' }] })
    expect(bandAgents([held], failed)).toEqual([held])
  })
})

describe('triageKeysActive', () => {
  it('is false without a mounted queue or without items', () => {
    expect(triageKeysActive(0, things)).toBe(false)
    expect(triageKeysActive(1, [])).toBe(false)
  })

  it('is true with a mounted queue and items', () => {
    expect(triageKeysActive(2, things)).toBe(true)
  })
})
