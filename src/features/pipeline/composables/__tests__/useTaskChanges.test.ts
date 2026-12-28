import { describe, expect, it } from 'vitest'
import { parseDiffLines } from '@/features/pipeline/composables/useTaskChanges'

const HEAD = 'diff --git a/a.txt b/a.txt\nindex dbcfccd..0635127 100644\n--- a/a.txt\n+++ b/a.txt\n'
/** `kind old new text`, the way a reader sees it. */
const read = (patch: string) => parseDiffLines(patch).map(l => `${l.kind} ${l.old ?? '-'} ${l.new ?? '-'} ${l.text}`)

describe('parseDiffLines', () => {
  it('numbers several hunks, and keeps a line that itself starts with --- or +++', () => {
    expect(read(`${HEAD}@@ -1,3 +1,3 @@\n--- sql comment\n+B0\n b\n c\n@@ -12,2 +12,3 @@ func x() {\n m\n-n\n+N\n+++ plus\n`)).toEqual([
      'meta - - @@ -1,3 +1,3 @@',
      'del 1 - -- sql comment',
      'add - 1 B0',
      'context 2 2 b',
      'context 3 3 c',
      'meta - - @@ -12,2 +12,3 @@',
      'context 12 12 m',
      'del 13 - n',
      'add - 13 N',
      'add - 14 ++ plus',
    ])
  })

  it('counts no number for git\'s note on a missing newline', () => {
    expect(read(`${HEAD}@@ -1 +1,2 @@\n-a\n\\ No newline at end of file\n+a\n+b\n\\ No newline at end of file\n`).slice(1)).toEqual([
      'del 1 - a',
      'meta - - No newline at end of file',
      'add - 1 a',
      'add - 2 b',
      'meta - - No newline at end of file',
    ])
  })

  it('reads a new file, whose old side is empty', () => {
    expect(read('diff --git a/n b/n\nnew file mode 100644\nindex 0000000..e69de29\n--- /dev/null\n+++ b/n\n@@ -0,0 +1,2 @@\n+x\n+y\n'))
      .toEqual(['meta - - @@ -0,0 +1,2 @@', 'add - 1 x', 'add - 2 y'])
  })

  it('reads a rename, with and without changed lines', () => {
    const rename = 'diff --git a/old name.txt b/new.txt\nsimilarity index 90%\nrename from old name.txt\nrename to new.txt\n'
    expect(read(rename)).toEqual([])
    expect(read(`${rename}index 1..2 100644\n--- a/old name.txt\t\n+++ b/new.txt\n@@ -1 +1 @@\n-a\n+b\n`).slice(1)).toEqual(['del 1 - a', 'add - 1 b'])
    expect(read('')).toEqual([])
  })
})
