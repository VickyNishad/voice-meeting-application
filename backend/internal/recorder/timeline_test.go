package recorder

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpusSamples(t *testing.T) {
	cases := map[string]struct {
		pkt  []byte
		want int
	}{
		"celt 20ms (webrtc silence)": {opusSilence, 960},
		"silk 20ms":                  {[]byte{0x08, 0}, 960},  // config 1
		"silk 60ms":                  {[]byte{0x18, 0}, 2880}, // config 3
		"hybrid 10ms":                {[]byte{0x60, 0}, 480},  // config 12
		"celt 2.5ms":                 {[]byte{0x80, 0}, 120},  // config 16
		"two frames (code 1)":        {[]byte{0xf9, 0}, 1920}, // config 31, c=1
		"code 3, 3 frames":           {[]byte{0xfb, 0x03}, 2880},
		"empty":                      {nil, 0},
		"code 3 without count":       {[]byte{0xfb}, 0},
	}
	for name, c := range cases {
		if got := opusSamples(c.pkt); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// oggPages returns (granule position, packet count) of every page.
func oggPages(t *testing.T, b []byte) (granules []uint64, packets int) {
	t.Helper()
	for len(b) >= 27 {
		if string(b[:4]) != "OggS" {
			t.Fatalf("bad page header")
		}
		gran := binary.LittleEndian.Uint64(b[6:14])
		n := int(b[26])
		segs := b[27 : 27+n]
		size := 0
		for _, s := range segs {
			size += int(s)
			if s < 255 {
				packets++
			}
		}
		granules = append(granules, gran)
		b = b[27+n+size:]
	}
	return granules, packets
}

func voice(at time.Time) Packet { return Packet{At: at, Payload: []byte{0xfc, 0xaa, 0xbb, 0xcc}} } // CELT 20 ms

func TestWriteOgg_FillsGapsAndKeepsExactDuration(t *testing.T) {
	from := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	to := from.Add(2 * time.Second)
	// 200 ms of audio starting at 500 ms, then 100 ms at 1500 ms.
	var pkts []Packet
	for i := 0; i < 10; i++ {
		pkts = append(pkts, voice(from.Add(500*time.Millisecond+time.Duration(i)*20*time.Millisecond)))
	}
	for i := 0; i < 5; i++ {
		pkts = append(pkts, voice(from.Add(1500*time.Millisecond+time.Duration(i)*20*time.Millisecond)))
	}
	var buf bytes.Buffer
	n, err := WriteOgg(&buf, pkts, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if n != 15 {
		t.Fatalf("audio packets written = %d, want 15", n)
	}
	granules, packets := oggPages(t, buf.Bytes())
	last := granules[len(granules)-1]
	if granules[len(granules)-1] == ^uint64(0) && len(granules) > 1 {
		last = granules[len(granules)-2]
	}
	// 2 s at 48 kHz = 96000 samples = 100 frames of 20 ms (+ 2 header packets).
	if last < 96000 || last > 96000+960 {
		t.Fatalf("timeline length %d samples, want ~96000", last)
	}
	if packets < 100 {
		t.Fatalf("packets %d: gaps were not filled with silence", packets)
	}
}

func TestWriteOgg_OnlyPacketsInsideTheWindow(t *testing.T) {
	from := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	pkts := []Packet{
		voice(from.Add(-40 * time.Millisecond)), // before: excluded
		voice(from.Add(100 * time.Millisecond)),
		voice(from.Add(999 * time.Millisecond)),
		voice(from.Add(time.Second)), // at "to": excluded
	}
	n, err := WriteOgg(&bytes.Buffer{}, pkts, from, from.Add(time.Second))
	if err != nil || n != 2 {
		t.Fatalf("written %d (%v), want 2", n, err)
	}
}

func TestWriteOgg_PlacesAudioAtItsTime(t *testing.T) {
	from := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	// One voice packet at exactly 1 s: 50 silence frames must come first.
	if _, err := WriteOgg(&buf, []Packet{voice(from.Add(time.Second))}, from, from.Add(1100*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	idx := bytes.Index(b, []byte{0xfc, 0xaa, 0xbb, 0xcc})
	if idx < 0 {
		t.Fatal("voice packet missing")
	}
	silenceBefore := bytes.Count(b[:idx], opusSilence)
	if silenceBefore != 50 {
		t.Fatalf("%d silence frames before the voice packet, want 50 (1 s)", silenceBefore)
	}
}

func TestWriteOgg_DropsInvalidPackets(t *testing.T) {
	from := time.Now()
	n, err := WriteOgg(&bytes.Buffer{}, []Packet{{At: from.Add(10 * time.Millisecond), Payload: nil}}, from, from.Add(100*time.Millisecond))
	if err != nil || n != 0 {
		t.Fatalf("written %d (%v), want 0", n, err)
	}
}

// Regression: the Ogg writer must not close the caller's file (the recorder
// closes it itself and treated "file already closed" as a failure).
func TestWriteOgg_DoesNotCloseTheCallersFile(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "x.ogg"))
	if err != nil {
		t.Fatal(err)
	}
	from := time.Now()
	if _, err := WriteOgg(f, []Packet{voice(from)}, from, from.Add(100*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("caller's Close failed: %v", err)
	}
}
