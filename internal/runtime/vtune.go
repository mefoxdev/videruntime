package runtime

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sync"

	"github.com/mefoxdev/vide-formats/vtune"
	"github.com/mefoxdev/videruntime/internal/vtsynth"
)

// Vtune songs (.vtune, made in the Vtune editor of ViDE Studio) play like any
// other sound: "play music "theme.vtune"" or "play sound "jingle"" (a name
// without an extension may be a .vtune too). The song is synthesized by the
// editor's own synthesizer (vtsynth) when it starts, so it sounds exactly as in
// the editor; the result is kept for the next start.

// checkVTune makes sure the file is a song that can be played: it decodes and
// validates it and checks its length without synthesizing it.
func checkVTune(c *Clip) error {
	s, err := vtune.Unmarshal(c.Data)
	if err != nil {
		return fmt.Errorf("это не песня Vtune или файл повреждён")
	}
	if err := s.Validate(); err != nil {
		return fmt.Errorf("песня Vtune с ошибкой: %v", err)
	}
	if vtsynth.Frames(s, 44100) > vtsynth.MaxSeconds*44100 {
		return fmt.Errorf("песня длиннее %d минут", vtsynth.MaxSeconds/60)
	}
	// Synthesize it for the sound card in the background now, so that the step
	// that starts it does not wait (the clip is checked when it is first loaded).
	go decodeVTune(c, deviceRate)
	return nil
}

// vtuneCache keeps the last synthesized songs: a song is synthesized once per
// sample rate however often it starts.
var vtuneCache = struct {
	sync.Mutex
	keys []vtuneKey
	pcm  map[vtuneKey][]byte
}{pcm: map[vtuneKey][]byte{}}

type vtuneKey struct {
	clip *Clip
	rate int
}

const vtuneCacheEntries = 4

// decodeVTune synthesizes the song as signed 16-bit little-endian stereo.
func decodeVTune(c *Clip, sampleRate int) (io.ReadSeeker, error) {
	k := vtuneKey{c, sampleRate}
	vtuneCache.Lock()
	pcm, ok := vtuneCache.pcm[k]
	vtuneCache.Unlock()
	if !ok {
		s, err := vtune.Unmarshal(c.Data)
		if err != nil {
			return nil, err
		}
		mono, err := vtsynth.Render(s, sampleRate)
		if err != nil {
			return nil, err
		}
		if len(mono) == 0 {
			mono = make([]float32, sampleRate/10) // an empty song: a moment of silence, so a loop has something to repeat
		}
		pcm = make([]byte, len(mono)*4)
		for i, v := range mono {
			x := int16(math.Round(float64(max(-1, min(1, v))) * 32767))
			binary.LittleEndian.PutUint16(pcm[i*4:], uint16(x))
			binary.LittleEndian.PutUint16(pcm[i*4+2:], uint16(x))
		}
		vtuneCache.Lock()
		if len(vtuneCache.keys) >= vtuneCacheEntries {
			delete(vtuneCache.pcm, vtuneCache.keys[0])
			vtuneCache.keys = vtuneCache.keys[1:]
		}
		vtuneCache.keys = append(vtuneCache.keys, k)
		vtuneCache.pcm[k] = pcm
		vtuneCache.Unlock()
	}
	return bytes.NewReader(pcm), nil
}
