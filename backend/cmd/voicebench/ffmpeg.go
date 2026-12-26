package main

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os/exec"
	"sync"
	"time"
)

// ffmpegVariants are the filter chains compared in PRD section 6.3. Arguments are built here, never from user text.
var ffmpegVariants = []struct{ name, filter string }{
	{"resample only", ""},
	{"high-pass", "highpass=f=80"},
	{"high-pass + light denoise", "highpass=f=80,afftdn=nr=10:nf=-45"},
}

// runFFmpeg feeds 48 kHz mono PCM in 20 ms frames, paced like a live microphone, and measures how long each frame takes to come
// out as 16 kHz mono PCM. The delay is what ffmpeg adds to every reply on top of the end-of-answer wait.
func runFFmpeg(args []string) error {
	fs := flag.NewFlagSet("ffmpeg", flag.ExitOnError)
	secs := fs.Int("seconds", 10, "seconds of audio to stream per variant")
	fs.Parse(args)

	if _, err := measureFFmpeg("", 1); err != nil { // the first start of the process is slow on a cold disk cache
		return err
	}
	fmt.Println("| ffmpeg filters | Start to first output (ms) | Added delay median (ms) | p95 (ms) | CPU time per audio second (ms) |")
	fmt.Println("|---|---|---|---|---|")
	for _, v := range ffmpegVariants {
		r, err := measureFFmpeg(v.filter, *secs)
		if err != nil {
			return fmt.Errorf("%s: %w", v.name, err)
		}
		fmt.Printf("| %s | %s | %s | %s | %d |\n", v.name, ms(r.start), ms(r.delay.pct(50)), ms(r.delay.pct(95)), r.cpu.Milliseconds()/int64(*secs))
	}
	return nil
}

type ffmpegResult struct {
	start time.Duration
	delay stats
	cpu   time.Duration
}

func measureFFmpeg(filter string, secs int) (ffmpegResult, error) {
	const inRate, outRate, frameMs = 48000, 16000, 20
	args := []string{"-hide_banner", "-loglevel", "error", "-fflags", "nobuffer", "-probesize", "32", "-analyzeduration", "0",
		"-f", "s16le", "-ar", fmt.Sprint(inRate), "-ac", "1", "-i", "pipe:0"}
	if filter != "" {
		args = append(args, "-af", filter)
	}
	// -probesize 32 -analyzeduration 0 matters most: by default ffmpeg waits about a second of input to probe the stream before
	// it writes anything, so every call would start a second behind. The input format is known (raw PCM), so probing is pointless.
	args = append(args, "-ar", fmt.Sprint(outRate), "-ac", "1", "-flush_packets", "1", "-f", "s16le", "pipe:1")

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs)*time.Second+30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return ffmpegResult{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ffmpegResult{}, err
	}
	began := time.Now()
	if err := cmd.Start(); err != nil {
		return ffmpegResult{}, err
	}

	frames := secs * 1000 / frameMs
	inBytes := inRate * frameMs / 1000 * 2
	outBytes := outRate * frameMs / 1000 * 2
	wrote := make([]time.Time, frames)
	var mu sync.Mutex
	var res ffmpegResult
	var firstOut time.Time
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		total := 0
		next := 0 // next frame whose output is not complete yet
		for {
			n, err := stdout.Read(buf)
			now := time.Now()
			if n > 0 {
				if firstOut.IsZero() {
					firstOut = now
				}
				total += n
				mu.Lock()
				for next < frames && total >= (next+1)*outBytes {
					if !wrote[next].IsZero() {
						res.delay.add(now.Sub(wrote[next]))
					}
					next++
				}
				mu.Unlock()
			}
			if err != nil {
				if err != io.EOF {
					return
				}
				return
			}
		}
	}()

	// A voiced-sounding signal: a few harmonics plus noise. The content doesn't change ffmpeg's timing.
	rng := rand.New(rand.NewSource(1))
	frame := make([]byte, inBytes)
	tick := time.NewTicker(frameMs * time.Millisecond)
	defer tick.Stop()
	sample := 0
	for i := 0; i < frames; i++ {
		<-tick.C
		for j := 0; j < inBytes/2; j++ {
			t := float64(sample) / inRate
			v := 0.2*math.Sin(2*math.Pi*140*t) + 0.1*math.Sin(2*math.Pi*420*t) + 0.02*(rng.Float64()-0.5)
			binary.LittleEndian.PutUint16(frame[2*j:], uint16(int16(v*32767)))
			sample++
		}
		mu.Lock()
		wrote[i] = time.Now()
		mu.Unlock()
		if _, err := stdin.Write(frame); err != nil {
			return res, err
		}
	}
	_ = stdin.Close()
	<-done
	if err := cmd.Wait(); err != nil {
		return res, err
	}
	if !firstOut.IsZero() {
		res.start = firstOut.Sub(began)
	}
	res.cpu = cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
	return res, nil
}
