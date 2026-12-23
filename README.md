# NovaBot (Go)

Lightweight local voice assistant:
**openWakeWord (`hey_nova.onnx`) → Whisper Tiny (EN) → MiniLM NLU → actions (note/timer/greeting) → KittenTTS/Piper**

Extras: embedded web UI (`-web-port`), Wake-on-LAN (`internal/wol`), music playback (`internal/music`).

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

## Target Machine Note (Intel Core i3-2120 / Sandy Bridge)

`ENVIRONMENT.md` specifies an **Intel Core i3-2120** (Sandy Bridge: SSE4.2 + AVX, **no AVX2**).
- Always prefer the `int8` Whisper model configured in `config.yaml`.
- Keep `wake_word.num_threads: 1` and `stt.num_threads: 2` / `tts.num_threads: 2`.
- If a prebuilt `libonnxruntime.so` or `libsherpa-onnx-c-api.so` crashes with `SIGILL` (illegal instruction) on the i3-2120, compile `onnxruntime` / `sherpa-onnx` from source on the target Debian 13 host and set `runtime.onnxruntime_lib_path` in `config.yaml`.


## Optional: Music Playback

Music search uses `yt-dlp` (auto-downloaded by `scripts/download_models.sh`).
Playback requires `mpv` (install via your package manager, e.g. `sudo apt install mpv`).
Without mpv, the music player is disabled but search still works.
