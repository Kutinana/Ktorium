package main

import (
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/stage"
	"ktorium/motion"
)

const (
	stagePoll            = 750 * time.Millisecond
	portraitMoveDuration = 300 * time.Millisecond
)

type stagePicture struct {
	id     string
	bitmap *ui.Bitmap
	pixels *image.RGBA
	flip   bool
}
type stageSprite struct {
	picture                      stagePicture
	at                           time.Time
	pan                          stagePanMotion
	placement, previousPlacement stagePlacement
	movedAt                      time.Time
	duration                     float64
	from, to, rise               float32
}

type stagePanMotion struct {
	pan              stagePan
	started, stopped time.Time
}

func (m *stagePanMotion) set(pan stagePan, stopped bool, now time.Time, reduced bool) {
	if pan != m.pan || (!stopped && !m.stopped.IsZero()) {
		m.pan, m.started, m.stopped = pan, now, time.Time{}
	}
	if stopped && m.stopped.IsZero() {
		m.stopped = now
		if reduced && !m.started.IsZero() {
			m.stopped = m.started
		}
	}
}

func (m stagePanMotion) crop(frame ui.Rect, width, height float32, now time.Time, reduced bool) (ui.Rect, bool) {
	if !m.stopped.IsZero() {
		now = m.stopped
	}
	crop, moving := backgroundCrop(frame, width, height, m.pan, now.Sub(m.started), reduced)
	return crop, moving && m.stopped.IsZero()
}

func (s stageSprite) position(now time.Time) stagePlacement {
	if s.movedAt.IsZero() {
		return s.placement
	}
	t := min(1., max(0., float64(now.Sub(s.movedAt))/float64(portraitMoveDuration)))
	mix := func(a, b float64) float64 { return a + (b-a)*t }
	return stagePlacement{
		X:     mix(s.previousPlacement.X, s.placement.X),
		Y:     mix(s.previousPlacement.Y, s.placement.Y),
		Scale: mix(s.previousPlacement.Scale, s.placement.Scale),
	}
}

func (s stageSprite) progress(now time.Time) float32 {
	if s.duration <= 0 {
		return 1
	}
	return float32(min(1, max(0, now.Sub(s.at).Seconds()/s.duration)))
}
func (s stageSprite) alpha(now time.Time) float32 {
	t := s.progress(now)
	return s.from + (s.to-s.from)*t
}

type stageLayer struct {
	target  stagePicture
	sprites []stageSprite
	blend   portraitBuffer
}

func (l *stageLayer) change(now time.Time, pic stagePicture, background bool, seconds float64, placement stagePlacement, reduced, frozen bool, exit ...stage.SlotFade) bool {
	if pic.id == l.target.id && pic != l.target {
		// A sharper decode or an edited file replaces the same actor in place.
		for i, s := range l.sprites {
			if s.picture == l.target && s.to == 1 {
				l.sprites[i].picture = pic
			}
		}
		l.target = pic
	}
	if pic != l.target {
		enter, leave := .3, .25
		if background {
			enter, leave = seconds, seconds
		} else if pic.id != "" && l.target.id != "" {
			enter, leave = .15, .15
		} else if pic.id == "" && len(exit) > 0 && exit[0].Set {
			leave = exit[0].Seconds
		}
		// Re-entering during a fade-out must not add the new portrait
		// on top of an independently running (possibly very long) exit.
		if !background && l.target.id == "" {
			leave = enter
		}
		if reduced || frozen {
			enter, leave = 0, 0
		}
		if frozen {
			l.sprites = nil
		}
		for i, s := range l.sprites {
			// A new expression may interrupt a dissolve. Fade the whole
			// current mixture from its current weights on the same clock.
			if s.to == 0 && background {
				continue
			}
			s.from, s.to, s.rise = s.alpha(now), 0, s.rise*(1-s.progress(now))
			s.at, s.duration = now, leave
			l.sprites[i] = s
		}
		if pic.id != "" {
			s := stageSprite{picture: pic, placement: placement, to: 1, at: now, duration: enter}
			if !background && l.target.id == "" {
				s.rise = portraitRise
			}
			if !background {
				l.preparePortrait(&s)
			}
			l.sprites = append(l.sprites, s)
		}
		l.target = pic
	}
	instant := reduced || frozen
	l.sprites = slices.DeleteFunc(l.sprites, func(s stageSprite) bool { return s.to == 0 && (instant || s.progress(now) >= 1) })
	if len(l.sprites) < 2 {
		l.blend = portraitBuffer{}
	}
	moving := false
	for i := range l.sprites {
		s := &l.sprites[i]
		if s.to == 1 && s.placement != placement {
			s.previousPlacement, s.placement, s.movedAt = s.position(now), placement, now
		}
		if instant {
			s.duration = 0
			s.movedAt = time.Time{}
		}
		moving = moving || s.progress(now) < 1 || (!s.movedAt.IsZero() && now.Sub(s.movedAt) < portraitMoveDuration)
	}
	return moving
}

type stagePulse struct {
	effect stageEffect
	start  time.Time
	phase  float64
}
type stageView struct {
	portraitPresets       [3]stagePreset
	dialoguePreset        stagePreset
	scriptIssues          []stageIssue
	prefetch              []stageFile
	project               projectContext
	cfg                   *stageConfig
	settingsChanged       bool
	check                 time.Time
	now, clockAt          time.Time
	reply                 *coreReply
	target                stageTarget
	cues                  stage.CueState
	cueAlpha              float32
	cueMore               ui.Rect
	baseline              stageBaseline
	locations             map[stageResource]stageLocation
	beforeLocations       map[stageResource]stageLocation
	assets                stageAssets
	audio                 stageAudio
	pending               []stageEffect
	pulses                []stagePulse
	shakeX, shakeY, flash float32
	flashColor            uint32
	portraitMotion        [3]struct{ x, y, scale float32 }
	cg                    stageCG
	visuals               stageVisuals
	snapVisuals           bool
	expressions           [3]string
	beforeExpressions     [3]string
	expressionIssues      []stageIssue
	layers                [4]stageLayer
	outgoing              stageLayer
	backgroundAt          time.Time
	backgroundProgress    float32
	beforeMidpoint        bool
	speakerSide           string
	wipeCanvas            *ui.Canvas
	scale                 float32
	service               ui.Services
	muted, expanded       bool
	playCurrent           bool

	pictureWidth, pictureHeight int
	overlayFrame                ui.Rect // settled dimensions for caption and choice layout
	overlayDPI                  float32

	lineIndex                    int
	readNext, typing             bool
	typedAt                      time.Time
	typingSpeed                  float64
	line, choice                 *coreItem
	showSecondary                bool
	runes                        []rune
	visible                      int
	frame, musicBox, issuesBox   ui.Rect
	scroll, scrollLimit          float32
	stageScroll, optionsScroll   panelScroll
	issuesFade, issuesHeight     motion.Spring
	optionsFade, optionsOffset   motion.Spring
	summary, detail, shownDetail string
	fonts                        stageFonts
	caption                      stageCaption
	options                      []stageButton
	optionItem                   *coreItem
	optionView                   ui.Rect
	optionScale                  float32
	optionMarkUntranslated       bool
	optionScroll, optionLimit    float32
	hoverX, hoverY               float32
	over                         bool
}

func (s *stageView) resetPlayback() {
	s.audio.close()
	s.reply = nil
	s.cues, s.cueAlpha, s.cueMore = stage.CueState{}, 0, ui.Rect{}
	s.target, s.baseline = stageTarget{}, stageBaseline{}
	s.portraitPresets, s.dialoguePreset = [3]stagePreset{}, stagePreset{}
	s.locations, s.beforeLocations, s.prefetch = nil, nil, nil
	s.layers, s.outgoing = [4]stageLayer{}, stageLayer{}
	s.cg, s.visuals, s.snapVisuals = stageCG{}, stageVisuals{}, false
	s.backgroundAt, s.beforeMidpoint, s.wipeCanvas = time.Time{}, false, nil
	s.pending, s.pulses = nil, nil
	s.shakeX, s.shakeY, s.flash = 0, 0, 0
	s.line, s.choice, s.runes = nil, nil, nil
	s.caption, s.options, s.optionItem = stageCaption{}, nil, nil
	s.summary, s.detail = "", ""
	s.stopTyping()
	s.readNext, s.playCurrent = true, true
	s.scroll, s.optionScroll = 0, 0
	s.stageScroll.reset()
	s.optionsScroll.reset()
	s.issuesFade.Snap(0)
	s.issuesHeight.Snap(0)
	s.optionsFade.Snap(0)
	s.optionsOffset.Snap(0)
}

func (s *stageView) advanceClock(wallTime time.Time, active bool) {
	// Stage motion uses elapsed active time. Asset polling uses wall time.
	if s.clockAt.IsZero() {
		s.now, s.clockAt = wallTime, wallTime
		return
	}
	if wallTime.After(s.clockAt) {
		if active {
			s.now = s.now.Add(wallTime.Sub(s.clockAt))
		}
		s.clockAt = wallTime
	}
}

func (s *stageView) stopTyping() {
	s.readNext, s.typing = false, false
	s.visible = len(s.runes)
}

func (s *stageView) accept(p *previewPane, now time.Time, configChanged bool) {
	r := p.lastReply
	latest := !p.waiting && !p.errorBar.active
	playCurrent := s.playCurrent && latest
	if r == nil || r == s.reply && !configChanged && !playCurrent && (s.baseline.Active() || !latest) {
		return
	}
	fresh := r != s.reply
	// reached and atCurrent refer to the core cursor, including when text
	// mode exposes a trailing pending choice from a legacy reply.
	previousScene := s.target.Scenery
	s.target = p.stageState()
	if configChanged {
		s.baseline = stageBaseline{}
		s.pending = nil
	}
	beat := stageBeatAt(r, r.CurrentIndex)
	changedBeat := s.reply == nil || stageBeatAt(s.reply, s.reply.CurrentIndex) != beat
	if latest && (playCurrent || changedBeat || configChanged) {
		s.beginPresets(previousScene, now, p.active && !p.reduced && !configChanged)
	}
	fire := s.baseline.Diff(beat, s.target.Shots, latest)
	if fresh {
		if changedBeat {
			s.audio.stopSpeech()
			s.pending = nil
			s.snapVisuals = false
		}
		s.setDialogue(p, r, now)
	}
	s.reply = r
	if !p.active {
		return
	}
	if playCurrent {
		fire = s.target.Shots
		s.playCurrent = false
		s.snapVisuals = false
		if previous := s.target.BeforeEffects; previous != nil {
			s.visuals.snap(*previous)
		}
	}
	for _, f := range fire {
		if stage.SoundKind(f.Kind) != "" {
			if f.Kind == "voice" {
				s.audio.stopSpeech()
				s.pending = slices.DeleteFunc(s.pending, func(pending stageEffect) bool { return pending.Kind == "voice" })
			}
			if !s.muted {
				s.pending = append(s.pending, f)
			}
		} else if !p.reduced && f.Seconds > 0 {
			if f.Kind == "portraitmotion" {
				for i, portrait := range s.target.Portraits {
					if stage.SideName(i) == f.Side {
						f.ID = portrait.ID
						break
					}
				}
			}
			s.pulses = append(s.pulses, stagePulse{f, now, rand.Float64() * 2 * math.Pi})
		}
	}
}

func (s *stageView) setDialogue(p *previewPane, r *coreReply, now time.Time) {
	previous, index := s.line, s.lineIndex
	s.line, s.choice = nil, nil
	s.lineIndex = -1
	for i := min(p.current, len(r.Items)-1); i >= 0; i-- {
		item := &r.Items[i]
		if i == p.current && item.Kind == "choice" {
			s.choice = item
		}
		if item.Kind == "line" {
			s.line, s.lineIndex = item, i
			break
		}
	}
	if s.choice == nil && p.pending != nil {
		s.choice = &p.pending.item
	}
	// A section can supply secondary text even with the global preference
	// off. Keep the caption and all choice buttons on the same layout.
	s.showSecondary = r.SecondaryLocale != nil || s.line != nil && s.line.SecondaryText != nil ||
		s.choice != nil && slices.ContainsFunc(s.choice.Options, func(o coreOption) bool { return o.SecondaryText != nil })
	s.runes = nil
	if s.line != nil {
		s.runes = []rune(s.line.Text)
	}
	newLine := s.line != nil && (previous == nil || index != s.lineIndex || previous.LineNumber != s.line.LineNumber || previous.Text != s.line.Text)
	s.typing = p.active && s.readNext && newLine && s.choice == nil && !p.reduced
	s.readNext = false
	s.typedAt = now
	s.typingSpeed = p.settings.stageTypeSpeed()
	s.optionScroll = 0
}

func (s *stageView) locate() {
	base := s.project.root()
	s.locations = map[stageResource]stageLocation{}
	s.beforeLocations = nil
	s.prefetch = s.prefetch[:0]
	for _, ref := range s.target.PrefetchSounds {
		if loc := locateStageResource(base, s.cfg, stageResource{ref.Kind, ref.ID}); loc.file.path != "" {
			s.prefetch = append(s.prefetch, loc.file)
		}
	}
	add := func(locations map[stageResource]stageLocation, kind, id string) {
		r := stageResource{kind, id}
		if _, ok := locations[r]; !ok && id != "" {
			locations[r] = locateStageResource(base, s.cfg, r)
		}
	}
	s.expressionIssues = s.expressionIssues[:0]
	add(s.locations, "background", s.target.Background)
	add(s.locations, "cg", s.target.CG)
	for i, portrait := range s.target.Portraits {
		s.expressions[i] = s.locatePortrait(s.locations, portrait, true)
	}
	if s.target.BackgroundChange || s.target.CGChange {
		s.beforeLocations = map[stageResource]stageLocation{}
		add(s.beforeLocations, "background", s.target.Before.Background)
		add(s.beforeLocations, "cg", s.target.CGPrevious)
		if stageCurtain(s.target.Transition) {
			for i, portrait := range s.target.Before.Portraits {
				s.beforeExpressions[i] = s.locatePortrait(s.beforeLocations, portrait, false)
			}
		}
	}
	add(s.locations, "music", s.target.Music.Track)
	add(s.locations, "ambience", s.target.Ambience.Track)
	for _, f := range s.target.Shots {
		if kind := stage.SoundKind(f.Kind); kind != "" {
			add(s.locations, kind, f.ID)
		}
	}
}

func (s *stageView) locatePortrait(locations map[stageResource]stageLocation, p stage.Portrait, report bool) string {
	id := p.ID
	if id == "" {
		return id
	}
	if p.Expression != "" {
		base := s.project.root()
		var missing []string
		for _, candidate := range stage.ExpressionCandidates(id, p.Expression) {
			if loc := locateStageResource(base, s.cfg, stageResource{"portrait", candidate}); loc.file.path != "" {
				locations[stageResource{"portrait", candidate}] = loc
				return candidate
			} else {
				missing = append(missing, loc.issue)
			}
		}
		if report {
			s.expressionIssues = append(s.expressionIssues, stageIssue{Category: "missing", Detail: strings.Join(missing, "\n")})
		}
	}
	r := stageResource{"portrait", id}
	if _, ok := locations[r]; !ok {
		locations[r] = locateStageResource(s.project.root(), s.cfg, r)
	}
	return id
}

func (s *stageView) update(c *ui.Context, p *previewPane, x, y float32, over bool, dt time.Duration) bool {
	s.service = c.Services()
	s.assets.frameStart = s.assets.tick + 1
	wallTime := c.Now()
	s.advanceClock(wallTime, p.active)
	now := s.now
	poll := !wallTime.Before(s.check)
	changed := s.settingsChanged
	s.settingsChanged = false
	if poll {
		s.check = wallTime.Add(stagePoll)
	}
	c.After(s.check.Sub(wallTime))
	fresh := s.reply != p.lastReply
	s.accept(p, now, changed)
	cueMoving := s.updateCues(c, p)
	if poll || fresh || changed {
		s.locate()
	}
	s.updateBackgroundMotion(p.backgroundAt, wallTime)
	cgProgress := float32(1)
	if !p.cgAt.IsZero() && s.target.CGSeconds > 0 {
		cgProgress = float32(min(1, max(0, wallTime.Sub(p.cgAt).Seconds()/s.target.CGSeconds)))
	}
	aspect := stageAspects[s.cfg.aspect].ratio
	s.frame = stageFrame(p.width, p.height, p.historyY, p.height-p.historyBottom, aspect, stageButtonColumn(p.width, p.historyBottom))
	s.hoverX, s.hoverY, s.over = x, y, over
	s.updateTyping(now, p.settings.stageTypeSpeed(), p.reduced)
	issues := slices.Clone(s.scriptIssues)
	for _, issue := range s.target.Issues {
		// Static argument diagnostics already come from the source scan.
		if issue.Category == "context" {
			issue.Category = "invalid"
		} else if issue.Category != "unknown" {
			continue
		}
		if !slices.Contains(issues, issue) {
			issues = append(issues, issue)
		}
	}
	resources := sortedStageResources(s.locations)

	picturesMoving, pictureIssues := s.updatePictures(now, p.reduced || s.snapVisuals, !p.active, p.splitResizing, cgProgress)
	visualsMoving := s.updateVisuals(now, p.reduced || !p.active)
	audioMoving, audioIssues := s.updateAudio(now, resources, !p.waiting && !p.errorBar.active, !p.active, p.settings)
	issues = append(issues, pictureIssues...)
	issues = append(issues, s.expressionIssues...)
	for _, r := range resources {
		if loc := s.locations[r]; r.kind == "cg" || r.kind == "ambience" || r.kind == "voice" {
			missing := stageIssue{Category: "missing", Detail: loc.issue}
			if loc.file.path == "" && !slices.Contains(issues, missing) {
				issues = append(issues, missing)
			}
		}
	}
	issues = append(issues, audioIssues...)
	s.summary, s.detail = stageIssueText(issues)
	s.animatePulses(now, s.frame.H, p.reduced)
	moving := s.layout(p, dt)
	s.stageScroll.limit, s.stageScroll.height, s.stageScroll.clampEdges = float64(s.scrollLimit), p.historyBottom, true
	s.optionsScroll.limit, s.optionsScroll.height, s.optionsScroll.clampEdges = float64(s.optionLimit), s.optionView.H, true
	s.stageScroll.update(c, wallTime, dt, p.reduced)
	s.optionsScroll.update(c, wallTime, dt, p.reduced)
	s.scroll, s.optionScroll = float32(s.stageScroll.viewport.Value), float32(s.optionsScroll.viewport.Value)
	return moving || visualsMoving || cueMoving || s.typing || picturesMoving || audioMoving || len(s.pulses) > 0
}

func (s *stageView) updateTyping(now time.Time, speed float64, reduced bool) {
	if !s.typing || reduced || speed == 0 {
		s.typing = false
		s.visible = len(s.runes)
		return
	}
	if s.typingSpeed != speed {
		// Keep the already visible part when the speed changes mid-line.
		elapsed := float64(now.Sub(s.typedAt))
		s.typedAt = now.Add(-time.Duration(math.Ceil(elapsed * s.typingSpeed / speed)))
		s.typingSpeed = speed
	}
	s.visible = min(len(s.runes), int(max(0., now.Sub(s.typedAt).Seconds())*speed))
	s.typing = s.visible < len(s.runes)
}

func (s *stageView) updateBackgroundMotion(start, wallTime time.Time) {
	if start.IsZero() || wallTime.Sub(start).Seconds() >= s.target.BackgroundSeconds {
		s.backgroundAt = time.Time{}
		s.outgoing, s.wipeCanvas = stageLayer{}, nil
		return
	}
	if start != s.backgroundAt && (s.target.Transition == "fade" || s.target.Transition == "wipe") {
		s.outgoing, s.layers[0] = s.layers[0], stageLayer{}
	}
	s.backgroundAt = start
	s.backgroundProgress = float32(wallTime.Sub(start).Seconds() / s.target.BackgroundSeconds)
}

func (s *stageView) updatePictures(now time.Time, reduced, frozen, resizing bool, cgProgress float32) (bool, []stageIssue) {
	var issues []stageIssue
	transitioning := !s.backgroundAt.IsZero()
	moving := transitioning || cgProgress < 1
	if reduced || frozen {
		cgProgress = 1
	}
	scale := s.pixelScale() * 2
	limit := func(size float32) int {
		n := max(1, int(size*scale))
		if n > 64 {
			n = n / 64 * 64
		}
		return n
	}
	width, height := limit(s.frame.W), limit(s.frame.H)
	// The frame and crop follow the divider/window on every frame, but
	// decoding and uploading a different bitmap at every size bucket is
	// unnecessary. Choose the new decode bounds once resizing settles.
	if !resizing || s.pictureWidth == 0 {
		s.pictureWidth, s.pictureHeight = width, height
	}
	picture := func(r stageResource, previous bool, layer *stageLayer) (stagePicture, bool) {
		pic := stagePicture{id: r.id}
		locations := s.locations
		if previous {
			locations = s.beforeLocations
		}
		if file := locations[r].file; file.path != "" {
			entry, ok := s.assets.getPicture(stageAssetKey{file, r.kind, s.pictureWidth, s.pictureHeight})
			if !ok {
				moving = true
				if r.id == layer.target.id {
					pic = layer.target
				}
				return pic, false
			}
			if entry.err != nil && !previous {
				issues = append(issues, stageIssue{Category: "decode", Detail: file.path + " · " + entry.err.Error()})
			}
			pic.bitmap, pic.pixels = entry.image, entry.portrait
		}
		return pic, true
	}
	background := func(layer *stageLayer, pic stagePicture, scenery stageScenery) {
		layer.change(now, pic, true, 0, stagePlacement{}, reduced, true)
		for i := range layer.sprites {
			sprite := &layer.sprites[i]
			sprite.pan.set(scenery.Pan, scenery.PanStopped, now, reduced)
			if sprite.picture.bitmap != nil {
				w, h := sprite.picture.bitmap.Size()
				_, panning := sprite.pan.crop(s.frame, float32(w), float32(h), now, reduced)
				moving = moving || panning && !frozen
			}
		}
	}

	curtain := s.target.BackgroundChange && (s.target.Transition == "black" || s.target.Transition == "white")
	before := curtain && transitioning && s.backgroundProgress < .5
	if s.beforeMidpoint && !before {
		// The new background gets its own pan, even when it uses the same image.
		s.layers[0] = stageLayer{}
	}
	s.beforeMidpoint = before
	visible := s.target.Scenery
	if before {
		visible = s.target.Before
	}
	bg := &s.layers[0]
	pic, _ := picture(stageResource{"background", s.target.Background}, false, bg)
	if before {
		pic, _ = picture(stageResource{"background", visible.Background}, true, bg)
	}
	background(bg, pic, visible)
	if transitioning && !curtain {
		old := s.target.Before
		pic, _ := picture(stageResource{"background", old.Background}, true, &s.outgoing)
		background(&s.outgoing, pic, old)
	}
	s.speakerSide = visible.ActivePortraitSide()
	for i, portrait := range s.target.Portraits {
		layer := &s.layers[i+1]
		preset := &s.portraitPresets[i]
		if reduced || frozen {
			*preset = stagePreset{}
		}
		_, running := preset.sample(now)
		explicit := preset.animation.Name != ""
		if !before && running && !preset.animation.Entering && visible.Portraits[i].ID == "" {
			// The target slot is empty already. Keep the prior decoded
			// sprite just until the exit preset reaches its last frame.
			moving = true
			continue
		}
		pos := portrait.Placement
		id := s.expressions[i]
		pic, ready := picture(stageResource{"portrait", id}, false, layer)
		pic.flip = portrait.Flip
		if before {
			prior := visible.Portraits[i]
			pic, ready = picture(stageResource{"portrait", s.beforeExpressions[i]}, true, layer)
			pic.flip = prior.Flip
			pos = prior.Placement
		}
		// Keep a decoded portrait visible while its replacement loads,
		// even when scrubbing the cursor or using reduced motion.
		if ready || layer.target.bitmap == nil && (frozen || reduced || curtain) {
			// Presets replace the default rise/fade. A changed expression
			// on the same actor still uses its normal cross-dissolve.
			snap := explicit && (layer.target.id == "" || pic.id == "" || preset.start == now)
			animating := layer.change(now, pic, false, 0, pos, reduced, frozen || curtain || snap, s.target.PortraitExit[i])
			moving = moving || (animating || running) && !frozen
			if !running && !before {
				*preset = stagePreset{}
			}
		}
	}
	cg, _ := picture(stageResource{"cg", s.target.CG}, false, &stageLayer{target: s.cg.current})
	prior := stagePicture{}
	if cgProgress < 1 {
		prior, _ = picture(stageResource{"cg", s.target.CGPrevious}, true, &stageLayer{target: s.cg.previous})
	}
	s.cg = stageCG{cg, prior, cgProgress, s.target.CGTransition}
	return moving, issues
}

func (s *stageView) updateAudio(now time.Time, resources []stageResource, latest, frozen bool, settings *programSettings) (bool, []stageIssue) {
	var issues []stageIssue
	music := s.locations[stageResource{"music", s.target.Music.Track}].file
	ambience := s.locations[stageResource{"ambience", s.target.Ambience.Track}].file
	moving := s.audio.sync(now, s.target.Music, s.target.Ambience, music, ambience, s.muted, frozen, settings.musicGain())
	if s.audio.ambience.err != nil {
		issues = append(issues, stageIssue{Category: "decode", Detail: ambience.path + " · " + s.audio.ambience.err.Error()})
	}
	if s.audio.err != nil {
		issues = append(issues, stageIssue{Category: "decode", Detail: music.path + " · " + s.audio.err.Error()})
	}
	if !latest || s.muted || frozen {
		s.pending = nil
	}
	// Warm all current sound effects, including the silent first result.
	for _, r := range resources {
		loc := s.locations[r]
		if r.kind != "sound" && r.kind != "voice" || loc.file.path == "" {
			continue
		}
		entry, ok := s.assets.get(stageAssetKey{file: loc.file, kind: "sound"})
		if !ok {
			moving = true
			continue
		}
		if entry.err != nil {
			issues = append(issues, stageIssue{Category: "decode", Detail: loc.file.path + " · " + entry.err.Error()})
		}
	}
	s.pending = slices.DeleteFunc(s.pending, func(f stageEffect) bool {
		file := s.locations[stageResource{stage.SoundKind(f.Kind), f.ID}].file
		if file.path == "" {
			return true
		}
		entry, ok := s.assets.get(stageAssetKey{file: file, kind: "sound"})
		if ok && entry.sound != nil {
			gain := f.Volume * settings.effectsGain()
			if f.Kind == "voice" {
				s.audio.playSpeech(entry.sound, gain)
			} else {
				s.audio.play(entry.sound, gain)
			}
		}
		return ok
	})
	for _, file := range s.prefetch {
		s.assets.get(stageAssetKey{file: file, kind: "sound"})
	}
	return moving, issues
}

func sortedStageResources(m map[stageResource]stageLocation) []stageResource {
	keys := make([]stageResource, 0, len(m))
	for r := range m {
		keys = append(keys, r)
	}
	slices.SortFunc(keys, func(a, b stageResource) int {
		if a.kind != b.kind {
			return strings.Compare(a.kind, b.kind)
		}
		return strings.Compare(a.id, b.id)
	})
	return keys
}
func stageIssueText(issues []stageIssue) (string, string) {
	var summary, detail []string
	counts := map[string]int{}
	for _, i := range issues {
		counts[i.Category]++
		detail = append(detail, i.Detail)
	}
	for _, item := range []struct {
		kind    string
		caption func(int) string
	}{
		{"missing", messages().StageMissingAssets}, {"unknown", messages().StageUnknownTags}, {"invalid", messages().StageInvalidTags}, {"decode", messages().StageUnreadableAssets},
	} {
		if n := counts[item.kind]; n > 0 {
			summary = append(summary, item.caption(n))
		}
	}
	return strings.Join(summary, " · "), strings.Join(detail, "\n")
}

func (s *stageView) animatePulses(now time.Time, height float32, reduced bool) {
	s.shakeX, s.shakeY, s.flash = 0, 0, 0
	for i := range s.portraitMotion {
		s.portraitMotion[i].x, s.portraitMotion[i].y, s.portraitMotion[i].scale = 0, 0, 1
	}
	s.pulses = slices.DeleteFunc(s.pulses, func(p stagePulse) bool {
		elapsed := now.Sub(p.start).Seconds()
		left := 1 - elapsed/p.effect.Seconds
		if reduced || left <= 0 {
			return true
		}
		switch p.effect.Kind {
		case "flash":
			if alpha := float32(left); alpha >= s.flash {
				s.flash, s.flashColor = alpha, p.effect.Color
			}
		case "portraitmotion":
			for i := range s.portraitMotion {
				if stage.SideName(i) == p.effect.Side && s.target.Portraits[i].ID == p.effect.ID {
					x, y, scale := stagePortraitMotion(p.effect.Motion, 1-left, height)
					d := &s.portraitMotion[i]
					d.x, d.y, d.scale = d.x+x, d.y+y, d.scale*scale
				}
			}
		case "shake":
			// A new direction at 30 Hz, with linearly decaying amplitude.
			angle := p.phase + math.Sin(p.phase+math.Floor(elapsed*30)*17.31)*math.Pi
			r := float64(height) * stageShakeDistance * p.effect.Strength * left
			s.shakeX += float32(r * math.Cos(angle))
			s.shakeY += float32(r * math.Sin(angle))
		}
		return false
	})
	d := math.Hypot(float64(s.shakeX), float64(s.shakeY))
	if limit := float64(height) * stageShakeDistance; d > limit {
		s.shakeX *= float32(limit / d)
		s.shakeY *= float32(limit / d)
	}
}

func (s *stageView) inputScroll(ev ui.InputEvent) {
	x, y := s.overlayPoint(ev.X, ev.Y+s.scroll)
	if s.choice != nil && s.optionView.Contains(x, y) {
		local := ev
		_, sy := s.overlayScale()
		local.DY /= sy
		if s.optionsScroll.input(local) {
			return
		}
	}
	s.stageScroll.input(ev)
}

func (s *stageView) action(p *previewPane, x, y float32) previewAction {
	y += s.scroll
	switch {
	case s.cueAlpha > 0 && s.frame.Contains(x, y) && s.cueMore.Contains(x, y):
		return previewAction{stageControl: "cues"}
	case s.summary != "" && s.issuesBox.Contains(x, y):
		return previewAction{stageControl: "issues"}
	case s.frame.Contains(x, y):
		if s.typing {
			return previewAction{stageControl: "reveal"}
		}
		if p.waiting || p.errorBar.active {
			return previewAction{activate: !p.active}
		}
		x, y := s.overlayPoint(x, y)
		if s.choice != nil && s.choice.Pending && s.optionView.Contains(x, y) {
			for i, b := range s.options {
				if b.box.Contains(x, y+s.optionScroll-float32(s.optionsOffset.Value)) && s.choice.Options[i].CanSelect {
					return previewAction{choiceLine: s.choice.Options[i].LineNumber}
				}
			}
			return previewAction{}
		}
		return previewAction{advance: p.canAdvance(), activate: !p.active}
	}
	return previewAction{}
}
