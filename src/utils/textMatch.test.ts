import { expect, it } from 'vitest'
import { splitMatches } from './textMatch'

it('splits around matches, ignoring case and taking the text literally', () => {
  expect(splitMatches('Die Änderung, die änderung', 'änderung')).toEqual(['Die ', 'Änderung', ', die ', 'änderung', ''])
  expect(splitMatches('a.b a-b (x) \\d', '(x) \\d')).toEqual(['a.b a-b ', '(x) \\d', ''])
  expect(splitMatches('axb a-b', 'a-b')).toEqual(['axb ', 'a-b', ''])
  expect(splitMatches('am\n  Cache', 'am cache')).toEqual(['', 'am\n  Cache', ''])
  expect(splitMatches('abc', 'x')).toEqual(['abc'])
  expect(splitMatches('abc', '')).toEqual(['abc'])
})
