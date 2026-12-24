#!/usr/bin/env node
// trich-dev status — read-only steering digest for trich.
// Requires only Node.js (host-available; no dependencies, no logic layer).

import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const DEFAULT_STATUSES = [ 'proposed', 'ready', 'active', 'blocked', 'done', 'cut' ]
const REQUIRED_CARD_STATUSES = new Set([ 'ready', 'active', 'blocked' ])
const TASK_ID_RE = /^M\d+-T\d+(?:\/[A-Za-z0-9._-]+)?$/
const TASK_MILESTONE_RE = /^(M\d+)-T\d+/
const TODO_ROW_ID_RE = /^todo (\d+)$/
const TODO_QUEUE_STATUSES = new Set([ 'queued' ])
const MILESTONE_ID_RE = /^M\d+$/
const SCHEMA = 'trich-dev-status/v0'
const WATCH_SCHEMA = 'trich-dev-watch/v1'
const DEFAULT_STALE_AFTER = 600

const METRIC_ALIASES = {
  cold: [
    'cold', 'coldms', 'coldstart', 'coldstartup', 'coldfirstframe',
    'coldfirstpresent', 'startupcold', 'startupcoldms'
  ],
  warm: [
    'warm', 'warmms', 'warmstart', 'warmstartup', 'warmtemplate',
    'warmtemplatems', 'startupwarm', 'startupwarmms'
  ],
  restore: [
    'restore', 'restorems', 'restorestart', 'restorestartup', 'reattach',
    'reattachms', 'startuprestore', 'startuprestorems'
  ],
  rebuild: [
    'rebuild', 'rebuildms', 'rebuildtest', 'rebuildtestms', 'loop', 'loopms',
    'rebuildloop', 'buildtest', 'buildtestms', 'rebuilttestloop'
  ],
  hostLoad: [
    'hostload', 'parallelhostload', 'hostloadms', 'hostloadcpu', 'hostloadrss'
  ]
}

const METRIC_LABELS = {
  cold: 'cold',
  warm: 'warm',
  restore: 'restore',
  rebuild: 'rebuild/test',
  hostLoad: 'host load'
}

function usage() {
  return [
    'Usage: trich-dev status [options]',
    '       trich-dev watch [options]',
    '',
    'Commands:',
    '  status              Print the concise owner status digest (default)',
    '  watch               Summarize active/recent opencode agent sessions',
    '',
    'Options:',
    '  --json              Print the digest/sessions as JSON',
    '  --check             Validate ledger/task references and result files;',
    '                      exit nonzero on errors',
    '  --root DIR          Read a trich directory (default: parent of bin/)',
    '  -h, --help          Show this help',
    '',
    'Watch options:',
    '  --all               Include idle/completed sessions (default: active only)',
    '  --session ID        Show one session by id',
    '  --parent ID         Filter by parent session id',
    '  --dir DIR           Filter by session directory (default: repo root)',
    '  --any-dir           Ignore the directory filter',
    '  --include-self      Include this process\'s OPENCODE_SESSION_ID (excluded by default)',
    '  --limit N           Maximum sessions to show (default 10)',
    '  --chars N           Max characters for thought/tool snippets (default 160)',
    '  --db PATH           Opencode DB path (default: XDG data dir + opencode/opencode.db)',
    '  --stale-after SEC   Mark busy sessions with no activity for SEC seconds stale',
    '                      (default 600; 0 disables). A recent session part or',
    '                      running tool keeps a busy session running.',
    '  --hide-stale        Omit stale sessions from watch output',
    '',
    'Environment:',
    '  TRICH_NEXT_ROOT      Default trich directory for --root',
    '  TRICH_OPENCODE_DB    Default opencode DB path for watch --db',
  ].join('\n')
}

function parseArgs(argv) {
  const opts = {
    command: 'status',
    json: false,
    check: false,
    root: process.env.TRICH_NEXT_ROOT || null,
    help: false,
    all: false,
    anyDir: false,
    includeSelf: false,
    session: null,
    parent: null,
    dir: null,
    db: process.env.TRICH_OPENCODE_DB || null,
    limit: 10,
    chars: 160,
    staleAfter: DEFAULT_STALE_AFTER,
    hideStale: false
  }

  let i = 0

  if (argv[ i ] && !argv[ i ].startsWith('-')) {
    opts.command = argv[ i ]
    i++
  }

  for (; i < argv.length; i++) {
    const arg = argv[ i ]

    if (arg === '--json')
      opts.json = true
    else if (arg === '--check')
      opts.check = true
    else if (arg === '--help' || arg === '-h')
      opts.help = true
    else if (arg === '--all')
      opts.all = true
    else if (arg === '--any-dir')
      opts.anyDir = true
    else if (arg === '--include-self')
      opts.includeSelf = true
    else if (arg === '--hide-stale')
      opts.hideStale = true
    else if (arg === '--root') {
      i++
      if (!argv[ i ])
        throw new Error('--root requires a directory')
      opts.root = argv[ i ]
    }
    else if (arg.startsWith('--root=')) {
      opts.root = arg.slice('--root='.length)
      if (!opts.root)
        throw new Error('--root requires a directory')
    }
    else if (arg === '--session' || arg === '--parent' || arg === '--dir' || arg === '--db') {
      i++
      if (!argv[ i ])
        throw new Error(arg + ' requires a value')
      opts[arg.slice(2)] = argv[ i ]
    }
    else if (arg.startsWith('--session=') || arg.startsWith('--parent=') ||
             arg.startsWith('--dir=') || arg.startsWith('--db=')) {
      const idx = arg.indexOf('=')

      opts[arg.slice(2, idx)] = arg.slice(idx + 1)
    }
    else if (arg === '--limit' || arg === '--chars') {
      i++
      if (!argv[ i ])
        throw new Error(arg + ' requires a number')
      const n = Number(argv[ i ])

      if (!Number.isFinite(n) || n < 1)
        throw new Error(arg + ' must be a positive number')
      opts[arg.slice(2)] = Math.floor(n)
    }
    else if (arg.startsWith('--limit=') || arg.startsWith('--chars=')) {
      const idx = arg.indexOf('=')
      const n = Number(arg.slice(idx + 1))

      if (!Number.isFinite(n) || n < 1)
        throw new Error(arg.slice(0, idx) + ' must be a positive number')
      opts[arg.slice(2, idx)] = Math.floor(n)
    }
    else if (arg === '--stale-after') {
      i++
      if (!argv[ i ])
        throw new Error('--stale-after requires a number')
      const n = Number(argv[ i ])

      if (!Number.isFinite(n) || n < 0)
        throw new Error('--stale-after must be a non-negative number')
      opts.staleAfter = n
    }
    else if (arg.startsWith('--stale-after=')) {
      const n = Number(arg.slice('--stale-after='.length))

      if (!Number.isFinite(n) || n < 0)
        throw new Error('--stale-after must be a non-negative number')
      opts.staleAfter = n
    }
    else
      throw new Error('unknown argument: ' + arg)
  }

  return opts
}

function makeState(root) {
  return {
    root,
    errors: [],
    warnings: [],
    ledger: {
      found: false,
      statuses: new Set(DEFAULT_STATUSES),
      milestones: new Map(),
      sectionMilestones: new Set(),
      taskRows: [],
      rowsById: new Map()
    },
    taskCards: [],
    status: {
      found: false,
      updated: null,
      milestoneText: null,
      milestoneId: null,
      decisions: [],
      blocked: []
    },
    scenarios: {
      scripts: [],
      resultFiles: [],
      results: [],
      passed: 0,
      failed: 0,
      other: 0
    },
    benchmarks: {
      files: [],
      records: {},
      found: []
    }
  }
}

function relPath(root, file) {
  return path.relative(root, file).split(path.sep).join('/')
}

function issue(file, line, message) {
  return { file, line: line || null, message }
}

function addError(state, file, line, message) {
  state.errors.push(issue(file, line, message))
}

function addWarning(state, file, line, message) {
  state.warnings.push(issue(file, line, message))
}

function formatIssue(item) {
  const loc = item.file || '(root)'
  return (item.line ? loc + ':' + item.line : loc) + ': ' + item.message
}

function readText(state, file, required) {
  const rel = relPath(state.root, file)

  if (!fs.existsSync(file)) {
    if (required)
      addError(state, rel, null, 'file not found')
    return null
  }

  try {
    return fs.readFileSync(file, 'utf8')
  }
  catch (err) {
    addError(state, rel, null, 'cannot read file: ' + err.message)
    return null
  }
}

function normalizeOwner(value) {
  let text = String(value == null ? '' : value).trim().replace(/\s+/g, ' ')

  if ([ '-', '--', '—', '–' ].includes(text))
    text = '—'

  return text
}

function parseCells(line) {
  let text = line.trim()

  if (text.startsWith('|'))
    text = text.slice(1)
  if (text.endsWith('|'))
    text = text.slice(0, -1)

  return text.split('|').map(cell => cell.trim())
}

function isSeparatorCells(cells) {
  return cells.length > 0 && cells.every(cell => /^:?-+:?$/.test(cell))
}

function headerNorm(header) {
  return header.toLowerCase().replace(/\s+/g, ' ').trim()
}

function headerIndex(header, names) {
  for (const name of names) {
    const idx = header.indexOf(name)

    if (idx >= 0)
      return idx
  }
  return -1
}

function parseLedger(state) {
  const file = path.join(state.root, 'LEDGER.md')
  const text = readText(state, file, true)

  if (text == null)
    return

  const ledger = state.ledger

  ledger.found = true

  const lines = text.split(/\r?\n/)
  const statuses = new Set()

  for (const line of lines) {
    const m = line.match(/^Statuses:\s*(.+)$/i)

    if (!m)
      continue

    for (const token of m[1].matchAll(/`([^`]+)`/g))
      statuses.add(token[1].trim().toLowerCase())
  }

  if (statuses.size > 0)
    ledger.statuses = statuses

  const seenTaskIds = new Map()
  let heading = ''
  let i = 0

  while (i < lines.length) {
    const line = lines[i]

    if (/^#{1,6}\s+/.test(line)) {
      heading = line.replace(/^#{1,6}\s+/, '').trim()
      const headingMilestone = heading.match(/^(M\d+)\b/)

      if (headingMilestone && MILESTONE_ID_RE.test(headingMilestone[1]))
        ledger.sectionMilestones.add(headingMilestone[1])
      i++
      continue
    }

    if (line.trim().startsWith('|')) {
      const block = []

      while (i < lines.length && lines[i].trim().startsWith('|')) {
        block.push({ line: i + 1, text: lines[i] })
        i++
      }

      parseLedgerTable(state, block, heading, seenTaskIds)
      continue
    }

    i++
  }

  for (const row of ledger.taskRows) {
    if (row.externalTodo) {
      validateTodoRow(state, row)
      continue
    }

    const milestoneMatch = row.id.match(TASK_MILESTONE_RE)
    const milestone = milestoneMatch ? milestoneMatch[1] : row.id.split('-')[0]

    if (ledger.milestones.size > 0 &&
        !ledger.milestones.has(milestone) &&
        !ledger.sectionMilestones.has(milestone))
      addError(state, 'LEDGER.md', row.line,
        'task ' + row.id + ' references unknown milestone ' + milestone)
  }
}

function validateTodoRow(state, row) {
  const match = row.id.match(TODO_ROW_ID_RE)

  if (!match)
    return

  const todoDir = path.join(state.root, 'todo')
  const num = match[1]

  if (!fs.existsSync(todoDir) || !fs.statSync(todoDir).isDirectory()) {
    addError(state, 'LEDGER.md', row.line,
      'todo row ' + row.id + ' has no todo/ card directory')
    return
  }

  let entries = []

  try {
    entries = fs.readdirSync(todoDir, { withFileTypes: true })
      .filter(entry => entry.isFile() && entry.name.startsWith(num + '-') &&
        entry.name.endsWith('.md'))
      .map(entry => entry.name)
      .sort()
  }
  catch (err) {
    addError(state, 'LEDGER.md', row.line,
      'todo row ' + row.id + ' cannot list todo/: ' + err.message)
    return
  }

  if (entries.length === 0)
    addError(state, 'LEDGER.md', row.line,
      'todo row ' + row.id + ' references no card under todo/' + num + '-*.md')
  else if (entries.length > 1)
    addError(state, 'LEDGER.md', row.line,
      'todo row ' + row.id + ' matches multiple cards: ' + entries.join(', '))
}

function parseLedgerTable(state, block, heading, seenTaskIds) {
  const ledger = state.ledger
  const headerLine = block[0]

  if (block.length < 2) {
    addError(state, 'LEDGER.md', headerLine.line, 'markdown table has no rows or separator')
    return
  }

  const header = parseCells(headerLine.text).map(headerNorm)
  const second = parseCells(block[1].text)

  if (!isSeparatorCells(second))
    addError(state, 'LEDGER.md', headerLine.line, 'markdown table is missing its separator row')

  const dataRows = block.slice(1).filter(entry => {
    const cells = parseCells(entry.text)

    return !isSeparatorCells(cells)
  })

  const hasMilestone = header.includes('milestone')
  const hasId = header.includes('id')
  const hasStatus = header.includes('status')

  if (hasMilestone && header.includes('goal') && header.includes('gate')) {
    const milestoneIdx = header.indexOf('milestone')
    const goalIdx = header.indexOf('goal')
    const gateIdx = header.indexOf('gate')

    for (const entry of dataRows) {
      const cells = parseCells(entry.text)

      if (cells.length !== header.length) {
        addError(state, 'LEDGER.md', entry.line,
          'expected ' + header.length + ' columns, found ' + cells.length)
      }

      const milestoneCell = (cells[milestoneIdx] || '').trim()
      const goal = (cells[goalIdx] || '').trim()
      const gate = (cells[gateIdx] || '').trim()

      if (!milestoneCell) {
        addError(state, 'LEDGER.md', entry.line, 'milestone row has an empty milestone')
        continue
      }

      const idMatch = milestoneCell.match(/^(M\d+)(?:\s+(.*))?$/)

      if (!idMatch) {
        addError(state, 'LEDGER.md', entry.line,
          'malformed milestone "' + milestoneCell + '" (expected M<number> <name>)')
        continue
      }

      const id = idMatch[1]
      const name = (idMatch[2] || '').trim()

      if (!MILESTONE_ID_RE.test(id))
        addError(state, 'LEDGER.md', entry.line, 'malformed milestone ID "' + id + '"')
      if (!goal)
        addError(state, 'LEDGER.md', entry.line, 'milestone ' + id + ' has an empty goal')
      if (!gate)
        addError(state, 'LEDGER.md', entry.line, 'milestone ' + id + ' has an empty gate')
      if (ledger.milestones.has(id))
        addError(state, 'LEDGER.md', entry.line, 'duplicate milestone ID ' + id)

      ledger.milestones.set(id, { id, name, goal, gate, line: entry.line, heading })
    }
    return
  }

  if (hasId && !hasStatus) {
    addError(state, 'LEDGER.md', headerLine.line, 'task table has an ID column but no Status column')
    return
  }

  if (!hasId || !hasStatus)
    return

  const idIdx = header.indexOf('id')
  const statusIdx = header.indexOf('status')
  const ownerIdx = headerIndex(header, [ 'owner' ])
  const titleIdx = headerIndex(header, [ 'task', 'item', 'title', 'name' ])
  const gateIdx = headerIndex(header, [ 'gate / evidence', 'gate', 'evidence' ])

  for (const entry of dataRows) {
    const cells = parseCells(entry.text)

    if (cells.length !== header.length) {
      addError(state, 'LEDGER.md', entry.line,
        'expected ' + header.length + ' columns, found ' + cells.length)
    }

    const id = (cells[idIdx] || '').trim()
    const status = (cells[statusIdx] || '').trim().toLowerCase()
    const owner = ownerIdx >= 0 ? normalizeOwner(cells[ownerIdx]) : ''
    const title = titleIdx >= 0 ? (cells[titleIdx] || '').trim() : ''
    const gate = gateIdx >= 0 ? (cells[gateIdx] || '').trim() : ''

    if (!id) {
      addError(state, 'LEDGER.md', entry.line, 'task row has an empty ID')
      continue
    }

    const externalTodo = TODO_ROW_ID_RE.test(id)

    if (!externalTodo && !TASK_ID_RE.test(id))
      addError(state, 'LEDGER.md', entry.line, 'malformed task ID "' + id + '"')
    if (!status)
      addError(state, 'LEDGER.md', entry.line, 'task ' + id + ' has an empty status')
    else if (!ledger.statuses.has(status) &&
             !(externalTodo && TODO_QUEUE_STATUSES.has(status)))
      addError(state, 'LEDGER.md', entry.line,
        'task ' + id + ' has unknown status "' + status + '"')
    if (!owner)
      addError(state, 'LEDGER.md', entry.line, 'task ' + id + ' has an empty owner')
    if (titleIdx >= 0 && !title)
      addError(state, 'LEDGER.md', entry.line, 'task ' + id + ' has an empty title')
    if (seenTaskIds.has(id)) {
      const first = seenTaskIds.get(id)

      addError(state, 'LEDGER.md', entry.line,
        'duplicate task ID ' + id + ' (first at line ' + first + ')')
    }
    else {
      seenTaskIds.set(id, entry.line)
    }

    const row = {
      id,
      status,
      owner,
      title,
      gate,
      line: entry.line,
      heading,
      taskCard: null,
      externalTodo
    }

    ledger.taskRows.push(row)
    if (!ledger.rowsById.has(id))
      ledger.rowsById.set(id, row)
  }
}

function parseTaskCards(state) {
  const ledger = state.ledger
  const tasksDir = path.join(state.root, 'tasks')
  const cardsById = new Map()

  if (!fs.existsSync(tasksDir) || !fs.statSync(tasksDir).isDirectory()) {
    addError(state, 'tasks', null, 'directory not found')

    for (const row of ledger.taskRows) {
      if (REQUIRED_CARD_STATUSES.has(row.status))
        addError(state, 'LEDGER.md', row.line,
          'task ' + row.id + ' (' + row.status + ') has no task card under tasks/')
    }
    return
  }

  let entries = []

  try {
    entries = fs.readdirSync(tasksDir, { withFileTypes: true })
  }
  catch (err) {
    addError(state, 'tasks', null, 'cannot list directory: ' + err.message)
    return
  }

  entries = entries
    .filter(entry => entry.isFile() && entry.name.endsWith('.md'))
    .sort((a, b) => a.name.localeCompare(b.name))

  for (const entry of entries) {
    const full = path.join(tasksDir, entry.name)
    const rel = relPath(state.root, full)
    const m = entry.name.match(/^(M\d+-T\d+)(?:[-.]|$)/)

    if (!m) {
      addError(state, rel, null, 'filename does not start with a task ID (expected M0-T1-...md)')
      continue
    }

    const fileId = m[1]
    const text = readText(state, full, false)

    if (text == null)
      continue

    const lines = text.split(/\r?\n/)
    const headingMatch = text.match(/^#\s+(\S+)/m)
    let headingId = null

    if (!headingMatch) {
      addError(state, rel, null, 'missing "# <task-id> ..." heading')
    }
    else {
      const headingToken = headingMatch[1].replace(/[—–-]+$/, '')
      const hm = headingToken.match(/^(M\d+-T\d+)$/)

      if (!hm) {
        addError(state, rel, null,
          'heading does not start with a task ID (found "' + headingMatch[1] + '")')
      }
      else {
        headingId = hm[1]

        if (headingId !== fileId)
          addError(state, rel, null,
            'heading task ID ' + headingId + ' does not match filename ID ' + fileId)
      }
    }

    const statusMatch = text.match(/^Status:\s*(.+?)\s*$/m)
    const ownerMatch = text.match(/^Owner:\s*(.+?)\s*$/m)
    let status = null

    if (!statusMatch) {
      addError(state, rel, null, 'missing "Status:" line')
    }
    else {
      status = statusMatch[1].trim().toLowerCase()

      if (!ledger.statuses.has(status))
        addError(state, rel, null, 'unknown status "' + status + '"')
    }

    let owner = null

    if (!ownerMatch) {
      addError(state, rel, null, 'missing "Owner:" line')
    }
    else {
      owner = normalizeOwner(ownerMatch[1])
    }

    const ledgerId = headingId || fileId
    const row = ledger.rowsById.get(ledgerId)

    if (!row)
      addError(state, rel, null, 'references unknown ledger task ' + ledgerId)
    else {
      if (status && status !== row.status)
        addError(state, rel, null,
          'status "' + status + '" does not match LEDGER.md status "' + row.status +
          '" for ' + ledgerId + ' (LEDGER.md:' + row.line + ')')

      if (owner && owner !== row.owner)
        addError(state, rel, null,
          'owner "' + owner + '" does not match LEDGER.md owner "' + row.owner +
          '" for ' + ledgerId + ' (LEDGER.md:' + row.line + ')')
    }

    const card = { id: fileId, headingId, status, owner, path: rel, lineCount: lines.length }

    state.taskCards.push(card)

    if (!cardsById.has(fileId))
      cardsById.set(fileId, [])
    cardsById.get(fileId).push(card)
  }

  for (const row of ledger.taskRows) {
    const cards = cardsById.get(row.id) || []

    if (cards.length > 1)
      addError(state, 'tasks', null,
        'multiple task cards reference ' + row.id + ': ' + cards.map(c => c.path).join(', '))

    if (cards.length > 0)
      row.taskCard = cards[0].path

    if (REQUIRED_CARD_STATUSES.has(row.status) && cards.length === 0)
      addError(state, 'LEDGER.md', row.line,
        'task ' + row.id + ' (' + row.status + ') has no task card under tasks/')
  }
}

function parseStatusDoc(state) {
  const file = path.join(state.root, 'STATUS.md')
  const text = readText(state, file, false)

  if (text == null) {
    addWarning(state, 'STATUS.md', null, 'file not found; status digest will omit updated/decisions')
    return
  }

  const doc = state.status

  doc.found = true

  const lines = text.split(/\r?\n/)
  const updated = text.match(/^Updated:\s*(.+?)\s*$/m)

  if (updated)
    doc.updated = updated[1].trim()

  let section = null

  for (const line of lines) {
    const heading = line.match(/^##\s+(.+?)\s*$/)

    if (heading) {
      section = heading[1].trim().toLowerCase()
      continue
    }

    if (section === 'current milestone') {
      const trimmed = line.trim()

      if (!trimmed || doc.milestoneText)
        continue

      let value = trimmed.replace(/^\*+|\*+$/g, '').trim()

      if (!value)
        continue

      doc.milestoneText = value
      const idMatch = value.match(/\b(M\d+)\b/)

      if (idMatch)
        doc.milestoneId = idMatch[1]
    }
    else if (section && section.startsWith('decisions needed')) {
      const trimmed = line.trim()

      if (trimmed)
        doc.decisions.push(trimmed)
    }
    else if (section && section.startsWith('blocked')) {
      const trimmed = line.trim()

      if (trimmed)
        doc.blocked.push(trimmed)
    }
  }

  if (doc.decisions.length === 1 && /^none\b\.?$/i.test(doc.decisions[0]))
    doc.decisions = []
}

function findFiles(state, dir, predicate) {
  const out = []

  if (!fs.existsSync(dir))
    return out

  let stat

  try {
    stat = fs.statSync(dir)
  }
  catch {
    return out
  }
  if (!stat.isDirectory())
    return out

  function walk(current) {
    let entries = []

    try {
      entries = fs.readdirSync(current, { withFileTypes: true })
    }
    catch (err) {
      addError(state, relPath(state.root, current), null, 'cannot list directory: ' + err.message)
      return
    }

    entries.sort((a, b) => a.name.localeCompare(b.name))

    for (const entry of entries) {
      if (entry.name.startsWith('.') || entry.name === 'node_modules')
        continue

      const full = path.join(current, entry.name)

      if (entry.isDirectory())
        walk(full)
      else if (entry.isFile() && predicate(full, entry.name))
        out.push(full)
    }
  }

  walk(dir)
  return out
}

function readJson(state, file) {
  const rel = relPath(state.root, file)
  let text

  try {
    text = fs.readFileSync(file, 'utf8')
  }
  catch (err) {
    addError(state, rel, null, 'cannot read file: ' + err.message)
    return null
  }

  try {
    return JSON.parse(text)
  }
  catch (err) {
    addError(state, rel, null, 'invalid JSON: ' + err.message)
    return null
  }
}

function canonicalMetric(raw) {
  const norm = String(raw || '').toLowerCase().replace(/[^a-z0-9]/g, '')

  if (!norm)
    return null

  for (const [ metric, aliases ] of Object.entries(METRIC_ALIASES)) {
    if (aliases.includes(norm))
      return metric
  }
  return null
}

function numericValue(value) {
  if (typeof value === 'number' && Number.isFinite(value))
    return value
  if (typeof value === 'string' && value.trim()) {
    const n = Number(value)

    if (Number.isFinite(n))
      return n
  }
  return null
}

function normalizedEntries(obj) {
  const map = new Map()

  for (const [ key, value ] of Object.entries(obj)) {
    const norm = key.toLowerCase().replace(/[^a-z0-9]/g, '')

    if (!map.has(norm))
      map.set(norm, value)
  }
  return map
}

function pickNumericField(entries, names) {
  for (const name of names) {
    if (!entries.has(name))
      continue

    const n = numericValue(entries.get(name))

    if (n != null)
      return n
  }
  return null
}

function stringField(obj, names) {
  for (const name of names) {
    const value = obj[name]

    if (typeof value === 'string' && value.trim())
      return value.trim()
  }
  return null
}

function extractBenchRecords(obj, source, meta) {
  const records = []

  function addMeasurement(metric, raw, fieldName) {
    const n = numericValue(raw)

    if (n != null) {
      records.push({
        metric,
        value: n,
        min: null,
        max: null,
        unit: 'ms',
        source,
        field: fieldName,
        date: meta.date,
        machine: meta.machine
      })
      return true
    }

    if (!raw || typeof raw !== 'object' || Array.isArray(raw))
      return false

    const entries = normalizedEntries(raw)
    const median = pickNumericField(entries, [
      'median', 'medianms', 'p50', 'p50ms', 'value', 'valuems', 'ms', 'medianvalue'
    ])

    if (median == null)
      return false

    const min = pickNumericField(entries, [ 'min', 'minms', 'minvalue' ])
    const max = pickNumericField(entries, [ 'max', 'maxms', 'maxvalue' ])
    const unitValue = entries.get('unit')

    records.push({
      metric,
      value: median,
      min,
      max,
      unit: typeof unitValue === 'string' && unitValue.trim() ? unitValue.trim() : 'ms',
      source,
      field: fieldName,
      date: meta.date,
      machine: meta.machine
    })
    return true
  }

  function walk(node, prefix) {
    if (Array.isArray(node)) {
      for (const item of node) {
        if (item && typeof item === 'object' && !Array.isArray(item)) {
          const name = stringField(item, [ 'metric', 'name', 'key', 'kind', 'benchmark' ])
          const metric = name ? canonicalMetric(name) : null

          if (metric && addMeasurement(metric, item, prefix || name))
            continue
        }
        walk(item, prefix)
      }
      return
    }

    if (!node || typeof node !== 'object')
      return

    for (const [ key, value ] of Object.entries(node)) {
      const metric = canonicalMetric(key)
      const fieldName = prefix ? prefix + '.' + key : key

      if (metric) {
        if (addMeasurement(metric, value, fieldName))
          continue
      }

      if (value && typeof value === 'object')
        walk(value, fieldName)
    }
  }

  walk(obj, '')
  return records
}

function parseBench(state) {
  const benchDir = path.join(state.root, 'bench')
  const files = findFiles(state, benchDir, (full, name) => {
    const lower = name.toLowerCase()

    return lower.endsWith('.json') && !lower.includes('budget')
  })

  const loaded = []

  for (const file of files) {
    const data = readJson(state, file)

    if (data == null)
      continue

    const rel = relPath(state.root, file)
    const meta = {
      date: stringField(data, [ 'date', 'timestamp', 'generatedAt', 'runDate' ]),
      machine: stringField(data, [ 'machine', 'host', 'environment' ])
    }
    const records = extractBenchRecords(data, rel, meta)

    if (data && typeof data === 'object' && !Array.isArray(data)) {
      const kind = typeof data.kind === 'string' ? data.kind.toLowerCase() : ''

      if (kind === 'budget' || kind === 'budgets') {
        state.benchmarks.found.push(rel)
        continue
      }
    }

    let stat = { mtimeMs: 0 }

    try {
      stat = fs.statSync(file)
    }
    catch {}

    state.benchmarks.files.push(rel)
    if (records.length > 0)
      state.benchmarks.found.push(rel)

    loaded.push({ file, rel, mtimeMs: stat.mtimeMs, records })
  }

  loaded.sort((a, b) => b.mtimeMs - a.mtimeMs || a.rel.localeCompare(b.rel))

  for (const entry of loaded) {
    for (const record of entry.records) {
      if (!state.benchmarks.records[record.metric])
        state.benchmarks.records[record.metric] = record
    }
  }
}

function isScenarioResultFile(rel) {
  const norm = rel.toLowerCase()
  const parts = norm.split('/')

  if (parts.some(part => part === 'results'))
    return true
  if (parts[parts.length - 1].includes('result'))
    return true
  return false
}

function normalizeScenarioStatus(raw) {
  if (typeof raw === 'boolean')
    return raw ? 'pass' : 'fail'

  const lower = String(raw == null ? '' : raw).trim().toLowerCase()

  if ([ 'pass', 'passed', 'ok', 'success', 'succeeded', 'true' ].includes(lower))
    return 'pass'
  if ([ 'fail', 'failed', 'failure', 'error', 'errored', 'false' ].includes(lower))
    return 'fail'
  if ([ 'skip', 'skipped' ].includes(lower))
    return 'skip'
  if ([ 'pending', 'not_run', 'notrun', 'planned', 'not-run' ].includes(lower))
    return 'pending'
  return 'other'
}

function scenarioRecordFromObject(item, fallbackName, source) {
  if (typeof item === 'string' || typeof item === 'boolean') {
    if (!fallbackName)
      return null

    const status = normalizeScenarioStatus(item)

    return {
      name: fallbackName,
      status,
      rawStatus: String(item),
      reason: null,
      source
    }
  }

  if (!item || typeof item !== 'object' || Array.isArray(item))
    return null

  const name = stringField(item, [ 'name', 'id', 'scenario', 'script', 'case' ]) || fallbackName

  if (!name)
    return null

  let rawStatus = item.status ?? item.result ?? item.outcome

  if (rawStatus == null) {
    if (typeof item.passed === 'boolean')
      rawStatus = item.passed
    else if (typeof item.pass === 'boolean')
      rawStatus = item.pass
    else if (typeof item.ok === 'boolean')
      rawStatus = item.ok
  }

  if (rawStatus == null)
    return null

  let reason = null

  for (const key of [ 'error', 'reason', 'message', 'detail', 'details' ]) {
    if (typeof item[key] === 'string' && item[key].trim()) {
      reason = item[key].trim()
      break
    }
  }

  if (!reason && Array.isArray(item.failures) && item.failures.length > 0)
    reason = item.failures.map(v => typeof v === 'string' ? v : JSON.stringify(v)).join('; ')

  return {
    name,
    status: normalizeScenarioStatus(rawStatus),
    rawStatus: typeof rawStatus === 'boolean' ? String(rawStatus) : String(rawStatus),
    reason,
    source
  }
}

function extractScenarioRecords(node, source, fallbackName = null) {
  const records = []

  if (Array.isArray(node)) {
    for (const item of node) {
      const record = scenarioRecordFromObject(item, fallbackName, source)

      if (record)
        records.push(record)
      else if (item && typeof item === 'object')
        records.push(...extractScenarioRecords(item, source))
    }
    return records
  }

  if (!node || typeof node !== 'object')
    return records

  const containerKeys = [ 'scenarios', 'results', 'cases', 'tests' ]
  const presentContainers = containerKeys.filter(key => key in node)

  if (presentContainers.length > 0) {
    for (const key of presentContainers) {
      const value = node[key]

      if (Array.isArray(value) || (value && typeof value === 'object')) {
        if (Array.isArray(value)) {
          records.push(...extractScenarioRecords(value, source, fallbackName))
        }
        else {
          for (const [ name, item ] of Object.entries(value)) {
            const record = scenarioRecordFromObject(item, name, source)

            if (record)
              records.push(record)
            else if (item && typeof item === 'object')
              records.push(...extractScenarioRecords(item, source, name))
          }
        }
      }
    }
    return records
  }

  const selfRecord = scenarioRecordFromObject(node, fallbackName, source)

  if (selfRecord && (node.name || node.id || node.scenario || fallbackName))
    return [ selfRecord ]

  for (const [ name, item ] of Object.entries(node)) {
    if (Array.isArray(item) || (item && typeof item === 'object')) {
      const record = scenarioRecordFromObject(item, name, source)

      if (record)
        records.push(record)
      else
        records.push(...extractScenarioRecords(item, source, name))
    }
    else if (typeof item === 'string' || typeof item === 'boolean') {
      const record = scenarioRecordFromObject(item, name, source)

      if (record)
        records.push(record)
    }
  }

  return records
}

function parseScenarios(state) {
  const scenariosDir = path.join(state.root, 'scenarios')
  const oracleDir = path.join(state.root, 'oracle')
  const scriptFiles = findFiles(state, scenariosDir, (full, name) => name.endsWith('.scn'))

  state.scenarios.scripts = scriptFiles
    .map(file => relPath(state.root, file).replace(/^scenarios\//, '').replace(/\.scn$/, ''))
    .sort()

  const candidateFiles = [
    ...findFiles(state, scenariosDir, (full, name) => name.endsWith('.json')),
    ...findFiles(state, oracleDir, (full, name) => name.endsWith('.json'))
  ].filter(file => isScenarioResultFile(relPath(state.root, file)))

  const loaded = []

  for (const file of candidateFiles) {
    const rel = relPath(state.root, file)
    const data = readJson(state, file)

    if (data == null)
      continue

    const records = extractScenarioRecords(data, rel)
    let stat = { mtimeMs: 0 }

    try {
      stat = fs.statSync(file)
    }
    catch {}

    state.scenarios.resultFiles.push(rel)
    if (records.length === 0)
      addWarning(state, rel, null, 'scenario result file contains no recognizable scenario records')

    loaded.push({ rel, mtimeMs: stat.mtimeMs, records })
  }

  loaded.sort((a, b) => b.mtimeMs - a.mtimeMs || a.rel.localeCompare(b.rel))

  const seen = new Set()

  for (const entry of loaded) {
    for (const record of entry.records) {
      if (seen.has(record.name))
        continue
      seen.add(record.name)
      state.scenarios.results.push(record)
    }
  }

  state.scenarios.results.sort((a, b) => a.name.localeCompare(b.name))

  for (const result of state.scenarios.results) {
    if (result.status === 'pass')
      state.scenarios.passed++
    else if (result.status === 'fail')
      state.scenarios.failed++
    else
      state.scenarios.other++
  }
}

function formatNumber(n) {
  if (typeof n !== 'number' || !Number.isFinite(n))
    return String(n)
  if (Number.isInteger(n))
    return String(n)
  return String(Number(n.toFixed(2)))
}

function formatMeasurement(record) {
  let text = formatNumber(record.value) + ' ' + (record.unit || 'ms')
  const range = []

  if (record.min != null)
    range.push('min ' + formatNumber(record.min))
  if (record.max != null)
    range.push('max ' + formatNumber(record.max))
  if (range.length > 0)
    text += ' (' + range.join(', ') + ')'
  if (record.source)
    text += ' [' + record.source + ']'
  if (record.machine)
    text += ' machine=' + record.machine

  return text
}

function buildDigest(state) {
  const ledger = state.ledger
  const groupNames = [ 'ready', 'active', 'blocked', 'proposed', 'done', 'cut' ]
  const rows = {}

  for (const name of groupNames)
    rows[name] = []

  for (const row of ledger.taskRows) {
    if (row.status && rows[row.status])
      rows[row.status].push({
        id: row.id,
        status: row.status,
        owner: row.owner,
        title: row.title,
        gate: row.gate || null,
        taskCard: row.taskCard,
        line: row.line
      })
  }

  const counts = {}

  for (const name of groupNames)
    counts[name] = rows[name].length

  const milestoneId = state.status.milestoneId || deriveCurrentMilestone(ledger)
  const milestoneRow = milestoneId ? ledger.milestones.get(milestoneId) : null
  let milestoneLabel = state.status.milestoneText

  if (!milestoneLabel && milestoneRow)
    milestoneLabel = milestoneRow.id + ' — ' + (milestoneRow.name || milestoneRow.goal)
  if (!milestoneLabel)
    milestoneLabel = 'not stated'

  const benchmarkMetrics = [ 'cold', 'warm', 'restore', 'rebuild', 'hostLoad' ]
  const benchmarks = {}

  for (const metric of benchmarkMetrics)
    benchmarks[metric] = state.benchmarks.records[metric] || null

  return {
    schema: SCHEMA,
    root: state.root,
    updated: state.status.updated,
    currentMilestone: {
      id: milestoneId || null,
      label: milestoneLabel,
      goal: milestoneRow ? milestoneRow.goal : null,
      gate: milestoneRow ? milestoneRow.gate : null,
      declaredInStatus: Boolean(state.status.milestoneText)
    },
    counts,
    rows,
    scenarios: {
      availableScripts: state.scenarios.scripts,
      resultsAvailable: state.scenarios.results.length > 0,
      passed: state.scenarios.passed,
      failed: state.scenarios.failed,
      other: state.scenarios.other,
      results: state.scenarios.results,
      resultFiles: state.scenarios.resultFiles
    },
    benchmarks: {
      metrics: benchmarks,
      files: state.benchmarks.files
    },
    decisions: state.status.decisions,
    statusBlocked: state.status.blocked,
    check: {
      ok: state.errors.length === 0,
      errors: state.errors,
      warnings: state.warnings
    }
  }
}

function deriveCurrentMilestone(ledger) {
  if (ledger.milestones.size === 0)
    return null

  const ids = [ ...ledger.milestones.keys() ]

  for (const id of ids) {
    const rows = ledger.taskRows.filter(row => row.id.startsWith(id + '-'))
    const open = rows.filter(row => !['done', 'cut'].includes(row.status))

    if (open.length > 0)
      return id
  }
  return ids[ids.length - 1]
}

function renderHuman(digest) {
  const lines = []

  lines.push('Trich — status')
  lines.push('====================')
  if (digest.updated)
    lines.push('Updated: ' + digest.updated)
  lines.push('Current milestone: ' + digest.currentMilestone.label)

  if (digest.currentMilestone.gate)
    lines.push('  Gate: ' + digest.currentMilestone.gate)

  const rows = digest.rows
  const counts = digest.counts

  lines.push('')
  lines.push('Tasks: ' + counts.ready + ' ready, ' + counts.active + ' active, ' +
    counts.blocked + ' blocked')
  lines.push('Ready:')

  if (rows.ready.length === 0)
    lines.push('  (none)')
  else {
    for (const row of rows.ready)
      lines.push('  - ' + row.id + ' (owner: ' + row.owner + '): ' + row.title)
  }

  lines.push('Active:')

  if (rows.active.length === 0)
    lines.push('  (none)')
  else {
    for (const row of rows.active)
      lines.push('  - ' + row.id + ' (owner: ' + row.owner + '): ' + row.title)
  }

  lines.push('Blocked:')

  if (rows.blocked.length === 0)
    lines.push('  (none)')
  else {
    for (const row of rows.blocked) {
      lines.push('  - ' + row.id + ' (owner: ' + row.owner + '): ' + row.title)

      if (row.gate)
        lines.push('      gate: ' + row.gate)
    }
  }

  if (digest.statusBlocked.length > 0 &&
      !(digest.statusBlocked.length === 1 && /^none\b/i.test(digest.statusBlocked[0]))) {
    lines.push('  STATUS.md notes:')
    for (const item of digest.statusBlocked)
      lines.push('    ' + item)
  }

  lines.push('Other: ' + counts.proposed + ' proposed, ' + counts.done + ' done, ' +
    counts.cut + ' cut')

  lines.push('')
  const sc = digest.scenarios

  if (sc.resultsAvailable) {
    lines.push('Scenarios: ' + sc.passed + ' passed, ' + sc.failed + ' failed' +
      (sc.other > 0 ? ', ' + sc.other + ' pending/other' : '') +
      ' (' + sc.availableScripts.length + ' script(s) available)')

    for (const result of sc.results) {
      if (result.status === 'fail') {
        lines.push('  FAIL ' + result.name + (result.reason ? ': ' + result.reason : '') +
          ' [' + result.source + ']')
      }
      else if (result.status !== 'pass') {
        lines.push('  ' + result.status.toUpperCase() + ' ' + result.name +
          ' [' + result.source + ']')
      }
    }
  }
  else {
    lines.push('Scenarios: 0 passed, 0 failed (no results recorded; ' +
      sc.availableScripts.length + ' script(s) available' +
      (sc.availableScripts.length > 0 ? ': ' + sc.availableScripts.join(', ') : '') + ')')
  }

  lines.push('')
  lines.push('Benchmarks:')
  for (const [ metric, label ] of Object.entries(METRIC_LABELS)) {
    const record = digest.benchmarks.metrics[metric]

    if (metric === 'hostLoad' && record == null)
      continue
    lines.push('  ' + label + ': ' + (record ? formatMeasurement(record) : 'not measured'))
  }

  lines.push('')
  lines.push('Owner decisions:')

  if (digest.decisions.length === 0)
    lines.push('  None recorded in STATUS.md.')
  else {
    for (const item of digest.decisions) {
      if (/^[-*+]\s+/.test(item))
        lines.push('  ' + item)
      else
        lines.push('  - ' + item)
    }
  }

  lines.push('')

  if (digest.check.errors.length === 0 && digest.check.warnings.length === 0) {
    lines.push('Checks: ok')
  }
  else {
    for (const err of digest.check.errors)
      lines.push('ERROR ' + formatIssue(err))
    for (const warn of digest.check.warnings)
      lines.push('WARN ' + formatIssue(warn))
    lines.push('Checks: ' + digest.check.errors.length + ' error(s), ' +
      digest.check.warnings.length + ' warning(s)')
  }

  return lines.join('\n') + '\n'
}

function renderCheck(state, json) {
  if (json) {
    const digest = buildDigest(state)

    return JSON.stringify(digest, null, 2) + '\n'
  }

  const lines = []

  for (const err of state.errors)
    lines.push('ERROR ' + formatIssue(err))
  for (const warn of state.warnings)
    lines.push('WARN ' + formatIssue(warn))

  if (state.errors.length === 0)
    lines.push('check: ok (' + state.warnings.length + ' warning(s))')
  else
    lines.push('check: failed (' + state.errors.length + ' error(s), ' +
      state.warnings.length + ' warning(s))')

  return lines.join('\n') + '\n'
}

function defaultDbPath() {
  return path.join(process.env.XDG_DATA_HOME || path.join(os.homedir(), '.local', 'share'),
                   'opencode', 'opencode.db')
}

function defaultSessionDir(root) {
  const dir = path.resolve(root)
  const gitPath = path.join(dir, '.git')

  try {
    const stat = fs.statSync(gitPath)

    if (stat.isFile()) {
      const match = fs.readFileSync(gitPath, 'utf8').match(/^gitdir:\s*(.+)$/m)

      if (match) {
        const common = path.resolve(path.resolve(dir, match[1].trim()), '..', '..')

        if (path.basename(common) == '.git')
          return path.dirname(common)
      }
    }
    else if (stat.isDirectory())
      return dir
  }
  catch {}
  return dir
}

function formatDuration(ms) {
  if (!Number.isFinite(ms) || ms < 0)
    return '?'
  const totalSeconds = Math.floor(ms / 1000)
  const days = Math.floor(totalSeconds / 86400)
  const hours = Math.floor((totalSeconds % 86400) / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60

  if (days > 0)
    return days + 'd' + String(hours).padStart(2, '0') + 'h'
  if (hours > 0)
    return hours + 'h' + String(minutes).padStart(2, '0') + 'm'
  if (minutes > 0)
    return minutes + 'm' + String(seconds).padStart(2, '0') + 's'
  return seconds + 's'
}

function shrinkText(value, maxChars) {
  let text = String(value == null ? '' : value).replace(/\s+/g, ' ').trim()

  if (text.length > maxChars)
    text = text.slice(0, Math.max(0, maxChars - 1)) + '…'
  return text
}

function parseJsonField(text) {
  try {
    return JSON.parse(text)
  }
  catch {
    return null
  }
}

function toolInputSummary(input, maxChars) {
  if (!input || typeof input !== 'object')
    return ''
  for (const key of [ 'command', 'filePath', 'path', 'pattern', 'url', 'description' ]) {
    if (typeof input[key] === 'string' && input[key].trim())
      return shrinkText(input[key], maxChars)
  }
  try {
    return shrinkText(JSON.stringify(input), maxChars)
  }
  catch {
    return ''
  }
}

// Busy-session stale heuristic (read-only, never mutates the DB): a busy
// session is stale when its session_v2 row update is older than staleAfter and
// no session_part row was created/updated within the same window. That catches
// orphaned rows with time_busy > time_idle while keeping a genuinely active
// long-running tool running: a recent running tool (or any fresh part) is
// active evidence; a running tool whose own part timestamp is old is treated
// as orphaned too. staleAfter 0 disables stale classification.
function classifyBusySession({ busy, idleOutcome, rowUpdatedAt, latestPartAt, now, staleAfter }) {
  let status = busy ? 'running' : 'idle'
  let stale = false

  if (!busy) {
    if (idleOutcome)
      status = idleOutcome
    return { status, stale }
  }

  const thresholdMs = staleAfter * 1000

  if (staleAfter > 0 && now - rowUpdatedAt > thresholdMs) {
    const partAgo = latestPartAt == null ? Infinity : now - latestPartAt

    if (partAgo > thresholdMs) {
      status = 'stale'
      stale = true
    }
  }
  return { status, stale }
}

async function runWatch(opts, root) {
  let DatabaseSync

  try {
    ({ DatabaseSync } = await import('node:sqlite'))
  }
  catch (err) {
    throw new Error('node:sqlite is unavailable (Node 22.5+ required): ' + err.message)
  }

  const dbPath = opts.db ? path.resolve(process.cwd(), opts.db) : defaultDbPath()

  if (!fs.existsSync(dbPath))
    throw new Error('opencode DB not found: ' + dbPath)

  const state = makeState(root)

  parseLedger(state)

  const db = new DatabaseSync(dbPath, { readOnly: true })
  const now = Date.now()
  const filters = []
  const params = []
  const sessionDir = opts.dir ? path.resolve(process.cwd(), opts.dir) : defaultSessionDir(root)

  if (opts.session) {
    filters.push('id = ?')
    params.push(opts.session)
  }
  else {
    if (opts.parent) {
      filters.push('parent_id = ?')
      params.push(opts.parent)
    }
    if (!opts.anyDir) {
      filters.push('directory = ?')
      params.push(sessionDir)
    }
    if (!opts.all)
      filters.push('(time_idle IS NULL OR time_busy > time_idle)')
    if (!opts.includeSelf && process.env.OPENCODE_SESSION_ID) {
      filters.push('id <> ?')
      params.push(process.env.OPENCODE_SESSION_ID)
    }
  }

  const where = filters.length > 0 ? ' where ' + filters.join(' and ') : ''
  const sql = 'select id, parent_id, title, directory, agent, model, time_created, ' +
    'time_updated, time_idle, time_busy, idle_outcome from session_v2' +
    where + ' order by time_updated desc'
  // With --hide-stale, fetch all matching rows so stale ones do not consume
  // the limit before live sessions are found; otherwise keep the SQL limit.
  const rows = opts.hideStale
    ? db.prepare(sql).all(...params)
    : db.prepare(sql + ' limit ?').all(...params, opts.limit)
  const countStmt = db.prepare('select type, count(*) c from session_part where session_id=? group by type')
  const reasonStmt = db.prepare("select time_created, data from session_part " +
    "where session_id=? and type='reasoning' order by time_created desc, rowid desc limit 8")
  const toolStmt = db.prepare("select time_created, data from session_part " +
    "where session_id=? and type='tool' order by time_created desc, rowid desc limit 1")
  const partTimeStmt = db.prepare('select max(time_created) as max_created, ' +
    'max(time_updated) as max_updated from session_part where session_id=?')
  const sessions = []

  for (const row of rows) {
    const counts = {}
    let model = null
    let taskId = null
    let task = null
    let lastReasoning = null
    let lastTool = null

    for (const c of countStmt.all(row.id))
      counts[c.type] = c.c
    model = parseJsonField(row.model)
    const taskMatch = String(row.title || '').match(/\b(M\d+-T\d+)\b/)

    if (taskMatch) {
      taskId = taskMatch[1]
      const ledgerRow = state.ledger.rowsById.get(taskId)

      if (ledgerRow)
        task = { id: taskId, status: ledgerRow.status, owner: ledgerRow.owner, title: ledgerRow.title }
    }

    for (const reasonRow of reasonStmt.all(row.id)) {
      const data = parseJsonField(reasonRow.data)

      if (data && typeof data.text === 'string' && data.text.trim()) {
        lastReasoning = { at: reasonRow.time_created, text: shrinkText(data.text, opts.chars) }
        break
      }
    }

    const toolRow = toolStmt.get(row.id)

    if (toolRow) {
      const data = parseJsonField(toolRow.data)

      if (data) {
        const toolState = data.state || {}

        lastTool = { at: toolRow.time_created,
                     name: data.name || 'tool',
                     status: toolState.status || '',
                     input: toolInputSummary(toolState.input, opts.chars) }
      }
    }

    const busy = row.time_busy != null && (row.time_idle == null || row.time_busy > row.time_idle)
    const partTime = partTimeStmt.get(row.id)
    let latestPartAt = null

    for (const value of [ partTime?.max_created, partTime?.max_updated ]) {
      if (Number.isFinite(value) && (latestPartAt == null || value > latestPartAt))
        latestPartAt = value
    }

    const { status, stale } = classifyBusySession({
      busy,
      idleOutcome: row.idle_outcome,
      rowUpdatedAt: row.time_updated,
      latestPartAt,
      now,
      staleAfter: opts.staleAfter
    })

    if (opts.hideStale && stale)
      continue

    sessions.push({
      id: row.id,
      parent_id: row.parent_id,
      title: row.title,
      directory: row.directory,
      agent: row.agent,
      model: model ? { id: model.id || null, variant: model.variant || null } : null,
      status,
      stale,
      created: row.time_created,
      updated: row.time_updated,
      age_ms: now - row.time_created,
      updated_ago_ms: now - row.time_updated,
      parts: { reasoning: counts.reasoning || 0, tool: counts.tool || 0 },
      task,
      task_id: taskId,
      last_thought: lastReasoning,
      last_tool: lastTool
    })

    if (opts.hideStale && sessions.length >= opts.limit)
      break
  }

  db.close()
  const activeCount = sessions.filter(s => s.status === 'running' && !s.stale).length
  const staleCount = sessions.filter(s => s.stale).length

  return {
    schema: WATCH_SCHEMA,
    db: dbPath,
    now,
    filters: {
      session: opts.session,
      parent: opts.parent,
      dir: opts.session ? null : (opts.anyDir ? null : sessionDir),
      all: opts.all,
      anyDir: opts.anyDir,
      includeSelf: opts.includeSelf,
      limit: opts.limit,
      chars: opts.chars,
      staleAfter: opts.staleAfter,
      hideStale: opts.hideStale
    },
    active_count: activeCount,
    stale_count: staleCount,
    ledgerErrors: state.errors.map(formatIssue),
    sessions
  }
}

function renderWatchHuman(result) {
  const lines = []

  lines.push('Trich — agents')
  lines.push('====================')
  lines.push('DB: ' + result.db)
  lines.push(result.filters.all ? 'Showing active and idle/recent sessions.' : 'Showing active sessions only (use --all for idle/recent, --session ID for one).')
  lines.push('Active: ' + result.active_count + '  Stale: ' + result.stale_count +
    '  Shown: ' + result.sessions.length)
  lines.push('')

  if (result.sessions.length === 0) {
    lines.push('No matching agent sessions.')

    if (result.filters.hideStale)
      lines.push('Stale sessions are hidden by --hide-stale.')
    if (!result.filters.all)
      lines.push('Try `trich-dev watch --all` to include idle/completed sessions.')
    return lines.join('\n') + '\n'
  }

  for (const s of result.sessions) {
    lines.push('[' + s.status + '] ' + (s.title || '(untitled)'))
    lines.push('  id: ' + s.id + (s.parent_id ? '  parent: ' + s.parent_id : ''))
    if (s.task)
      lines.push('  task: ' + s.task.id + ' (' + s.task.status + ', owner ' + s.task.owner + '): ' + s.task.title)
    else if (s.task_id)
      lines.push('  task: ' + s.task_id + ' (not found in ledger)')
    lines.push('  agent: ' + (s.agent || '?') + (s.model?.id ? '  model: ' + s.model.id + (s.model.variant ? ' (' + s.model.variant + ')' : '') : ''))
    lines.push('  age: ' + formatDuration(s.age_ms) + '  updated: ' + formatDuration(Math.max(0, s.updated_ago_ms)) + ' ago' +
      '  parts: ' + s.parts.reasoning + ' reasoning, ' + s.parts.tool + ' tools')
    if (s.last_thought)
      lines.push('  last thought: ' + s.last_thought.text)
    if (s.last_tool)
      lines.push('  last tool: ' + s.last_tool.name + (s.last_tool.status ? ' (' + s.last_tool.status + ')' : '') +
        (s.last_tool.input ? ': ' + s.last_tool.input : ''))
    lines.push('')
  }

  return lines.join('\n')
}

async function main() {
  let opts

  try {
    opts = parseArgs(process.argv.slice(2))
  }
  catch (err) {
    process.stderr.write('trich-dev: ' + err.message + '\n\n' + usage() + '\n')
    process.exitCode = 2
    return
  }

  if (opts.help) {
    process.stdout.write(usage() + '\n')
    return
  }

  if (opts.command !== 'status' && opts.command !== 'watch') {
    process.stderr.write('trich-dev: unknown command: ' + opts.command + '\n\n' + usage() + '\n')
    process.exitCode = 2
    return
  }

  const defaultRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const root = opts.root ? path.resolve(process.cwd(), opts.root) : defaultRoot

  if (!fs.existsSync(root) || !fs.statSync(root).isDirectory()) {
    process.stderr.write('trich-dev: trich root not found: ' + root + '\n')
    process.exitCode = 2
    return
  }

  if (opts.command === 'watch') {
    let result

    try {
      result = await runWatch(opts, root)
    }
    catch (err) {
      process.stderr.write('trich-dev: watch: ' + err.message + '\n')
      process.exitCode = 2
      return
    }
    if (opts.json)
      process.stdout.write(JSON.stringify(result, null, 2) + '\n')
    else
      process.stdout.write(renderWatchHuman(result))
    return
  }

  const state = makeState(root)

  parseLedger(state)
  parseTaskCards(state)
  parseStatusDoc(state)
  parseBench(state)
  parseScenarios(state)

  const digest = buildDigest(state)

  if (opts.check) {
    process.stdout.write(renderCheck(state, opts.json))

    if (state.errors.length > 0)
      process.exitCode = 1
    return
  }

  if (opts.json)
    process.stdout.write(JSON.stringify(digest, null, 2) + '\n')
  else
    process.stdout.write(renderHuman(digest))

  if (state.errors.length > 0)
    process.exitCode = 1
}

main().catch(err => {
  process.stderr.write('trich-dev: ' + (err?.message || String(err)) + '\n')
  process.exitCode = 2
})
