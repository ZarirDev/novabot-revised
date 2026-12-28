# NovaBot (Go)

Lightweight local voice assistant:
**openWakeWord (`hey_nova.onnx`) → Whisper Tiny (EN) → MiniLM NLU → actions (note/timer/greeting) → KittenTTS/Piper**

Extras: embedded web UI (`-web-port`), Wake-on-LAN (`internal/wol`), music playback (`internal/music`).

## UI/UX

The web UI is a faithful port of the original NovaBot design: dark sidebar navigation, amber accent color, monospace typography, sparkline system-stat dashboard, now-playing music bar, PC-audio settings, and Wake-on-LAN device management. The original wake-word confirmation ping (1 kHz tone + two-tone confirmation) is synthesized in code and played on wake-word detection.

Open the UI at `http://<host>:<web-port>/` (default port 8080).

## Configuration

`config.yaml` is a typed YAML configuration with validation, `NOVABOT_*` environment overrides, and relative-path resolution.

New in this release:

- `app.wake_sound` — `"none"`, `"chime"`, `"ping"`, or `"both"` (default: `"ping"`). Controls the sound played when the wake word is detected. `"ping"` reproduces the original NovaBot confirmation tone.
- `app.wake_chime` — existing synthesized chime settings (frequency, duration, volume), used when `wake_sound` is `"chime"` or `"both"`.

The web UI settings page maps the "PC audio mode" toggle to `app.wake_chime.enabled` (audio feedback on/off), and exposes master output volume, default sink/source selection, and runtime logging toggles.

## Why Go instead of Rust?

- **Token efficiency & simplicity**: Go requires significantly less boilerplate for an I/O-bound orchestration loop (no lifetimes, borrow-checker gymnastics across audio threads, or trait/macro layers), compiles in seconds, and ships stdlib YAML-friendly structs, `log/slog`, `context`, and `os/signal`.
- **Same inference speed**: 99%+ of runtime is spent inside the native C++ ONNX Runtime engine (openWakeWord + Whisper Tiny + KittenTTS), not host glue code.
- **Environment fit**: Go (`go1.27.5`) and `gcc`/`CGO` are already installed; Rust (`rustc`/`cargo`) is not.

Rust would only be preferable if writing custom lock-free DSP kernels or embedded zero-GC firmware.

## Quick Start

```bash
# 1. Fetch Go dependencies
go mod tidy

# 2. Download required models (~230 MB total):
#    - openWakeWord melspectrogram.onnx & embedding_model.onnx
#    - Whisper Tiny EN (sherpa-onnx int8)
#    - KittenTTS nano v0.1 fp16 (sherpa-onnx)
./scripts/download_models.sh

# 3. Build
make build

# 4. Verify models, ONNX Runtime, and audio backend
./bin/novabot -config ./config.yaml -check

# 5. Run
./bin/novabot -config ./config.yaml
```

## Useful CLI Flags

- `-config <path>` — path to `config.yaml` (default `./config.yaml`)
- `-check` — verify config, model files, audio backends, and `libonnxruntime.so`
- `-debug-wake` — periodically print peak wake-word scores for threshold tuning
- `-list-voices` — list KittenTTS speaker IDs (`0..7`)
- `-test-tts "Hello from Nova"` — test KittenTTS synthesis & playback
- `-test-stt path/to/file.wav` — test Whisper Tiny transcription on a 16kHz mono PCM WAV

## Environment Overrides

- `NOVABOT_WAKE_THRESHOLD`
- `NOVABOT_WAKE_MODEL`
- `NOVABOT_TTS_SPEAKER_ID`
- `NOVABOT_TTS_VOICE`
- `NOVABOT_AUDIO_BACKEND` (`auto|pipewire|pulse|alsa|command`)
- `NOVABOT_INPUT_DEVICE`
- `NOVABOT_OUTPUT_DEVICE`
- `NOVABOT_ORT_LIB`
- `NOVABOT_LOG_LEVEL`

## Web UI API

The embedded web UI (`-web-port`, default 8080) serves the original NovaBot interface and the following JSON endpoints:

| Endpoint | Method | Description |
|---|---|---|
| `/api/stats` | GET | System statistics (CPU, memory, load, temperature, disk, goroutines, uptime) for the dashboard. |
| `/api/settings` | GET/POST | Flattened configuration. The "PC audio mode" toggle writes `app.wake_chime.enabled`. |
| `/api/audio/volume` | GET/POST | Master output volume (0-200). |
| `/api/audio/devices` | GET/POST | PulseAudio/PipeWire sink and source enumeration; POST sets the default sink/source. |
| `/api/logging` | GET/POST | Runtime logging toggles (`audio_stats`, `wakeword`). |
| `/api/music/status` | GET | mpv player status (title, artist, position, duration, volume, paused, idle). |
| `/api/music/search` | GET | YouTube search via yt-dlp (`?q=`). |
| `/api/music/play` | POST | Play a URL (`?url=`). |
| `/api/music/pause\|next\|prev\|stop` | POST | Transport controls. |
| `/api/music/seek` | POST | Seek to position (`{"position": N}`). |
| `/api/music/volume` | POST | Set player volume (`{"volume": N}`). |
| `/api/wol/devices` | GET/POST/DELETE | Saved Wake-on-LAN devices. |
| `/api/wol/scan` | POST | LAN scan (ping sweep + ARP + rDNS). |
| `/api/wol/wake` | POST | Send magic packet (`?mac=` & `?ip=`). |
| `/api/wol/boot/{mac}` | POST/DELETE | Boot-to/queue or cancel pending boot. |
| `/api/logs` | GET | Recent log lines (`?n=200`). |

## Dependencies

- `github.com/k2-fsa/sherpa-onnx-go-linux` — Whisper STT + KittenTTS/Piper TTS
- `github.com/yalue/onnxruntime_go` — ONNX Runtime bindings
- `github.com/shirou/gopsutil/v4` — system statistics for the dashboard (new)
- `gopkg.in/yaml.v3` — YAML configuration

## Target Machine Note (Intel Core i3-2120 / Sandy Bridge)

`ENVIRONMENT.md` specifies an **Intel Core i3-2120** (Sandy Bridge: SSE4.2 + AVX, **no AVX2**).
- Always prefer the `int8` Whisper model configured in `config.yaml`.
- Keep `wake_word.num_threads: 1` and `stt.num_threads: 2` / `tts.num_threads: 2`.
- If a prebuilt `libonnxruntime.so` or `libsherpa-onnx-c-api.so` crashes with `SIGILL` (illegal instruction) on the i3-2120, compile `onnxruntime` / `sherpa-onnx` from source on the target Debian 13 host and set `runtime.onnxruntime_lib_path` in `config.yaml`.


## Optional: Music Playback

Music search uses `yt-dlp` (auto-downloaded by `scripts/download_models.sh`).
Playback requires `mpv` (install via your package manager, e.g. `sudo apt install mpv`).
Without mpv, the music player is disabled but search still works.
