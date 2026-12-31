import { expect, test } from 'vitest'
import { formatDate } from './format'

test('dates follow the configured time zone, across the change to summer time', () => {
  // The night when summer time starts.
  expect(formatDate('2028-03-26T00:59:00Z', 'Europe/Paris')).toContain('01:59')
  expect(formatDate('2028-03-26T01:00:00Z', 'Europe/Paris')).toContain('03:00')
  expect(formatDate('2028-03-26T01:00:00Z', 'America/Cayenne')).toMatch(/25\/03\/2028.*22:00/)
})
