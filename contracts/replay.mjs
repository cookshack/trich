// Stub replay runner for scenario v0.
// Implements a small deterministic in-memory editor model sufficient for the
// example scenario and clear structured errors for unsupported operations.

import { atom, str, list } from './sexpr.mjs'

function headOf(node) {
  if (node && node.kind == 'list' && node.items.length > 0 && node.items[0].kind == 'atom')
    return node.items[0].value

  return null
}

function scalarNode(value) {
  if (value === null || value === undefined)
    return atom('nil')

  if (typeof value == 'number')
    return atom(String(value))

  if (typeof value == 'boolean')
    return atom(value ? '1' : '0')

  return str(String(value))
}

function effectNode(name, ...args) {
  return list([ atom('effect'), str(name), ...args.map(scalarNode) ])
}

function diffNode(key, oldValue, newValue) {
  if (oldValue === newValue)
    return null

  return list([ atom('diff'), str(key), scalarNode(oldValue), scalarNode(newValue) ])
}

function compactDiffs(diffs) {
  return diffs.filter(d => d !== null)
}

class ReplayError extends Error {
  constructor(code, message, node) {
    super(message)
    this.name = 'ReplayError'
    this.code = code
    this.node = node
  }
}

function parseScenario(root) {
  const name = root.items[1].value
  const fixtures = []
  let events = null
  let expect = null

  for (let i = 3; i < root.items.length; i++)
  {
    const rec = root.items[i]
    const head = headOf(rec)

    if (head == 'fixture')
      fixtures.push({ path: rec.items[2].value, content: rec.items[3].value })
    else if (head == 'events')
      events = rec.items.slice(1)
    else if (head == 'expect')
      expect = rec.items.slice(1)
  }

  return { name, fixtures, events: events || [], expect: expect || [] }
}

const KEY_COMMANDS = {
  'C-e': 'line end',
  'C-a': 'line start',
  'A->': 'buffer end',
  'M->': 'buffer end',
  'End': 'buffer end',
  'C-x C-s': 'save',
}

const SUPPORTED_COMMANDS = new Set([ 'line end', 'line start', 'buffer end', 'buffer start', 'save' ])

export function replayStub(root, file) {
  const scenario = parseScenario(root)
  const disk = new Map()
  const buffers = new Map()
  const steps = []
  const errors = []

  for (const fixture of scenario.fixtures)
    disk.set(fixture.path, fixture.content)

  let current = null
  let viewport = { cols: 80, rows: 24 }
  let seq = 0

  const requireBuffer = node => {
    if (current === null)
      throw new ReplayError('REPLAY_NO_BUFFER', 'event needs an open buffer; add (open "...") first', node)

    return current
  }

  const movePoint = (node, target) => {
    const name = requireBuffer(node)
    const buf = buffers.get(name)
    const old = buf.point

    buf.point = target

    return {
      effects: [ effectNode('move-point', name, old, target) ],
      diffs: compactDiffs([ diffNode('buffer.' + name + '.point', old, target) ]),
    }
  }

  const saveCurrent = (args, node) => {
    const name = requireBuffer(node)
    const buf = buffers.get(name)

    if (args.length > 1)
      throw new ReplayError('REPLAY_COMMAND_ARGS', 'save takes at most one path argument', node)

    const target = args.length == 1 ? args[0] : name

    if (typeof target != 'string')
      throw new ReplayError('REPLAY_COMMAND_ARGS', 'save path must be a string', node)

    const oldDisk = disk.has(target) ? disk.get(target) : null
    const oldModified = buf.modified

    disk.set(target, buf.text)
    buf.modified = 0

    return {
      effects: [ effectNode('save', target, name) ],
      diffs: compactDiffs([
        diffNode('file.' + target + '.text', oldDisk, buf.text),
        diffNode('buffer.' + name + '.modified', oldModified, 0),
      ]),
    }
  }

  const executeCommand = (name, args, node) => {
    if (SUPPORTED_COMMANDS.has(name) == false)
      throw new ReplayError('REPLAY_UNSUPPORTED_COMMAND', 'stub backend does not support command ' + JSON.stringify(name), node)

    if (name == 'save')
      return saveCurrent(args, node)

    if (args.length > 0)
      throw new ReplayError('REPLAY_COMMAND_ARGS', 'command ' + JSON.stringify(name) + ' takes no arguments in the stub backend', node)

    const bufName = requireBuffer(node)
    const buf = buffers.get(bufName)

    if (name == 'buffer end')
      return movePoint(node, buf.text.length)

    if (name == 'buffer start')
      return movePoint(node, 0)

    if (name == 'line start')
    {
      if (buf.point <= 0)
        return movePoint(node, 0)

      const prev = buf.text.lastIndexOf('\n', buf.point - 1)

      return movePoint(node, prev + 1)
    }

    if (name == 'line end')
    {
      const next = buf.text.indexOf('\n', buf.point)

      return movePoint(node, next == -1 ? buf.text.length : next)
    }

    throw new ReplayError('REPLAY_UNSUPPORTED_COMMAND', 'stub backend does not support command ' + JSON.stringify(name), node)
  }

  const openFile = (path, node) => {
    const oldCurrent = current
    const effects = []
    const diffs = []

    if (buffers.has(path) == false)
    {
      if (disk.has(path) == false)
        throw new ReplayError('REPLAY_OPEN_MISSING', 'open path ' + JSON.stringify(path) + ' has no fixture and is not on the stub disk', node)

      buffers.set(path, { text: disk.get(path), modified: 0, point: 0, mark: null })
      effects.push(effectNode('open-buffer', path))
      diffs.push(diffNode('buffer.' + path + '.exists', null, 1))
      diffs.push(diffNode('buffer.' + path + '.text', null, disk.get(path)))
      diffs.push(diffNode('buffer.' + path + '.modified', null, 0))
      diffs.push(diffNode('buffer.' + path + '.point', null, 0))
    }
    else
      effects.push(effectNode('switch-buffer', path))

    current = path
    diffs.push(diffNode('current-buffer', oldCurrent, path))

    return { effects, diffs: compactDiffs(diffs) }
  }

  const typeText = (text, node) => {
    const name = requireBuffer(node)
    const buf = buffers.get(name)
    const oldText = buf.text
    const oldPoint = buf.point
    const oldModified = buf.modified

    buf.text = oldText.slice(0, oldPoint) + text + oldText.slice(oldPoint)
    buf.point = oldPoint + text.length
    buf.modified = 1

    return {
      effects: [ effectNode('insert', name, oldPoint, text) ],
      diffs: compactDiffs([
        diffNode('buffer.' + name + '.text', oldText, buf.text),
        diffNode('buffer.' + name + '.point', oldPoint, buf.point),
        diffNode('buffer.' + name + '.modified', oldModified, buf.modified),
      ]),
    }
  }

  const resizeViewport = (cols, rows) => {
    const oldSize = viewport.cols + 'x' + viewport.rows
    const newSize = cols + 'x' + rows

    viewport = { cols, rows }

    return {
      effects: [ effectNode('resize', cols, rows) ],
      diffs: compactDiffs([ diffNode('viewport.size', oldSize, newSize) ]),
    }
  }

  const injectPayload = node => {
    const kindNode = node.items[1]
    const kind = kindNode.value

    if (kind == 'shell')
    {
      const id = node.items[2].value
      const text = node.items[3].value

      return { effects: [ effectNode('inject', 'shell', id, text) ], diffs: [] }
    }

    const id = node.items[2].value
    const method = node.items[3].value
    const json = node.items[4].value

    return { effects: [ effectNode('inject', 'lsp', id, method, json) ], diffs: [] }
  }

  try
  {
    for (const eventNode of scenario.events)
    {
      seq++

      const head = headOf(eventNode)

      let resolved = null
      let result = null

      if (head == 'open')
        resolved = 'open'
      else if (head == 'type')
        resolved = 'insert'
      else if (head == 'resize')
        resolved = 'resize'
      else if (head == 'inject')
        resolved = 'inject'
      else if (head == 'key')
      {
        const key = eventNode.items[1].value

        resolved = KEY_COMMANDS[key] || 'none'

        if (resolved == 'none')
          result = { effects: [ effectNode('unbound-key', key) ], diffs: [] }
      }
      else if (head == 'command')
      {
        resolved = eventNode.items[1].value

        if (resolved != 'save' && resolved != 'line end' && resolved != 'line start' && resolved != 'buffer end' && resolved != 'buffer start')
          throw new ReplayError('REPLAY_UNSUPPORTED_COMMAND', 'stub backend does not support command ' + JSON.stringify(resolved), eventNode)
      }
      else if (head == 'save')
      {
        resolved = 'save'

        // Event save is handled as a save command with an optional path.
        const args = eventNode.items.length == 3 ? [ eventNode.items[2].value ] : []

        result = saveCurrent(args, eventNode)
      }
      else
        throw new ReplayError('REPLAY_UNSUPPORTED_EVENT', 'stub backend does not support event ' + JSON.stringify(head), eventNode)

      if (result === null)
      {
        if (head == 'open')
          result = openFile(eventNode.items[1].value, eventNode)
        else if (head == 'type')
          result = typeText(eventNode.items[1].value, eventNode)
        else if (head == 'resize')
          result = resizeViewport(eventNode.items[1].value, eventNode.items[2].value)
        else if (head == 'inject')
          result = injectPayload(eventNode)
        else if (head == 'key')
        {
          const key = eventNode.items[1].value
          const command = KEY_COMMANDS[key] || 'none'

          if (command == 'none')
            result = { effects: [ effectNode('unbound-key', key) ], diffs: [] }
          else
            result = executeCommand(command, [], eventNode)
        }
        else if (head == 'command')
        {
          const name = eventNode.items[1].value
          const args = eventNode.items.slice(2).map(item => item.kind == 'string' ? item.value : Number(item.value))

          result = executeCommand(name, args, eventNode)
        }
      }

      const inputNode = list([ atom('input'), ...eventNode.items ])

      steps.push(list([
        atom('step'),
        list([ atom('seq'), atom(String(seq)) ]),
        inputNode,
        list([ atom('command'), str(resolved) ]),
        ...result.effects,
        ...result.diffs,
      ]))
    }
  }
  catch (e)
  {
    if (e instanceof ReplayError)
    {
      errors.push({
        file,
        line: e.node && e.node.line ? e.node.line : 1,
        col: e.node && e.node.col ? e.node.col : 1,
        code: e.code,
        message: e.message,
      })

      return { errors, trace: null, summary: null }
    }

    throw e
  }

  const expectRecord = node => {
    const head = headOf(node)

    if (head == 'buffer')
    {
      const name = node.items[1].value
      const pred = node.items[2]
      const kind = headOf(pred)

      if (buffers.has(name) == false)
      {
        errors.push({
          file,
          line: node.line,
          col: node.col,
          code: 'REPLAY_EXPECT_FAILED',
          message: 'buffer ' + JSON.stringify(name) + ' is not open',
        })
        return
      }

      const actual = buffers.get(name).text
      const expected = pred.items[1].value
      const ok = kind == 'equals' ? actual == expected : actual.includes(expected)

      if (ok == false)
      {
        errors.push({
          file,
          line: node.line,
          col: node.col,
          code: 'REPLAY_EXPECT_FAILED',
          message: 'buffer ' + JSON.stringify(name) + ' ' + kind + ' check failed: expected ' + JSON.stringify(expected) + ', got ' + JSON.stringify(actual),
        })
      }

      return
    }

    const path = node.items[1].value
    const pred = node.items[2]
    const kind = headOf(pred)

    if (disk.has(path) == false)
    {
      if (kind == 'exists')
        return

      errors.push({
        file,
        line: node.line,
        col: node.col,
        code: 'REPLAY_EXPECT_FAILED',
        message: 'file ' + JSON.stringify(path) + ' does not exist',
      })
      return
    }

    if (kind == 'exists')
      return

    const actual = disk.get(path)
    const expected = pred.items[1].value
    const ok = kind == 'equals' ? actual == expected : actual.includes(expected)

    if (ok == false)
    {
      errors.push({
        file,
        line: node.line,
        col: node.col,
        code: 'REPLAY_EXPECT_FAILED',
        message: 'file ' + JSON.stringify(path) + ' ' + kind + ' check failed: expected ' + JSON.stringify(expected) + ', got ' + JSON.stringify(actual),
      })
    }
  }

  for (const node of scenario.expect)
    expectRecord(node)

  if (errors.length > 0)
    return { errors, trace: null, summary: null }

  const trace = list([
    atom('trace'),
    list([ atom('version'), atom('0') ]),
    list([ atom('scenario'), str(scenario.name) ]),
    ...steps,
  ])

  return {
    errors: [],
    trace,
    summary: {
      scenario: scenario.name,
      backend: 'stub',
      events: scenario.events.length,
      expectations: scenario.expect.length,
    },
  }
}
