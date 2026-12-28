# NovaBot Migration Plan

Combining the **original NovaBot UI/UX** (visual design, layout, interactions) with the **revised NovaBot functionality** (voice pipeline, architecture, config, music, WoL).

Status: Audit complete — awaiting instruction to begin implementation.

---

## 1. Executive Summary

| Generation | Role in merged build |
|---|---|
| **Original** (`github.com/ZarirDev/novabot`) | **UI/UX wins.** Visual design, layout, components, colors, typography, animations, sidebar navigation, dark theme, sparkline dashboard stats, PC-audio settings, WoL boot-entries. |
| **Revised** (`novabot-revised`, this repo) | **Everything else wins.** Config system (`config.yaml`), voice pipeline (openWakeWord → Whisper → MiniLM NLU → KittenTTS/Piper), audio backends (pipewire/pulse/alsa/command), music (mpv IPC), WoL store + magic packet + LAN scan, embedded web UI server. |

The original `assets/ping.wav` is **empty (0 bytes)** — there is no reusable audio file. The original "ping" is synthesized in code (`audio.GenerateTone` + `audio.GenerateTTSAudio`) and played on wake-word detection. This must be ported into the revised audio package (rule 2).

---

## 2. Repository Audit

### 2.1 Revised repository (this repo)

**Location:** `/home/zarir/Documents/Projects/novabot-revised`

- Language/runtime: Go 1.24, module `novabot`
- Build: `Makefile` (`make build`), entry `cmd/novabot/main.go`
- Dependencies: `github.com/k2-fsa/sherpa-onnx-go-linux v1.13.8`, `github.com/yalue/onnxruntime_go v1.21.0`, `gopkg.in/yaml.v3 v3.0.1`
- Config: `config.yaml` (typed YAML struct, env overrides `NOVABOT_*`, validation, path resolution)
- Models present: `hey_nova.onnx`, `embedding_model.onnx`, `melspectrogram.onnx` (openWakeWord); `sherpa-onnx-whisper-tiny.en`; `vits-piper-en_US-lessac-medium`; `kitten-nano-en-v0_1-fp16`; `all-MiniLM-L6-v2` (NLU)

**Packages:**
| Package | Responsibility |
|---|---|
| `cmd/novabot/main.go` | Entry point; flags (`-config`, `-check`, `-web-port`, `-test-tts`, …); wires runner + web UI |
| `internal/app/runner.go` | Wake word → capture → Whisper STT → NLU → action dispatcher → TTS loop; plays wake chime |
| `internal/audio/audio.go` | Capture/playback backends (pipewire/pulse/alsa/command), WAV encode, `GenerateChime` (wake chime), RMS/VAD helpers |
| `internal/config/config.go` | Typed `Config`, defaults, load/validate/env override |
| `internal/nlu/` | MiniLM embedder + nearest-centroid intent classifier |
| `internal/stt/whisper.go` | sherpa-onnx Whisper Tiny EN |
| `internal/tts/kitten.go` | sherpa-onnx KittenTTS nano + Piper VITS |
| `internal/wakeword/detector.go` | openWakeWord 3-stage ONNX (mel → embedding → classifier) |
| `internal/actions/` | Task dispatcher: note/timer/greeting/play/pause/resume/stop/unknown |
| `internal/music/` | mpv JSON-IPC player + yt-dlp search |
| `internal/wol/` | Device store, magic packet, LAN scan (ping sweep + ARP + rDNS) |
| `internal/webui/` | Embedded web UI server (`embed.FS`), `LogBuffer` + `BufferHandler` |

**Web UI (revised):**
- SPA shell `internal/webui/web/index.html` + page fragments in `web/pages/*.html` (dashboard, music, wol, settings, logs, config, status, actions, header, footer)
- Routing: pathname-based (`/dashboard`, `/music`, …), `history.pushState`, loads fragments via `/pages/<name>.html`
- Single CSS `web/css/style.css`: light theme by default (`#f1f5f9`, sky-blue accent `#0ea5e9`), dark-theme toggle via CSS custom properties
- Single JS `web/js/app.js`: theme, routing, toast, dashboards/music/wol/settings/logs API calls
- API endpoints: `/api/status`, `/api/config`, `/api/command`, `/api/music/*`, `/api/wol/*`, `/api/logs`, `/api/settings`

### 2.2 Original repository (reference)

**Location:** cloned at `/tmp/kilo2/novabot-original`

- Language/runtime: Go 1.25, module `github.com/ZarirDev/novabot`
- Build: `Makefile`; entry `cmd/novabot/main.go` (server) + `cmd/novabot-client/` (client CLI for PC-audio streaming + boot agent)
- Dependencies: `github.com/gen2brain/malgo`, `github.com/shirou/gopsutil/v4`, `github.com/stanislaw-glogowski/openwakeword_go` (vendored as `third_party/openwakeword_go`), `github.com/yalue/onnxruntime_go v1.36.0`
- Config: env-based only (`HTTP_PORT`, `UDP_AUDIO_PORT`, `WAKE_WORD`) — no YAML file
- Models: `models/hey_nova.onnx` only (no Whisper/TTS — original is a server for a separate client)

**Packages:**
| Package | Responsibility |
|---|---|
| `cmd/novabot/main.go` | HTTP server + mode manager + audio player + wakeword detector |
| `cmd/novabot-client/` | Client app: install/uninstall/update, systemd unit, GRUB boot control, TUI, capture streamer, boot check-in |
| `internal/server/` | HTTP API + embedded static web UI (`/api/v1/…`) |
| `internal/mode/manager.go` | ASSISTANT vs PC_AUDIO mode, UDP audio stream listener, **wake ping on trigger** |
| `internal/audio/` | `player.go` (aplay + UDP listener), `volume.go` (pactl), `devices.go` (pactl sinks/sources), `quality.go` (presets low/standard/high/studio), `synth.go` (`GenerateTone`, `GenerateTTSAudio`), `capture.go`, `toggles.go` |
| `internal/wakeword/` | detector + `openword.go` (vendored openWakeWord) |
| `internal/wol/` | devices, scan, magic packet, boot-register/check-in/dispatch protocol |
| `internal/music/` | mpv player + yt-dlp search |
| `internal/client/` | client-side capture, stream, devices, grub, quality, register, tui |

**Web UI (original) — THE VISUAL REFERENCE:**
- Single `internal/server/static/index.html`, hash-routed (`#/dashboard`, `#/music`, `#/settings`, `#/devices`)
- Sidebar navigation (dashboard / music / settings / devices) + brand mark + mode pill + live dot
- 6 CSS files: `base.css` (tokens + layout), `components.css` (cards, sparklines, lists), `dashboard.css` (grid), `devices.css` (WoL rows/boot/pending), `music.css` (now-playing, transport, search, results), `settings.css` (groups, toggles, status dots, quality picker, volume, device selects)
- 6 JS files: `shared.js` (router + helpers), `dashboard.js` (stats polling), `music.js` (now playing/search/transport), `settings.js` (PC audio, quality, volume, devices, logging), `devices.js` (WoL saved/found/scan/edit/boot), `main.js` (polling loops)
- Design tokens: bg `#0b0b0d`, side `#0e0e12`, surface `#131317`, border `rgba(255,255,255,0.07)`, text `#e6e7ea`, accent `#f0b429` (amber), assistant `#22d3ee`, pc `#a78bfa`; monospace + system sans; sparkline charts; status dots with pulse animation

**Original API endpoints (used by original UI):**
- `GET /api/v1/stats` — dashboard system stats (cpu, mem, load, temp, disk, goroutines, uptime)
- `GET /api/v1/mode` — current mode (ASSISTANT / PC_AUDIO)
- `GET/POST /api/v1/settings` — `pc_audio_enabled` toggle
- `GET/POST /api/v1/audio/status` — PC-audio stream status
- `GET/POST /api/v1/audio/quality` — quality presets
- `GET/POST /api/v1/audio/volume` — output volume (0-200)
- `GET/POST /api/v1/audio/devices` — sinks/sources (pactl)
- `GET/POST /api/v1/logging` — audio-stats + wakeword-log toggles
- `GET/POST /api/v1/music/*` — status, search, play (JSON body `{url}`), pause, next, prev, seek, volume, stop, debug
- `GET/POST /api/v1/wol/devices`, `DELETE /api/v1/wol/devices/{mac}`, `POST /api/v1/wol/scan`, `POST/DELETE /api/v1/wol/boot/{mac}`

---

## 3. Original Ping Sound — Exact Findings

**There is no playable audio asset.** Verified:

- `assets/ping.wav` — **0 bytes (empty)**. Not usable.
- `assets/snap-sound.mp3` — 12,140 bytes, exists but **never referenced** in any Go/JS/HTML file.
- No Go file reads `assets/ping.wav` or `assets/snap-sound.mp3`.

**The original ping is synthesized in code:**

File: `internal/server/internal/audio/synth.go`
```go
func GenerateTone(freq float64, durationMs int, sampleRate int) []byte   // single-tone WAV
func GenerateTTSAudio(sampleRate int) []byte                              // two-tone: 880Hz 120ms + 1320Hz 200ms
```

File: `internal/mode/manager.go` — `onWakeWord()`:
```go
log.Println("[NOVABOT] Wake word detected! Playing confirmation ping...")
pingAudio := audio.GenerateTone(1000.0, 100, 16000)   // 1 kHz, 100 ms, exponential decay
m.player.PlayWAV(pingAudio)
ttsAudio := audio.GenerateTTSAudio(16000)               // confirmation two-tone
m.player.PlayWAV(ttsAudio)
```

**Playback behavior:** On every wake-word trigger, the server plays a 1 kHz decaying tone (100 ms) immediately followed by a two-tone confirmation (880 Hz → 1320 Hz). Played via `aplay` on the default PulseAudio sink.

**Migration implication (rule 2):** Do not look for a `.wav` file — there isn't one. Port the synthesis functions (`GenerateTone`, `GenerateTTSAudio`) into the revised `internal/audio` package and invoke them from the revised wake-word flow (`internal/app/runner.go`), replacing or augmenting the existing `audio.GenerateChime` wake chime.

---

## 4. Feature Inventory

### 4.1 Original-only features
- PC_AUDIO mode (UDP audio stream from client → server speakers)
- pactl-based output volume control (0-200%) applied to running aplay/mpv streams
- pactl sink/source enumeration & default device switching
- Audio quality presets (low/standard/high/studio, 16kHz→96kHz)
- System stats dashboard (CPU, memory, load, temperature, disk, goroutines, uptime) via gopsutil
- Client `novabot-client`: capture streamer, boot agent (GRUB/EFI boot-registration + check-in), systemd service, TUI
- systemd service unit + install/uninstall scripts

### 4.2 Revised-only features
- Typed YAML `config.yaml` with validation, env overrides, path resolution
- Whisper Tiny STT + KittenTTS/Piper TTS (full voice pipeline on one machine)
- MiniLM NLU intent classifier (note/timer/play/pause/resume/stop/greeting)
- openWakeWord 3-stage detector (hey_nova.onnx)
- Embedded web UI server with LogBuffer log capture
- `generateChime` wake chime (revised audio package)
- CLI flags (`-check`, `-test-tts`, `-test-stt`, `-list-voices`, `-debug-wake`)

### 4.3 Overlapping features (revised wins per rule 3)
| Feature | Revised implementation | Original implementation | Decision |
|---|---|---|---|
| Config | `config.yaml` typed struct | env vars only | **Revised** |
| Wake word | openWakeWord 3-stage (onnxruntime_go) | openWakeWord (vendored) | **Revised** |
| STT | Whisper Tiny (sherpa-onnx) | none (client streams audio) | **Revised** |
| TTS | KittenTTS + Piper (sherpa-onnx) | none | **Revised** |
| Music | mpv IPC + yt-dlp | mpv (similar) | **Revised** |
| WoL | store + magic packet + LAN scan | store + scan + boot protocol | **Revised** (keep boot protocol optional) |
| Audio I/O | pipewire/pulse/alsa/command backends | aplay + pactl + UDP stream | **Revised** architecture |
| Web UI | embedded server, SPA, `/api/*` | embedded server, SPA, `/api/v1/*` | **Original UI** + revised backend |

---

## 5. Migration Matrix

### 5.1 Original UI elements to port (visual design — original wins)

| Element | Source | Destination | Notes |
|---|---|---|---|
| Dark theme tokens & colors | `base.css` | `web/css/style.css` | `--bg #0b0b0d`, accent `#f0b429`, surface, borders |
| Sidebar layout (brand + nav + mode pill + foot) | `index.html` `<aside.sidebar>` | `web/index.html` or `pages/*` | Replace top-nav with left sidebar |
| Nav items with SVG icons (dashboard/music/settings/devices) | `index.html` `<nav.side-nav>` | `web/index.html` | Keep revised page names |
| Sparkline stat cards (cpu/mem/load/temp/disk/bot) | `dashboard.css` + `index.html` dashboard | `web/pages/dashboard.html` | Needs new stats backend endpoint |
| Now-playing bar (title/artist, seek, transport, volume) | `music.css` + `index.html` music | `web/pages/music.html` | Connect to revised `/api/music/*` |
| Settings cards: PC audio toggle, stream status dot, quality picker, volume control, device selects, logging toggles | `settings.css` + `index.html` settings | `web/pages/settings.html` | Partial — depends on backend (see 5.5) |
| WoL: saved devices with boot-to dropdown + pending badge, scan LAN, add/edit/remove | `devices.css` + `index.html` devices | `web/pages/wol.html` | Connect to revised `/api/wol/*` |
| Animations: pulse live dot, status dot states, hover transitions | all CSS | `web/css/style.css` | Port keyframes |
| Responsive breakpoints (1024px / 760px) | `base.css` | `web/css/style.css` | Port |

### 5.2 Original assets to reuse

| Asset | Location | Status | Decision |
|---|---|---|---|
| `assets/ping.wav` | original repo | **0 bytes, empty** | NOT reusable — no audio content |
| `assets/snap-sound.mp3` | original repo | 12 KB, unreferenced | Not referenced; do not import unless user wants it |
| `models/hey_nova.onnx` | original repo | present | Already present in revised (`model/hey_nova.onnx`) |
| Wake-word ping synthesis | `internal/audio/synth.go` | code | **Port into revised `internal/audio`** |

### 5.3 Ping sound integration details

**What to port (revised `internal/audio/audio.go` or new file `internal/audio/ping.go`):**

```go
// GeneratePing — original NovaBot wake confirmation: 1 kHz decaying tone (100 ms)
func GeneratePing(sampleRate int) []byte

// GenerateConfirmation — original two-tone: 880 Hz (120 ms) + 1320 Hz (200 ms)
func GenerateConfirmation(sampleRate int) []byte
```

**Where to wire it:**
- `internal/app/runner.go` — after wake word is detected (where `audio.GenerateChime` is currently played), play `GeneratePing` + `GenerateConfirmation` instead of/in addition to the chime. Gate on a config flag (e.g. `app.wake_ping_enabled` or reuse `wake_chime`).
- Volume: route through the same playback path as TTS (`audio.PlayFloat32`) so it respects the revised output device/volume.

**Do NOT** import the empty `assets/ping.wav` or `snap-sound.mp3`.

### 5.4 Revised functionality to preserve (do NOT replace with original)

- `config.yaml` + `internal/config` (typed config, validation, env overrides)
- Voice pipeline: `wakeword` → `stt/whisper` → `nlu` → `actions` → `tts/kitten`
- `internal/audio` backends (pipewire/pulse/alsa/command), `GenerateChime`
- `internal/music` (mpv IPC + yt-dlp)
- `internal/wol` (store, magic packet, LAN scan)
- `internal/webui` server + `LogBuffer`
- `internal/actions` dispatcher
- CLI flags & `Makefile` build

### 5.5 Overlapping functionality — which implementation wins

| Area | Revised | Original | Winner | Rationale |
|---|---|---|---|---|
| Config | YAML typed struct | env vars | **Revised** | Rule 3; richer, validated |
| Wake word | openWakeWord (onnxruntime_go) | openWakeWord (vendored) | **Revised** | Already integrated |
| STT/TTS | Whisper + KittenTTS/Piper | none | **Revised** | Full local pipeline |
| Music | mpv + yt-dlp | mpv | **Revised** | Same, revised is cleaner |
| WoL | store + scan + magic packet | store + scan + boot protocol | **Revised** | Boot protocol is client-server; optional later |
| Audio I/O | backends + `GenerateChime` | aplay + pactl + UDP PC_AUDIO | **Revised** | Rule 3; pactl is Linux-Pulse specific |
| Web UI visuals | light top-nav SPA | dark sidebar SPA | **Original** | Rule 1 |
| Web UI API | `/api/*` | `/api/v1/*` | **Revised** (paths) + **Original** (shapes where useful) | Keep revised endpoints; adapt UI JS |

### 5.6 New UI-to-backend integrations required

The original-styled UI needs data the revised server does not currently expose. Two integration paths exist:

**Path A (recommended, minimal backend change):** Adapt original-styled JS to revised endpoints.
- Dashboard status → `GET /api/status` (revised returns flat map; original expects cpu/mem/load/temp/disk/goroutines). Revised `/api/status` is a generic map — sufficient for a simple status panel, but **not** the sparkline stats dashboard.
- Music → `GET/POST /api/music/*` (revised) — mostly compatible; original sends `play` as JSON body `{url}`, revised uses query param `?url=`. Adapt JS.
- WoL → `GET/POST /api/wol/devices`, `POST /api/wol/scan`, `POST /api/wol/wake`, `POST /api/wol/add`, `POST /api/wol/remove` — compatible; original also has `DELETE /api/wol/devices/{mac}` and `POST/DELETE /api/v1/wol/boot/{mac}` (revised lacks boot dispatch).
- Settings/config → `GET/POST /api/settings` (revised flattens config) — compatible-ish; original UI expects `pc_audio_enabled`, `audio.status`, `audio.quality`, `audio.volume`, `audio.devices`, `logging` — **revised does not expose these**.

**Path B (fuller original parity):** Add endpoints to revised server + port minimal original backend code.
- `GET /api/stats` — system stats (cpu/mem/load/temp/disk/goroutines/uptime). Requires `github.com/shirou/gopsutil/v4` (original dependency) + stats collector.
- `GET/POST /api/audio/mode` — PC_AUDIO/ASSISTANT toggle. Requires mode manager (original) — **conflicts with revised audio architecture** (no UDP stream, no pactl). **Defer / optional.**
- `GET/POST /api/audio/quality`, `/api/audio/volume`, `/api/audio/devices` — requires pactl + quality presets (original). **Defer / optional** (Linux Pulse-specific, conflicts with revised backends).
- `GET/POST /api/logging` — audio-stats/wakeword-log toggles. Requires original `audio/toggles.go`.

**Recommendation:** Path A for v1 (port visuals, connect to existing revised endpoints, simplify settings to what revised exposes). Path B items flagged as "phase 3 / optional" in 5.10.

### 5.7 Files that need modification

| File | Change |
|---|---|
| `internal/webui/web/index.html` | Replace shell with original sidebar layout; keep revised script/src references |
| `internal/webui/web/css/style.css` | Replace with original design tokens + components (dark theme, sidebar, sparklines, status dots, animations) |
| `internal/webui/web/js/app.js` | Rewrite routing/API calls to match original-styled pages + revised endpoints |
| `internal/webui/web/pages/dashboard.html` | Sparkline stat cards + system status |
| `internal/webui/web/pages/music.html` | Now-playing bar, transport, search, results (original look) |
| `internal/webui/web/pages/settings.html` | PC audio toggle, stream status, quality picker, volume, devices, logging (adapt to available endpoints) |
| `internal/webui/web/pages/wol.html` | Saved devices w/ boot-to dropdown, pending badge, scan, add/edit/remove |
| `internal/webui/server.go` | Add any new endpoints (stats, audio mode/quality/volume/devices, logging) if Path B; keep existing |
| `internal/audio/audio.go` | Add `GeneratePing` + `GenerateConfirmation` (or new `ping.go`) |
| `internal/app/runner.go` | Play original ping on wake word (gate on config) |
| `internal/config/config.go` | Optional: add `wake_ping` / audio settings fields if Path B |
| `go.mod` | Add `github.com/shirou/gopsutil/v4` only if Path B stats endpoint is implemented |

### 5.8 New files that need creation

| File | Purpose |
|---|---|
| `internal/audio/ping.go` | `GeneratePing` / `GenerateConfirmation` (ported from original `synth.go`) |
| `internal/webui/web/pages/...` | Any new page fragments for ported sections |
| `MIGRATION_PLAN.md` | this document |

### 5.9 Dependencies to add or remove

| Dependency | Action | Reason |
|---|---|---|
| `github.com/shirou/gopsutil/v4` | **Add only if** Path B stats dashboard is implemented | Original used it for cpu/mem/load/temp/disk |
| `github.com/gen2brain/malgo` | Do NOT add | Original capture approach; revised uses pipewire/pulse/alsa backends |
| `github.com/stanislaw-glogowski/openwakeword_go` | Do NOT add | Revised already integrates openWakeWord via onnxruntime_go |

No dependencies need removal.

### 5.10 Potential regressions & compatibility concerns

| Concern | Severity | Mitigation |
|---|---|---|
| Revised `/api/status` is a flat map, not the structured stats object the original dashboard expects | Medium | Either simplify dashboard panel, or add `/api/stats` + gopsutil (Path B) |
| Original settings UI controls (`pc_audio_enabled`, audio quality, volume, devices, logging) have no revised backend equivalents | High | Gate those settings sections behind available endpoints; hide/disable when backend doesn't support; or implement Path B endpoints |
| Original `play` uses JSON body `{url}`; revised uses `?url=` query param | Low | Adapt `music.js` to revised endpoint |
| Original hash routing (`#/dashboard`); revised pathname routing (`/dashboard`) | Low | Keep revised pathname routing; style to look like original |
| Original uses pactl (PulseAudio-specific) for volume/devices; revised is backend-agnostic | High | Do NOT port pactl code unconditionally; mark as optional/Linux-only |
| `assets/ping.wav` is empty — risk of "missing audio asset" confusion | Low | Document that ping is synthesized; do not commit empty file |
| Revised config has `wake_chime`; adding a separate ping may double-play on wake | Medium | Make ping replace chime, or add a single `wake_sound` config choice (none/chime/ping/both) |

### 5.11 Phased Implementation Plan

**Phase 1 — Visual port (original UI wins, revised backend)**
1. Replace `web/css/style.css` with original design tokens + components (dark theme, sidebar, cards, sparklines, status dots, animations).
2. Replace `web/index.html` shell with original sidebar layout; keep revised page-loading mechanism.
3. Port `web/pages/dashboard.html`, `music.html`, `settings.html`, `wol.html` to original visual style.
4. Rewrite `web/js/app.js` to drive the ported pages, calling existing revised API endpoints (`/api/status`, `/api/music/*`, `/api/wol/*`, `/api/settings`, `/api/logs`).
5. Build + run; verify navigation, music, WoL, settings, logs all work with revised backend.

**Phase 2 — Original ping sound (rule 2)**
1. Add `internal/audio/ping.go` with `GeneratePing` + `GenerateConfirmation` (ported from original `synth.go`).
2. Wire into `internal/app/runner.go` wake-word path, gated by config (replace or augment `GenerateChime`).
3. Verify ping plays on wake word through the revised output device/volume path.

**Phase 3 — Backend parity (optional / Path B)**
1. Add `github.com/shirou/gopsutil/v4`; add `/api/stats` endpoint + stats collector for the sparkline dashboard.
2. Decide whether to implement PC_AUDIO mode / pactl volume / audio devices / audio quality endpoints (conflict with revised audio architecture — mark optional).
3. Connect settings UI sections to whichever endpoints exist.

**Phase 4 — Polish & cleanup**
1. Remove unused revised page fragments (`config.html`, `status.html`, `actions.html`, `header.html`, `footer.html`) or fold into ported design.
2. Update `config.yaml` / docs if new config fields added.
3. Final build + `make check`; run on target hardware.

---

## 6. Open Questions (for next instruction)

1. **Settings scope:** Should the ported settings page include PC-audio mode, audio quality, volume, and device selectors (Path B, requiring new backend endpoints + gopsutil/pactl), or should it be limited to what the revised backend already exposes (`/api/settings` config flush)?
2. **Ping vs chime:** Should the original ping replace the revised wake chime entirely, play in addition to it, or be user-selectable via config?
3. **Stats dashboard:** Implement `/api/stats` + gopsutil for the original sparkline dashboard, or simplify the dashboard panel to the revised `/api/status` map?

Once you confirm direction on these, I will begin implementation starting with Phase 1.
