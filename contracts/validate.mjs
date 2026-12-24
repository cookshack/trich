// Schema validation for trich text contracts v0.

import { parseSexpr, ParseError } from './sexpr.mjs'

export const FORMATS = [ 'scenario', 'state', 'frame', 'trace' ]

export const FORMAT_BY_EXT = {
  '.scn': 'scenario',
  '.state': 'state',
  '.frame': 'frame',
  '.trace': 'trace',
}

export const SUPPORTED_VERSIONS = {
  scenario: [ 0 ],
  state: [ 0 ],
  frame: [ 0 ],
  trace: [ 0 ],
}

const REL_PATH_BAD_SEGMENT = /(^|\/)\.\.(\/|$)/
const NAME_RE = /^[A-Za-z0-9._-]+$/
const KEY_SEQ_RE = /^\S+( \S+)*$/
const ENV_KEY_RE = /^[A-Z_][A-Z0-9_]*$/
const OPTION_KEY_RE = /^[A-Za-z0-9._-]+$/
const STYLE_CODE_RE = /^[0-9a-z]$/
const FLAG_SET = new Set([ 'bold', 'italic', 'underline', 'reverse', 'dim' ])
const LAYOUT_KINDS = new Set([ 'pane', 'status', 'prompt', 'overlay' ])
const PROMPT_KINDS = new Set([ 'minibuffer', 'yn', 'ask', 'search', 'overlay' ])
const SENSITIVE_KEY_RE = /(secret|token|password|passwd|credential|api[-_]?key|private[-_]?key|authorization)/i
const HOME_PATH_RE = /(?:^|[^A-Za-z0-9_])\/(?:home|Users)\/[^/\s"']+/
const SECRET_VALUE_RES = [
  /\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{10,}\b/,
  /\bsk-[A-Za-z0-9_-]{8,}\b/,
  /-----BEGIN [A-Z ]*PRIVATE KEY-----/,
  /\bBearer\s+[A-Za-z0-9._~+\/-]{12,}\b/i,
  /\bAKIA[0-9A-Z]{16}\b/,
  /\bxox[baprs]-[A-Za-z0-9-]{10,}\b/,
]

const INT_RE = /^(0|-?[1-9][0-9]*)$/

export function detectFormat(path) {
  for (const ext of Object.keys(FORMAT_BY_EXT))
    if (path.endsWith(ext))
      return FORMAT_BY_EXT[ext]

  return null
}

function headOf(node) {
  if (node && node.kind == 'list' && node.items.length > 0 && node.items[0].kind == 'atom')
    return node.items[0].value

  return null
}

function intOf(node) {
  if (node && node.kind == 'atom' && INT_RE.test(node.value) == false)
    return null

  if (node.kind != 'atom')
    return null

  const n = Number(node.value)

  return Number.isSafeInteger(n) ? n : null
}

function isBoolNode(node) {
  return node && node.kind == 'atom' && (node.value == '0' || node.value == '1')
}

function scalarEqual(a, b) {
  return a.kind == b.kind && a.value == b.value
}

function isScalar(node) {
  return node && (node.kind == 'atom' || node.kind == 'string')
}

function codepointLength(value) {
  return [ ...value ].length
}

function validateVersion(node, format, errors, file, expectedAt) {
  if (!node || node.kind != 'list' || headOf(node) != 'version')
  {
    errors.push({
      file,
      line: node ? node.line : 1,
      col: node ? node.col : 1,
      code: 'E_VERSION',
      message: 'expected (version 0) at ' + expectedAt,
    })
    return
  }

  if (node.items.length != 2 || node.items[1].kind != 'atom' || INT_RE.test(node.items[1].value) == false)
  {
    errors.push({
      file,
      line: node.line,
      col: node.col,
      code: 'E_VERSION',
      message: 'version must be an integer, e.g. (version 0)',
    })
    return
  }

  const v = Number(node.items[1].value)
  const supported = SUPPORTED_VERSIONS[format] || []

  if (supported.includes(v) == false)
  {
    errors.push({
      file,
      line: node.line,
      col: node.col,
      code: 'E_VERSION',
      message: 'unsupported ' + format + ' version ' + v + '; supported: ' + supported.join(', '),
    })
  }
}

export function validateText(text, format, file) {
  const errors = []

  let forms

  try
  {
    forms = parseSexpr(text)
  }
  catch (e)
  {
    if (e instanceof ParseError)
    {
      errors.push({ file, line: e.line, col: e.col, code: e.code, message: e.message })
      return errors
    }

    throw e
  }

  if (forms.length == 0)
  {
    errors.push({ file, line: 1, col: 1, code: 'E_PARSE_EMPTY', message: 'empty document' })
    return errors
  }

  if (forms.length > 1)
  {
    const extra = forms[1]

    errors.push({
      file,
      line: extra.line,
      col: extra.col,
      code: 'E_PARSE_TOPLEVEL',
      message: 'expected one top-level form, found ' + forms.length,
    })
  }

  const root = forms[0]
  const ctx = { file, errors }
  const expectedHead = format

  if (root.kind != 'list' || headOf(root) != expectedHead)
  {
    errors.push({
      file,
      line: root.line,
      col: root.col,
      code: 'E_FORMAT_ROOT',
      message: 'expected (' + expectedHead + ' ...) root, got ' + (headOf(root) || root.kind),
    })
    return errors
  }

  if (format == 'scenario')
    validateScenario(root, ctx)
  else if (format == 'state')
    validateState(root, ctx)
  else if (format == 'frame')
    validateFrame(root, ctx)
  else if (format == 'trace')
    validateTrace(root, ctx)

  scanRedaction(root, ctx)

  errors.sort((a, b) => a.line - b.line || a.col - b.col || a.code.localeCompare(b.code))

  return errors
}

function pushError(ctx, node, code, message) {
  ctx.errors.push({
    file: ctx.file,
    line: node && node.line ? node.line : 1,
    col: node && node.col ? node.col : 1,
    code,
    message,
  })
}

function requireString(ctx, node, code, label) {
  if (!node || node.kind != 'string')
  {
    pushError(ctx, node, code, label + ' must be a string')
    return null
  }

  return node
}

function requireInt(ctx, node, code, label, opts = {}) {
  if (!node || node.kind != 'atom' || INT_RE.test(node.value) == false)
  {
    pushError(ctx, node, code, label + ' must be an integer')
    return null
  }

  const n = Number(node.value)

  if (Number.isSafeInteger(n) == false)
  {
    pushError(ctx, node, code, label + ' is out of range')
    return null
  }

  if (opts.min !== undefined && n < opts.min)
  {
    pushError(ctx, node, code, label + ' must be >= ' + opts.min + ', got ' + n)
    return null
  }

  if (opts.max !== undefined && n > opts.max)
  {
    pushError(ctx, node, code, label + ' must be <= ' + opts.max + ', got ' + n)
    return null
  }

  return n
}

function validateRelPath(ctx, node, code, label) {
  const s = requireString(ctx, node, code, label)

  if (!s)
    return null

  const v = s.value

  if (v === '' || v.startsWith('/') || /^[A-Za-z]:[\\/]/.test(v) || v.includes('\0') || REL_PATH_BAD_SEGMENT.test(v))
  {
    pushError(ctx, node, code, label + ' must be a relative path without .., got ' + JSON.stringify(v))
    return null
  }

  return s
}

function checkRedactedKey(ctx, keyNode, keyText, valueNode, valueText) {
  if (SENSITIVE_KEY_RE.test(keyText) && valueText != 'REDACTED')
    pushError(ctx, valueNode, 'E_REDACTION_KEY', 'sensitive key ' + JSON.stringify(keyText) + ' must have value "REDACTED"')
}

function scanRedaction(root, ctx) {
  const seen = new Set()

  const visit = node => {
    if (!node || seen.has(node))
      return

    seen.add(node)

    if (node.kind == 'string')
    {
      const v = node.value

      if (HOME_PATH_RE.test(v))
        pushError(ctx, node, 'E_REDACTION_PATH', 'home path must be normalized to $HOME/...')

      for (const re of SECRET_VALUE_RES)
      {
        if (re.test(v))
        {
          pushError(ctx, node, 'E_REDACTION_SECRET', 'possible secret value in contract text; use REDACTED')
          break
        }
      }

      return
    }

    if (node.kind == 'list')
      for (const item of node.items)
        visit(item)
  }

  visit(root)
}

// Shared field-shape helper: record has `start` scalar/field items followed by
// fields expected in exact canonical order. Returns array of field argument
// arrays or null if the shape is wrong.
function checkFields(ctx, record, start, expected, code, label) {
  const actual = record.items.slice(start)

  if (actual.length != expected.length)
  {
    pushError(ctx, record, code, label + ': expected fields [' + expected.join(', ') + '], got ' + actual.length + ' field(s)')
    return null
  }

  const out = []

  for (let i = 0; i < expected.length; i++)
  {
    const field = actual[i]

    if (!field || field.kind != 'list' || headOf(field) != expected[i])
    {
      pushError(ctx, field || record, code, label + ': expected field (' + expected[i] + ' ...) at position ' + (i + 1) + ', got (' + (headOf(field) || (field && field.kind)) + ' ...)')
      return null
    }

    out.push(field)
  }

  return out
}

function fieldArgs(ctx, field, arity, code, label) {
  if (field.items.length != arity + 1)
  {
    pushError(ctx, field, code, label + ': expected ' + arity + ' value(s), got ' + (field.items.length - 1))
    return null
  }

  return field.items.slice(1)
}

// ---------------------------------------------------------------------------
// Scenario

function validateKeySequence(ctx, node, code, label) {
  const s = requireString(ctx, node, code, label)

  if (!s)
    return

  if (s.value === '' || KEY_SEQ_RE.test(s.value) == false)
    pushError(ctx, node, code, label + ' must be space-separated non-empty key tokens, got ' + JSON.stringify(s.value))
}

function validateCommandArgs(ctx, node, start, code, label) {
  for (let i = start; i < node.items.length; i++)
  {
    if (isScalar(node.items[i]) == false)
      pushError(ctx, node.items[i], code, label + ' arguments must be strings or integers')
  }
}

function validateInjection(ctx, node, kindNodeIndex, code, label) {
  const kindNode = node.items[kindNodeIndex]

  if (!kindNode || kindNode.kind != 'atom')
  {
    pushError(ctx, kindNode || node, code, label + ' kind must be atom shell or lsp')
    return
  }

  const kind = kindNode.value

  if (kind == 'shell')
  {
    if (node.items.length != kindNodeIndex + 3)
    {
      pushError(ctx, node, code, label + ' shell form is (shell "<id>" "<text>")')
      return
    }

    const id = requireString(ctx, node.items[kindNodeIndex + 1], code, label + ' session id')

    if (id && id.value === '')
      pushError(ctx, node.items[kindNodeIndex + 1], code, label + ' session id must not be empty')

    requireString(ctx, node.items[kindNodeIndex + 2], code, label + ' shell output')
    return
  }

  if (kind == 'lsp')
  {
    if (node.items.length != kindNodeIndex + 4)
    {
      pushError(ctx, node, code, label + ' lsp form is (lsp "<id>" "<method>" "<json>")')
      return
    }

    const id = requireString(ctx, node.items[kindNodeIndex + 1], code, label + ' server id')

    if (id && id.value === '')
      pushError(ctx, node.items[kindNodeIndex + 1], code, label + ' server id must not be empty')

    const method = requireString(ctx, node.items[kindNodeIndex + 2], code, label + ' lsp method')

    if (method && method.value === '')
      pushError(ctx, node.items[kindNodeIndex + 2], code, label + ' lsp method must not be empty')

    const json = requireString(ctx, node.items[kindNodeIndex + 3], code, label + ' lsp payload JSON')

    if (json)
    {
      try
      {
        JSON.parse(json.value)
      }
      catch (e)
      {
        pushError(ctx, json, code, label + ' lsp payload is not valid JSON: ' + e.message)
      }
    }

    return
  }

  pushError(ctx, kindNode, code, label + ' kind must be shell or lsp, got ' + JSON.stringify(kind))
}

function validateScenarioEvent(ctx, node) {
  if (node.kind != 'list')
  {
    pushError(ctx, node, 'E_SCENARIO_EVENT', 'event must be a list')
    return
  }

  const head = headOf(node)

  if (head == 'key')
  {
    if (node.items.length != 2)
    {
      pushError(ctx, node, 'E_SCENARIO_EVENT', 'key form is (key "<seq>")')
      return
    }

    validateKeySequence(ctx, node.items[1], 'E_SCENARIO_KEY', 'key sequence')
    return
  }

  if (head == 'command')
  {
    if (node.items.length < 2)
    {
      pushError(ctx, node, 'E_SCENARIO_EVENT', 'command form is (command "<name>" [args...])')
      return
    }

    const name = requireString(ctx, node.items[1], 'E_SCENARIO_COMMAND', 'command name')

    if (name && name.value === '')
      pushError(ctx, node.items[1], 'E_SCENARIO_COMMAND', 'command name must not be empty')

    validateCommandArgs(ctx, node, 2, 'E_SCENARIO_COMMAND', 'command')
    return
  }

  if (head == 'type')
  {
    if (node.items.length != 2)
    {
      pushError(ctx, node, 'E_SCENARIO_EVENT', 'type form is (type "<text>")')
      return
    }

    requireString(ctx, node.items[1], 'E_SCENARIO_EVENT', 'type text')
    return
  }

  if (head == 'open')
  {
    if (node.items.length != 2)
    {
      pushError(ctx, node, 'E_SCENARIO_EVENT', 'open form is (open "<path>")')
      return
    }

    validateRelPath(ctx, node.items[1], 'E_SCENARIO_PATH', 'open path')
    return
  }

  if (head == 'save')
  {
    if (node.items.length != 1 && node.items.length != 2)
    {
      pushError(ctx, node, 'E_SCENARIO_EVENT', 'save form is (save ["<path>"])')
      return
    }

    if (node.items.length == 2)
      validateRelPath(ctx, node.items[1], 'E_SCENARIO_PATH', 'save path')

    return
  }

  if (head == 'resize')
  {
    if (node.items.length != 3)
    {
      pushError(ctx, node, 'E_SCENARIO_EVENT', 'resize form is (resize <cols> <rows>)')
      return
    }

    requireInt(ctx, node.items[1], 'E_SCENARIO_EVENT', 'resize cols', { min: 1 })
    requireInt(ctx, node.items[2], 'E_SCENARIO_EVENT', 'resize rows', { min: 1 })
    return
  }

  if (head == 'inject')
  {
    validateInjection(ctx, node, 1, 'E_SCENARIO_EVENT', 'inject')
    return
  }

  pushError(ctx, node, 'E_SCENARIO_EVENT', 'unknown event ' + JSON.stringify(head))
}

function validatePredicate(ctx, node, allowExists, code, label) {
  if (!node || node.kind != 'list' || node.items.length < 1 || node.items[0].kind != 'atom')
  {
    pushError(ctx, node, code, label + ' predicate must be a list, e.g. (contains "text")')
    return
  }

  const pred = node.items[0].value

  if (allowExists && pred == 'exists')
  {
    if (node.items.length != 1)
      pushError(ctx, node, code, label + ' (exists) takes no arguments')

    return
  }

  if (pred != 'contains' && pred != 'equals')
  {
    pushError(ctx, node, code, label + ' predicate must be contains' + (allowExists ? ', equals, or exists' : ' or equals') + ', got ' + JSON.stringify(pred))
    return
  }

  if (node.items.length != 2)
  {
    pushError(ctx, node, code, label + ' (' + pred + ' ...) takes one string')
    return
  }

  requireString(ctx, node.items[1], code, label + ' ' + pred + ' text')
}

function validateScenarioExpectation(ctx, node) {
  if (node.kind != 'list')
  {
    pushError(ctx, node, 'E_SCENARIO_EXPECT', 'expectation must be a list')
    return
  }

  const head = headOf(node)

  if (head == 'buffer')
  {
    if (node.items.length != 3)
    {
      pushError(ctx, node, 'E_SCENARIO_EXPECT', 'buffer expectation is (buffer "<name>" (contains|equals "<text>"))')
      return
    }

    const name = requireString(ctx, node.items[1], 'E_SCENARIO_EXPECT', 'buffer name')

    if (name && name.value === '')
      pushError(ctx, node.items[1], 'E_SCENARIO_EXPECT', 'buffer name must not be empty')

    validatePredicate(ctx, node.items[2], false, 'E_SCENARIO_EXPECT', 'buffer')
    return
  }

  if (head == 'file')
  {
    if (node.items.length != 3)
    {
      pushError(ctx, node, 'E_SCENARIO_EXPECT', 'file expectation is (file "<path>" (exists|contains|equals ...))')
      return
    }

    validateRelPath(ctx, node.items[1], 'E_SCENARIO_PATH', 'expect file path')
    validatePredicate(ctx, node.items[2], true, 'E_SCENARIO_EXPECT', 'file')
    return
  }

  pushError(ctx, node, 'E_SCENARIO_EXPECT', 'unknown expectation ' + JSON.stringify(head))
}

function validateScenario(root, ctx) {
  const items = root.items

  if (items.length < 2 || items[1].kind != 'string')
  {
    pushError(ctx, root, 'E_SCENARIO_SCHEMA', 'scenario must start with (scenario "<name>" (version 0) ...)')
    return
  }

  const name = items[1].value

  if (NAME_RE.test(name) == false)
    pushError(ctx, items[1], 'E_SCENARIO_NAME', 'scenario name must match ' + NAME_RE + ', got ' + JSON.stringify(name))

  if (items.length < 3 || headOf(items[2]) != 'version')
  {
    pushError(ctx, items[2] || root, 'E_SCENARIO_ORDER', 'expected (version 0) immediately after scenario name')
  }
  else
    validateVersion(items[2], 'scenario', ctx.errors, ctx.file, 'after scenario name')

  const phaseFor = { description: 1, env: 2, fixture: 3, events: 4, expect: 5 }
  const seen = { description: 0, events: 0, expect: 0 }
  const fixturePaths = new Map()

  let lastPhase = 0

  for (let i = 3; i < items.length; i++)
  {
    const rec = items[i]
    const head = headOf(rec)

    if (head == 'version')
    {
      pushError(ctx, rec, 'E_SCENARIO_ORDER', 'duplicate or misplaced version record')
      continue
    }

    if (head == null || phaseFor[head] === undefined)
    {
      pushError(ctx, rec, 'E_SCENARIO_SCHEMA', 'unknown scenario record ' + JSON.stringify(head))
      continue
    }

    const phase = phaseFor[head]

    if (phase < lastPhase)
    {
      pushError(ctx, rec, 'E_SCENARIO_ORDER', 'record ' + head + ' is out of canonical order (version, description, env, fixture, events, expect)')
    }
    else if (phase == lastPhase && head != 'env' && head != 'fixture')
    {
      pushError(ctx, rec, 'E_SCENARIO_ORDER', 'duplicate or misplaced ' + head + ' record')
    }

    lastPhase = Math.max(lastPhase, phase)

    if (head == 'description')
    {
      seen.description++

      if (rec.items.length != 2)
      {
        pushError(ctx, rec, 'E_SCENARIO_SCHEMA', 'description form is (description "<text>")')
        continue
      }

      requireString(ctx, rec.items[1], 'E_SCENARIO_SCHEMA', 'description text')
      continue
    }

    if (head == 'env')
    {
      if (rec.items.length != 3)
      {
        pushError(ctx, rec, 'E_SCENARIO_SCHEMA', 'env form is (env "<NAME>" "<VALUE>")')
        continue
      }

      const key = requireString(ctx, rec.items[1], 'E_SCENARIO_ENV', 'env name')
      const value = requireString(ctx, rec.items[2], 'E_SCENARIO_ENV', 'env value')

      if (key && ENV_KEY_RE.test(key.value) == false)
        pushError(ctx, key, 'E_SCENARIO_ENV', 'env name must match ' + ENV_KEY_RE + ', got ' + JSON.stringify(key.value))

      if (key && value)
        checkRedactedKey(ctx, key, key.value, value, value.value)

      continue
    }

    if (head == 'fixture')
    {
      if (rec.items.length != 4)
      {
        pushError(ctx, rec, 'E_SCENARIO_SCHEMA', 'fixture form is (fixture file "<path>" "<content>")')
        continue
      }

      if (rec.items[1].kind != 'atom' || rec.items[1].value != 'file')
      {
        pushError(ctx, rec.items[1], 'E_SCENARIO_FIXTURE', 'fixture kind must be file')
        continue
      }

      const path = validateRelPath(ctx, rec.items[2], 'E_SCENARIO_FIXTURE', 'fixture path')

      requireString(ctx, rec.items[3], 'E_SCENARIO_FIXTURE', 'fixture content')

      if (path)
      {
        if (fixturePaths.has(path.value))
          pushError(ctx, rec.items[2], 'E_SCENARIO_FIXTURE', 'duplicate fixture path ' + JSON.stringify(path.value))
        else
          fixturePaths.set(path.value, rec.items[2])
      }

      continue
    }

    if (head == 'events')
    {
      seen.events++

      if (rec.items.length < 2)
      {
        pushError(ctx, rec, 'E_SCENARIO_SCHEMA', 'events must contain at least one event')
        continue
      }

      for (let j = 1; j < rec.items.length; j++)
        validateScenarioEvent(ctx, rec.items[j])

      continue
    }

    if (head == 'expect')
    {
      seen.expect++

      if (rec.items.length < 2)
      {
        pushError(ctx, rec, 'E_SCENARIO_SCHEMA', 'expect must contain at least one expectation')
        continue
      }

      for (let j = 1; j < rec.items.length; j++)
        validateScenarioExpectation(ctx, rec.items[j])
    }
  }

  if (seen.events == 0)
    pushError(ctx, root, 'E_SCENARIO_SCHEMA', 'missing events section')

  if (seen.expect == 0)
    pushError(ctx, root, 'E_SCENARIO_SCHEMA', 'missing expect section')
}

// ---------------------------------------------------------------------------
// State

function checkActive(ctx, node, label, activeState) {
  if (node.value != '1')
    return

  activeState.count++

  if (activeState.count > 1)
    pushError(ctx, node, 'E_STATE_ACTIVE', 'at most one ' + label + ' may be active')
}

function validateState(root, ctx) {
  const items = root.items

  if (items.length < 2 || headOf(items[1]) != 'version')
    pushError(ctx, items[1] || root, 'E_STATE_ORDER', 'expected (version 0) immediately after state')
  else
    validateVersion(items[1], 'state', ctx.errors, ctx.file, 'after state')

  const phaseFor = { buffer: 1, tab: 2, pane: 3, prompt: 4, option: 5 }
  const lastKey = { buffer: null, tab: null, pane: null, prompt: null, option: null }
  const bufferNames = new Set()
  const bufferIds = new Set()
  const tabIds = new Set()
  const paneIds = new Set()
  const promptIds = new Set()
  const optionKeys = new Set()
  const paneRefs = []
  const seenActive = {
    tab: { count: 0 },
    pane: { count: 0 },
    prompt: { count: 0 },
  }

  let lastPhase = 0
  let recordCount = 0

  for (let i = 2; i < items.length; i++)
  {
    const rec = items[i]
    const head = headOf(rec)

    if (head == 'version')
    {
      pushError(ctx, rec, 'E_STATE_ORDER', 'duplicate or misplaced version record')
      continue
    }

    if (head == null || phaseFor[head] === undefined)
    {
      pushError(ctx, rec, 'E_STATE_SCHEMA', 'unknown state record ' + JSON.stringify(head))
      continue
    }

    const phase = phaseFor[head]

    if (phase < lastPhase)
      pushError(ctx, rec, 'E_STATE_ORDER', 'record ' + head + ' is out of canonical order (version, buffer, tab, pane, prompt, option)')

    lastPhase = Math.max(lastPhase, phase)
    recordCount++

    if (head == 'buffer')
    {
      const fields = checkFields(ctx, rec, 2, [ 'id', 'mode', 'modified', 'text' ], 'E_STATE_FIELD', 'buffer')

      if (rec.items.length < 2 || rec.items[1].kind != 'string' || rec.items[1].value === '')
      {
        pushError(ctx, rec.items[1] || rec, 'E_STATE_SCHEMA', 'buffer name must be a non-empty string')
        continue
      }

      const name = rec.items[1].value

      if (lastKey.buffer !== null && name <= lastKey.buffer)
        pushError(ctx, rec.items[1], 'E_STATE_ORDER', 'buffers must be sorted by name ascending without duplicates; ' + JSON.stringify(name) + ' after ' + JSON.stringify(lastKey.buffer))

      lastKey.buffer = name

      if (bufferNames.has(name))
        pushError(ctx, rec.items[1], 'E_STATE_DUPLICATE', 'duplicate buffer ' + JSON.stringify(name))
      bufferNames.add(name)

      if (!fields)
        continue

      const idArgs = fieldArgs(ctx, fields[0], 1, 'E_STATE_FIELD', 'buffer id')
      const modeArgs = fieldArgs(ctx, fields[1], 1, 'E_STATE_FIELD', 'buffer mode')
      const modifiedArgs = fieldArgs(ctx, fields[2], 1, 'E_STATE_FIELD', 'buffer modified')
      const textArgs = fieldArgs(ctx, fields[3], 1, 'E_STATE_FIELD', 'buffer text')

      if (idArgs)
      {
        const id = requireInt(ctx, idArgs[0], 'E_STATE_FIELD', 'buffer id', { min: 1 })

        if (id !== null)
        {
          if (bufferIds.has(id))
            pushError(ctx, idArgs[0], 'E_STATE_DUPLICATE', 'duplicate buffer id ' + id)
          bufferIds.add(id)
        }
      }

      if (modeArgs)
      {
        const mode = requireString(ctx, modeArgs[0], 'E_STATE_FIELD', 'buffer mode')

        if (mode && mode.value === '')
          pushError(ctx, modeArgs[0], 'E_STATE_FIELD', 'buffer mode must not be empty')
      }

      if (modifiedArgs && isBoolNode(modifiedArgs[0]) == false)
        pushError(ctx, modifiedArgs[0], 'E_STATE_FIELD', 'buffer modified must be 0 or 1')

      if (textArgs)
        requireString(ctx, textArgs[0], 'E_STATE_FIELD', 'buffer text')

      continue
    }

    if (head == 'tab')
    {
      const fields = checkFields(ctx, rec, 1, [ 'id', 'active' ], 'E_STATE_FIELD', 'tab')

      if (!fields)
        continue

      const idArgs = fieldArgs(ctx, fields[0], 1, 'E_STATE_FIELD', 'tab id')
      const activeArgs = fieldArgs(ctx, fields[1], 1, 'E_STATE_FIELD', 'tab active')

      if (idArgs)
      {
        const id = requireInt(ctx, idArgs[0], 'E_STATE_FIELD', 'tab id', { min: 1 })

        if (id !== null)
        {
          if (lastKey.tab !== null && id <= lastKey.tab)
            pushError(ctx, idArgs[0], 'E_STATE_ORDER', 'tabs must be sorted by id ascending without duplicates')

          lastKey.tab = id

          if (tabIds.has(id))
            pushError(ctx, idArgs[0], 'E_STATE_DUPLICATE', 'duplicate tab id ' + id)
          tabIds.add(id)
        }
      }

      if (activeArgs)
      {
        if (isBoolNode(activeArgs[0]) == false)
          pushError(ctx, activeArgs[0], 'E_STATE_FIELD', 'tab active must be 0 or 1')
        else
          checkActive(ctx, activeArgs[0], 'tab', seenActive.tab)
      }

      continue
    }

    if (head == 'pane')
    {
      const fields = checkFields(ctx, rec, 1, [ 'id', 'tab', 'buffer', 'active', 'point', 'mark', 'scroll', 'rect' ], 'E_STATE_FIELD', 'pane')

      if (!fields)
        continue

      const idArgs = fieldArgs(ctx, fields[0], 1, 'E_STATE_FIELD', 'pane id')
      const tabArgs = fieldArgs(ctx, fields[1], 1, 'E_STATE_FIELD', 'pane tab')
      const bufferArgs = fieldArgs(ctx, fields[2], 1, 'E_STATE_FIELD', 'pane buffer')
      const activeArgs = fieldArgs(ctx, fields[3], 1, 'E_STATE_FIELD', 'pane active')
      const pointArgs = fieldArgs(ctx, fields[4], 1, 'E_STATE_FIELD', 'pane point')
      const markArgs = fieldArgs(ctx, fields[5], 1, 'E_STATE_FIELD', 'pane mark')
      const scrollArgs = fieldArgs(ctx, fields[6], 1, 'E_STATE_FIELD', 'pane scroll')

      let paneRef = null

      if (idArgs)
      {
        const id = requireInt(ctx, idArgs[0], 'E_STATE_FIELD', 'pane id', { min: 1 })

        if (id !== null)
        {
          if (lastKey.pane !== null && id <= lastKey.pane)
            pushError(ctx, idArgs[0], 'E_STATE_ORDER', 'panes must be sorted by id ascending without duplicates')

          lastKey.pane = id

          if (paneIds.has(id))
            pushError(ctx, idArgs[0], 'E_STATE_DUPLICATE', 'duplicate pane id ' + id)
          paneIds.add(id)
        }
      }

      if (tabArgs)
      {
        const tabId = requireInt(ctx, tabArgs[0], 'E_STATE_FIELD', 'pane tab id', { min: 1 })

        if (tabId !== null)
          paneRef = { node: tabArgs[0], kind: 'tab', id: tabId }
      }

      if (bufferArgs)
      {
        const b = bufferArgs[0]

        if (b.kind == 'string' && b.value !== '')
        {
          if (paneRef == null)
            paneRef = { node: b, kind: 'buffer', name: b.value }
          else
            paneRef.bufferName = b.value
        }
        else if (b.kind == 'atom' && b.value == 'none')
        {
          // ok
        }
        else
          pushError(ctx, b, 'E_STATE_FIELD', 'pane buffer must be a non-empty string or none')

        if (b.kind == 'string' && b.value !== '' && paneRef)
          paneRef.bufferNode = paneRef.bufferNode || b
      }

      if (paneRef)
      {
        if (paneRef.kind == 'buffer')
        {
          // buffer came from tab field; normalize
          paneRef.bufferName = paneRef.name
          paneRef.bufferNode = paneRef.node
        }

        paneRefs.push(paneRef)
      }

      if (activeArgs)
      {
        if (isBoolNode(activeArgs[0]) == false)
          pushError(ctx, activeArgs[0], 'E_STATE_FIELD', 'pane active must be 0 or 1')
        else
          checkActive(ctx, activeArgs[0], 'pane', seenActive.pane)
      }

      if (pointArgs)
        requireInt(ctx, pointArgs[0], 'E_STATE_FIELD', 'pane point', { min: 0 })

      if (markArgs)
      {
        const m = markArgs[0]

        if (m.kind == 'atom' && m.value == 'nil')
        {
          // ok
        }
        else
          requireInt(ctx, m, 'E_STATE_FIELD', 'pane mark', { min: 0 })
      }

      if (scrollArgs)
        requireInt(ctx, scrollArgs[0], 'E_STATE_FIELD', 'pane scroll', { min: 0 })

      validateRect(ctx, fields[7], 'E_STATE_FIELD', null, null)

      continue
    }

    if (head == 'prompt')
    {
      const fields = checkFields(ctx, rec, 1, [ 'id', 'kind', 'text', 'active' ], 'E_STATE_FIELD', 'prompt')

      if (!fields)
        continue

      const idArgs = fieldArgs(ctx, fields[0], 1, 'E_STATE_FIELD', 'prompt id')
      const kindArgs = fieldArgs(ctx, fields[1], 1, 'E_STATE_FIELD', 'prompt kind')
      const textArgs = fieldArgs(ctx, fields[2], 1, 'E_STATE_FIELD', 'prompt text')
      const activeArgs = fieldArgs(ctx, fields[3], 1, 'E_STATE_FIELD', 'prompt active')

      if (idArgs)
      {
        const id = requireInt(ctx, idArgs[0], 'E_STATE_FIELD', 'prompt id', { min: 1 })

        if (id !== null)
        {
          if (lastKey.prompt !== null && id <= lastKey.prompt)
            pushError(ctx, idArgs[0], 'E_STATE_ORDER', 'prompts must be sorted by id ascending without duplicates')

          lastKey.prompt = id

          if (promptIds.has(id))
            pushError(ctx, idArgs[0], 'E_STATE_DUPLICATE', 'duplicate prompt id ' + id)
          promptIds.add(id)
        }
      }

      if (kindArgs)
      {
        const kind = requireString(ctx, kindArgs[0], 'E_STATE_FIELD', 'prompt kind')

        if (kind && PROMPT_KINDS.has(kind.value) == false)
          pushError(ctx, kindArgs[0], 'E_STATE_FIELD', 'prompt kind must be one of ' + [ ...PROMPT_KINDS ].join(', '))
      }

      if (textArgs)
        requireString(ctx, textArgs[0], 'E_STATE_FIELD', 'prompt text')

      if (activeArgs)
      {
        if (isBoolNode(activeArgs[0]) == false)
          pushError(ctx, activeArgs[0], 'E_STATE_FIELD', 'prompt active must be 0 or 1')
        else
          checkActive(ctx, activeArgs[0], 'prompt', seenActive.prompt)
      }

      continue
    }

    if (head == 'option')
    {
      if (rec.items.length != 3)
      {
        pushError(ctx, rec, 'E_STATE_SCHEMA', 'option form is (option "<key>" "<value>")')
        continue
      }

      const key = requireString(ctx, rec.items[1], 'E_STATE_OPTION', 'option key')
      const value = requireString(ctx, rec.items[2], 'E_STATE_OPTION', 'option value')

      if (key)
      {
        if (OPTION_KEY_RE.test(key.value) == false)
          pushError(ctx, rec.items[1], 'E_STATE_OPTION', 'option key must match ' + OPTION_KEY_RE)

        if (lastKey.option !== null && key.value <= lastKey.option)
          pushError(ctx, rec.items[1], 'E_STATE_ORDER', 'options must be sorted by key ascending without duplicates')

        lastKey.option = key.value

        if (optionKeys.has(key.value))
          pushError(ctx, rec.items[1], 'E_STATE_DUPLICATE', 'duplicate option ' + JSON.stringify(key.value))
        optionKeys.add(key.value)

        if (value)
          checkRedactedKey(ctx, key, key.value, value, value.value)
      }
    }
  }

  if (recordCount == 0)
    pushError(ctx, root, 'E_STATE_EMPTY', 'state snapshot has no records')

  for (const ref of paneRefs)
  {
    if (ref.kind == 'tab')
    {
      if (tabIds.has(ref.id) == false)
        pushError(ctx, ref.node, 'E_STATE_REF', 'pane references missing tab id ' + ref.id)

      if (ref.bufferName !== undefined && bufferNames.has(ref.bufferName) == false)
        pushError(ctx, ref.bufferNode, 'E_STATE_REF', 'pane references missing buffer ' + JSON.stringify(ref.bufferName))
    }
    else if (ref.kind == 'buffer' && bufferNames.has(ref.name) == false)
      pushError(ctx, ref.node, 'E_STATE_REF', 'pane references missing buffer ' + JSON.stringify(ref.name))
  }
}

// Rect helper shared by state and frame. cols/rows may be null when unknown.
function validateRect(ctx, node, code, cols, rows) {
  if (!node || node.kind != 'list' || headOf(node) != 'rect')
  {
    pushError(ctx, node, code, 'rect must be (rect <x> <y> <w> <h>)')
    return null
  }

  if (node.items.length != 5)
  {
    pushError(ctx, node, code, 'rect form is (rect <x> <y> <w> <h>)')
    return null
  }

  const x = requireInt(ctx, node.items[1], code, 'rect x', { min: 0 })
  const y = requireInt(ctx, node.items[2], code, 'rect y', { min: 0 })
  const w = requireInt(ctx, node.items[3], code, 'rect w', { min: 1 })
  const h = requireInt(ctx, node.items[4], code, 'rect h', { min: 1 })

  if (x === null || y === null || w === null || h === null)
    return null

  if (cols !== null && cols !== undefined && x + w > cols)
    pushError(ctx, node, code, 'rect x+w=' + (x + w) + ' exceeds width ' + cols)

  if (rows !== null && rows !== undefined && y + h > rows)
    pushError(ctx, node, code, 'rect y+h=' + (y + h) + ' exceeds height ' + rows)

  return { x, y, w, h, node }
}

// ---------------------------------------------------------------------------
// Frame

function validateFrame(root, ctx) {
  const items = root.items

  if (items.length < 2 || headOf(items[1]) != 'version')
    pushError(ctx, items[1] || root, 'E_FRAME_ORDER', 'expected (version 0) immediately after frame')
  else
    validateVersion(items[1], 'frame', ctx.errors, ctx.file, 'after frame')

  const phaseFor = {
    'frame-id': 1,
    size: 2,
    cursor: 3,
    scroll: 4,
    style: 5,
    layout: 6,
    widget: 7,
    hit: 8,
    row: 9,
  }
  const requiredSingle = [ 'frame-id', 'size', 'cursor', 'scroll' ]
  const seenSingle = new Set()
  const styleCodes = new Set()
  const lastStyle = { code: null }
  const lastLayout = { key: null }
  const layoutKeys = new Set()
  const widgetIds = new Map()
  const lastWidgetId = { id: null }
  const hitIds = new Set()
  const lastHitId = { id: null }

  let lastPhase = 0
  let cols = null
  let rows = null
  let styleCount = 0
  let layoutCount = 0
  let rowCount = 0
  let nextRowY = 0

  for (let i = 2; i < items.length; i++)
  {
    const rec = items[i]
    const head = headOf(rec)

    if (head == 'version')
    {
      pushError(ctx, rec, 'E_FRAME_ORDER', 'duplicate or misplaced version record')
      continue
    }

    if (head == null || phaseFor[head] === undefined)
    {
      pushError(ctx, rec, 'E_FRAME_SCHEMA', 'unknown frame record ' + JSON.stringify(head))
      continue
    }

    const phase = phaseFor[head]

    if (phase < lastPhase)
    {
      pushError(ctx, rec, 'E_FRAME_ORDER', 'record ' + head + ' is out of canonical order')
      continue
    }

    if (phase == lastPhase && (head == 'frame-id' || head == 'size' || head == 'cursor' || head == 'scroll'))
    {
      pushError(ctx, rec, 'E_FRAME_ORDER', 'duplicate ' + head + ' record')
      continue
    }

    lastPhase = Math.max(lastPhase, phase)

    if (head == 'frame-id')
    {
      if (rec.items.length != 2)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'frame-id form is (frame-id <int>)')
        continue
      }

      requireInt(ctx, rec.items[1], 'E_FRAME_FIELD', 'frame-id', { min: 0 })
      seenSingle.add(head)
      continue
    }

    if (head == 'size')
    {
      if (rec.items.length != 3)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'size form is (size <cols> <rows>)')
        continue
      }

      cols = requireInt(ctx, rec.items[1], 'E_FRAME_FIELD', 'size cols', { min: 1 })
      rows = requireInt(ctx, rec.items[2], 'E_FRAME_FIELD', 'size rows', { min: 1 })
      seenSingle.add(head)
      continue
    }

    if (head == 'cursor')
    {
      if (rec.items.length != 3)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'cursor form is (cursor <x> <y>)')
        continue
      }

      const x = requireInt(ctx, rec.items[1], 'E_FRAME_FIELD', 'cursor x', { min: 0 })
      const y = requireInt(ctx, rec.items[2], 'E_FRAME_FIELD', 'cursor y', { min: 0 })

      if (cols !== null && x !== null && x >= cols)
        pushError(ctx, rec.items[1], 'E_FRAME_FIELD', 'cursor x ' + x + ' must be < width ' + cols)

      if (rows !== null && y !== null && y >= rows)
        pushError(ctx, rec.items[2], 'E_FRAME_FIELD', 'cursor y ' + y + ' must be < height ' + rows)

      seenSingle.add(head)
      continue
    }

    if (head == 'scroll')
    {
      if (rec.items.length != 3)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'scroll form is (scroll <top> <left>)')
        continue
      }

      requireInt(ctx, rec.items[1], 'E_FRAME_FIELD', 'scroll top', { min: 0 })
      requireInt(ctx, rec.items[2], 'E_FRAME_FIELD', 'scroll left', { min: 0 })
      seenSingle.add(head)
      continue
    }

    if (head == 'style')
    {
      styleCount++

      if (rec.items.length != 6)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'style form is (style <code> "<name>" "<fg>" "<bg>" "<flags>")')
        continue
      }

      const codeNode = rec.items[1]

      if (codeNode.kind != 'atom' || STYLE_CODE_RE.test(codeNode.value) == false)
      {
        pushError(ctx, codeNode, 'E_FRAME_STYLE', 'style code must be one char [0-9a-z]')
        continue
      }

      const code = codeNode.value

      if (lastStyle.code !== null && code <= lastStyle.code)
        pushError(ctx, codeNode, 'E_FRAME_ORDER', 'styles must be sorted by code ascending without duplicates')

      lastStyle.code = code

      if (styleCodes.has(code))
        pushError(ctx, codeNode, 'E_FRAME_DUPLICATE', 'duplicate style code ' + JSON.stringify(code))
      styleCodes.add(code)

      const name = requireString(ctx, rec.items[2], 'E_FRAME_STYLE', 'style name')
      const fg = requireString(ctx, rec.items[3], 'E_FRAME_STYLE', 'style fg')
      const bg = requireString(ctx, rec.items[4], 'E_FRAME_STYLE', 'style bg')
      const flags = requireString(ctx, rec.items[5], 'E_FRAME_STYLE', 'style flags')

      if (name && name.value === '')
        pushError(ctx, rec.items[2], 'E_FRAME_STYLE', 'style name must not be empty')

      if (fg && fg.value === '')
        pushError(ctx, rec.items[3], 'E_FRAME_STYLE', 'style fg must not be empty')

      if (bg && bg.value === '')
        pushError(ctx, rec.items[4], 'E_FRAME_STYLE', 'style bg must not be empty')

      if (flags && flags.value != '-')
      {
        const tokens = flags.value.split(',')

        for (const token of tokens)
        {
          if (FLAG_SET.has(token) == false)
            pushError(ctx, rec.items[5], 'E_FRAME_STYLE', 'unknown style flag ' + JSON.stringify(token))
        }
      }

      continue
    }

    if (head == 'layout')
    {
      layoutCount++

      if (rec.items.length != 4)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'layout form is (layout <kind> <id> (rect x y w h))')
        continue
      }

      const kindNode = rec.items[1]

      if (kindNode.kind != 'atom' || LAYOUT_KINDS.has(kindNode.value) == false)
      {
        pushError(ctx, kindNode, 'E_FRAME_LAYOUT', 'layout kind must be one of ' + [ ...LAYOUT_KINDS ].join(', '))
        continue
      }

      const id = requireInt(ctx, rec.items[2], 'E_FRAME_LAYOUT', 'layout id', { min: 0 })
      const key = kindNode.value + ':' + (id === null ? '?' : String(id).padStart(6, '0'))

      if (lastLayout.key !== null && key <= lastLayout.key)
        pushError(ctx, rec, 'E_FRAME_ORDER', 'layout records must be sorted by kind then id ascending without duplicates')

      lastLayout.key = key

      if (layoutKeys.has(key))
        pushError(ctx, rec, 'E_FRAME_DUPLICATE', 'duplicate layout region ' + kindNode.value + ' ' + id)
      layoutKeys.add(key)

      validateRect(ctx, rec.items[3], 'E_FRAME_RECT', cols, rows)
      continue
    }

    if (head == 'widget')
    {
      if (rec.items.length != 4)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'widget form is (widget <id> "<kind>" (rect x y w h))')
        continue
      }

      const id = requireInt(ctx, rec.items[1], 'E_FRAME_FIELD', 'widget id', { min: 1 })

      if (id !== null)
      {
        if (lastWidgetId.id !== null && id <= lastWidgetId.id)
          pushError(ctx, rec.items[1], 'E_FRAME_ORDER', 'widgets must be sorted by id ascending without duplicates')

        lastWidgetId.id = id

        if (widgetIds.has(id))
          pushError(ctx, rec.items[1], 'E_FRAME_DUPLICATE', 'duplicate widget id ' + id)
      }

      const kind = requireString(ctx, rec.items[2], 'E_FRAME_FIELD', 'widget kind')

      if (kind && kind.value === '')
        pushError(ctx, rec.items[2], 'E_FRAME_FIELD', 'widget kind must not be empty')

      const rect = validateRect(ctx, rec.items[3], 'E_FRAME_RECT', cols, rows)

      if (id !== null && rect)
        widgetIds.set(id, rect)

      continue
    }

    if (head == 'hit')
    {
      if (rec.items.length != 6)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'hit form is (hit <id> (rect x y w h) <widget-id> "<action>" "<target>")')
        continue
      }

      const id = requireInt(ctx, rec.items[1], 'E_FRAME_FIELD', 'hit id', { min: 1 })

      if (id !== null)
      {
        if (lastHitId.id !== null && id <= lastHitId.id)
          pushError(ctx, rec.items[1], 'E_FRAME_ORDER', 'hits must be sorted by id ascending without duplicates')

        lastHitId.id = id

        if (hitIds.has(id))
          pushError(ctx, rec.items[1], 'E_FRAME_DUPLICATE', 'duplicate hit id ' + id)
        hitIds.add(id)
      }

      const rect = validateRect(ctx, rec.items[2], 'E_FRAME_RECT', cols, rows)
      const widgetId = requireInt(ctx, rec.items[3], 'E_FRAME_FIELD', 'hit widget id', { min: 1 })
      const action = requireString(ctx, rec.items[4], 'E_FRAME_FIELD', 'hit action')

      if (action && action.value === '')
        pushError(ctx, rec.items[4], 'E_FRAME_FIELD', 'hit action must not be empty')

      requireString(ctx, rec.items[5], 'E_FRAME_FIELD', 'hit target')

      if (widgetId !== null)
      {
        const widget = widgetIds.get(widgetId)

        if (!widget)
          pushError(ctx, rec.items[3], 'E_FRAME_REF', 'hit references missing widget id ' + widgetId)
        else if (rect)
        {
          if (rect.x < widget.x || rect.y < widget.y || rect.x + rect.w > widget.x + widget.w || rect.y + rect.h > widget.y + widget.h)
            pushError(ctx, rec.items[2], 'E_FRAME_HIT_BOUNDS', 'hit rect must be inside widget ' + widgetId + ' rect')
        }
      }

      continue
    }

    if (head == 'row')
    {
      if (rec.items.length != 4)
      {
        pushError(ctx, rec, 'E_FRAME_SCHEMA', 'row form is (row <y> "<text>" "<attrs>")')
        continue
      }

      const y = requireInt(ctx, rec.items[1], 'E_FRAME_FIELD', 'row y', { min: 0 })

      if (y !== null)
      {
        if (y != nextRowY)
          pushError(ctx, rec.items[1], 'E_FRAME_ORDER', 'rows must cover y=0..height-1 in ascending order; expected ' + nextRowY + ', got ' + y)
        nextRowY = y + 1
      }

      const text = requireString(ctx, rec.items[2], 'E_FRAME_FIELD', 'row text')
      const attrs = requireString(ctx, rec.items[3], 'E_FRAME_FIELD', 'row attrs')

      if (text && cols !== null)
      {
        const len = codepointLength(text.value)

        if (len != cols)
          pushError(ctx, rec.items[2], 'E_FRAME_ROW_WIDTH', 'row text has ' + len + ' code points, expected width ' + cols)
      }

      if (attrs && cols !== null)
      {
        const chars = [ ...attrs.value ]

        if (chars.length != cols)
          pushError(ctx, rec.items[3], 'E_FRAME_ROW_WIDTH', 'row attrs has ' + chars.length + ' cells, expected width ' + cols)

        for (let c = 0; c < chars.length; c++)
        {
          if (styleCodes.has(chars[c]) == false)
          {
            pushError(ctx, rec.items[3], 'E_FRAME_STYLE_REF', 'row ' + (y === null ? '?' : y) + ' col ' + c + ' uses undefined style ' + JSON.stringify(chars[c]))
            break
          }
        }
      }

      rowCount++
      continue
    }
  }

  for (const name of requiredSingle)
  {
    if (seenSingle.has(name) == false)
      pushError(ctx, root, 'E_FRAME_MISSING', 'missing required frame record ' + name)
  }

  if (styleCount == 0)
    pushError(ctx, root, 'E_FRAME_MISSING', 'missing style records (at least style 0 default is required)')

  if (styleCodes.has('0') == false)
    pushError(ctx, root, 'E_FRAME_MISSING', 'style 0 (default) must be defined')

  if (layoutCount == 0)
    pushError(ctx, root, 'E_FRAME_MISSING', 'missing layout records (at least one layout region is required)')

  if (rows !== null && rowCount != rows)
    pushError(ctx, root, 'E_FRAME_ROWS', 'expected ' + rows + ' row records, got ' + rowCount)
}

// ---------------------------------------------------------------------------
// Trace

function validateTraceInput(ctx, node) {
  if (!node || node.kind != 'list' || node.items.length < 2 || node.items[0].kind != 'atom' || node.items[0].value != 'input')
  {
    pushError(ctx, node, 'E_TRACE_INPUT', 'trace input form is (input <kind> ...)')
    return
  }

  const kindNode = node.items[1]

  if (kindNode.kind != 'atom')
  {
    pushError(ctx, kindNode, 'E_TRACE_INPUT', 'input kind must be an atom')
    return
  }

  const kind = kindNode.value
  const rest = node.items.length - 2

  if (kind == 'key')
  {
    if (rest != 1)
    {
      pushError(ctx, node, 'E_TRACE_INPUT', 'input key form is (input key "<seq>")')
      return
    }

    validateKeySequence(ctx, node.items[2], 'E_TRACE_INPUT', 'input key')
    return
  }

  if (kind == 'command')
  {
    if (rest < 1)
    {
      pushError(ctx, node, 'E_TRACE_INPUT', 'input command form is (input command "<name>" [args...])')
      return
    }

    const name = requireString(ctx, node.items[2], 'E_TRACE_INPUT', 'input command name')

    if (name && name.value === '')
      pushError(ctx, node.items[2], 'E_TRACE_INPUT', 'input command name must not be empty')

    validateCommandArgs(ctx, node, 3, 'E_TRACE_INPUT', 'input command')
    return
  }

  if (kind == 'type')
  {
    if (rest != 1)
    {
      pushError(ctx, node, 'E_TRACE_INPUT', 'input type form is (input type "<text>")')
      return
    }

    requireString(ctx, node.items[2], 'E_TRACE_INPUT', 'input type text')
    return
  }

  if (kind == 'open')
  {
    if (rest != 1)
    {
      pushError(ctx, node, 'E_TRACE_INPUT', 'input open form is (input open "<path>")')
      return
    }

    validateRelPath(ctx, node.items[2], 'E_TRACE_INPUT', 'input open path')
    return
  }

  if (kind == 'save')
  {
    if (rest != 0 && rest != 1)
    {
      pushError(ctx, node, 'E_TRACE_INPUT', 'input save form is (input save ["<path>"])')
      return
    }

    if (rest == 1)
      validateRelPath(ctx, node.items[2], 'E_TRACE_INPUT', 'input save path')

    return
  }

  if (kind == 'resize')
  {
    if (rest != 2)
    {
      pushError(ctx, node, 'E_TRACE_INPUT', 'input resize form is (input resize <cols> <rows>)')
      return
    }

    requireInt(ctx, node.items[2], 'E_TRACE_INPUT', 'input resize cols', { min: 1 })
    requireInt(ctx, node.items[3], 'E_TRACE_INPUT', 'input resize rows', { min: 1 })
    return
  }

  if (kind == 'inject')
  {
    validateInjection(ctx, node, 2, 'E_TRACE_INPUT', 'input inject')
    return
  }

  pushError(ctx, kindNode, 'E_TRACE_INPUT', 'unknown trace input kind ' + JSON.stringify(kind))
}

function validateScalarArg(ctx, node, code, label) {
  if (isScalar(node) == false)
  {
    pushError(ctx, node, code, label + ' must be a string, integer atom, or atom like nil')
    return false
  }

  if (node.kind == 'atom' && INT_RE.test(node.value) == false && /^[A-Za-z0-9._:-]+$/.test(node.value) == false)
  {
    pushError(ctx, node, code, label + ' atom contains unsupported characters; quote it or use nil/none')
    return false
  }

  return true
}

function validateTrace(root, ctx) {
  const items = root.items

  if (items.length < 2 || headOf(items[1]) != 'version')
    pushError(ctx, items[1] || root, 'E_TRACE_ORDER', 'expected (version 0) immediately after trace')
  else
    validateVersion(items[1], 'trace', ctx.errors, ctx.file, 'after trace')

  if (items.length < 3 || headOf(items[2]) != 'scenario')
  {
    pushError(ctx, items[2] || root, 'E_TRACE_ORDER', 'expected (scenario "<name>") after version')
  }
  else
  {
    const rec = items[2]

    if (rec.items.length != 2 || rec.items[1].kind != 'string' || NAME_RE.test(rec.items[1].value) == false)
      pushError(ctx, rec, 'E_TRACE_SCHEMA', 'scenario form is (scenario "<name>") with name matching ' + NAME_RE)
  }

  let stepCount = 0

  for (let i = 3; i < items.length; i++)
  {
    const rec = items[i]
    const head = headOf(rec)

    if (head == 'version' || head == 'scenario')
    {
      pushError(ctx, rec, 'E_TRACE_ORDER', 'duplicate or misplaced ' + head + ' record')
      continue
    }

    if (head != 'step')
    {
      pushError(ctx, rec, 'E_TRACE_SCHEMA', 'expected (step ...), got ' + JSON.stringify(head))
      continue
    }

    stepCount++
    validateTraceStep(ctx, rec, stepCount)
  }

  if (stepCount == 0)
    pushError(ctx, root, 'E_TRACE_EMPTY', 'trace has no steps')
}

function validateTraceStep(ctx, rec, expectedSeq) {
  const children = rec.items.slice(1)

  if (children.length < 3)
  {
    pushError(ctx, rec, 'E_TRACE_STEP', 'step form is (step (seq N) (input ...) (command "...") (effect ...)* (diff ...)*)')
    return
  }

  if (headOf(children[0]) != 'seq')
    pushError(ctx, children[0], 'E_TRACE_STEP', 'step must start with (seq N)')
  else
  {
    const seq = children[0]

    if (seq.items.length != 2)
      pushError(ctx, seq, 'E_TRACE_STEP', 'seq form is (seq <int>)')
    else
    {
      const n = requireInt(ctx, seq.items[1], 'E_TRACE_SEQ', 'step seq', { min: 1 })

      if (n !== null && n != expectedSeq)
        pushError(ctx, seq.items[1], 'E_TRACE_SEQ', 'step seq must be ' + expectedSeq + ' (contiguous from 1), got ' + n)
    }
  }

  if (headOf(children[1]) != 'input')
    pushError(ctx, children[1], 'E_TRACE_STEP', 'second step field must be (input ...)')
  else
    validateTraceInput(ctx, children[1])

  if (headOf(children[2]) != 'command')
    pushError(ctx, children[2], 'E_TRACE_STEP', 'third step field must be (command "<resolved>")')
  else
  {
    const cmd = children[2]

    if (cmd.items.length != 2)
      pushError(ctx, cmd, 'E_TRACE_STEP', 'command form is (command "<name>")')
    else
    {
      const name = requireString(ctx, cmd.items[1], 'E_TRACE_STEP', 'resolved command')

      if (name && name.value === '')
        pushError(ctx, cmd.items[1], 'E_TRACE_STEP', 'resolved command must not be empty')
    }
  }

  let effectCount = 0
  let diffCount = 0
  let sawDiff = false

  for (let i = 3; i < children.length; i++)
  {
    const child = children[i]
    const head = headOf(child)

    if (head == 'effect')
    {
      if (sawDiff)
      {
        pushError(ctx, child, 'E_TRACE_STEP', 'effects must precede diffs in a step')
        continue
      }

      effectCount++

      if (child.items.length < 2)
      {
        pushError(ctx, child, 'E_TRACE_STEP', 'effect form is (effect "<name>" [args...])')
        continue
      }

      const name = requireString(ctx, child.items[1], 'E_TRACE_STEP', 'effect name')

      if (name && name.value === '')
        pushError(ctx, child.items[1], 'E_TRACE_STEP', 'effect name must not be empty')

      for (let j = 2; j < child.items.length; j++)
        validateScalarArg(ctx, child.items[j], 'E_TRACE_EFFECT', 'effect arg')

      continue
    }

    if (head == 'diff')
    {
      sawDiff = true
      diffCount++

      if (child.items.length != 4)
      {
        pushError(ctx, child, 'E_TRACE_STEP', 'diff form is (diff "<key>" <old> <new>)')
        continue
      }

      const key = requireString(ctx, child.items[1], 'E_TRACE_DIFF', 'diff key')

      if (key && (key.value === '' || /\s/.test(key.value)))
        pushError(ctx, child.items[1], 'E_TRACE_DIFF', 'diff key must be non-empty without whitespace')

      const oldOk = validateScalarArg(ctx, child.items[2], 'E_TRACE_DIFF', 'diff old')
      const newOk = validateScalarArg(ctx, child.items[3], 'E_TRACE_DIFF', 'diff new')

      if (oldOk && newOk && scalarEqual(child.items[2], child.items[3]))
        pushError(ctx, child, 'E_TRACE_DIFF', 'diff old and new values are identical')

      continue
    }

    pushError(ctx, child, 'E_TRACE_STEP', 'unexpected step field ' + JSON.stringify(head) + '; expected effect or diff')
  }

  if (effectCount == 0 && diffCount == 0)
    pushError(ctx, rec, 'E_TRACE_STEP', 'step must record at least one effect or diff')
}
