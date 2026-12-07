package main

import (
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
)

type stageStream struct {
	player *audio.Player
	err    error
}
type stageStreamJob struct {
	ready  chan stageStream
	cancel chan struct{}
}

func loadStageMusic(path string) *stageStreamJob {
	return loadAssetAudio(path, 1)
}

func loadAssetAudio(path string, volume float64) *stageStreamJob {
	job := &stageStreamJob{make(chan stageStream), make(chan struct{})}
	go func() {
		f, err := os.Open(path)
		var p *audio.Player
		if err == nil {
			p, err = audio.OpenStream(f)
			if err != nil {
				f.Close()
			} else {
				p.SetVolume(volume)
			}
		}
		select {
		case job.ready <- stageStream{p, err}:
		case <-job.cancel:
			if p != nil {
				p.Close()
			}
		}
	}()
	return job
}

type stageVoice struct {
	player            *audio.Player
	start             time.Time
	from, to, seconds float64
	resume            bool
}

func (v stageVoice) gain(now time.Time) (float64, bool) {
	if v.seconds <= 0 {
		return v.to, false
	}
	t := min(1, max(0, now.Sub(v.start).Seconds()/v.seconds))
	return v.from + (v.to-v.from)*t, t < 1
}
func (v *stageVoice) fade(now time.Time, to, seconds float64) {
	v.from, _ = v.gain(now)
	v.start, v.to, v.seconds = now, to, seconds
}
func (v stageVoice) update(now time.Time, muted bool, gain float64) bool {
	volume, moving := v.gain(now)
	if muted {
		volume = 0
	}
	v.player.SetVolume(volume * gain)
	return moving
}

func (a *stageAudio) setMusicGain(now time.Time, gain float64, muted bool) {
	if a.voice.player != nil {
		a.voice.update(now, muted, gain)
	}
	for _, v := range a.leaving {
		v.update(now, muted, gain)
	}
}

func (v *stageVoice) setFrozen(frozen bool) {
	if v.player == nil {
		return
	}
	if frozen {
		v.resume = v.player.Playing()
		v.player.Pause()
	} else if v.resume {
		v.resume = false
		v.player.Play()
	}
}

type stageAudio struct {
	goal    stageMusic
	file    stageFile
	open    *stageStreamJob
	err     error
	voice   stageVoice
	leaving []stageVoice
	sounds  []*audio.Player
	frozen  bool
}

func (a *stageAudio) close() {
	if a.open != nil {
		close(a.open.cancel)
	}
	if a.voice.player != nil {
		a.voice.player.Close()
	}
	for _, v := range a.leaving {
		v.player.Close()
	}
	for _, p := range a.sounds {
		p.Close()
	}
	*a = stageAudio{}
}

func (a *stageAudio) play(s *audio.Sound, volume float64) {
	p := s.NewPlayer().SetVolume(volume)
	p.Play()
	a.sounds = append(a.sounds, p)
}

func (a *stageAudio) setFrozen(frozen bool) {
	if a.frozen == frozen {
		return
	}
	a.frozen = frozen
	a.voice.setFrozen(frozen)
	for i := range a.leaving {
		a.leaving[i].setFrozen(frozen)
	}
	if frozen {
		for _, p := range a.sounds {
			p.Close()
		}
		a.sounds = nil
	}
}

// The decoder's identity is the track and its resolved file revision. An
// unchanged target never calls Play again on a naturally finished stream.
func (a *stageAudio) sync(now time.Time, target stageMusic, file stageFile, muted, frozen bool, gain float64) bool {
	a.setFrozen(frozen)
	change := compareStageMusic(a.goal, target, file != a.file)
	if change.replace {
		if a.open != nil {
			close(a.open.cancel)
			a.open = nil
		}
		if v := a.voice; v.player != nil {
			if frozen {
				v.player.Close()
			} else {
				v.fade(now, 0, change.fadeOut)
				a.leaving = append(a.leaving, v)
			}
		}
		if frozen {
			for _, v := range a.leaving {
				v.player.Close()
			}
			a.leaving = nil
		}
		a.voice, a.file, a.err = stageVoice{}, file, nil
		if file.path != "" {
			a.open = loadStageMusic(file.path)
		}
	}
	if !change.replace && target.Track == "" && target.Seconds != a.goal.Seconds {
		for i := range a.leaving {
			a.leaving[i].fade(now, 0, change.fadeOut)
		}
	}
	fresh := false
	if a.open != nil {
		select {
		case stream := <-a.open.ready:
			a.open, a.err = nil, stream.err
			if stream.player != nil {
				a.voice = stageVoice{player: stream.player, to: target.Volume}
				fresh = true
			}
		default:
		}
	}
	moving := a.open != nil
	if v := &a.voice; v.player != nil {
		if !fresh && change.volume {
			v.fade(now, target.Volume, target.Seconds)
		}
		moving = v.update(now, muted, gain) && !frozen || moving
		if fresh || change.loop {
			v.player.SetLoop(target.Loop)
		}
		if fresh || change.pause {
			if frozen {
				v.resume = !target.Paused
			} else if target.Paused {
				v.player.Pause()
			} else {
				v.player.Play()
			}
		}
	}
	a.goal = target
	a.leaving = slices.DeleteFunc(a.leaving, func(v stageVoice) bool {
		if v.update(now, muted, gain) {
			moving = moving || !frozen
			return false
		}
		v.player.Close()
		return true
	})
	a.sounds = slices.DeleteFunc(a.sounds, func(p *audio.Player) bool {
		if muted || !p.Playing() {
			p.Close()
			return true
		}
		return false
	})
	return moving
}
