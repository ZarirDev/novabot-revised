#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
MODEL_DIR="${ROOT_DIR}/model"

mkdir -p "${MODEL_DIR}"

download() {
  local url="$1"
  local dest="$2"
  if [[ -f "${dest}" ]]; then
    echo "OK (exists): ${dest}"
    return
  fi
  echo "Downloading: ${url}"
  curl -fL --retry 3 -o "${dest}.tmp" "${url}"
  mv "${dest}.tmp" "${dest}"
}

echo "==> 1/3 openWakeWord shared feature models"
download \
  "https://github.com/dscripka/openWakeWord/releases/download/v0.5.1/melspectrogram.onnx" \
  "${MODEL_DIR}/melspectrogram.onnx"
download \
  "https://github.com/dscripka/openWakeWord/releases/download/v0.5.1/embedding_model.onnx" \
  "${MODEL_DIR}/embedding_model.onnx"

echo "==> 2/3 Whisper Tiny (English, sherpa-onnx)"
WHISPER_DIR="${MODEL_DIR}/sherpa-onnx-whisper-tiny.en"
if [[ -f "${WHISPER_DIR}/tiny.en-encoder.int8.onnx" ]]; then
  echo "OK (exists): ${WHISPER_DIR}"
else
  WHISPER_TAR="${MODEL_DIR}/sherpa-onnx-whisper-tiny.en.tar.bz2"
  download \
    "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-tiny.en.tar.bz2" \
    "${WHISPER_TAR}"
  tar -xjf "${WHISPER_TAR}" -C "${MODEL_DIR}"
  rm -f "${WHISPER_TAR}"
fi

echo "==> 3/4 KittenTTS nano v0.1 fp16 (sherpa-onnx)"
KITTEN_DIR="${MODEL_DIR}/kitten-nano-en-v0_1-fp16"
if [[ -f "${KITTEN_DIR}/model.fp16.onnx" ]]; then
  echo "OK (exists): ${KITTEN_DIR}"
else
  KITTEN_TAR="${MODEL_DIR}/kitten-nano-en-v0_1-fp16.tar.bz2"
  download \
    "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/kitten-nano-en-v0_1-fp16.tar.bz2" \
    "${KITTEN_TAR}"
  tar -xjf "${KITTEN_TAR}" -C "${MODEL_DIR}"
  rm -f "${KITTEN_TAR}"
fi

echo "==> 4/4 Piper VITS en_US-lessac-medium (sherpa-onnx, natural voice)"
PIPER_DIR="${MODEL_DIR}/vits-piper-en_US-lessac-medium"
if [[ -f "${PIPER_DIR}/en_US-lessac-medium.onnx" ]]; then
  echo "OK (exists): ${PIPER_DIR}"
else
  PIPER_TAR="${MODEL_DIR}/vits-piper-en_US-lessac-medium.tar.bz2"
  download \
    "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-piper-en_US-lessac-medium.tar.bz2" \
    "${PIPER_TAR}"
  tar -xjf "${PIPER_TAR}" -C "${MODEL_DIR}"
  rm -f "${PIPER_TAR}"
fi

echo "==> 5/5 all-MiniLM-L6-v2 (ONNX, for NLU intent classification)"
MINILM_DIR="${MODEL_DIR}/all-MiniLM-L6-v2"
mkdir -p "${MINILM_DIR}/onnx"
if [[ -f "${MINILM_DIR}/onnx/model.onnx" && -f "${MINILM_DIR}/vocab.txt" ]]; then
  echo "OK (exists): ${MINILM_DIR}"
else
  download \
    "https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2/resolve/main/onnx/model.onnx" \
    "${MINILM_DIR}/onnx/model.onnx"
  download \
    "https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2/resolve/main/vocab.txt" \
    "${MINILM_DIR}/vocab.txt"
fi

echo "==> 6/6 yt-dlp (standalone binary for music search)"
if command -v yt-dlp >/dev/null 2>&1; then
  echo "OK (exists): $(command -v yt-dlp)"
else
  mkdir -p "${HOME}/.local/bin"
  download \
    "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp" \
    "${HOME}/.local/bin/yt-dlp"
  chmod +x "${HOME}/.local/bin/yt-dlp"
fi

echo "==> Done! Models in ${MODEL_DIR}:"
ls -lh "${MODEL_DIR}"
