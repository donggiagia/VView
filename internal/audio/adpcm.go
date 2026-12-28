// Package audio sends the sound a machine plays.
//
// Sound is stereo at 48 kHz, squeezed to a quarter with IMA ADPCM: about
// 400 kbit/s, no noticeable work, and simple enough to undo in the page.
package audio

import (
	"encoding/binary"
	"errors"
)

// ErrNoDevice means the machine has nothing to play sound on.
var ErrNoDevice = errors.New("Máy kia không có thiết bị phát âm thanh")

const (
	Rate     = 48000
	Channels = 2
	// PacketFrames is how many samples per channel a packet holds: 20 ms.
	PacketFrames = Rate / 50
	header       = 4 + 2*4
	// PacketSize is the length of a packet. It fits one network datagram.
	PacketSize = header + PacketFrames*Channels/2
)

var steps = [89]int{7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88,
	97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876,
	963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894,
	6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767}

var turns = [8]int{-1, -1, -1, -1, 2, 4, 6, 8}

type channel struct{ at, step int }

func (c *channel) apply(code int) int {
	s := steps[c.step]
	d := s >> 3
	if code&4 != 0 {
		d += s
	}
	if code&2 != 0 {
		d += s >> 1
	}
	if code&1 != 0 {
		d += s >> 2
	}
	if code&8 != 0 {
		d = -d
	}
	c.at = min(max(c.at+d, -32768), 32767)
	c.step = min(max(c.step+turns[code&7], 0), 88)
	return c.at
}

func (c *channel) encode(v int) int {
	d, code := v-c.at, 0
	if d < 0 {
		d, code = -d, 8
	}
	s := steps[c.step]
	for bit := 4; bit > 0; bit >>= 1 {
		if d >= s {
			code |= bit
			d -= s
		}
		s >>= 1
	}
	c.apply(code)
	return code
}

// Encoder makes packets. Each carries what is needed to start from it, so a
// lost one is heard as a gap and nothing more.
type Encoder struct {
	seq uint32
	ch  [Channels]channel
}

// Encode packs PacketFrames interleaved stereo samples.
func (e *Encoder) Encode(pcm []int16) []byte {
	b := make([]byte, header, PacketSize)
	e.seq++
	binary.BigEndian.PutUint32(b, e.seq)
	for i, c := range e.ch {
		binary.BigEndian.PutUint16(b[4+4*i:], uint16(int16(c.at)))
		b[6+4*i] = byte(c.step)
	}
	for i := 0; i < len(pcm); i += 2 {
		b = append(b, byte(e.ch[0].encode(int(pcm[i]))|e.ch[1].encode(int(pcm[i+1]))<<4))
	}
	return b
}

// Decode undoes Encode. It returns nil for anything that is not a packet.
func Decode(b []byte) (seq uint32, pcm []int16) {
	if len(b) != PacketSize {
		return 0, nil
	}
	var ch [Channels]channel
	for i := range ch {
		ch[i] = channel{int(int16(binary.BigEndian.Uint16(b[4+4*i:]))), min(int(b[6+4*i]), 88)}
	}
	pcm = make([]int16, 0, PacketFrames*Channels)
	for _, v := range b[header:] {
		pcm = append(pcm, int16(ch[0].apply(int(v&15))), int16(ch[1].apply(int(v>>4))))
	}
	return binary.BigEndian.Uint32(b), pcm
}
