// Test-only shim translating legacy --work DIR to process cwd for agent-cli.
import Process from 'node:process'
import { fileURLToPath } from 'node:url'
import Path from 'node:path'

const here = Path.dirname(fileURLToPath(import.meta.url))
const real = Path.join(here, '..', '..', 'agent-cli', 'agent-cli.mjs')
const argv = Process.argv.slice(2)
const out = []
let cwd = ''
for (let i = 0; i < argv.length; i++) {
  const a = argv[i]
  if (a === '--work' && i + 1 < argv.length) { cwd = argv[++i]; continue }
  if (a.startsWith('--work=')) { cwd = a.slice(7); continue }
  out.push(a)
}
if (cwd) { try { (await import('node:fs')).mkdirSync(cwd, { recursive: true }) } catch {} ; Process.chdir(cwd) }
Process.argv = [Process.argv[0], real, ...out]
await import(real)
