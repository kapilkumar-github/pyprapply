#!/usr/bin/env bash
# Downloads the speech models used by backend/cmd/voicebench and, later, the voice service (docs/ai-interviewer-prd.md section 6.3).
# Models are never committed. Usage: scripts/voice-models.sh [DIR]    (default ~/voice-models, or $VOICE_MODELS_DIR)
# After extracting, every model file is checked against scripts/voice-models.sha256, so a changed upstream file is noticed.
set -euo pipefail

dir="${1:-${VOICE_MODELS_DIR:-$HOME/voice-models}}"
here="$(cd "$(dirname "$0")" && pwd)"
base=https://github.com/k2-fsa/sherpa-onnx/releases/download
mkdir -p "$dir"
cd "$dir"

fetch() { # release file
  local name="${2%.tar.bz2}"
  if [[ "$2" == *.tar.bz2 && -d "$name" ]] || [[ "$2" != *.tar.bz2 && -f "$2" ]]; then return; fi
  echo "downloading $2"
  curl -fsSL --retry 3 -o "$2" "$base/$1/$2"
  if [[ "$2" == *.tar.bz2 ]]; then tar xjf "$2" && rm "$2"; fi
}

fetch asr-models silero_vad.onnx
fetch asr-models sherpa-onnx-whisper-base.en.tar.bz2
fetch asr-models sherpa-onnx-whisper-small.en.tar.bz2
fetch tts-models kokoro-int8-en-v0_19.tar.bz2
fetch tts-models kokoro-en-v0_19.tar.bz2

if command -v sha256sum >/dev/null; then check=(sha256sum --check --quiet); else check=(shasum -a 256 --check --quiet); fi # macOS has shasum
"${check[@]}" "$here/voice-models.sha256" && echo "all model files match scripts/voice-models.sha256"
