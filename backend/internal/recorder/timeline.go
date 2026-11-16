package recorder

import (
	"io"
	"sort"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"
)

// Packet is one captured Opus packet placed on the wall-clock timeline.
//
// At is derived when the packet is captured: the track's first packet is
// anchored at its arrival time and every later packet is placed by its RTP
// timestamp distance from the first one, so network jitter does not move audio.
type Packet struct {
	At      time.Time
	Payload []byte
}

const (
	sampleRate     = 48000
	frameSamples   = 960 // 20 ms at 48 kHz
	samplesPerMs   = sampleRate / 1000
	maxGapFillSecs = 6 * 60 * 60 // never synthesize more than 6 h of silence
)

// opusSilence is a 20 ms Opus (CELT) silence frame, the same frame WebRTC
// uses for comfort silence. Gaps in a track are filled with it so the Ogg
// timeline stays continuous (granule positions are derived from frame sizes).
var opusSilence = []byte{0xf8, 0xff, 0xfe}

// opusSamples returns the number of 48 kHz samples in an Opus packet, from
// its TOC byte (RFC 6716 §3.1). 0 means the packet is invalid.
func opusSamples(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	toc := p[0]
	cfg := int(toc >> 3)
	var frame int // samples per frame
	switch {
	case cfg < 12: // SILK: 10, 20, 40, 60 ms
		frame = []int{480, 960, 1920, 2880}[cfg%4]
	case cfg < 16: // Hybrid: 10, 20 ms
		frame = []int{480, 960}[cfg%2]
	default: // CELT: 2.5, 5, 10, 20 ms
		frame = []int{120, 240, 480, 960}[cfg%4]
	}
	switch toc & 0x03 {
	case 0:
		return frame
	case 1, 2:
		return 2 * frame
	default:
		if len(p) < 2 {
			return 0
		}
		return int(p[1]&0x3f) * frame
	}
}

// WriteOgg writes the packets that fall inside [from, to) as an Ogg Opus
// stream whose timeline starts exactly at from and ends at to (silence before,
// between and after the packets). It returns the number of audio packets written.
func WriteOgg(w io.Writer, pkts []Packet, from, to time.Time) (int, error) {
	// The Ogg writer closes its output on Close when it is an io.Closer; the
	// caller owns w, so only its Write method is handed over.
	ow, err := oggwriter.NewWith(struct{ io.Writer }{w}, sampleRate, 2)
	if err != nil {
		return 0, err
	}
	in := make([]Packet, 0, len(pkts))
	for _, p := range pkts {
		if !p.At.Before(from) && p.At.Before(to) && opusSamples(p.Payload) > 0 {
			in = append(in, p)
		}
	}
	sort.SliceStable(in, func(i, j int) bool { return in[i].At.Before(in[j].At) })

	total := int(to.Sub(from).Milliseconds()) * samplesPerMs
	if total > maxGapFillSecs*sampleRate {
		total = maxGapFillSecs * sampleRate
	}
	cursor := 0 // samples written so far
	write := func(payload []byte) error {
		cursor += opusSamples(payload)
		return ow.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2}, Payload: payload})
	}
	fill := func(until int) error {
		for cursor+frameSamples/2 <= until { // fill gaps of 10 ms or more
			if err := write(opusSilence); err != nil {
				return err
			}
		}
		return nil
	}
	written := 0
	for _, p := range in {
		target := int(p.At.Sub(from).Milliseconds()) * samplesPerMs
		if err := fill(target); err != nil {
			return written, err
		}
		if cursor > target+frameSamples*5 {
			continue // overlapping duplicate (more than 100 ms behind): drop
		}
		if err := write(p.Payload); err != nil {
			return written, err
		}
		written++
	}
	if err := fill(total); err != nil {
		return written, err
	}
	return written, ow.Close()
}
