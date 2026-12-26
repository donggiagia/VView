package audio

import (
	"math"
	"testing"
)

func tone(n int) []int16 {
	p := make([]int16, 0, n*2)
	for i := range n {
		t := float64(i) / Rate
		p = append(p, int16(9000*math.Sin(2*math.Pi*440*t)), int16(7000*math.Sin(2*math.Pi*1000*t)))
	}
	return p
}

func TestSoundSurvives(t *testing.T) {
	const packets = 50
	in := tone(PacketFrames * packets)
	var e Encoder
	var signal, noise float64
	for i := range packets {
		part := in[i*PacketFrames*2 : (i+1)*PacketFrames*2]
		b := e.Encode(part)
		if len(b) != PacketSize || len(b) > 1100 {
			t.Fatalf("packet of %d bytes", len(b))
		}
		if i == 0 || i == 7 {
			continue // settling, and one lost on the way
		}
		seq, out := Decode(b)
		if seq != uint32(i+1) || len(out) != len(part) {
			t.Fatalf("packet %d: seq %d, %d samples", i, seq, len(out))
		}
		for j := range part {
			d := float64(part[j]) - float64(out[j])
			signal += float64(part[j]) * float64(part[j])
			noise += d * d
		}
	}
	if db := 10 * math.Log10(signal/noise); db < 25 {
		t.Fatalf("only %.1f dB above the noise", db)
	}
}

func TestDecodeRejectsJunk(t *testing.T) {
	for _, n := range []int{0, 3, PacketSize - 1, PacketSize + 1} {
		if _, p := Decode(make([]byte, n)); p != nil {
			t.Errorf("accepted %d bytes", n)
		}
	}
	b := make([]byte, PacketSize)
	for i := range b {
		b[i] = 0xFF // includes an impossible step
	}
	if _, p := Decode(b); len(p) != PacketFrames*2 {
		t.Fatal("damaged packet not decoded to its full length")
	}
}
