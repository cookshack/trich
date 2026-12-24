#!/usr/bin/env node

// Coverage matrix + parity checker for todo 091 test tiers.
//
// Compares the committed manifest (test-tiers.json) against live runner
// discovery (host tests files, logic-go test.sh --list, m5/check.mjs --list):
// fails if any test/script/stage is added/removed/renamed/re-tiered without a
// manifest refresh, if the fast tier references anything outside the full
// set, or if full orchestration leaves an m5 stage unaccounted/silently
// skipped. Options:
//
//   node bench/test-coverage.mjs            check parity (JSON summary)
//   node bench/test-coverage.mjs --matrix   print markdown matrix (check)
//   node bench/test-coverage.mjs --json PATH
//   node bench/test-coverage.mjs --manifest PATH
//   node bench/test-coverage.mjs --help

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'

import {
  discoverHost, discoverLogic, discoverM5, markdownMatrix, repoRootDir,
  readManifest, validateCoverage,
} from './test-tier-config.mjs'

if ((Process.env.TRICH_HEAVY_LOCK_HELD || '') != '1' &&
    !Process.argv.includes('--help') && !Process.argv.includes('-h')) {
  // Pure read/list discovery does not need the heavy lock; keep this comment
  // so future edits do not accidentally wrap it.
}

function usage() {
  return `usage: test-coverage.mjs [--matrix] [--json PATH] [--manifest PATH] [--help]

Reads ${Path.join(repoRootDir, 'bench', 'test-tiers.json')} and live runner listings.
Exit 0 parity PASS, 1 mismatch, 2 usage/input error.`
}

let matrix = false
let jsonPath = null
let manifestFile = null

for (let i = 0; i < Process.argv.length - 2; i++) {
  const a = Process.argv[ i + 2 ]
  if (a == '--help' || a == '-h') {
    console.log(usage())
    Process.exit(0)
  }
  if (a == '--matrix') {
    matrix = true
    continue
  }
  if (a == '--json') {
    const v = Process.argv[ i + 3 ]
    if (!v) {
      console.error('test-coverage: --json needs a path')
      Process.exit(2)
    }
    jsonPath = Path.resolve(v)
    i++
    continue
  }
  if (a.startsWith('--json=')) {
    jsonPath = Path.resolve(a.slice('--json='.length))
    continue
  }
  if (a == '--manifest') {
    const v = Process.argv[ i + 3 ]
    if (!v) {
      console.error('test-coverage: --manifest needs a path')
      Process.exit(2)
    }
    manifestFile = Path.resolve(v)
    i++
    continue
  }
  console.error('test-coverage: unknown option: ' + a)
  Process.exit(2)
}

let manifest
try {
  manifest = readManifest(manifestFile || undefined)
  const live = { host: discoverHost(), logic: discoverLogic(), m5: discoverM5() }
  const cov = validateCoverage(manifest, live)
  if (matrix)
    process.stdout.write(markdownMatrix(manifest, live))
  else
    console.log(JSON.stringify(cov, null, 2))
  if (jsonPath) {
    Fs.mkdirSync(Path.dirname(jsonPath), { recursive: true })
    Fs.writeFileSync(jsonPath, JSON.stringify(cov, null, 2) + '\n')
  }
  if (!cov.ok) {
    for (const err of cov.errors)
      console.error('test-coverage: FAIL ' + err)
    Process.exitCode = 1
  } else if (!matrix) {
    console.log('test-coverage: PASS full=' + cov.counts.full_total +
      ' fast=' + cov.counts.fast_total +
      ' (host ' + cov.counts.host_fast + '/' + cov.counts.host_full +
      ', logic ' + cov.counts.logic_fast + '/' + cov.counts.logic_full +
      ', m5 ' + cov.counts.m5_fast + '/' + cov.counts.m5_full + ')')
  }
} catch (err) {
  console.error('test-coverage: ' + (err && (err.stack || err.message) || err))
  Process.exitCode = 2
}
