#!/usr/bin/env bash
# Measures how many interview calls this machine can hold. Run it on a machine you are thinking of using.
#   scripts/hw-check.sh full [MAX_CALLS]   speech to text and text to speech (default MAX_CALLS 12)
#   scripts/hw-check.sh stt  [MAX_CALLS]   speech to text only: for a machine that will only transcribe (default 10)
# Needs: Go with cgo (a C compiler: on a Mac, `xcode-select --install`), ffmpeg, curl, tar, about 3 GB of disk.
# Takes 15 to 30 minutes. The whole output is also saved to ~/hw-check-result-DATE.txt. It contains no secrets.
set -euo pipefail

mode="${1:-full}"
max="${2:-$([ "$mode" = stt ] && echo 10 || echo 12)}"
here="$(cd "$(dirname "$0")" && pwd)"
models="${VOICE_MODELS_DIR:-$HOME/voice-models}"
out="$HOME/hw-check-result-$(date +%Y%m%d-%H%M).txt"
exec > >(tee "$out") 2>&1

for tool in go ffmpeg curl tar; do
  command -v "$tool" >/dev/null || { echo "missing $tool: install it first (on a Mac: brew install go ffmpeg)" >&2; exit 1; }
done
[ "$mode" = full ] || [ "$mode" = stt ] || { echo "usage: $0 full|stt [MAX_CALLS]" >&2; exit 1; }

"$here/voice-models.sh" "$models"

echo "== machine ($(date -u +%FT%TZ), mode $mode)"
if [ "$(uname)" = Darwin ]; then
  system_profiler SPHardwareDataType 2>/dev/null | grep -E "Model Name|Model Identifier|Processor|Cores|Memory"
  echo "power source: $(pmset -g ps | head -1)"
  echo "thermal before: $(pmset -g therm 2>/dev/null | grep -E 'CPU_Speed_Limit|No thermal' | tr '\n' ' ')"
else
  lscpu | grep -E "Model name|^CPU\(s\)|Thread|Core"
  free -h | head -2
fi

cd "$here/../backend"
go build -o /tmp/voicebench ./cmd/voicebench

echo "== ffmpeg"
/tmp/voicebench ffmpeg

if [ "$mode" = stt ]; then
  echo "== speech to text, 1 thread per engine"
  /tmp/voicebench speech --models "$models" --threads 1 --sentences 6 --tts fp32 --stt base.en:int8,small.en:int8
  echo "== speech to text, 2 threads per engine"
  /tmp/voicebench speech --models "$models" --threads 2 --sentences 6 --tts fp32 --stt base.en:int8,small.en:int8
  echo "== calls at once, speech to text only"
  /tmp/voicebench load --stt-only --models "$models" --calls "1,$(seq -s, 2 2 "$max")" --turns 6 --threads 1 --stt base.en:int8 --tts fp32
else
  echo "== one thread per engine (the setting that matters when many calls share cores)"
  /tmp/voicebench speech --models "$models" --threads 1 --sentences 6 --tts fp32,int8 --stt base.en:int8
  echo "== calls at once"
  /tmp/voicebench load --models "$models" --calls "1,$(seq -s, 2 2 "$max")" --turns 3 --threads 1 --stt base.en:int8 --tts fp32
fi

if [ "$(uname)" = Darwin ]; then
  echo "thermal after: $(pmset -g therm 2>/dev/null | grep -E 'CPU_Speed_Limit|No thermal' | tr '\n' ' ')"
fi
echo "== done. Saved to $out"
