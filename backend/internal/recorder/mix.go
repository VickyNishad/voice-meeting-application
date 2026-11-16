package recorder

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Mixer mixes aligned Ogg Opus timelines into one Ogg Opus file with ffmpeg.
type Mixer struct {
	FFmpeg string // path or name on PATH
}

// Available reports whether ffmpeg can be executed.
func (m Mixer) Available() error {
	if _, err := exec.LookPath(m.bin()); err != nil {
		return fmt.Errorf("ffmpeg not found (%s): recordings need ffmpeg; set FFMPEG_PATH or RECORDING_ENABLED=false", m.bin())
	}
	return nil
}

func (m Mixer) bin() string {
	if m.FFmpeg == "" {
		return "ffmpeg"
	}
	return m.FFmpeg
}

// Voice processing applied to every recording, tuned for clear, natural speech:
//   - highpass 70 Hz on each source removes rumble without thinning voices;
//   - the sources are summed WITHOUT normalisation (amix would otherwise make
//     every voice quieter the more people are in the meeting);
//   - loudnorm (EBU R128) brings the result to -16 LUFS, the usual target for
//     spoken word: quiet or distant voices become clearly audible instead of
//     sitting in the background, with a -1.5 dBTP true-peak ceiling (no clipping);
//   - Opus 64 kb/s in "audio" mode (fuller, more natural than "voip" mode).
const (
	sourceFilter = "highpass=f=70"
	masterFilter = "loudnorm=I=-16:TP=-1.5:LRA=11,aresample=48000"
)

// Mix writes the sum of the inputs (all starting at the same instant) to out
// as mono Opus in Ogg, loudness-normalised for clear speech.
func (m Mixer) Mix(ctx context.Context, inputs []string, out string) error {
	if len(inputs) == 0 {
		return errors.New("mix: no inputs")
	}
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-y"}
	for _, in := range inputs {
		args = append(args, "-i", in)
	}
	var b strings.Builder
	for i := range inputs {
		fmt.Fprintf(&b, "[%d:a]%s[s%d];", i, sourceFilter, i)
	}
	if len(inputs) == 1 {
		fmt.Fprintf(&b, "[s0]%s[o]", masterFilter)
	} else {
		for i := range inputs {
			fmt.Fprintf(&b, "[s%d]", i)
		}
		fmt.Fprintf(&b, "amix=inputs=%d:duration=longest:normalize=0,%s[o]", len(inputs), masterFilter)
	}
	filter := b.String()
	args = append(args, "-filter_complex", filter, "-map", "[o]",
		"-ac", "1", "-ar", "48000", "-c:a", "libopus", "-b:a", "64k", "-vbr", "on", "-application", "audio", out)
	cmd := exec.CommandContext(ctx, m.bin(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 500 {
			msg = msg[:500]
		}
		return fmt.Errorf("ffmpeg: %w: %s", err, msg)
	}
	return nil
}
