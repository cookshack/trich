// Test-only child-process shim: legacy check scripts still spell their fixture
// directory as `--work DIR`; the product CLIs no longer accept that flag and
// instead use the child process current directory. Strip the legacy pair and
// spawn with cwd=DIR so scripts exercise the real process-cwd contract.
import Fs from 'node:fs'
import Path from 'node:path'
import {
  execFile as nodeExecFile,
  execFileSync as nodeExecFileSync,
  fork as nodeFork,
  spawn as nodeSpawn,
  spawnSync as nodeSpawnSync,
} from 'node:child_process'

function usesCwdHelper(command, args) {
  const candidates = [ String(command || '') ]
  if ((Path.basename(String(command || '')) === 'node' ||
       Path.basename(String(command || '')) === 'nodejs') &&
      Array.isArray(args) && args.length > 0)
    candidates.push(String(args[0]))
  return candidates.some(c => {
    const base = Path.basename(c)
    return base === 'trich-opencode.mjs' || base === 'trich-mounts.mjs'
  })
}

function normalize(command, args, options) {
  let cwd = options && options.cwd
  let translated = false
  const out = []
  const list = Array.isArray(args) ? args : []
  const keepCwd = usesCwdHelper(command, list)

  for (let i = 0; i < list.length; i++) {
    const a = list[ i ]

    if ((a === '--work' || (a === '--cwd' && !keepCwd)) &&
        i + 1 < list.length) {
      cwd = list[ i + 1 ]
      translated = true
      i++
      continue
    }
    if (typeof a === 'string' &&
        (a.startsWith('--work=') ||
         (a.startsWith('--cwd=') && !keepCwd))) {
      cwd = a.slice(a.startsWith('--work=') ? 7 : 6)
      translated = true
      continue
    }
    out.push(a)
  }
  const opts = { ...(options || {}) }

  if (cwd != null && cwd !== '') {
    opts.cwd = cwd
    if (translated) {
      try { Fs.mkdirSync(cwd, { recursive: true }) } catch {}
    }
  }
  return { args: out, options: opts }
}

export function spawn(command, args, options) {
  const n = normalize(command, args, options)

  return nodeSpawn(command, n.args, n.options)
}

export function spawnSync(command, args, options) {
  const n = normalize(command, args, options)

  return nodeSpawnSync(command, n.args, n.options)
}

export function execFile(file, args, options, callback) {
  let cb = callback
  let opts = options

  if (typeof opts === 'function') {
    cb = opts
    opts = undefined
  }
  const n = normalize(file, args, opts)

  return cb ? nodeExecFile(file, n.args, n.options, cb)
            : nodeExecFile(file, n.args, n.options)
}

export function execFileSync(file, args, options) {
  const n = normalize(command, args, options)

  return nodeExecFileSync(file, n.args, n.options)
}

export function fork(modulePath, args, options) {
  const n = normalize(command, args, options)

  return nodeFork(modulePath, n.args, n.options)
}
