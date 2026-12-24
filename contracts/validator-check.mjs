#!/usr/bin/env node

// M6-T17 contract validator regression check for bare and explicit save forms.

import fs from 'node:fs'
import path from 'node:path'
import crypto from 'node:crypto'
import { fileURLToPath } from 'node:url'
import { spawnSync } from 'node:child_process'

import { validateText } from './validate.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const repoRoot = path.resolve(here, '..')
const contract = path.join(here, 'trich-contract.mjs')

function fail(message)
{
  throw new Error(message)
}

function check(cond, message)
{
  if (cond == false)
    fail(message)
}

function codesOf(errors)
{
  return errors.map(e => e.code).sort()
}

function expectValid(label, text, format)
{
  const errors = validateText(text, format, label + '.scn')

  if (errors.length > 0)
  {
    fail(label + ': expected valid, got ' + errors.map(e => e.code + ': ' + e.message).join('; '))
  }
}

function expectInvalid(label, text, format, code)
{
  const errors = validateText(text, format, label + '.scn')

  check(errors.length > 0, label + ': expected ' + code + ', got valid')
  check(codesOf(errors).includes(code),
    label + ': expected ' + code + ', got ' + codesOf(errors).join(', '))
}

function scenarioText(events)
{
  return [
    '(scenario "save-check"',
    '  (version 0)',
    '  (events ' + events + ')',
    '  (expect (file "a.txt" (exists))))',
    '',
  ].join('\n')
}

function traceText(input)
{
  return [
    '(trace',
    '  (version 0)',
    '  (scenario "save-check")',
    '  (step',
    '    (seq 1)',
    '    (input ' + input + ')',
    '    (command "save")',
    '    (effect "save" "a.txt" "a.txt")))',
    '',
  ].join('\n')
}

function collectContractFiles()
{
  const dirs = [ path.join(repoRoot, 'scenarios', 'examples') ]
  const files = []

  for (const name of fs.readdirSync(path.join(repoRoot, 'scenarios')).sort())
  {
    const full = path.join(repoRoot, 'scenarios', name)

    if (name.endsWith('.scn'))
      files.push(full)
  }

  const walk = dir => {
    for (const name of fs.readdirSync(dir).sort())
    {
      const full = path.join(dir, name)

      if (fs.statSync(full).isDirectory())
        walk(full)
      else if (/\.(scn|state|frame|trace)$/.test(name))
        files.push(full)
    }
  }

  for (const dir of dirs)
    walk(dir)

  return files.sort()
}

function digestFiles(files)
{
  const out = []

  for (const file of files)
  {
    const hash = crypto.createHash('sha256')

    hash.update(fs.readFileSync(file))
    out.push(file + ':' + hash.digest('hex'))
  }

  return out
}

function checkExistingContracts()
{
  const files = collectContractFiles()

  check(files.length > 0, 'no canonical contract files found')

  const before = digestFiles(files)
  const res = spawnSync(process.execPath, [ contract, 'check', ...files ], {
    encoding: 'utf8',
  })

  if (res.error)
    fail('could not run trich-contract check: ' + res.error.message)
  check(res.status == 0,
    'trich-contract check failed status=' + res.status + ' stderr=' + res.stderr.trim())
  check(digestFiles(files).join('\n') == before.join('\n'),
    'canonical contract files changed during check')

  console.log('validator-check: PASS existing contracts (' + files.length + ' files unchanged)')
}

function main()
{
  expectValid('scenario-bare-save', scenarioText('(open "a.txt") (save)'), 'scenario')
  expectValid('scenario-explicit-save', scenarioText('(open "a.txt") (save "out/a.txt")'), 'scenario')

  expectInvalid('scenario-save-extra-arg',
    scenarioText('(open "a.txt") (save "a.txt" "b.txt")'), 'scenario', 'E_SCENARIO_EVENT')
  expectInvalid('scenario-save-too-many-args',
    scenarioText('(open "a.txt") (save "a.txt" "b.txt" "c.txt")'), 'scenario', 'E_SCENARIO_EVENT')
  expectInvalid('scenario-save-abs-path',
    scenarioText('(open "a.txt") (save "/tmp/a.txt")'), 'scenario', 'E_SCENARIO_PATH')
  expectInvalid('scenario-save-dotdot-path',
    scenarioText('(open "a.txt") (save "../a.txt")'), 'scenario', 'E_SCENARIO_PATH')
  expectInvalid('scenario-save-inner-dotdot-path',
    scenarioText('(open "a.txt") (save "out/../a.txt")'), 'scenario', 'E_SCENARIO_PATH')
  expectInvalid('scenario-save-nonstring-path',
    scenarioText('(open "a.txt") (save 5)'), 'scenario', 'E_SCENARIO_PATH')

  console.log('validator-check: PASS scenario save valid/invalid cases')

  expectValid('trace-bare-save', traceText('save'), 'trace')
  expectValid('trace-explicit-save', traceText('save "out/a.txt"'), 'trace')

  expectInvalid('trace-save-extra-arg',
    traceText('save "a.txt" "b.txt"'), 'trace', 'E_TRACE_INPUT')
  expectInvalid('trace-save-abs-path',
    traceText('save "/tmp/a.txt"'), 'trace', 'E_TRACE_INPUT')
  expectInvalid('trace-save-dotdot-path',
    traceText('save "../a.txt"'), 'trace', 'E_TRACE_INPUT')
  expectInvalid('trace-save-inner-dotdot-path',
    traceText('save "out/../a.txt"'), 'trace', 'E_TRACE_INPUT')
  expectInvalid('trace-save-nonstring-path',
    traceText('save 5'), 'trace', 'E_TRACE_INPUT')

  console.log('validator-check: PASS trace save valid/invalid cases')

  checkExistingContracts()
  console.log('validator-check: PASS all M6-T17 validation checks')
}

try
{
  main()
}
catch (err)
{
  console.error('validator-check: FAIL ' + (err && err.stack ? err.stack : err))
  process.exit(1)
}
