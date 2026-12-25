#!/bin/sh
# weight: 4200 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 175. Todo 136 native host-only Docker Containers/Details UI over the 135
#      bounded `docker` op contract: list/details/back/split/other/refresh,
#      loading/error/unavailable/empty/timeout/truncated/redaction, cancel and
#      stale isolation, native y/n stop confirm + deferred/error/no-mutation
#      policy, capability/role denials, pointer/key/command/A-x/describe-key/
#      script/bury/close/modeline hooks, theme/narrow/tiny/scale2/windowed
#      PPM redraw parity, and safe host_docker logs without token/secret leaks.
D_DIR="$TMP/docker136"
D_WORK="$D_DIR/work"
D_FAKE="$D_DIR/fake-docker-svc.mjs"
mkdir -p "$D_DIR" "$D_WORK"
chmod 700 "$D_DIR"
printf 'work line 1\nwork line 2\n' >"$D_WORK/work.txt"

cat >"$D_FAKE" <<'NODE'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile, hostTokenFile, logFile, modeArg ] = process.argv.slice(2)
const mode = modeArg || 'normal'
const STOP_APPROVED = mode === 'approved' || mode === 'stop-deferred' || mode === 'stop-error'
let seq = 1
let listCalls = 0
let detailsCalls = 0
let dockerSeq = 0
let stopped = new Set()
let pending = new Map()
let containers = makeContainers()
let panes = [ { id: 'pane-1', view: 'view-1', first_line: 0 } ]
let activePane = 'pane-1'
let split = false
let splitOrient = 'horizontal'
let focus = 'view-1'
let ring = [ 'view-1' ]
let connGrant = false
let connStop = false
let hostToken = ''
try { hostToken = Fs.readFileSync(hostTokenFile, 'utf8').trim() } catch {}

const log = Fs.createWriteStream(logFile, { flags: 'a' })
function logreq(obj) { log.write(JSON.stringify(obj) + '\n') }
function send(s, obj) { s.write(JSON.stringify(obj) + '\n') }

function roleRank(role) {
  return (role === 'edit' || role === 'command') ? 2 : (role === 'read-only' ? 1 : 0)
}
function resetState() {
  for (const j of pending.values()) if (j.timer) clearTimeout(j.timer)
  pending = new Map()
  listCalls = 0
  detailsCalls = 0
  dockerSeq = 0
  stopped = new Set()
  containers = mode === 'empty' ? [] : makeContainers()
  panes = [ { id: 'pane-1', view: 'view-1', first_line: 0 } ]
  activePane = 'pane-1'
  split = false
  splitOrient = 'horizontal'
  focus = 'view-1'
  ring = [ 'view-1' ]
}
function makeContainers() {
  if (mode === 'sanitize') {
    return [
      { id: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
        name: 'evil\u001b[31mname\nTOKEN=SUPER_SECRET_TOKEN_136 x',
        image: 'sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef',
        status: 'Up 2 hours\u001b[0m\nTOKEN=STATUS_SECRET_136',
        ports: '127.0.0.1:8443->8443/tcp /home/matt/secret/ports',
        created: '2026-12-25 10:00:00 +0000 UTC',
        command: "sh -c 'curl https://secret.example/private --token=CMD_SECRET_136 --password=HUNTER2_SECRET && sleep 9'" },
      { id: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
        name: 'api', image: 'sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff',
        status: 'Exited (0) 3 minutes ago', ports: '',
        created: '2026-12-25 09:00:00 +0000 UTC',
        command: 'node server.js --token=CMD_SECRET_2_136' },
    ]
  }
  const arr = []
  for (let i = 1; i <= 132; i++) {
    const hex = i.toString(16).padStart(2, '0')
    const id = (hex + 'abcdef0123456789'.repeat(4)).slice(0, 64)
    const image = i % 2 === 1 ? 'sha256:' + hex.repeat(32).slice(0, 64)
                               : 'ghcr.io/example/app:' + i
    const imageShort = image.startsWith('sha256:') ? image.slice(7, 19) : image
    const name = i <= 99 ? 'svc-' + String(i).padStart(2, '0')
                         : 'svx-' + String(i - 100).padStart(2, '0')
    arr.push({ id, name, image, image_short: imageShort,
      status: 'Up ' + i + ' minutes',
      ports: i % 3 === 0 ? '0.0.0.0:' + (8000 + i) + '->80/tcp' : '',
      created: '2026-12-25 10:' + String(i % 60).padStart(2, '0') + ':00 +0000 UTC',
      command: 'cmd-' + i + ' --serve' })
  }
  return arr
}
function listField(c) {
  return { id: c.id, name: c.name, image: c.image, image_short: c.image_short }
}
function detailObj(c) {
  return { id: c.id, name: c.name, image: c.image, image_short: c.image_short,
    status: c.status, ports: c.ports, created: c.created, command: c.command }
}
function findContainer(ref) {
  const clean = String(ref || '')
  for (const c of containers) {
    if (stopped.has(c.id)) continue
    if (c.id === clean || c.name === clean || c.id.startsWith(clean) ||
        c.id.slice(0, 12) === clean.slice(0, 12)) return c
  }
  return null
}
function metaBase(action, dockerId, timeoutMs) {
  return { v: 1, type: 'response', seq, docker_id: dockerId, action,
    runtime_kind: mode === 'sanitize' ? 'docker\nINJECT' : 'docker',
    status: 'ok', timed_out: false, cancelled: false, no_mutation: true,
    read_only: true, truncated: false, output_truncated: false,
    rows_truncated: false, fields_truncated: false, output_bytes: 128,
    output_limit: 262144, rows_limit: 256, timeout_ms: timeoutMs || 5000,
    limits: { max_output_bytes: 262144, max_rows: 256, max_timeout_ms: 30000,
      max_concurrent: 4 } }
}
function listOk(req) {
  const dockerId = 'docker-' + (++dockerSeq)
  if (mode === 'timeout') {
    return { id: req.id, ok: true, ...metaBase('list', dockerId, 15),
      status: 'timed_out', timed_out: true, count: 0, containers: [],
      output_bytes: 0 }
  }
  if (mode === 'truncated') {
    const live = containers.filter(c => !stopped.has(c.id))
    return { id: req.id, ok: true, ...metaBase('list', dockerId, 5000),
      count: 260, truncated: true, rows_truncated: true,
      containers: live.slice(0, 3).map(listField) }
  }
  const live = containers.filter(c => !stopped.has(c.id))
  return { id: req.id, ok: true, ...metaBase('list', dockerId, 5000),
    count: live.length, containers: live.map(listField),
    output_bytes: 176 * live.length }
}
function detailsOk(req, c) {
  const dockerId = 'docker-' + (++dockerSeq)
  if (mode === 'timeout' || mode === 'slow-details-timeout') {
    return { id: req.id, ok: true, ...metaBase('details', dockerId, 15),
      status: 'timed_out', timed_out: true, count: 0, container: null,
      output_bytes: 0 }
  }
  return { id: req.id, ok: true, ...metaBase('details', dockerId, 5000),
    count: 1, container: detailObj(c), output_bytes: 201 }
}
function errResp(req, action, code, error, extra) {
  return { v: 1, id: req.id, type: 'response', ok: false, seq, code, error,
    op: 'docker', action, no_mutation: true, ...extra }
}
function deferredStop(req) {
  return errResp(req, 'stop', 'capability_denied',
    'container stop is deferred pending owner-approved action policy',
    { capability: 'docker-stop', policy: 'deferred',
      reason: 'owner_approval_required', stop_enabled: false,
      read_only: true, no_mutation: true })
}
function settleCancelled(job) {
  const base = { v: 1, id: job.reqId, type: 'response', ok: true, seq,
    docker_id: job.dockerId, action: job.action,
    runtime_kind: 'docker', status: 'cancelled', timed_out: false,
    cancelled: true, no_mutation: true, read_only: true, truncated: false,
    output_truncated: false, rows_truncated: false, fields_truncated: false,
    output_bytes: 0, output_limit: 262144, rows_limit: 256, timeout_ms: 5000,
    limits: { max_output_bytes: 262144, max_rows: 256, max_timeout_ms: 30000,
      max_concurrent: 4 }, count: 0 }
  if (job.action === 'details') base.container = null
  else base.containers = []
  send(job.socket, base)
}
function handleCancel(req, s) {
  const wantReq = req.request_id != null ? String(req.request_id) : ''
  const wantDocker = req.docker_id != null ? String(req.docker_id) : ''
  const matched = []
  for (const [ key, job ] of Array.from(pending.entries())) {
    if (wantReq && job.reqId !== wantReq) continue
    if (wantDocker && job.dockerId !== wantDocker) continue
    matched.push(job)
    pending.delete(key)
  }
  if ((wantReq || wantDocker) && matched.length === 0) {
    send(s, errResp(req, 'cancel', 'not_found', 'no matching running docker request', {}))
    return
  }
  for (const job of matched) if (job.timer) clearTimeout(job.timer)
  send(s, { v: 1, id: req.id, type: 'response', ok: true, seq,
    action: 'cancel', cancelled: matched.length > 0,
    cancelled_count: matched.length,
    docker_ids: matched.map(j => j.dockerId), no_mutation: true })
  for (const job of matched) settleCancelled(job)
}
function finishList(req, s, dockerId) {
  if (mode === 'unavailable')
    return send(s, errResp(req, 'list', 'docker_unavailable',
      'container runtime is unavailable',
      { runtime_kind: 'docker', reason: 'daemon_unavailable' }))
  if (mode === 'first-error' && listCalls === 1)
    return send(s, errResp(req, 'list', 'runtime_unavailable',
      'no container runtime available: neither docker nor podman found on PATH',
      { runtime_kind: 'auto', reason: 'runtime_not_found' }))
  const r = listOk(req)
  if (dockerId) r.docker_id = dockerId
  send(s, r)
}
function finishDetails(req, s, dockerId) {
  if (mode === 'details-missing')
    return send(s, errResp(req, 'details', 'not_found', 'container not found',
      { runtime_kind: 'docker', reason: 'not_found' }))
  if (mode === 'timeout')
    return send(s, { id: req.id, ok: true, ...metaBase('details', dockerId, 15),
      status: 'timed_out', timed_out: true, count: 0, container: null,
      output_bytes: 0 })
  const c = findContainer(req.container || req.container_id)
  if (!c)
    return send(s, errResp(req, 'details', 'not_found', 'container not found',
      { runtime_kind: 'docker', reason: 'not_found' }))
  const r = detailsOk(req, c)
  if (dockerId) r.docker_id = dockerId
  send(s, r)
}
function handleDocker(req, s) {
  const action = req.action || 'list'
  if (action === 'cancel') return handleCancel(req, s)
  if (!connGrant) {
    return send(s, errResp(req, action, 'capability_denied',
      'docker capability denied for this connection',
      { capability: 'docker', policy: 'denied',
        reason: roleRank(req.role) < 2 ? 'role_denied' : 'host_window_required' }))
  }
  if (action === 'list') {
    listCalls++
    if (mode === 'slow' && listCalls === 1) {
      const dockerId = 'docker-' + (++dockerSeq)
      const reqId = req.id
      const timer = setTimeout(() => {
        pending.delete(reqId)
        finishList(req, s, dockerId)
      }, 350)
      pending.set(reqId, { reqId, dockerId, action, timer, socket: s })
      return
    }
    finishList(req, s)
    return
  }
  if (action === 'details') {
    detailsCalls++
    if (mode === 'slow-details' && detailsCalls === 1) {
      const dockerId = 'docker-' + (++dockerSeq)
      const reqId = req.id
      const timer = setTimeout(() => {
        pending.delete(reqId)
        finishDetails(req, s, dockerId)
      }, 350)
      pending.set(reqId, { reqId, dockerId, action, timer, socket: s })
      return
    }
    finishDetails(req, s)
    return
  }
  if (action === 'stop') {
    if (!connStop || mode === 'stop-deferred') return send(s, deferredStop(req))
    if (mode === 'stop-error')
      return send(s, errResp(req, 'stop', 'stop_failed', 'container stop failed',
        { runtime_kind: 'docker', reason: 'stop_failed' }))
    const c = findContainer(req.container || req.container_id)
    if (!c)
      return send(s, errResp(req, 'stop', 'not_found', 'container not found',
        { runtime_kind: 'docker', reason: 'not_found' }))
    stopped.add(c.id)
    send(s, { v: 1, id: req.id, type: 'response', ok: true, seq,
      action: 'stop', stopped: true, container_id: c.id, no_mutation: false })
    return
  }
  send(s, errResp(req, action, 'invalid_request',
    'docker action must be list, details, stop, or cancel', {}))
}

function viewEntry(vid) {
  if (vid === 'view-1')
    return { id: 'view-1', kind: 'editable', surface: 'editable', title: 'work.txt',
      buffer_name: 'work.txt', editable: true, line_count: 2,
      lines: [ 'work line 1', 'work line 2' ],
      cursor: { kind: 'line', line: 0, col: 0 }, selection: { kind: 'none' },
      scroll: { x: 0, y: 0 }, viewport: { cols: 80, rows: 18, first_line: 0 }, actions: [] }
  if (vid === 'view-docker')
    return { id: 'view-docker', kind: 'builtin', surface: 'docker',
      title: 'Docker Containers', editable: false, line_count: 0, rows: [],
      builtin: { surface: 'docker', mode: 'read-only', restore_policy: 'identity', line_count: 0 },
      cursor: { kind: 'line', line: 0, col: 0 }, selection: { kind: 'none' },
      scroll: { x: 0, y: 0 }, viewport: { cols: 80, rows: 18, first_line: 0 }, actions: [] }
  if (vid === 'view-docker-details')
    return { id: 'view-docker-details', kind: 'builtin', surface: 'docker-details',
      title: 'Docker Details', editable: false, line_count: 0, rows: [],
      builtin: { surface: 'docker-details', mode: 'read-only', restore_policy: 'identity', line_count: 0 },
      cursor: { kind: 'line', line: 0, col: 0 }, selection: { kind: 'none' },
      scroll: { x: 0, y: 0 }, viewport: { cols: 80, rows: 18, first_line: 0 }, actions: [] }
  return viewEntry('view-1')
}
function paneNode(p, rect) {
  return { kind: 'pane', id: p.id, view: p.view, rect,
    scroll: { x: 0, y: p.first_line || 0 },
    viewport: { cols: rect.cols, rows: rect.rows, first_line: p.first_line || 0,
      modeline_rows: 1, content_rows: Math.max(0, rect.rows - 1) } }
}
function activeViewEntry() {
  for (const p of panes) if (p.id === activePane) return viewEntry(p.view)
  return viewEntry('view-1')
}
function buildView(viewSchema) {
  let entries = [ viewEntry('view-1') ]
  if (panes.some(p => p.view === 'view-docker') || ring.includes('view-docker'))
    entries.push(viewEntry('view-docker'))
  if (panes.some(p => p.view === 'view-docker-details') || ring.includes('view-docker-details'))
    entries.push(viewEntry('view-docker-details'))
  let root
  if (!split) {
    panes = [ panes[0] ]
    root = paneNode(panes[0], { x: 0, y: 1, cols: 80, rows: 19 })
  } else {
    if (panes.length < 2) panes.push({ id: 'pane-2', view: 'view-docker-details', first_line: 0 })
    let r1, r2
    if (splitOrient === 'vertical') {
      r1 = { x: 0, y: 1, cols: 40, rows: 19 }
      r2 = { x: 40, y: 1, cols: 40, rows: 19 }
    } else {
      r1 = { x: 0, y: 1, cols: 80, rows: 9 }
      r2 = { x: 0, y: 10, cols: 80, rows: 10 }
    }
    root = { kind: 'split', orientation: splitOrient, ratio: 0.5,
      rect: { x: 0, y: 1, cols: 80, rows: 19 },
      children: [ paneNode(panes[0], r1), paneNode(panes[1], r2) ] }
  }
  const ae = activeViewEntry()
  return {
    seq, size: { cols: 80, rows: 20 }, view_schema: viewSchema,
    buffer: { name: ae.buffer_name || ae.title || 'Docker', modified: 0, point: 0 },
    point: { offset: 0, line: 0, col: 0 }, cursor: { x: 0, y: 0 },
    visible_lines: [],
    layout: {
      active_pane: activePane, focus,
      tabs: [ { id: 'tab-1', view: focus, title: ae.title || 'work.txt', kind: ae.kind || 'editable' } ],
      active_tab: 'tab-1', active_tab_index: 0, root,
    },
    views: entries, domain: { attention: [], sessions: [], files: [] },
    ring: ring.slice(),
  }
}
function resetToPrimary() {
  panes = [ { id: 'pane-1', view: 'view-1', first_line: 0 } ]
  activePane = 'pane-1'; split = false; focus = 'view-1'
}
function handleBuiltin(req) {
  const surface = req.surface || ''
  const action = req.action || 'open'
  if (action === 'select') return
  if (action === 'focus') {
    if (surface === 'docker' || surface === 'docker-details') {
      const vid = surface === 'docker' ? 'view-docker' : 'view-docker-details'
      const p = panes.find(p => p.view === vid)
      if (p) { activePane = p.id; focus = vid }
    }
    return
  }
  if (surface === 'docker') {
    ring = [ 'view-1', 'view-docker' ]
    split = false
    panes = [ { id: 'pane-1', view: 'view-docker',
      first_line: panes[0] ? panes[0].first_line || 0 : 0 } ]
    activePane = 'pane-1'; focus = 'view-docker'
  } else if (surface === 'docker-details') {
    if (!ring.includes('view-docker')) ring = [ 'view-1', 'view-docker' ]
    if (!ring.includes('view-docker-details')) ring.push('view-docker-details')
    if (req.open_in === 'split') {
      split = true
      splitOrient = req.orientation === 'vertical' ? 'vertical' : 'horizontal'
      panes = [ { id: 'pane-1', view: (panes[0] && panes[0].view) || 'view-docker', first_line: 0 },
        { id: 'pane-2', view: 'view-docker-details', first_line: 0 } ]
      activePane = 'pane-2'; focus = 'view-docker-details'
    } else {
      split = false
      panes = [ { id: 'pane-1', view: 'view-docker-details', first_line: 0 } ]
      activePane = 'pane-1'; focus = 'view-docker-details'
    }
  }
}
function handleCloseBuffer(req) {
  const vid = req.view || ''
  if (vid === 'view-docker-details') {
    ring = ring.filter(v => v !== 'view-docker-details')
    if (split) {
      split = false
      panes = [ { id: 'pane-1', view: 'view-docker', first_line: 0 } ]
      activePane = 'pane-1'; focus = 'view-docker'
    } else {
      panes = [ { id: 'pane-1', view: 'view-1', first_line: 0 } ]
      activePane = 'pane-1'; focus = 'view-1'
    }
  } else if (vid === 'view-docker') {
    ring = [ 'view-1' ]
    resetToPrimary()
  }
}

const server = Net.createServer((s) => {
  let buf = ''
  let viewSchema = 1
  s.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    for (;;) {
      const nl = buf.indexOf('\n')
      if (nl < 0) break
      const line = buf.slice(0, nl)
      buf = buf.slice(nl + 1)
      if (!line.trim()) continue
      let req
      try { req = JSON.parse(line) } catch { continue }
      const base = { v: 1, id: req.id, type: 'response', ok: true }
      const reqCaps = Array.isArray(req.capabilities) ? req.capabilities : []
      const role = req.role || ''
      const hostTokenOK = !!hostToken && req.host_token === hostToken
      const dockerRequested = reqCaps.includes('docker')
      if (req.op === 'hello') {
        const token = Fs.readFileSync(tokenFile, 'utf8').trim()
        if (req.token !== token) {
          send(s, { ...base, ok: false, code: 'bad_token', error: 'denied' })
          continue
        }
        resetState()
        const roleOk = roleRank(role) >= 2
        connGrant = mode !== 'denied' && mode !== 'nocap' &&
          dockerRequested && roleOk && hostTokenOK
        connStop = connGrant && STOP_APPROVED
        viewSchema = reqCaps.includes('view-window-v1') ? 2 : 1
        const neg = []
        if (reqCaps.includes('view-window-v1')) neg.push('view-window-v1')
        if (reqCaps.includes('view-only-events')) neg.push('view-only-events')
        if (reqCaps.includes('processes') && hostTokenOK && roleOk) neg.push('processes')
        if (reqCaps.includes('process-actions') && hostTokenOK && roleOk) neg.push('process-actions')
        if (connGrant) neg.push('docker')
        logreq({ op: 'hello', id: req.id, role, capabilities: reqCaps,
          host_token_present: !!req.host_token, host_token_ok: hostTokenOK,
          docker_granted: connGrant, stop_granted: connStop, mode })
        send(s, { ...base, protocol: 'trich-context', protocol_version: 1,
          capabilities: [ 'hello', 'view', 'state', 'frame', 'subscribe',
            'builtin-buffers', 'docker', 'view-window-v1', 'view-only-events' ],
          negotiated_capabilities: neg, surface_kinds: [ 'editable', 'builtin' ],
          view_schema: viewSchema,
          docker_access: {
            granted: connGrant,
            actions: [ 'list', 'details', 'cancel' ],
            stop: { granted: connStop,
              policy: connStop ? 'approved' : 'deferred',
              reason: connStop ? 'owner_approved' : 'owner_approval_required' },
          } })
        continue
      }
      logreq({ op: req.op || '', action: req.action || '', id: req.id || '',
        surface: req.surface || '', open_in: req.open_in || '',
        view: req.view || '', container: req.container || '',
        request_id: req.request_id || '', docker_id: req.docker_id || '' })
      if (req.op === 'view') {
        send(s, { ...base, view: buildView(viewSchema) })
      } else if (req.op === 'subscribe') {
        send(s, { ...base, subscriber: 'sub-0', seq })
      } else if (req.op === 'builtin') {
        if (req.action !== 'select') handleBuiltin(req)
        send(s, { ...base, seq, action: req.action || 'open',
          surface: req.surface || '', view: buildView(viewSchema) })
      } else if (req.op === 'view-scroll') {
        const pane = panes.find(p => p.id === req.pane) || panes[0]
        if (pane) pane.first_line = Number(req.y) || 0
        send(s, { ...base, seq, view: buildView(viewSchema) })
      } else if (req.op === 'close-buffer') {
        handleCloseBuffer(req)
        send(s, { ...base, seq, view: buildView(viewSchema) })
      } else if (req.op === 'bury') {
        if (ring.length > 1) {
          ring = ring.filter(v => !v.startsWith('view-docker'))
          resetToPrimary()
        }
        send(s, { ...base, seq, view: buildView(viewSchema) })
      } else if (req.op === 'focus') {
        const pane = panes.find(p => p.id === req.pane)
        if (pane) { activePane = pane.id; focus = pane.view }
        send(s, { ...base, seq, view: buildView(viewSchema) })
      } else if (req.op === 'docker') {
        handleDocker(req, s)
      } else {
        send(s, { ...base, seq })
      }
    }
  })
  s.on('error', () => {})
})
server.listen(sock, () => { Fs.chmodSync(sock, 0o600) })
process.on('SIGTERM', () => {
  for (const j of pending.values()) if (j.timer) clearTimeout(j.timer)
  server.close()
  try { Fs.unlinkSync(sock) } catch {}
  process.exit(0)
})
NODE

D_PID=""
stop_fake() {
  if [ -n "${D_PID:-}" ]; then
    kill -TERM "$D_PID" 2>/dev/null || true
    wait "$D_PID" 2>/dev/null || true
    D_PID=""
  fi
}
start_fake() {
  name=$1
  mode=$2
  stop_fake
  d="$D_DIR/$name"
  rm -rf "$d"
  mkdir -p "$d/runtime" "$d/steps"
  chmod 700 "$d/runtime"
  printf 'svc-token-175-%s\n' "$name" >"$d/runtime/token"
  printf 'host-token-175-%s\n' "$name" >"$d/runtime/host-token"
  chmod 600 "$d/runtime/token" "$d/runtime/host-token"
  node "$D_FAKE" "$d/runtime/context.sock" "$d/runtime/token" \
    "$d/runtime/host-token" "$d/svc.log" "$mode" \
    >"$d/svc.out" 2>"$d/svc.err" &
  D_PID=$!
  i=0
  while [ ! -S "$d/runtime/context.sock" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$D_PID" 2>/dev/null; then
      echo "test: 136 docker fake exited early ($name)" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$d/runtime/context.sock" ] || {
    echo "test: 136 docker fake socket missing ($name)" >&2
    exit 1
  }
}

run_docker_host() {
  name=$1
  script=$3
  shift 3
  d="$D_DIR/$name"
  mkdir -p "$d/steps"
  role="${D_ROLE:-edit}"
  set -- --socket "$d/runtime/context.sock" --token-file "$d/runtime/token" \
    --role "$role" --work "$D_WORK" --no-syntax --exit-after-ready \
    --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width "${D_WIDTH:-800}" --height "${D_HEIGHT:-400}" "$@"
  if [ "${D_NO_HOSTTOKEN:-0}" != 1 ]; then
    set -- "$@" --host-token-file "$d/runtime/host-token"
  fi
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${D_WL:-wayland-test}" \
    timeout 55 "$BIN" "$@" >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 136 docker host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    cat "$d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 136 docker host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

fail() { echo "test: 136 docker $1" >&2; exit 1; }
log_has() { grep -q -- "$2" "$1" || fail "$3 (missing: $2)"; }
log_not() { if grep -q -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

# =========================================================================
# A. Normal list/details/back/split/refresh/modeline/scroll/commands/A-x/stop-deferred.
# =========================================================================
start_fake main normal
cat >"$D_DIR/main.txt" <<'EOF'
command run docker
docker status
docker lines
docker wait 3000
docker status
docker lines
key Down
key End
key Home
docker select 2
docker status
scroll 5
docker status
command run refresh docker
docker wait 3000
key g
docker wait 3000
docker status
key Enter
docker wait 3000
docker status
docker lines
scroll 2
scroll -2
key b
docker wait 3000
docker status
key o
docker wait 3000
docker status
key b
docker wait 3000
command run docker details
docker wait 3000
docker status
docker lines
key Escape
docker status
command run docker
docker wait 3000
docker status
key s
docker status
docker lines
describe-key open
describe-key key s
describe-key open
describe-key key Enter
describe-key open
describe-key key o
describe-key open
describe-key key g
describe-key open
describe-key cancel
key q
docker status
command run docker
docker wait 3000
docker status
EOF
run_docker_host main main "$D_DIR/main.txt" --theme dark
M_OUT="$D_DIR/main/host.out"
M_SVC="$D_DIR/main/svc.log"
log_has "$M_SVC" '"op":"hello".*"docker_granted":true.*"stop_granted":false' "hello docker_access grant/deferred missing"
log_has "$M_OUT" '^info service_docker_access present=1 granted=1 negotiated=1 stop_granted=0 stop_policy=deferred stop_reason=owner_approval_required' "host docker_access parse log missing"
log_has "$M_OUT" '^info host_docker action=open result=ok ok=1 reused=0 source=direct' "docker open log missing"
log_has "$M_OUT" '^info host_docker_list action=list ok=1 rows=128 row_count=132 truncated=1 selection=0 scroll=0 runtime=docker source=poll' "docker list rows/truncation log missing"
log_has "$M_OUT" '^info host_docker_line kind=containers index=0 text="ID            NAME    IMAGE"' "containers header log missing"
log_has "$M_OUT" '^info host_docker_line kind=containers index=1 text="01abcdef0123  svc-01  010101010101  ⏹"' "containers first row log missing"
log_has "$M_OUT" '^info host_docker_scroll action=scroll kind=containers .*moved=1 source=script' "containers scroll log missing"
log_has "$M_OUT" '^info host_docker_action action=refresh result=requested ok=1 source=direct' "refresh docker command log missing"
log_has "$M_OUT" '^info host_docker_action action=refresh result=requested ok=1 source=key' "g key refresh log missing"
log_has "$M_OUT" '^info host_docker_request id=d[0-9]* action=details ok=1 timeout_ms=5000 container=03abcdef0123 source=key' "details request log missing"
log_has "$M_OUT" '^info host_docker_details action=details ok=1 container=03abcdef0123 lines=8 scroll=0 source=poll' "details ready log missing"
log_has "$M_OUT" '^info host_docker_line kind=details index=0 text="Docker > 03abcdef0123"' "details breadcrumb log missing"
log_has "$M_OUT" '^info host_docker_line kind=details index=2 text="Name     svc-03"' "details Name line missing"
log_has "$M_OUT" '^info host_docker_line kind=details index=4 text="Status   Up 3 minutes"' "details Status line missing"
log_has "$M_OUT" '^info host_docker_line kind=details index=7 text="Command  cmd-3 --serve"' "details Ports line missing"
log_has "$M_OUT" '^info host_docker_scroll action=scroll kind=details .*moved=0' "details scroll log missing"
log_has "$M_OUT" '^info host_docker_action action=details result=open ok=1 split=1 .*source=key' "other-pane split details log missing"
log_has "$M_OUT" '^info script_step .*command=command run docker details .*response_ok=1' "details command step failed"
log_has "$M_OUT" '^info script_step .*command=command run docker .*response_ok=1' "docker command step failed"
log_has "$M_OUT" '^info host_docker_status active=1 kind=containers .*details_in_flight=0' "containers not active after commands"
log_has "$M_OUT" '^info host_docker_stop action=stop ok=0 code=capability_denied capability=docker-stop policy=deferred reason=owner_approval_required stop_enabled=0 read_only=1 no_mutation=1 container=03abcdef0123 rows=128 denied=1 mode=host_policy source=key' "host deferred stop log missing"
log_not "$M_OUT" 'host_prompt active=1 kind=docker-stop' "deferred stop should not open confirm"
log_not "$M_SVC" '"op":"docker","action":"stop"' "deferred stop must not send stop op"
log_has "$M_OUT" 'describe-key.*stop container\|stop container' "describe-key stop-container command missing"
log_has "$M_OUT" '^info host_docker_status active=0' "q bury did not clear docker status"
log_has "$M_OUT" '^info host_docker_status active=1 kind=containers ' "reopen after bury missing"
check_ppm_ink "$D_DIR/main/final.ppm" 800 400 50
stop_fake

# A-x palette discovers docker command.
start_fake ax normal
cat >"$D_DIR/ax.txt" <<'EOF'
key A-x
text docker
key Enter
docker wait 3000
docker status
EOF
run_docker_host ax ax "$D_DIR/ax.txt" --theme dark
log_has "$D_DIR/ax/host.out" '^info host_docker action=open result=ok ' "A-x docker open missing"
log_has "$D_DIR/ax/host.out" '^info host_docker_list action=list ok=1 rows=128 ' "A-x docker list missing"
stop_fake

# Pointer clicks: row, stop icon, details back link/breadcrumb.
start_fake pointer normal
cat >"$D_DIR/pointer.txt" <<'EOF'
docker open
docker wait 3000
click active 1 36
docker status
click active 1 2
docker wait 3000
docker status
click active 0 2
docker wait 3000
docker status
EOF
run_docker_host pointer pointer "$D_DIR/pointer.txt" --theme dark
P_OUT="$D_DIR/pointer/host.out"
log_has "$P_OUT" '^info host_docker_click kind=stop hit=1 row=0 col=36 source=pointer' "pointer stop icon hit missing"
log_has "$P_OUT" '^info host_docker_click kind=row hit=1 row=0 col=2 source=pointer' "pointer row hit missing"
log_has "$P_OUT" '^info host_docker_request id=d[0-9]* action=details .*container=01abcdef0123' "pointer row details request missing"
log_has "$P_OUT" '^info host_docker_click kind=back hit=1 row=0 col=2 source=pointer' "pointer details back link missing"
log_has "$P_OUT" '^info host_docker action=open result=ok ok=1 reused=1 source=pointer' "pointer back did not reopen containers"
stop_fake

# =========================================================================
# B. Loading, cancel vs stale isolation for list and details.
# =========================================================================
start_fake slow slow
cat >"$D_DIR/slow.txt" <<'EOF'
docker open
docker status
docker refresh
docker status
docker wait 3000
docker status
docker lines
EOF
run_docker_host slow slow "$D_DIR/slow.txt"
S_OUT="$D_DIR/slow/host.out"
log_has "$S_OUT" '^info host_docker_status active=1 kind=containers .*list_in_flight=1 list_state=1 .*pending=1' "loading state before refresh missing"
log_has "$S_OUT" '^info host_docker_cancel id=d[0-9]* ok=1 response_ok=1 code= ' "refresh cancel request missing"
log_has "$S_OUT" '^info host_docker_result id=d[0-9]* action=list ok=1 stale=1 cancelled=1' "cancelled stale response missing"
log_has "$S_OUT" '^info host_docker_list action=list ok=1 rows=128 row_count=132 ' "new list after cancel missing"
log_has "$D_DIR/slow/svc.log" '"op":"docker","action":"cancel".*"request_id":"d[0-9]*"' "cancel action/request_id contract missing"
stop_fake

start_fake slowd slow-details
cat >"$D_DIR/slowd.txt" <<'EOF'
docker open
docker wait 3000
docker details
docker status
docker refresh
docker wait 3000
docker status
docker lines
EOF
run_docker_host slowd slowd "$D_DIR/slowd.txt"
SD_OUT="$D_DIR/slowd/host.out"
log_has "$SD_OUT" '^info host_docker_status active=1 kind=details .*details_in_flight=1 details_state=1 ' "details loading state missing"
log_has "$SD_OUT" '^info host_docker_cancel id=d[0-9]* ok=1 response_ok=1 ' "details cancel missing"
log_has "$SD_OUT" '^info host_docker_result id=d[0-9]* action=details ok=1 stale=1 cancelled=1' "details stale cancel missing"
log_has "$SD_OUT" '^info host_docker_details action=details ok=1 container=01abcdef0123 ' "details refresh result missing"
stop_fake

# =========================================================================
# C. Timeout / unavailable / recovery / empty / truncated / missing details.
# =========================================================================
start_fake timeout timeout
cat >"$D_DIR/timeout.txt" <<'EOF'
docker open
docker wait 3000
docker status
docker lines
EOF
run_docker_host timeout timeout "$D_DIR/timeout.txt"
T_OUT="$D_DIR/timeout/host.out"
log_has "$T_OUT" '^info host_docker_list action=list ok=0 code=timed_out rows=0 .*timed_out=1' "list timeout state missing"
log_has "$T_OUT" '^info host_docker_line kind=containers index=0 text="Docker request timed out"' "list timeout line missing"
stop_fake

start_fake firsterror first-error
cat >"$D_DIR/firsterror.txt" <<'EOF'
docker open
docker wait 3000
docker status
docker lines
key g
docker wait 3000
docker status
EOF
run_docker_host firsterror firsterror "$D_DIR/firsterror.txt"
FE_OUT="$D_DIR/firsterror/host.out"
log_has "$FE_OUT" '^info host_docker_list action=list ok=0 code=runtime_unavailable rows=0 ' "runtime_unavailable error state missing"
log_has "$FE_OUT" '^info host_docker_line kind=containers index=0 text="Container runtime unavailable"' "runtime unavailable line missing"
log_has "$FE_OUT" '^info host_docker_list action=list ok=1 rows=128 row_count=132 ' "refresh after error missing"
stop_fake

start_fake unavailable unavailable
cat >"$D_DIR/unavailable.txt" <<'EOF'
docker open
docker wait 3000
docker status
docker lines
EOF
run_docker_host unavailable unavailable "$D_DIR/unavailable.txt"
log_has "$D_DIR/unavailable/host.out" '^info host_docker_list action=list ok=0 code=docker_unavailable ' "docker_unavailable state missing"
log_has "$D_DIR/unavailable/host.out" '^info host_docker_line kind=containers index=0 text="Docker unavailable"' "docker unavailable line missing"
stop_fake

start_fake empty empty
cat >"$D_DIR/empty.txt" <<'EOF'
docker open
docker wait 3000
docker status
docker lines
EOF
run_docker_host empty empty "$D_DIR/empty.txt"
E_OUT="$D_DIR/empty/host.out"
log_has "$E_OUT" '^info host_docker_list action=list ok=1 rows=0 row_count=0 truncated=0 selection=-1' "empty list state missing"
log_has "$E_OUT" '^info host_docker_line kind=containers index=0 text="No containers"' "empty line missing"
stop_fake

start_fake truncated truncated
cat >"$D_DIR/truncated.txt" <<'EOF'
docker open
docker wait 3000
docker status
EOF
run_docker_host truncated truncated "$D_DIR/truncated.txt"
TR_OUT="$D_DIR/truncated/host.out"
log_has "$TR_OUT" '^info host_docker_list action=list ok=1 rows=3 row_count=260 truncated=1 selection=0' "service truncated list state missing"
log_has "$TR_OUT" '^info host_docker_status .*rows=3 row_count=260 truncated=1' "truncated status missing"
stop_fake

start_fake missing details-missing
cat >"$D_DIR/missing.txt" <<'EOF'
docker open
docker wait 3000
docker details
docker wait 3000
docker status
docker lines
EOF
run_docker_host missing missing "$D_DIR/missing.txt"
MI_OUT="$D_DIR/missing/host.out"
log_has "$MI_OUT" '^info host_docker_details action=details ok=0 code=not_found container=01abcdef0123 ' "details not_found state missing"
log_has "$MI_OUT" '^info host_docker_line kind=details index=1 text="Container not found"' "details not_found line missing"
stop_fake

# =========================================================================
# D. Sanitize/redaction defense in depth (raw hostile fields from fake).
# =========================================================================
start_fake sanitize sanitize
cat >"$D_DIR/sanitize.txt" <<'EOF'
docker open
docker wait 3000
docker status
docker lines
docker details
docker wait 3000
docker status
docker lines
EOF
run_docker_host sanitize sanitize "$D_DIR/sanitize.txt"
SA_OUT="$D_DIR/sanitize/host.out"
log_has "$SA_OUT" 'runtime=docker INJECT' "runtime sanitization missing"
log_has "$SA_OUT" '<redacted>' "token/password redaction missing"
log_has "$SA_OUT" '\[url\]' "URL redaction missing"
log_has "$SA_OUT" '\[path\]' "absolute path redaction missing"
for secret in SUPER_SECRET_TOKEN_136 HUNTER2_SECRET CMD_SECRET_136 CMD_SECRET_2_136 \
              STATUS_SECRET_136 https://secret.example /home/matt/secret; do
  if grep -Fq "$secret" "$SA_OUT" "$D_DIR/sanitize/host.err" "$D_DIR/sanitize/svc.log" 2>/dev/null; then
    fail "secret/URL/path leaked into logs: $secret"
  fi
done
if LC_ALL=C grep -q "$(printf '\033')" "$SA_OUT" "$D_DIR/sanitize/host.err"; then
  fail "raw control byte leaked into host logs"
fi
stop_fake

# =========================================================================
# E. Stop action: approved fake confirm/cancel/success/refresh, pointer stop,
#    service deferred/error/stale recheck.
# =========================================================================
start_fake stopok approved
cat >"$D_DIR/stopok.txt" <<'EOF'
docker open
docker wait 3000
click active 1 36
key Escape
key s
key n
key s
key y
docker wait 3000
docker status
command run refresh docker
docker wait 3000
docker status
docker lines
EOF
run_docker_host stopok approved "$D_DIR/stopok.txt" --theme dark
SO_OUT="$D_DIR/stopok/host.out"
log_has "$SO_OUT" '^info host_prompt active=1 kind=docker-stop ' "approved stop did not open native y/n confirm"
log_has "$SO_OUT" '^info host_docker_action action=stop result=confirm ok=1 .*source=pointer' "pointer stop icon did not open confirm"
log_has "$SO_OUT" '^info host_docker_action action=stop result=noop ok=1 .*reason=cancel source=key' "stop confirm Escape cancel missing"
log_has "$SO_OUT" '^info host_docker_action action=stop result=noop ok=1 .*reason=no source=key' "stop confirm n cancel missing"
log_has "$SO_OUT" '^info host_docker_stop action=stop ok=1 container=01abcdef0123 rows=127 selection=0 source=poll' "approved stop success row removal missing"
log_has "$SO_OUT" '^info host_docker_action action=stop result=allowed ok=1 response_ok=1 .*decision=allowed reason=stopped source=poll .*no_mutation=0' "approved stop allowed log missing"
log_has "$SO_OUT" '^info host_docker_list action=list ok=1 rows=128 row_count=131 ' "refresh after stop did not remove container"
log_has "$D_DIR/stopok/svc.log" '"op":"docker","action":"stop".*"container":"01abcdef0123' "service did not receive stop request"
stop_fake

start_fake stopsvcdef stop-deferred
cat >"$D_DIR/stopsvcdef.txt" <<'EOF'
docker open
docker wait 3000
key s
key y
docker wait 3000
docker status
docker lines
EOF
run_docker_host stopsvcdef stop-deferred "$D_DIR/stopsvcdef.txt"
SSD_OUT="$D_DIR/stopsvcdef/host.out"
log_has "$SSD_OUT" '^info host_prompt active=1 kind=docker-stop ' "service deferred stop prompt missing"
log_has "$SSD_OUT" '^info host_docker_stop action=stop ok=0 code=capability_denied capability=docker-stop policy=deferred reason=owner_approval_required stop_enabled=0 read_only=1 no_mutation=1 container=01abcdef0123 rows=128' "service deferred stop response log missing"
log_has "$SSD_OUT" '^info host_docker_action action=stop result=denied ok=0 response_ok=0 code=capability_denied decision=denied reason=owner_approval_required' "service deferred action log missing"
log_has "$SSD_OUT" '^info host_docker_status active=1 kind=containers .*rows=128 .*stop_in_flight=0' "service deferred stop did not keep row"
log_has "$D_DIR/stopsvcdef/svc.log" '"op":"docker","action":"stop"' "service deferred stop op missing"
stop_fake

start_fake stopserr stop-error
cat >"$D_DIR/stopserr.txt" <<'EOF'
docker open
docker wait 3000
key s
key y
docker wait 3000
docker status
docker lines
EOF
run_docker_host stopserr stop-error "$D_DIR/stopserr.txt"
SSE_OUT="$D_DIR/stopserr/host.out"
log_has "$SSE_OUT" '^info host_docker_stop action=stop ok=0 code=stop_failed capability= policy= reason=stop_failed stop_enabled=0 read_only=0 no_mutation=1 container=01abcdef0123 rows=128' "stop_failed response log missing"
log_has "$SSE_OUT" '^info host_docker_action action=stop result=failed ok=0 response_ok=0 code=stop_failed decision=denied reason=stop_failed' "stop_failed action log missing"
log_has "$SSE_OUT" '^info host_docker_status active=1 kind=containers .*rows=128 .*stop_in_flight=0' "stop_failed did not keep row"
stop_fake

start_fake stalestop approved
cat >"$D_DIR/stalestop.txt" <<'EOF'
docker open
docker wait 3000
key s
docker refresh
docker wait 3000
key y
docker wait 3000
docker status
EOF
run_docker_host stalestop approved "$D_DIR/stalestop.txt"
ST_OUT="$D_DIR/stalestop/host.out"
log_has "$ST_OUT" '^info host_docker_action action=stop result=stale ok=0 response_ok=0 code=stale_row decision=noop reason=list_changed' "stale confirm recheck missing"
log_not "$D_DIR/stalestop/svc.log" '"op":"docker","action":"stop"' "stale confirm must not send stop"
stop_fake

# =========================================================================
# F. Capability/role/no-token denials: no docker op, no builtin op, no data.
# =========================================================================
start_fake readonly normal
cat >"$D_DIR/deny.txt" <<'EOF'
command run docker
docker status
EOF
D_ROLE=read-only run_docker_host readonly normal "$D_DIR/deny.txt"
RO_OUT="$D_DIR/readonly/host.out"
log_has "$RO_OUT" '^info service_docker_access present=1 granted=0 negotiated=0' "read-only hello docker_access denial missing"
log_has "$RO_OUT" '^info host_docker action=open result=denied ok=0 code=capability_denied ' "read-only open denial missing"
log_not "$D_DIR/readonly/svc.log" '"op":"docker"' "read-only host sent docker op"
log_not "$D_DIR/readonly/svc.log" '"op":"builtin"' "read-only host sent builtin op"
stop_fake

start_fake denied denied
D_ROLE=edit run_docker_host denied denied "$D_DIR/deny.txt"
log_has "$D_DIR/denied/host.out" '^info host_docker action=open result=denied ok=0 code=capability_denied ' "service denied capability open log missing"
log_not "$D_DIR/denied/svc.log" '"op":"docker"' "denied host sent docker op"
stop_fake

start_fake notoken normal
D_NO_HOSTTOKEN=1 run_docker_host notoken normal "$D_DIR/deny.txt"
NT_OUT="$D_DIR/notoken/host.out"
log_has "$NT_OUT" '^info host_docker action=open result=denied ok=0 code=capability_denied ' "no-token open denial missing"
log_has "$D_DIR/notoken/svc.log" '"op":"hello".*"host_token_present":false.*"docker_granted":false' "no-token hello should not grant docker"
log_not "$D_DIR/notoken/svc.log" '"op":"docker"' "no-token host sent docker op"
stop_fake

# =========================================================================
# G. PPM visual matrix: themes, split, narrow/tiny, windowed, scale2, parity.
# =========================================================================
cat >"$D_DIR/visual.txt" <<'EOF'
docker open
docker wait 3000
key Down
key Down
key Enter
docker wait 3000
EOF
for theme in dark light modern-dark modern-light; do
  start_fake "theme-$theme" normal
  D_WIDTH=800 D_HEIGHT=400 run_docker_host "theme-$theme" "theme-$theme" "$D_DIR/visual.txt" --theme "$theme"
  log_has "$D_DIR/theme-$theme/host.out" '^info host_docker_list action=list ok=1 rows=128 ' "theme $theme containers missing"
  [ -s "$D_DIR/theme-$theme/final.ppm" ] || fail "theme $theme PPM missing"
  check_ppm_ink "$D_DIR/theme-$theme/final.ppm" 800 400 50
  stop_fake
done

start_fake split normal
cat >"$D_DIR/split.txt" <<'EOF'
docker open
docker wait 3000
key o
docker wait 3000
docker status
EOF
run_docker_host split split "$D_DIR/split.txt" --theme dark
log_has "$D_DIR/split/host.out" '^info host_docker_action action=details result=open ok=1 split=1 ' "split details open missing"
log_has "$D_DIR/split/host.out" '^info host_docker_status active=1 kind=details ' "split details active missing"
check_ppm_ink "$D_DIR/split/final.ppm" 800 400 50
stop_fake

start_fake narrow normal
D_WIDTH=360 D_HEIGHT=240 run_docker_host narrow narrow "$D_DIR/visual.txt" --theme dark
check_ppm_ink "$D_DIR/narrow/final.ppm" 360 240 30
stop_fake

start_fake tiny normal
D_WIDTH=240 D_HEIGHT=180 run_docker_host tiny tiny "$D_DIR/visual.txt" --theme light
check_ppm_ink "$D_DIR/tiny/final.ppm" 240 180 20
stop_fake

start_fake windowed normal
cat >"$D_DIR/windowed.txt" <<'EOF'
docker open
docker wait 3000
docker status
EOF
run_docker_host windowed windowed "$D_DIR/windowed.txt" --theme dark --windowed-view
log_has "$D_DIR/windowed/host.out" '^info service_window mode=windowed schema=2' "windowed negotiation missing"
log_has "$D_DIR/windowed/host.out" '^info host_docker_list action=list ok=1 rows=128 ' "windowed docker list missing"
check_ppm_ink "$D_DIR/windowed/final.ppm" 800 400 50
stop_fake

cat >"$D_DIR/parity.txt" <<'EOF'
docker open
docker wait 3000
key Down
docker wait 3000
scroll 4
docker wait 3000
key Enter
docker wait 3000
EOF
start_fake parity-partial normal
D_WIDTH=800 D_HEIGHT=400 run_docker_host parity-partial parity-partial "$D_DIR/parity.txt" --theme dark
if ! grep -q '^info redraw .*full=0 ' "$D_DIR/parity-partial/host.out"; then
  fail "partial docker redraw never used"
fi
stop_fake
start_fake parity-full normal
D_WIDTH=800 D_HEIGHT=400 run_docker_host parity-full parity-full "$D_DIR/parity.txt" --theme dark --full-redraw
if grep -q '^info redraw .*full=0 ' "$D_DIR/parity-full/host.out"; then
  fail "--full-redraw emitted partial docker frame"
fi
stop_fake
# Compare only stable post-wait snapshots (step-02/04/06/08) and the final
# frame so async service-response timing cannot race the per-action PPM.
for n in 02 04 06 08; do
  cmp -s "$D_DIR/parity-partial/steps/step-$n.ppm" \
    "$D_DIR/parity-full/steps/step-$n.ppm" || \
    fail "docker partial/full step PPM differs: step-$n.ppm"
done
cmp -s "$D_DIR/parity-partial/final.ppm" "$D_DIR/parity-full/final.ppm" || fail "docker partial/full final PPM differs"

# Scale=2 private Weston: pointer stop hit + doubled PPM dimensions.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$D_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$D_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || { cat "$D_DIR/weston-s2.log" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || { cat "$D_DIR/weston-s2.log" >&2; exit 1; }
start_fake scale2 normal
cat >"$D_DIR/scale2.txt" <<'EOF'
docker open
docker wait 3000
click active 1 36
key Escape
EOF
D_WL=wayland-test-s2 D_WIDTH=800 D_HEIGHT=400 \
  run_docker_host scale2 scale2 "$D_DIR/scale2.txt" --theme dark
log_has "$D_DIR/scale2/host.out" '^info host_docker_click kind=stop hit=1 row=0 col=36 source=pointer' "scale2 stop icon hit missing"
S2DIM=$(node - "$D_DIR/scale2/final.ppm" <<'NODE'
const Fs = require('fs'); const b = Fs.readFileSync(process.argv[2]); let p = 0
function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
tok(); const w = Number(tok()), h = Number(tok()); tok(); process.stdout.write(w + 'x' + h)
NODE
)
[ "$S2DIM" = "1600x800" ] || fail "scale2 PPM dimensions unexpected: $S2DIM"
stop_fake
kill -TERM -"$WESTON2_PID" 2>/dev/null || kill -TERM "$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""

# =========================================================================
# H. Token non-leak across all host logs/output.
# =========================================================================
for tokf in "$D_DIR"/*/runtime/token "$D_DIR"/*/runtime/host-token; do
  [ -f "$tokf" ] || continue
  tok=$(cat "$tokf")
  if grep -aFq "$tok" "$D_DIR"/*/host.out "$D_DIR"/*/host.err \
     "$D_DIR"/*/svc.out "$D_DIR"/*/svc.err "$D_DIR"/*/svc.log 2>/dev/null; then
    fail "token leaked into logs: $tokf"
  fi
done
if find "$D_DIR" \( -name '*.out' -o -name '*.err' -o -name '*.log' \) -print0 | \
   xargs -0 grep -lF 'SUPER_SECRET_TOKEN_136\|HUNTER2_SECRET\|CMD_SECRET_136\|/home/matt/secret\|secret.example' 2>/dev/null | \
   grep -v '/svc.log$' | grep -q .; then
  fail "secret/URL/path leaked into host logs"
fi

echo "test: PASS 175 docker containers/details UI contract, stop policy, cancel/stale, redaction, denials, PPMs"
