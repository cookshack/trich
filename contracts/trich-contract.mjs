#!/usr/bin/env node
// Validator, formatter, and stub replay runner for trich text contracts.
// Standalone Node ESM; no dependencies outside stdlib.

import fs from 'node:fs'
import path from 'node:path'

import { parseSexpr, formatSexpr } from './sexpr.mjs'
import { validateText, detectFormat, FORMAT_BY_EXT, FORMATS } from './validate.mjs'
import { replayStub } from './replay.mjs'

const KNOWN_EXTS = Object.keys(FORMAT_BY_EXT)

function formatError(e) {
  return e.file + ':' + e.line + ':' + e.col + ': error[' + e.code + ']: ' + e.message
}

function usage() {
  return [
    'usage: trich-contract.mjs <command> [options] <paths...>',
    '',
    'commands:',
    '  validate [--format NAME] <paths...>   validate scenario/state/frame/trace files',
    '  fmt [--check|--write] [--format NAME] <paths...>',
    '                                         pretty-print; --check verifies canonical bytes',
    '  check <paths...>                      validate + verify canonical formatting',
    '  replay [--backend stub|oracle] [--trace PATH] <scenario.scn>',
    '                                         replay a scenario against the stub model',
    '  help                                  show this help',
    '',
    'formats (extension): scenario (.scn), state (.state), frame (.frame), trace (.trace)',
    'files ending in .bad or with an unknown extension need --format when named directly',
  ].join('\n')
}

function collectFiles(inputs) {
  const out = []

  for (const input of inputs)
  {
    let stat

    try
    {
      stat = fs.statSync(input)
    }
    catch (e)
    {
      out.push({ path: input, error: { file: input, line: 1, col: 1, code: 'E_IO', message: e.message } })
      continue
    }

    if (stat.isDirectory())
    {
      const entries = fs.readdirSync(input).sort()

      for (const entry of entries)
      {
        const full = path.join(input, entry)
        const st = fs.statSync(full)

        if (st.isDirectory())
          out.push(...collectFiles([ full ]))
        else if (KNOWN_EXTS.some(ext => full.endsWith(ext)))
          out.push({ path: full })
      }
    }
    else
      out.push({ path: input })
  }

  return out
}

function readFileEntry(entry) {
  if (entry.error)
    return { errors: [ entry.error ] }

  try
  {
    return { text: fs.readFileSync(entry.path, 'utf8'), path: entry.path }
  }
  catch (e)
  {
    return { errors: [ { file: entry.path, line: 1, col: 1, code: 'E_IO', message: e.message } ] }
  }
}

function resolveFormat(file, override) {
  if (override)
  {
    if (FORMATS.includes(override) == false)
      return { error: { file, line: 1, col: 1, code: 'E_CLI_USAGE', message: 'unknown --format ' + JSON.stringify(override) + '; expected one of ' + FORMATS.join(', ') } }

    return { format: override }
  }

  const format = detectFormat(file)

  if (!format)
    return { error: { file, line: 1, col: 1, code: 'E_FORMAT_UNKNOWN', message: 'cannot infer format from extension; use --format scenario|state|frame|trace' } }

  return { format }
}

function reportErrors(errors) {
  for (const e of errors)
    process.stderr.write(formatError(e) + '\n')
}

function validateOne(entry, formatOverride) {
  const file = entry.path
  const read = readFileEntry(entry)

  if (read.errors)
    return { file, errors: read.errors, text: null, format: null }

  const resolved = resolveFormat(file, formatOverride)

  if (resolved.error)
    return { file, errors: [ resolved.error ], text: read.text, format: null }

  const errors = validateText(read.text, resolved.format, file)

  return { file, errors, text: read.text, format: resolved.format }
}

function runValidate(args) {
  let formatOverride = null
  const inputs = []

  for (let i = 0; i < args.length; i++)
  {
    if (args[i] == '--format')
    {
      formatOverride = args[++i]
      continue
    }

    inputs.push(args[i])
  }

  if (inputs.length == 0)
  {
    process.stderr.write('error[E_CLI_USAGE]: validate needs at least one path\n' + usage() + '\n')
    return 2
  }

  const files = collectFiles(inputs)

  let failed = false

  for (const entry of files)
  {
    const result = validateOne(entry, formatOverride)

    if (result.errors.length > 0)
    {
      failed = true
      reportErrors(result.errors)
    }
    else
      process.stdout.write('ok ' + result.file + ' (' + result.format + ')\n')
  }

  return failed ? 1 : 0
}

function formatOne(result) {
  if (result.errors.length > 0)
    return { errors: result.errors }

  let forms

  try
  {
    forms = parseSexpr(result.text)
  }
  catch (e)
  {
    return { errors: [ { file: result.file, line: e.line || 1, col: e.col || 1, code: e.code || 'E_PARSE', message: e.message } ] }
  }

  return { formatted: formatSexpr(forms[0]) }
}

function runFmt(args) {
  let formatOverride = null
  let mode = 'stdout'
  const inputs = []

  for (let i = 0; i < args.length; i++)
  {
    if (args[i] == '--format')
    {
      formatOverride = args[++i]
      continue
    }

    if (args[i] == '--check')
    {
      mode = 'check'
      continue
    }

    if (args[i] == '--write')
    {
      mode = 'write'
      continue
    }

    inputs.push(args[i])
  }

  if (inputs.length == 0)
  {
    process.stderr.write('error[E_CLI_USAGE]: fmt needs at least one path\n' + usage() + '\n')
    return 2
  }

  const files = collectFiles(inputs)

  if (mode == 'stdout' && files.length != 1)
  {
    process.stderr.write('error[E_CLI_USAGE]: fmt to stdout needs exactly one file; use --write or --check for multiple files\n')
    return 2
  }

  let failed = false

  for (const entry of files)
  {
    const result = validateOne(entry, formatOverride)

    if (result.errors.length > 0)
    {
      failed = true
      reportErrors(result.errors)
      continue
    }

    const formatted = formatOne(result)

    if (formatted.errors)
    {
      failed = true
      reportErrors(formatted.errors)
      continue
    }

    if (mode == 'stdout')
      process.stdout.write(formatted.formatted)
    else if (mode == 'check')
    {
      if (formatted.formatted != result.text)
      {
        failed = true
        reportErrors([ {
          file: result.file,
          line: 1,
          col: 1,
          code: 'E_FMT_NOT_CANONICAL',
          message: 'file is not canonically formatted; run fmt --write ' + result.file,
        } ])
      }
      else
        process.stdout.write('canonical ' + result.file + '\n')
    }
    else
    {
      if (formatted.formatted != result.text)
      {
        fs.writeFileSync(result.file, formatted.formatted)
        process.stdout.write('formatted ' + result.file + '\n')
      }
      else
        process.stdout.write('unchanged ' + result.file + '\n')
    }
  }

  return failed ? 1 : 0
}

function runCheck(args) {
  const inputs = args.filter(a => a != '--format')
  const formatIndex = args.indexOf('--format')
  const formatOverride = formatIndex >= 0 ? args[formatIndex + 1] : null
  const paths = formatIndex >= 0 ? args.filter((a, i) => i != formatIndex && i != formatIndex + 1) : inputs

  if (paths.length == 0)
  {
    process.stderr.write('error[E_CLI_USAGE]: check needs at least one path\n' + usage() + '\n')
    return 2
  }

  const files = collectFiles(paths)

  let failed = false

  for (const entry of files)
  {
    const result = validateOne(entry, formatOverride)

    if (result.errors.length > 0)
    {
      failed = true
      reportErrors(result.errors)
      continue
    }

    const formatted = formatOne(result)

    if (formatted.errors)
    {
      failed = true
      reportErrors(formatted.errors)
      continue
    }

    if (formatted.formatted != result.text)
    {
      failed = true
      reportErrors([ {
        file: result.file,
        line: 1,
        col: 1,
        code: 'E_FMT_NOT_CANONICAL',
        message: 'file is not canonically formatted; run fmt --write ' + result.file,
      } ])
      continue
    }

    process.stdout.write('ok ' + result.file + ' (' + result.format + ')\n')
  }

  return failed ? 1 : 0
}

function runReplay(args) {
  let backend = 'stub'
  let tracePath = null
  let formatOverride = null
  const inputs = []

  for (let i = 0; i < args.length; i++)
  {
    if (args[i] == '--backend')
    {
      backend = args[++i]
      continue
    }

    if (args[i] == '--trace')
    {
      tracePath = args[++i]
      continue
    }

    if (args[i] == '--format')
    {
      formatOverride = args[++i]
      continue
    }

    inputs.push(args[i])
  }

  if (inputs.length != 1)
  {
    process.stderr.write('error[E_CLI_USAGE]: replay needs exactly one scenario file\n' + usage() + '\n')
    return 2
  }

  if (backend != 'stub' && backend != 'oracle')
  {
    process.stderr.write('error[E_CLI_USAGE]: unknown --backend ' + JSON.stringify(backend) + '; expected stub or oracle\n')
    return 2
  }

  const file = inputs[0]
  const result = validateOne({ path: file }, formatOverride || 'scenario')

  if (result.errors.length > 0)
  {
    reportErrors(result.errors)
    return 1
  }

  if (result.format != 'scenario')
  {
    reportErrors([ { file, line: 1, col: 1, code: 'E_CLI_USAGE', message: 'replay needs a scenario (.scn)' } ])
    return 2
  }

  if (backend == 'oracle')
  {
    reportErrors([ {
      file,
      line: 1,
      col: 1,
      code: 'REPLAY_BACKEND_UNAVAILABLE',
      message: 'oracle backend is not installed in this worktree (M0-T1); use --backend stub or wait for the oracle driver',
    } ])
    return 1
  }

  const root = parseSexpr(result.text)[0]
  const replay = replayStub(root, file)

  if (replay.errors.length > 0)
  {
    reportErrors(replay.errors)
    return 1
  }

  const traceText = formatSexpr(replay.trace)

  if (tracePath)
  {
    if (tracePath == '-')
      process.stdout.write(traceText)
    else
    {
      fs.mkdirSync(path.dirname(tracePath), { recursive: true })
      fs.writeFileSync(tracePath, traceText)
    }
  }

  if (tracePath != '-')
  {
    const s = replay.summary

    process.stdout.write('replay: PASS backend=' + s.backend + ' scenario=' + JSON.stringify(s.scenario) + ' events=' + s.events + ' expectations=' + s.expectations + '\n')
  }

  return 0
}

function main(argv) {
  const command = argv[0]

  if (!command || command == 'help' || command == '--help' || command == '-h')
  {
    process.stdout.write(usage() + '\n')
    return command ? 0 : 2
  }

  if (command == 'validate')
    return runValidate(argv.slice(1))

  if (command == 'fmt')
    return runFmt(argv.slice(1))

  if (command == 'check')
    return runCheck(argv.slice(1))

  if (command == 'replay')
    return runReplay(argv.slice(1))

  process.stderr.write('error[E_CLI_USAGE]: unknown command ' + JSON.stringify(command) + '\n' + usage() + '\n')
  return 2
}

process.exit(main(process.argv.slice(2)))
