package stage

import (
	"fmt"
	"os"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// MyGo's player reads, seeks and closes the decoder on its own goroutine.
// Keep the source file open until the player closes it.
type streamDecoder struct {
	audio.Decoder
	file  *os.File
	guard func(string)
}

func (d streamDecoder) Read(samples []float32) (int, error) {
	if d.guard != nil {
		defer d.guard("stage audio stream read")
	}
	n, err := d.Decoder.Read(samples)
	if n < 0 || n > len(samples) {
		return 0, fmt.Errorf("audio decoder returned %d samples for a buffer of %d", n, len(samples))
	}
	return n, err
}

func (d streamDecoder) SetPosition(frame int64) error {
	if d.guard != nil {
		defer d.guard("stage audio stream seek")
	}
	return d.Decoder.SetPosition(frame)
}

func (d streamDecoder) Close() error {
	if d.guard != nil {
		defer d.guard("stage audio stream close")
	}
	return d.file.Close()
}

func OpenAudio(path string, volume float64, guard func(string)) (*audio.Player, error) {
	f, err := openMedia(path)
	if err != nil {
		return nil, err
	}
	decoder, _, err := audio.NewDecoder(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	player := audio.NewPlayer(streamDecoder{Decoder: decoder, file: f, guard: guard})
	return player.SetVolume(volume), nil
}
