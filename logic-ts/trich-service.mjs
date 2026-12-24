#!/usr/bin/env qjs
// QuickJS entry point for the trich TS/JS slice backend (M2-T3).

import * as std from 'std'
import { writeOut, writeErr, strerror } from './lib/fs.mjs'
import { runScenario } from './lib/scenario.mjs'
import { runProtocol } from './lib/protocol.mjs'

function usageText(argv0) {
  return 'usage: ' + argv0 + ' run <scenario.scn> [--work DIR] [--state PATH] ' +
    '[--frame PATH] [--trace PATH]\n' +
    '       ' + argv0 + ' --protocol stdio [--work DIR]\n' +
    '       ' + argv0 + ' --help\n' +
    '\n' +
    'Runs a trich v0 event scenario headlessly. Fixture files are\n' +
    'written into --work (or a temporary workspace), events feed the\n' +
    'slice core, and canonical .state/.frame/.trace files are emitted.\n' +
    'Outputs default to ./<scenario-name>.{state,frame,trace}.\n' +
    '\n' +
    '--protocol stdio serves line-delimited JSON requests on stdin and\n' +
    'one JSON response per line on stdout until EOF. --work sets the\n' +
    'workspace root; without it a temporary workspace is removed on exit.\n'
}

function protocolMain(argv, argv0) {
  const args = argv.slice(1)

  if (args.length < 1) {
    writeErr('trich-slice: --protocol needs a transport\n')
    writeErr(usageText(argv0))
    return 2
  }
  if (args[0] != 'stdio') {
    writeErr('trich-slice: unknown protocol transport: ' + args[0] + '\n')
    writeErr(usageText(argv0))
    return 2
  }
  let workArg = null

  for (let i = 1; i < args.length; i++) {
    const a = args[i]

    if (a == '--work' && i + 1 < args.length)
      workArg = args[++i]
    else if (a[0] == '-') {
      writeErr('trich-slice: unknown or incomplete option: ' + a + '\n')
      writeErr(usageText(argv0))
      return 2
    }
    else {
      writeErr('trich-slice: unexpected argument: ' + a + '\n')
      return 2
    }
  }
  return runProtocol(workArg)
}

function main(argv) {
  const envArgv0 = std.getenv('TRICH_SLICE_TS_ARGV0')
  const argv0 = envArgv0 && envArgv0.length ? envArgv0 : (argv[0] || 'trich-service-ts')

  if (argv.length < 2) {
    writeErr(usageText(argv0))
    return 2
  }
  const first = argv[1]

  if (first == '--help' || first == '-h') {
    writeOut(usageText(argv0))
    return 0
  }
  if (first == '--protocol')
    return protocolMain(argv.slice(1), argv0)
  if (first != 'run') {
    writeErr('trich-slice: unknown command: ' + first + '\n')
    writeErr(usageText(argv0))
    return 2
  }
  const opt = {
    scenarioPath: null,
    workArg: null,
    stateArg: null,
    frameArg: null,
    traceArg: null,
    emitDefaults: 1,
  }
  let haveScenario = false

  for (let i = 2; i < argv.length; i++) {
    const a = argv[i]

    if (a == '--work' && i + 1 < argv.length)
      opt.workArg = argv[++i]
    else if (a == '--state' && i + 1 < argv.length)
      opt.stateArg = argv[++i]
    else if (a == '--frame' && i + 1 < argv.length)
      opt.frameArg = argv[++i]
    else if (a == '--trace' && i + 1 < argv.length)
      opt.traceArg = argv[++i]
    else if (a[0] == '-') {
      writeErr('trich-slice: unknown or incomplete option: ' + a + '\n')
      writeErr(usageText(argv0))
      return 2
    }
    else if (!haveScenario) {
      opt.scenarioPath = a
      haveScenario = true
    }
    else {
      writeErr('trich-slice: unexpected argument: ' + a + '\n')
      return 2
    }
  }
  if (!haveScenario) {
    writeErr('trich-slice: run needs a scenario file\n')
    writeErr(usageText(argv0))
    return 2
  }
  return runScenario(opt)
}

const code = main(scriptArgs)

std.exit(code)
