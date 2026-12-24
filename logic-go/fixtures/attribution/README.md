# Synthetic attribution metadata fixture (todo 062)

No real host data, profiles, container IDs, credentials or secrets are present.
This root mimics a parent of trich runtime directories:

- `monitor/` (profile `Monitor`, context `ctx-monitor`): `service.pid` 2001,
  `host.pid` 2002, path-only `service.argv`, `profile-config.json`,
  `opencode/buffers/buf-1/server.json` (container pid 2003, safe container/
  container_id/buffer/workspace refs, decoy personal `ATTRIB_PATH_SENTINEL`
  paths), plus decoy `token`, `host-token`, `service.log`, `password` and
  `password.env` files that the attribution reader must never open or leak.
- `work/` (profile `Work`, context `ctx-work`): `service.pid` 2006 and decoy
  runtime files.

To scan safely, copy this tree to a temp directory and set owner-only modes
(`0700` dirs, `0600` files) as `attribution_test.go` and `processes-check.mjs`
do. The reader refuses symlinked, unowned or loose-mode paths and counts them
as `unsafe_skipped` with no errors or path/token leaks.
