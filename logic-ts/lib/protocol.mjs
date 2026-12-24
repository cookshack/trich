// M2-T0 line-delimited JSON stdio protocol, mirroring protocol.c.

import * as std from 'std'
import { workInit, workCleanup, strerror, writeErr, writeOut } from './fs.mjs'
import { parseJsonText, jsonGet, jsonString } from './json.mjs'
import { sxList, sxAddAtom, sxAddString } from './sexpr.mjs'
import { SliceCore, applyEvent, eventFromNode } from './slice.mjs'
import { buildState, buildFrame, astToText } from './scenario.mjs'

function writeLine(line) {
  writeOut(line + '\n')
}

function sendOk() {
  writeLine('{"ok":true}')
}

function sendError(message) {
  writeLine('{"ok":false,"error":' + jsonString(message) + '}')
}

function sendState(core) {
  let stateText
  let frameText

  try {
    stateText = astToText(buildState(core))
    frameText = astToText(buildFrame(core))
  }
  catch (e) {
    sendError('cannot build canonical state')
    return
  }
  writeLine('{"ok":true,"state":' + jsonString(stateText) +
            ',"frame":' + jsonString(frameText) + '}')
}

function eventNodeFromJson(event) {
  if (event == null || event.kind != 'array')
    return { ok: false, error: 'event must be a JSON array' }
  if (event.items.length == 0)
    return { ok: false, error: 'event array is empty' }
  if (event.items[0].kind != 'string')
    return { ok: false, error: 'event array must start with a string name' }
  const node = sxList()
  const head = event.items[0].str

  sxAddAtom(node, head)
  for (let i = 1; i < event.items.length; i++) {
    const item = event.items[i]

    if (item.kind == 'string') {
      if (i == 1 && head == 'inject')
        sxAddAtom(node, item.str)
      else
        sxAddString(node, item.str)
    }
    else if (item.kind == 'number')
      sxAddAtom(node, item.raw)
    else
      return { ok: false, error: 'event arguments must be strings or numbers' }
  }
  return { ok: true, node: node }
}

function applyEventNode(core, node) {
  const parsed = eventFromNode(node)

  if (!parsed.ok) {
    sendError(parsed.error.length ? parsed.error : 'invalid event')
    return
  }
  const res = applyEvent(core, parsed.event)

  if (!res.ok)
    sendError(res.error.length ? res.error : 'event failed')
  else
    sendOk()
}

function handleRequest(core, req) {
  const op = jsonGet(req, 'op')

  if (op == null) {
    sendError('missing op')
    return
  }
  if (op.kind != 'string') {
    sendError('op must be a string')
    return
  }
  const name = op.str

  if (name == 'open') {
    const path = jsonGet(req, 'path')

    if (path == null || path.kind != 'string') {
      sendError('open needs a string path')
      return
    }
    const node = sxList()

    sxAddAtom(node, 'open')
    sxAddString(node, path.str)
    applyEventNode(core, node)
    return
  }
  if (name == 'apply') {
    const event = jsonGet(req, 'event')

    if (event == null) {
      sendError('apply needs event')
      return
    }
    const built = eventNodeFromJson(event)

    if (!built.ok) {
      sendError(built.error.length ? built.error : 'invalid event')
      return
    }
    applyEventNode(core, built.node)
    return
  }
  if (name == 'save') {
    const path = jsonGet(req, 'path')

    if (path != null && path.kind != 'string') {
      sendError('save path must be a string')
      return
    }
    const node = sxList()

    sxAddAtom(node, 'save')
    if (path != null)
      sxAddString(node, path.str)
    applyEventNode(core, node)
    return
  }
  if (name == 'state') {
    sendState(core)
    return
  }
  sendError('unknown op: ' + name)
}

function handleLine(core, line) {
  const parsed = parseJsonText(line)

  if (!parsed.ok) {
    sendError(parsed.error.length ? parsed.error : 'invalid json')
    return
  }
  if (parsed.val.kind != 'object') {
    sendError('request must be a JSON object')
    return
  }
  handleRequest(core, parsed.val)
}

export function runProtocol(workArg) {
  const w = workInit(workArg)

  if (!w.ok) {
    writeErr('trich-slice: cannot create temp workspace: ' + strerror(w.errno) + '\n')
    return 2
  }
  const core = new SliceCore(w.work)

  try {
    for (;;) {
      const line = std.in.getline()

      if (line == null)
        break
      let clean = line

      while (clean.length > 0 &&
             (clean[clean.length - 1] == '\n' || clean[clean.length - 1] == '\r'))
        clean = clean.slice(0, -1)
      handleLine(core, clean)
    }
  }
  finally {
    workCleanup(w.work, w.temp)
  }
  return 0
}
