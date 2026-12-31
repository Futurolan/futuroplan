import { expect, test } from 'vitest'
import { differs } from './update'

const page = (name: string) => `<script type="module" crossorigin src="/assets/${name}"></script>`
const running = 'https://plan.example.org/assets/index-Ab_1-x.js'

test('only another interface of the application is an update', () => {
  expect(differs(page('index-Cd2.js'), running)).toBe(true)
  expect(differs(page('index-Ab_1-x.js'), running)).toBe(false)
  expect(differs('<h1>Wifi de l’hôtel</h1>', running)).toBe(false)
  expect(differs(page('index-Cd2.js'), 'http://localhost:8080/src/main.ts')).toBe(false) // development
})
