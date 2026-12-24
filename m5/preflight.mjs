#!/usr/bin/env node

// M5-T4 environment preflight / blocker report.
//
// Detects the exact M5-T5 environment blockers (Docker/Podman runtime and
// provider auth for a live opencode tool/diff run) without reading or printing
// any credential values. Credential/config files are only stat'ed (existence/
// type/mode/size); environment variables are checked for presence only and
// their names are reported, never their values. Prints a deterministic JSON
// summary (schema trich-m5-preflight v1). Default exit 0; --require-ready exits
// 1 while any blocker remains. Never runs docker info subcommands that could
// reach a daemon, and never reads auth.json or provider config contents.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'

const requireReady = Process.argv.includes('--require-ready')
const env = Process.env
const home = env.HOME || ''
const xdgData = env.XDG_DATA_HOME || (home ? Path.join(home, '.local', 'share') : '')
const xdgConfig = env.XDG_CONFIG_HOME || (home ? Path.join(home, '.config') : '')

function findOnPath(name) {
  const dirs = (env.PATH || '').split(':').filter(Boolean)

  for (const dir of dirs) {
    const candidate = Path.join(dir, name)

    try {
      const st = Fs.statSync(candidate)

      if (st.isFile() && (st.mode & 0o111) != 0)
        return candidate
    }
    catch {
    }
  }
  return null
}

function commandInfo(name) {
  const path = findOnPath(name)

  if (!path)
    return { available: false, path: null, version: null }
  const r = spawnSync(path, [ '--version' ], {
    encoding: 'utf8', timeout: 3000, maxBuffer: 64 * 1024,
  })
  const out = (r.status == 0 ? (r.stdout || '') : (r.stdout || r.stderr || ''))
    .split('\n').map(s => s.trim()).filter(Boolean)[ 0 ] || null

  return { available: true, path, version: out, exit_code: r.status }
}

function socketInfo(path) {
  if (!path)
    return { path: null, exists: false, is_socket: false, mode: null }
  try {
    const st = Fs.statSync(path)

    return {
      path,
      exists: true,
      is_socket: st.isSocket(),
      mode: (st.mode & 0o777).toString(8),
    }
  }
  catch {
    return { path, exists: false, is_socket: false, mode: null }
  }
}

function statOnly(file) {
  try {
    const st = Fs.statSync(file)

    return {
      path: file,
      exists: true,
      kind: st.isFile() ? 'file' : (st.isDirectory() ? 'dir' : 'other'),
      mode: (st.mode & 0o777).toString(8),
      size_bytes: st.size,
      contents_read: false,
    }
  }
  catch {
    return { path: file, exists: false, kind: null, mode: null, size_bytes: null, contents_read: false }
  }
}

const docker = commandInfo('docker')
const podman = commandInfo('podman')
const dockerSockets = [
  '/var/run/docker.sock',
  '/run/docker.sock',
].map(socketInfo)
const podmanSockets = [
  '/run/podman/podman.sock',
  env.XDG_RUNTIME_DIR ? Path.join(env.XDG_RUNTIME_DIR, 'podman', 'podman.sock') : null,
].filter(Boolean).map(socketInfo)
const anyRuntimeSocket = [ ...dockerSockets, ...podmanSockets ].some(s => s.exists && s.is_socket)
const containerRuntimeAvailable = docker.available || podman.available || anyRuntimeSocket

const opencode = commandInfo('opencode')
const opencodeVersionText = opencode.version || ''
const opencodeIs244 = opencodeVersionText.includes('2.4.4')
const localSubstitute = {
  kind: 'local-opencode-v2.4.4-server-process',
  required_version: '2.4.4',
  opencode_available: opencode.available,
  opencode_path: opencode.path,
  opencode_version: opencode.version,
  version_matches_2_4_4: opencodeIs244,
  available: opencode.available && opencodeIs244,
  path_used_in_m4: 'node m4/real-smoke.mjs',
  launcher: 'node m4/opencode-launch.mjs --work DIR --state-dir DIR',
  covers: [
    'HTTP Basic auth gate, /api/session discovery, live SSE',
    'prompt/steer/interrupt, form question reply/cancel, permission preflight/answer',
    'file open/edit/save, restore-save + context restart with server/session survival',
    'restored async HTTP reattach + /message history reload + secret non-leak',
  ],
  does_not_cover: [
    'real Docker/Podman agent container orchestration',
    'provider-backed live tool output/diff events (prompt fails without provider credentials)',
  ],
}

const authConfigFiles = [
  xdgData ? Path.join(xdgData, 'opencode', 'auth.json') : null,
  xdgConfig ? Path.join(xdgConfig, 'opencode', 'auth.json') : null,
  xdgConfig ? Path.join(xdgConfig, 'opencode', 'opencode.json') : null,
  xdgConfig ? Path.join(xdgConfig, 'opencode', 'opencode.jsonc') : null,
  home ? Path.join(home, '.opencode', 'auth.json') : null,
].filter(Boolean).map(statOnly)

// Provider key env names only; values are never read into the report.
const providerEnvNames = [
  'OPENAI_API_KEY',
  'ANTHROPIC_API_KEY',
  'GEMINI_API_KEY',
  'GOOGLE_GENERATIVE_AI_API_KEY',
  'OPENROUTER_API_KEY',
  'GROQ_API_KEY',
  'XAI_API_KEY',
  'DEEPSEEK_API_KEY',
  'MISTRAL_API_KEY',
  'AZURE_OPENAI_API_KEY',
  'COHERE_API_KEY',
  'TOGETHER_API_KEY',
  'FIREWORKS_API_KEY',
  'PERPLEXITY_API_KEY',
  'CEREBRAS_API_KEY',
  'AWS_ACCESS_KEY_ID',
  'AWS_SECRET_ACCESS_KEY',
  'GOOGLE_APPLICATION_CREDENTIALS',
]
const providerEnvPresent = providerEnvNames.filter(name =>
  Object.prototype.hasOwnProperty.call(env, name))
const configFilesPresent = authConfigFiles.filter(f => f.exists).map(f => f.path)
const providerAuthConfigured = providerEnvPresent.length > 0 || configFilesPresent.length > 0
// The M4 local opencode serve launcher uses a private HOME/XDG tree and inherits
// only process environment variables. Host HOME config files are therefore not
// visible to the isolated server (or to an agent container unless explicitly
// mounted); provider env keys are. Credential file contents are never read.
const providerAuthAvailableIsolated = providerEnvPresent.length > 0

const blockers = []

if (!containerRuntimeAvailable) {
  blockers.push({
    id: 'container-runtime',
    kind: 'docker-podman',
    blocked: true,
    summary: 'No Docker/Podman binary or container socket is available in this environment.',
    evidence: {
      docker,
      podman,
      docker_sockets: dockerSockets,
      podman_sockets: podmanSockets,
      docker_host_env_set: Boolean(env.DOCKER_HOST),
    },
    unblock: [
      'Provide Docker or Podman on the host (binary on PATH and reachable daemon/socket).',
      'Run the agent container with only its own context runtime-dir/socket mount and capability token/role; never mount other contexts or host credentials.',
      'Re-run: node m5/preflight.mjs --require-ready',
    ],
  })
}

if (!providerAuthAvailableIsolated) {
  blockers.push({
    id: 'provider-auth',
    kind: 'model-provider',
    blocked: true,
    summary: providerAuthConfigured
      ? 'Host provider config files are present, but no provider API-key env var is visible to an isolated/containerized opencode serve (private HOME/XDG); values were not read/printed.'
      : 'No model-provider auth config or provider API-key env var was detected (values not read/printed).',
    evidence: {
      config_files_stat_only: authConfigFiles,
      provider_env_names_present: providerEnvPresent,
      provider_env_values_read: false,
      credential_file_contents_read: false,
      host_provider_config_present: providerAuthConfigured,
      isolated_serve_provider_auth_available: providerAuthAvailableIsolated,
      isolated_real_smoke_note: 'm4/real-smoke.mjs runs opencode serve with a private HOME/XDG tree, so it tests protocol/auth without any host provider credentials; a provider-backed live tool/diff run needs provider auth configured for that isolated/container environment.',
    },
    unblock: [
      'Configure a model provider for opencode on the host (for example `opencode auth login` or provider-specific env vars in the environment that launches the isolated opencode server/container).',
      'Never commit or paste provider secrets into repo files, fixtures, logs, restore files, or issue reports.',
      'Verify with a prompt that produces tool/edit/diff events, then run the M5 workflow with --opencode-url/--opencode-token-env and record findings.',
    ],
  })
}

const summary = {
  schema: 'trich-m5-preflight',
  version: 1,
  blocked: blockers.length > 0,
  blocker_ids: blockers.map(b => b.id),
  blockers,
  container_runtime: {
    available: containerRuntimeAvailable,
    docker,
    podman,
    docker_sockets: dockerSockets,
    podman_sockets: podmanSockets,
    docker_host_env_set: Boolean(env.DOCKER_HOST),
  },
  provider_auth: {
    configured: providerAuthConfigured,
    host_config_present: providerAuthConfigured,
    isolated_serve_available: providerAuthAvailableIsolated,
    config_files_present: configFilesPresent,
    config_files_stat_only: authConfigFiles,
    provider_env_names_present: providerEnvPresent,
    provider_env_values_read: false,
    credential_file_contents_read: false,
  },
  opencode,
  local_substitute: localSubstitute,
  host_unblock_checklist: [
    '1. On the host with Docker/Podman + a configured model provider run: node m5/preflight.mjs --require-ready (expect blocked=false).',
    '2. Confirm the container runtime and a per-context opencode server/container (unique runtime dir, workspace bind mount, per-instance capability token/roles; no other contexts or host credentials mounted).',
    '3. Configure provider auth for the isolated/containerized opencode environment without writing secrets into the repo; confirm a real prompt emits tool/edit/diff events.',
    '4. Run the local v2.4.4 substitute smoke: node m4/real-smoke.mjs; then run the M5 gate: node m5/check.mjs (and ./m5/workflow-host.sh at the merged M5-T1/T2/T3 tip).',
    '5. Start the Go context service with --opencode-url + --opencode-token-env pointing at that server/container; run the M5 combined workflow with a real provider prompt and verify attention/diff/open-file/edit/save, detach/reattach, restore, and secret non-leak in logs/state/restore.',
    '6. Record exact commands/results in m5/README.md and unblock M5-T5 (or split any remaining security caveats into follow-ups).',
  ],
}

Process.stdout.write(JSON.stringify(summary, null, 2) + '\n')
if (requireReady && summary.blocked)
  Process.exit(1)
