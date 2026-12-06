import { mkdirSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(fileURLToPath(import.meta.url))
const dist = resolve(root, '../../center/webui/dist')
mkdirSync(dist, { recursive: true })
writeFileSync(resolve(dist, '.keep'), '')
