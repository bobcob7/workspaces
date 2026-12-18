# Ask dialog screenshots (Phase 0)

Taken from branch `feat/ask-phase0-t4` with Vite + headless Chromium (Playwright 1.65.1), `desktop/test/tauri-mock.js` for the IPC. There is no real Tauri webview here, so timings are from the mocked build. Script: `take-shots.mjs <repo root>` (needs Playwright resolvable from the script's directory and `npx vite --port 1420` running).

| File | Viewport | State |
|---|---|---|
| ask-starting-desktop.png / ask-starting-phone.png | 1280x800 / 390x844 | `reviews_ask` pending (held by the script), question typed and held, "Send when ready" |
| ask-ready-desktop.png / ask-ready-phone.png | same | session id returned, Timings pane expanded; no hand-off toast (the dialog shows the result) |
| ask-error-desktop.png / ask-error-phone.png | same | `reviews_ask` rejected with `ws_timeout`; the message shows once (in the dialog), Close and Try again shown |

Measured with getBoundingClientRect/getComputedStyle (all three states): buttons and the Timings summary are 40 px tall at 1280 wide and 48 px at 390 wide; no horizontal scroll; no overlapping controls. The script overrides `ask_timings_record` so the workspace marks are plausible.
