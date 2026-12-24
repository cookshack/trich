// Loaded via NODE_OPTIONS=--require only for headless Electron benchmark runs.
//
// Chromium must see `--ozone-platform=headless` (and the headless container
// flags) on the OS command line, but Electron also leaves those switches in
// process.argv, where Trich's Commander parser rejects switches it does not
// know. Remove only the Chromium-only switches from the app's view of argv;
// Chromium has already parsed the real command line, and Trich's own options
// (--no-sandbox, --profile, ...) are left alone.

const chromiumOnly = new Set([
  '--ozone-platform=headless',
  '--headless',
  '--disable-dev-shm-usage',
  '--disable-software-rasterizer'
])

process.argv = process.argv.filter(arg => {
  if (chromiumOnly.has(arg))
    return false
  if (arg.startsWith('--ozone-platform=') && arg != '--ozone-platform=x11' && arg != '--ozone-platform=wayland')
    return false
  return true
})
