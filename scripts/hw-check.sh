#!/usr/bin/env bash
# Run this on a machine you are thinking of buying or renting, to see how many interview calls it can hold.
# Needs: Go (with cgo, so a C compiler: Xcode command line tools on a Mac), ffmpeg, git, curl, about 3 GB of disk.
# Usage: scripts/hw-check.sh [MAX_CALLS]     (default 12; each call needs about 1 GB of RAM)
# Takes about 10 to 25 minutes. Paste the whole output back; it contains no secrets.
set -euo pipefail

max="${1:-12}"
here="$(cd "$(dirname "$0")" && pwd)"
models="${VOICE_MODELS_DIR:-$HOME/voice-models}"
"$here/voice-models.sh" "$models"

echo "== machine"
if [[ "$(uname)" == Darwin ]]; then
  sysctl -n machdep.cpu.brand_string; sysctl -n hw.physicalcpu hw.logicalcpu hw.memsize
else
  lscpu | grep -E "Model name|^CPU\(s\)|Thread|Core|Flags" | sed 's/Flags:.*\(avx512[a-z_0-9]*\).*/Flags: ... \1 .../'; free -h | head -2
fi

cd "$here/../backend"
go build -o /tmp/voicebench ./cmd/voicebench

echo "== ffmpeg"; /tmp/voicebench ffmpeg
echo "== one thread per engine (the setting that matters when many calls share cores)"
/tmp/voicebench speech --models "$models" --threads 1 --sentences 6 --tts fp32,int8 --stt base.en:int8
echo "== calls at once"
levels="$(seq -s, 2 2 "$max")"
/tmp/voicebench load --models "$models" --calls "1,$levels" --turns 3 --threads 1 --stt base.en:int8 --tts fp32
