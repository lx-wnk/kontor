import type { PipelineStage } from '@/types'
import { describe, expect, it } from 'vitest'
import { BOARD_COLUMNS, boardColumnOf, openTaskCount } from './stageLabels'

describe('board columns (R13)', () => {
  it('has the five columns in order', () => {
    expect(BOARD_COLUMNS.map(c => c.id)).toEqual(['backlog', 'ready', 'plan_review', 'in_progress', 'done'])
    expect(BOARD_COLUMNS.map(c => c.label)).toEqual(['Backlog', 'Ready', 'Plan review', 'In progress', 'Done'])
  })

  it.each<[PipelineStage, string]>([
    ['backlog', 'backlog'],
    ['ready', 'ready'],
    ['plan_review', 'plan_review'],
    ['implementation', 'in_progress'],
    ['self_review', 'in_progress'],
    ['finalization', 'in_progress'],
    ['on_hold', 'in_progress'],
    ['done', 'done'],
    ['cancelled', 'done'],
  ])('maps %s to %s', (stage, col) => {
    expect(boardColumnOf(stage)).toBe(col)
  })

  it('keeps on_hold on the board, under In progress', () => {
    expect(boardColumnOf('on_hold')).toBe('in_progress')
  })

  it('lists every mapped stage under exactly one column', () => {
    const all = BOARD_COLUMNS.flatMap(c => c.stages)
    expect(new Set(all).size).toBe(all.length)
  })
})

describe('openTaskCount', () => {
  it('counts every task outside the Done column, so done and cancelled never count', () => {
    const stages: PipelineStage[] = ['backlog', 'ready', 'plan_review', 'implementation', 'on_hold', 'done', 'cancelled']
    expect(openTaskCount(stages.map(currentStage => ({ currentStage })))).toBe(5)
    expect(openTaskCount([{ currentStage: 'done' }, { currentStage: 'cancelled' }])).toBe(0)
  })
})
