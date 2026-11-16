package recorder

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Runs where ffmpeg is installed (the backend image, CI); skipped otherwise.
func TestMix_ProducesOneFileOfTheWindowLength(t *testing.T) {
	m := Mixer{}
	if m.Available() != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	from := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	to := from.Add(3 * time.Second)
	var inputs []string
	for i, start := range []time.Duration{0, 1200 * time.Millisecond} {
		var pkts []Packet
		for k := 0; k < 25; k++ {
			pkts = append(pkts, voice(from.Add(start+time.Duration(k)*20*time.Millisecond)))
		}
		p := filepath.Join(dir, "in"+strconv.Itoa(i)+".ogg")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := WriteOgg(f, pkts, from, to); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		inputs = append(inputs, p)
	}
	out := filepath.Join(dir, "out.ogg")
	if err := m.Mix(context.Background(), inputs, out); err != nil {
		t.Fatal(err)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration:stream=codec_name,channels",
		"-of", "default=nw=1", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	s := string(probe)
	if !strings.Contains(s, "codec_name=opus") || !strings.Contains(s, "channels=1") {
		t.Fatalf("unexpected output format:\n%s", s)
	}
	var dur float64
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "duration=") {
			dur, _ = strconv.ParseFloat(strings.TrimPrefix(l, "duration="), 64)
		}
	}
	if dur < 2.9 || dur > 3.2 {
		t.Fatalf("duration %.3f s, want ~3 s", dur)
	}
}

func TestMix_ReportsFFmpegErrors(t *testing.T) {
	m := Mixer{}
	if m.Available() != nil {
		t.Skip("ffmpeg not installed")
	}
	err := m.Mix(context.Background(), []string{filepath.Join(t.TempDir(), "missing.ogg")}, filepath.Join(t.TempDir(), "o.ogg"))
	if err == nil {
		t.Fatal("expected an error for a missing input")
	}
}

func TestMixer_AvailableReportsMissingBinary(t *testing.T) {
	if err := (Mixer{FFmpeg: "definitely-not-ffmpeg-xyz"}).Available(); err == nil {
		t.Fatal("expected an error")
	}
}

// Quiet speech must come out clearly audible: the mix is loudness-normalised
// to about -16 LUFS (EBU R128) whatever the input level.
func TestMix_LevelsQuietVoicesToSpeechLoudness(t *testing.T) {
	m := Mixer{}
	if m.Available() != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	quiet := filepath.Join(dir, "quiet.ogg")
	// A 5 s, 300 Hz tone at about -40 dBFS (a distant, quiet speaker).
	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi",
		"-i", "sine=frequency=300:sample_rate=48000:duration=5", "-af", "volume=-37dB",
		"-c:a", "libopus", "-b:a", "64k", quiet).CombinedOutput(); err != nil {
		t.Fatalf("generate input: %v %s", err, out)
	}
	before := integratedLUFS(t, quiet)
	mixed := filepath.Join(dir, "mixed.ogg")
	if err := m.Mix(context.Background(), []string{quiet}, mixed); err != nil {
		t.Fatal(err)
	}
	after := integratedLUFS(t, mixed)
	t.Logf("integrated loudness: input %.1f LUFS -> recording %.1f LUFS", before, after)
	if after < -18 || after > -14 {
		t.Fatalf("recording loudness %.1f LUFS, want about -16", after)
	}
	if after-before < 15 {
		t.Fatalf("quiet voice was not raised enough (%.1f -> %.1f LUFS)", before, after)
	}
}

func integratedLUFS(t *testing.T, file string) float64 {
	t.Helper()
	out, _ := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", file, "-af", "ebur128", "-f", "null", "-").CombinedOutput()
	s := string(out)
	i := strings.LastIndex(s, "I:")
	if i < 0 {
		t.Fatalf("no loudness summary:\n%s", s)
	}
	f := strings.Fields(s[i+2:])
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		t.Fatalf("parse loudness %q: %v", f[0], err)
	}
	return v
}
