# Plan: Add actionable-task layer via lightweight local LLM

## Context

NovaBot currently echoes the Whisper transcript verbatim. The goal is to turn transcribed
speech into actionable tasks (e.g. "set a timer", "open app", "note", "reminder") instead
of parroting it back. The host is an Intel Core i3-2120 (Sandy Bridge: SSE4.2 + AVX,
**no AVX2**), 2 cores / 4 threads, 7.66 GiB RAM, integrated graphics, Debian 13.
Whisper Tiny already consumes ~2 threads; TTS uses ~2. There is no GPU acceleration
available, so any LLM must be small, CPU-friendly, and quantized.

## Recommended model

**Qwen2.5-1.5B-Instruct (GGUF, Q4_K_M)** served locally via `llama-server` (llama.cpp)
or Ollama.

- ~1.0 GiB on disk, ~1.3 GiB RAM at runtime with Q4_K_M.
- Strong instruction-following for its size; reliable JSON output for task schemas.
- Runs on pure CPU with SSE4.2/AVX; no AVX2 required.
- Inference on i3-2120: ~3-6 tokens/s for short prompts — acceptable for a voice
  assistant where the reply is short.

Alternatives considered:
- `gemma-2-2b-it` (Q4): better quality but ~1.6 GiB and noticeably slower on 2 cores.
- `phi-3.5-mini` (3.8B, Q4): too large/slow for this CPU; risks OOM alongside Whisper.
- `tinyllama-1.1b`: faster but poor structured-output reliability.
- Cloud APIs: rejected — user wants fully local; also adds network latency.

Avoid running the model in-process via Go bindings (go-llama.cpp) initially; instead
talk to a local HTTP server. This keeps the Go binary small, avoids CGO complexity, and
lets the model be swapped without rebuilding.

## Architecture

```
wake word -> VAD record -> Whisper STT -> LLM intent/task parser -> action dispatcher -> TTS reply
```

New package `internal/llm`:
- `Client` interface: `Parse(ctx, text) ([]Task, error)`.
- `HTTPClient` implementation targeting an OpenAI-compatible endpoint
  (llama-server `/v1/chat/completions` or Ollama `/v1/chat/completions`).
- `Task` struct: `{Type string, Args map[string]string, Reply string}`.
- Prompt template asking for a single JSON object: `{"tasks":[...],"reply":"..."}`.

New package `internal/actions`:
- Registry of action handlers keyed by `Task.Type` (e.g. `note`, `timer`, `reminder`,
  `open`, `query`, `none`).
- `Dispatcher` runs handlers, collects a spoken reply, returns it to TTS.

Runner change (step 4/5):
- After transcription, call `llm.Parse`; on failure fall back to echoing the text.
- Run dispatcher; speak the resulting reply (or `EmptyTranscriptReply`).

Config additions (`llm:` block):
- `enabled`, `base_url` (default `http://127.0.0.1:8080`), `model` (default
  `qwen2.5-1.5b-instruct`), `timeout_ms`, `max_tokens`, `temperature`.
- `actions:` allow-list / enabled flags.

## Implementation steps

1. Add `internal/llm` package with `Client`, `HTTPClient`, `Task`, prompt template,
   JSON parsing with fallback to echo.
2. Add `internal/actions` package with dispatcher + built-in handlers:
   - `note`: append text to a local notes file.
   - `timer`: start a goroutine timer that speaks when done.
   - `reminder`: store timestamped reminder.
   - `none`/unknown: pass through as reply.
3. Extend `config.Config` with `LLMConfig` and `ActionsConfig`; add defaults + validation.
4. Update `config.yaml` with an `llm:` section (disabled by default until server runs).
5. Modify `runner.Run` step 4/5 to call the parser and dispatcher; keep echo fallback.
6. Add `-test-llm` CLI flag for quick prompt testing.
7. Document setup: install llama.cpp, download GGUF, run `llama-server`.

## Validation

- Unit tests for JSON parsing (malformed input -> fallback).
- Manual: speak "hey nova, set a timer for two minutes" -> timer starts, spoken ack.
- Manual: speak "hey nova, note buy milk" -> appended to notes file.
- Performance: end-to-end latency measured; LLM step should add < 2s on i3-2120.
- Fallback: if server unreachable, bot echoes transcript (no crash).

## Risks / open questions

- JSON reliability of 1.5B model: mitigate with strict prompt + retry once + echo fallback.
- CPU contention: run llama-server with `-t 2` and keep Whisper/TTS threads as configured.
- Model download (~1GB) not automated; document in README/scripts.
- Task schema versioning: keep `Type` as free string initially; formalize later.

## Out of scope

- Streaming token output to TTS (would need partial decoding; defer).
- Multi-turn conversation memory.
- Tool use beyond the built-in action set.