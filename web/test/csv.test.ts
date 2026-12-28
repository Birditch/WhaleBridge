import assert from 'node:assert/strict'
import { test } from 'node:test'
import { toCsv } from '../src/lib/csv.ts'

test('toCsv escapes quotes, commas, newlines, and spreadsheet formulas', () => {
  const csv = toCsv(
    ['Name', 'Note', 'Amount'],
    [
      ['alice', 'plain', 10],
      ['bob, jr', 'says "hi"\nnow', '=SUM(A1:A2)'],
      ['+evil', '-cmd', '@import'],
      ['nulls', null, undefined],
    ],
  )
  assert.equal(
    csv,
    [
      'Name,Note,Amount',
      'alice,plain,10',
      '"bob, jr","says ""hi""\nnow",\'=SUM(A1:A2)',
      "'+evil,'-cmd,'@import",
      'nulls,,',
    ].join('\n'),
  )
})
