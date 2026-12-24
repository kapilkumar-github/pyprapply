package voice

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os/exec"
)

// Resampler turns the browser's audio into 16 kHz mono samples for the voice detector and speech to text.
type Resampler interface {
	// Write adds 16-bit mono PCM at the rate given when it was made. It must not block for long.
	Write(pcm []int16) error
	// Out delivers 16 kHz float samples, in chunks of about 20 ms. It is closed when the resampler stops.
	Out() <-chan []float32
	Close() error
}

// NewResampler returns a pass-through for 16 kHz and an ffmpeg process for everything else.
func NewResampler(ctx context.Context, rate int) (Resampler, error) {
	if rate == 16000 {
		return newPassthrough(), nil
	}
	return newFFmpeg(ctx, rate)
}

type passthrough struct{ out chan []float32 }

func newPassthrough() *passthrough { return &passthrough{out: make(chan []float32, 256)} }

func (p *passthrough) Write(pcm []int16) error {
	f := make([]float32, len(pcm))
	for i, v := range pcm {
		f[i] = float32(v) / 32768
	}
	select {
	case p.out <- f:
		return nil
	default:
		return fmt.Errorf("audio is backing up")
	}
}
func (p *passthrough) Out() <-chan []float32 { return p.out }
func (p *passthrough) Close() error          { close(p.out); return nil }

// ffmpegResampler is one long-lived ffmpeg process per call (PRD section 6.3). The arguments are built here from numbers only; nothing
// the user sends reaches a command line. -probesize 32 -analyzeduration 0 matters: without them ffmpeg waits about a second for input
// before it writes anything (docs/ai-interviewer.md).
type ffmpegResampler struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out chan []float32
}

func newFFmpeg(ctx context.Context, rate int) (*ffmpegResampler, error) {
	if rate < 8000 || rate > 48000 {
		return nil, fmt.Errorf("unsupported sample rate %d", rate)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error",
		"-fflags", "nobuffer", "-probesize", "32", "-analyzeduration", "0",
		"-f", "s16le", "-ar", fmt.Sprint(rate), "-ac", "1", "-i", "pipe:0",
		"-af", "highpass=f=80",
		"-ar", "16000", "-ac", "1", "-flush_packets", "1", "-f", "s16le", "pipe:1")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}
	r := &ffmpegResampler{cmd: cmd, in: in, out: make(chan []float32, 256)}
	go func() {
		defer close(r.out)
		buf := make([]byte, 640) // 20 ms
		for {
			n, err := io.ReadFull(stdout, buf)
			if n >= 2 {
				f := make([]float32, n/2)
				for i := range f {
					f[i] = float32(int16(binary.LittleEndian.Uint16(buf[2*i:]))) / 32768
				}
				select {
				case r.out <- f:
				default: // the call can't keep up: drop audio rather than stall the pipe
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return r, nil
}

func (r *ffmpegResampler) Write(pcm []int16) error {
	b := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	_, err := r.in.Write(b)
	return err
}
func (r *ffmpegResampler) Out() <-chan []float32 { return r.out }
func (r *ffmpegResampler) Close() error {
	_ = r.in.Close()
	err := r.cmd.Wait()
	if err != nil && r.cmd.ProcessState != nil && r.cmd.ProcessState.ExitCode() == -1 {
		return nil // killed with the call's context
	}
	return err
}
