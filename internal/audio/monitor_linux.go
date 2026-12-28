package audio

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"log"
	"os/exec"
	"time"
)

// Capture hands over what this machine plays, PacketFrames at a time, until
// ctx ends. Nothing comes while the machine is silent. The microphone is
// never opened: "@DEFAULT_MONITOR@" is what goes to the speakers.
//
// parec speaks to PulseAudio and to PipeWire alike and moves along when
// another output is chosen.
func Capture(ctx context.Context, out func([]int16)) error {
	worked := false
	for ctx.Err() == nil {
		heard, err := listen(ctx, out)
		worked = worked || heard
		if !worked && ctx.Err() == nil {
			log.Printf("sound: %v", err)
			return ErrNoDevice // it never started, so tell the user
		}
		select { // the sound server restarted, or the device is gone
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return nil
}

func listen(ctx context.Context, out func([]int16)) (heard bool, err error) {
	c := exec.CommandContext(ctx, "parec", "--device=@DEFAULT_MONITOR@", "--format=s16le", "--rate=48000", "--channels=2",
		"--latency-msec=20", "--client-name=VView", "--stream-name=VView")
	pipe, err := c.StdoutPipe()
	if err != nil {
		return false, err
	}
	if err := c.Start(); err != nil {
		return false, err
	}
	in := bufio.NewReaderSize(pipe, PacketFrames*Channels*2*4)
	raw, pcm := make([]byte, PacketFrames*Channels*2), make([]int16, PacketFrames*Channels)
	quiet := 0
	for {
		if _, err = io.ReadFull(in, raw); err != nil {
			break
		}
		heard = true
		loud := false
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
			loud = loud || pcm[i] != 0
		}
		if loud {
			quiet = 0
		} else if quiet++; quiet > 10 {
			continue
		}
		out(pcm)
	}
	if e := c.Wait(); e != nil {
		err = e
	}
	return heard, err
}
