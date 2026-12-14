# Ask dialog screenshots (Phase 0)

Taken from branch `feat/ask-phase0-t4` with Vite + headless Chromium (Playwright 1.65.1), `desktop/test/tauri-mock.js` for the IPC. There is no real Tauri webview here, so timings are from the mocked build. Script: `take-shots.mjs` (needs Playwright outside the repo and `npx vite --port 1420`).

| File | Viewport | State |
|---|---|---|
| ask-starting-desktop.png / ask-starting-phone.png | 1280x800 / 390x844 | `reviews_ask` pending (held by the script), question typed and held, "Send when ready" |
| ask-ready-desktop.png / ask-ready-phone.png | same | session id returned, Timings pane expanded, hand-off toast dismissed |
| ask-ready-{desktop,phone}-with-toast.png | same | same, with the "Started ..." toast still showing (on phone it covers the last Timings row) |
| ask-error-desktop.png / ask-error-phone.png | same | `reviews_ask` rejected with `ws_timeout`, Close and Try again shown |

Mock notes: the script overrides `ask_timings_record` so the workspace marks are plausible; the "First answer token" row still shows a huge negative offset because the mock transcript's timestamp is older than `t0`.
