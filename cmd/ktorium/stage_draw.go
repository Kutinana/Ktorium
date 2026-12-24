package main

import (
	"math"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/locale"
	"ktorium/internal/stage"
	"ktorium/motion"
)

const (
	stageEndingFade     = 1200 * time.Millisecond
	stageEndingTitleAt  = stageEndingFade + 300*time.Millisecond
	stageEndingTitleIn  = 600 * time.Millisecond
	stageEndingDuration = stageEndingTitleAt + stageEndingTitleIn
)

var (
	stageBlack = ui.Hex("#0E0D0C")
	stageInk   = ui.Hex("#F4EFE7")
	stageShade = ui.Hex("#0B0A09")
	stageGold  = ui.Hex("#E9C98B")
)

type stageCaption struct {
	item                            *coreItem
	width, height, size, scale      float32
	visible                         int
	box, bodyClip                   ui.Rect
	bodyScroll                      float32
	showSecondary, markUntranslated bool
	body, name, secondary           previewText
	badge                           previewBadge
}
type stageButton struct {
	hover           motion.Spring
	box             ui.Rect
	main, secondary previewText
	badge           previewBadge
}
type stageBacklogEntry struct {
	choice                bool
	speaker               string
	text                  string
	secondaryText         string
	name, body, secondary previewText
	y, height             float32
}
type stageBacklog struct {
	reply    *coreReply
	current  int
	width    float32
	height   float32
	scale    float32
	language string
	panel    ui.Rect
	header   previewText
	empty    previewText
	content  ui.Rect
	entries  []stageBacklogEntry
	contentH float32
	limit    float32
}

var stageEndingTitles = map[string]string{
	"zh": "— 完 —",
	"ja": "— 終 —",
	"en": "— The End —",
}

func stageEndingTitle(language string) string {
	if title := stageEndingTitles[locale.Normalize(language)]; title != "" {
		return title
	}
	if title := stageEndingTitles[locale.Primary(language)]; title != "" {
		return title
	}
	return stageEndingTitles[locale.Primary(currentInterfaceLanguage())]
}

func stageFont(actual, fallback string, size float32) ui.Font {
	if actual == "" {
		actual = fallback
	}
	font := scriptFont(actual)
	if locale.Primary(font.Lang) == "en" {
		font.Family = "Georgia, Times New Roman, serif"
	}
	return styled(font, size, size*stageLabelLeading, 400)
}

func (p *previewPane) stageSpeakerName(item *coreItem) (string, string) {
	if item.SpeakerName == nil {
		return "", ""
	}
	// Core can localize the speaker name even when the line itself falls back.
	if item.SpeakerID != nil && item.ActualLocale != "" && untranslatedLocale(item.ActualLocale, item.RequestedLocale) {
		for _, speaker := range p.speakers {
			if strings.EqualFold(speaker.ID, *item.SpeakerID) {
				if name := speaker.Names[locale.Normalize(item.ActualLocale)]; name != "" {
					return name, item.ActualLocale
				}
				break
			}
		}
	}
	return *item.SpeakerName, item.SpeakerLocale
}

func (s *stageView) captionText(value string, font ui.Font, width, x, y float32) previewText {
	return s.stageText(value, font, width, x, y, false)
}

func (s *stageView) speakerText(value string, font ui.Font, width, x, y float32) previewText {
	return s.stageText(value, font, width, x, y, true)
}

func (s *stageView) stageText(value string, font ui.Font, width, x, y float32, speaker bool) previewText {
	h := s.overlaySize().H
	span := ui.Span{Text: value, Shadow: ui.NewTextShadow(0, .002*h, .006*h, ui.RGB(0, 0, 0).Alpha(.55))}
	if speaker {
		span.LetterSpacing = font.Size * nameTrackingEm
	}
	return positionPreviewText(ui.ShapeRichText([]ui.Span{span}, font, width), x, y)
}

func (s *stageView) secondaryText(value string, font ui.Font, width float32) previewText {
	text := s.captionText(value, font, width, 0, 0)
	lines := text.layout.Lines()
	if len(lines) <= 2 {
		return text
	}
	value = strings.TrimRight(value[:ui.UTF16ByteOffset(value, lines[1].End)], " \t\n\r")
	for {
		text = s.captionText(value+"…", font, width, 0, 0)
		if len(text.layout.Lines()) <= 2 || value == "" {
			return text
		}
		_, n := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-n]
	}
}

func (s *stageView) layoutCaption(p *previewPane) {
	ref := s.overlaySize()
	w, h := ref.W, ref.H
	c, item := &s.caption, s.line
	if item == nil {
		*c = stageCaption{}
		return
	}
	showSecondary := s.showSecondary
	mark := p.settings.showUntranslated()
	x := s.pixel(w * .12)
	width := max(1, w-2*x)
	nameY := s.pixel(h * .69)
	if showSecondary {
		nameY = s.pixel(h * .595)
	}
	if c.item != item || c.width != w || c.height != h || c.scale != s.scale || c.showSecondary != showSecondary || c.markUntranslated != mark {
		*c = stageCaption{item: item, width: w, height: h, scale: s.scale, showSecondary: showSecondary, markUntranslated: mark,
			visible: -1, size: max(dialogueMinFont/s.pixelScale(), h*dialogueFontSize), box: s.dialogueRect(showSecondary)}
		if item.SecondaryText != nil {
			font := s.fonts.contentFont(item.SecondaryLocale, p.activeSecondaryLocale(), h*translationFontSize)
			font.LineHeight = translationLeading
			c.secondary = s.secondaryText(*item.SecondaryText, font, width)
		}
		if name, language := p.stageSpeakerName(item); name != "" {
			font := s.fonts.speakerFont(language, "", h*nameFontSize)
			c.name = fitPreviewLine(s.speakerText, name, font, width, x, nameY)
		}
	}
	if c.visible == s.visible {
		return
	}
	c.visible = s.visible
	font := s.fonts.contentFont(item.ActualLocale, "", c.size)
	font.LineHeight = dialogueLeading
	y := nameY + s.pixel(h*.05)
	c.body, c.badge = layoutTextWithBadge(s.captionText, string(s.runes[:s.visible]), font, width, x, y, c.size/17,
		mark && !s.typing && untranslatedLocale(item.ActualLocale, item.RequestedLocale))
	gap := s.pixel(h * translationGap)
	available := h - y
	if c.secondary.layout != nil {
		available -= gap + c.secondary.box.H
	}
	lines := c.body.layout.Lines()
	c.bodyScroll = 0
	if len(lines) > 0 {
		first := max(0, len(lines)-3)
		// At the minimum 12 px font, a narrow frame may fit fewer full rows.
		// Keep the most recent row and the secondary text inside the frame.
		for first < len(lines)-1 && c.body.box.H-lines[first].Rect.Y > available {
			first++
		}
		c.bodyScroll = lines[first].Rect.Y
	}
	c.bodyClip = ui.Rect{X: x, Y: y, W: width, H: c.body.box.H - c.bodyScroll}
	c.secondary.box.X, c.secondary.box.Y = x, y+c.bodyClip.H+gap
}

func (s *stageView) layoutOptions(p *previewPane) {
	ref := s.overlaySize()
	w, h := ref.W, ref.H
	width := s.pixel(w * optionWidthW)
	showSecondary := s.showSecondary
	area := ui.Rect{X: s.pixel((w - width) / 2), W: width, H: s.dialogueRect(showSecondary).Y}
	mark := p.settings.showUntranslated()
	if area == s.optionView && s.optionItem == s.choice && s.optionScale == s.scale && s.optionMarkUntranslated == mark {
		return
	}
	if s.choice == nil {
		return
	}
	s.optionItem, s.optionView, s.optionScale = s.choice, area, s.scale
	s.optionMarkUntranslated = mark
	s.options, s.optionLimit = nil, 0
	y, gap, size := float32(0), s.pixel(h*optionGap), h*optionFontSize
	textWidth := max(1, width-2*size)
	height := s.pixel(h * .07)
	if showSecondary {
		height = s.pixel(h * .095)
	}
	for _, o := range s.choice.Options {
		var b stageButton
		b.main, b.badge = layoutTextWithBadge(previewSingleLine, o.Text, s.fonts.contentFont(o.ActualLocale, "", size), textWidth, 0, 0, size/17,
			mark && untranslatedLocale(o.ActualLocale, o.RequestedLocale))
		if o.SecondaryText != nil {
			b.secondary = previewSingleLine(*o.SecondaryText, s.fonts.contentFont(o.SecondaryLocale, p.activeSecondaryLocale(), h*.022), textWidth, 0, 0)
		}
		b.box = ui.Rect{X: area.X, Y: y, W: width, H: height}
		labelWidth := max(b.main.box.W, b.badge.bounds.X+b.badge.bounds.W)
		b.main.box.X, b.main.box.Y = (width-labelWidth)/2, (b.box.H-b.main.box.H-b.secondary.box.H)/2
		b.badge.bounds = offsetRect(b.badge.bounds, b.main.box.X, b.main.box.Y)
		b.badge.label.box = offsetRect(b.badge.label.box, b.main.box.X, b.main.box.Y)
		b.secondary.box.X, b.secondary.box.Y = (width-b.secondary.box.W)/2, b.main.box.Y+b.main.box.H
		y += b.box.H + gap
		s.options = append(s.options, b)
	}
	total := y - gap
	offset := max(0, (area.H-total)/2)
	for i := range s.options {
		s.options[i].box.Y += offset
	}
	s.optionLimit = max(0, total-area.H)
}

func (s *stageView) musicLabel() string {
	id := s.target.Music.Track
	if id == "" || !s.audio.frozen && (s.audio.voice.player == nil || !s.audio.voice.player.Playing()) {
		return ""
	}
	return "♪ " + strings.TrimSuffix(id, filepath.Ext(id))
}

func (s *stageView) layout(p *previewPane, dt time.Duration) bool {
	// Stage overlays have proportional geometry. While the viewport is
	// changing, keep their shaped text and scale it with the stage; a new
	// line, choice or setting can still update at the reference size.
	if !p.splitResizing || s.overlayDPI != s.scale || s.overlayFrame.W <= 0 || s.overlayFrame.H <= 0 {
		s.overlayFrame = ui.Rect{W: s.frame.W, H: s.frame.H}
		s.overlayDPI = s.scale
	}
	s.layoutCaption(p)
	s.layoutOptions(p)
	s.layoutBacklog(p)
	frame := s.frame
	font := interfaceFont(12, 16, 400)
	y := frame.Y + frame.H
	music := s.musicLabel()
	musicW := float32(0)
	if music != "" {
		musicW = min(frame.W*.26, newPreviewText(music, font, 0, 0, 0).box.W+8)
	}
	s.musicBox = ui.Rect{X: frame.X, Y: y, W: musicW, H: stageStatusHeight}
	start := frame.X + musicW
	s.issuesBox = ui.Rect{X: start, Y: y, W: max(0, frame.W-musicW), H: stageStatusHeight}
	bottom := y + stageStatusHeight
	detail := s.cueDetails()
	if s.expanded && s.detail != "" {
		if detail != "" {
			detail += "\n"
		}
		detail += s.detail
	}
	detailOpen := detail != ""
	target := 0.
	if detailOpen {
		s.shownDetail = detail
		target = float64(newPreviewText(detail, font, frame.W, 0, 0).box.H + 8)
	}
	fading := stepVisibility(&s.issuesFade, detailOpen, dt, p.reduced)
	moving := step(&s.issuesHeight, target, dt, motion.Layout, false, p.reduced)
	if !detailOpen && s.issuesFade.Value == 0 {
		s.shownDetail = ""
	}
	s.scrollLimit = max(0, bottom+float32(s.issuesHeight.Value)-p.historyBottom)
	return moving || fading
}

func stageCentered(out *ui.Painter, label string, box ui.Rect, font ui.Font, color ui.Color) {
	if label == "" || box.W <= 0 {
		return
	}
	text := previewSingleLine(label, font, box.W, 0, 0)
	paintPreviewText(out, text, box.X+(box.W-text.box.W)/2, box.Y+(box.H-text.box.H)/2, color)
}

func (s *stageView) draw(out *ui.Painter, p *previewPane, viewport ui.Rect) {
	if s.frame.W <= 0 {
		return
	}
	if scale := out.Scale(); scale != s.scale {
		s.scale = scale
		s.service.Invalidate()
	}
	x, y := viewport.X, viewport.Y-s.scroll
	frame := offsetRect(s.frame, x, y)
	out.Clip(frame, stageFrameRadius, func() {
		out.Fill(frame, stageBlack, 0)
		s.drawScene(out, p, frame)
		if !s.backgroundAt.IsZero() && stageCurtain(s.target.Transition) {
			alpha := smoothstep(2 * min(s.backgroundProgress, 1-s.backgroundProgress))
			out.Fill(frame, stageCurtainInk(s.target.Transition).Alpha(alpha), 0)
		}
		mask := s.visuals.mask.value(s.now, mixStageOverlay)
		if mask.alpha > 0 && !s.target.Mask.CoverUI {
			out.Fill(frame, mask.ink(), 0)
		}
		sx, sy := s.overlayScale()
		if sx == 1 && sy == 1 {
			s.drawDialogue(out, frame)
			s.drawOptions(out, frame)
		} else {
			out.Transform(ui.Scaling(sx, sy), frame.X, frame.Y, func() {
				s.drawDialogue(out, frame)
				s.drawOptions(out, frame)
			})
		}
		s.drawCues(out, frame)
		if s.flash > 0 {
			out.Fill(frame, stageRGB(s.flashColor).Alpha(s.flash), 0)
		}
		if mask.alpha > 0 && s.target.Mask.CoverUI {
			out.Fill(frame, mask.ink(), 0)
		}
		if p.ended {
			elapsed := p.lastFrame.Sub(p.endingAt)
			black := smoothstep(min(1, max(0, float32(elapsed)/float32(stageEndingFade))))
			out.Fill(frame, ui.RGB(0, 0, 0).Alpha(black), 0)
			title := min(1, max(0, float32(elapsed-stageEndingTitleAt)/float32(stageEndingTitleIn)))
			if title > 0 {
				end := stageEndingTitle(p.scriptLanguage)
				stageCentered(out, end, frame, stageFont(p.scriptLanguage, "", frame.H*endFontSize), stageInk.Alpha(.65*title))
			}
		}
		if s.backlogOpen {
			if sx == 1 && sy == 1 {
				s.drawBacklog(out, frame)
			} else {
				out.Transform(ui.Scaling(sx, sy), frame.X, frame.Y, func() {
					s.drawBacklog(out, frame)
				})
			}
		}
	})
	font := interfaceFont(12, 16, 400)
	color := p.palette.speaker
	stageCentered(out, s.musicLabel(), offsetRect(s.musicBox, x, y), font, color)
	stageCentered(out, s.summary, offsetRect(s.issuesBox, x, y), font, color)
	if s.issuesFade.Value > 0 && s.issuesHeight.Value > 0 {
		y := frame.Y + frame.H + stageStatusHeight
		out.Clip(ui.Rect{X: frame.X, Y: y, W: frame.W, H: float32(s.issuesHeight.Value)}, 0, func() {
			detail := newPreviewText(s.shownDetail, font, frame.W, 0, 0)
			paintPreviewText(out, detail, frame.X, y, color.Alpha(float32(s.issuesFade.Value)))
		})
	}
}

func stageRGB(color uint32) ui.Color {
	return ui.RGB(uint8(color>>16), uint8(color>>8), uint8(color))
}

func (s *stageView) drawScene(out *ui.Painter, p *previewPane, frame ui.Rect) {
	camera := s.visuals.camera.value(s.now, mixStageCamera)
	scale := float32(camera.Scale / 100)
	if scale == 0 {
		scale = 1
	}
	x := frame.X + frame.W*float32(camera.X/100)
	y := frame.Y + frame.H*float32(camera.Y/100)
	draw := func() {
		s.drawBackground(out, p, frame)
		if s.cg.current.id == "" || s.cg.progress < 1 {
			for i, layer := range s.layers[1:] {
				for _, sprite := range layer.sprites {
					s.drawSprite(out, p, frame, i+1, sprite, sprite.alpha(s.now))
				}
			}
		}
		s.drawCG(out, p, frame)
		if tint := s.visuals.tint.value(s.now, mixStageOverlay); tint.alpha > 0 {
			out.Fill(frame, tint.ink(), 0)
		}
	}
	if scale == 1 && s.shakeX == 0 && s.shakeY == 0 {
		draw()
		return
	}
	out.Transform(ui.Translation(s.shakeX, s.shakeY), 0, 0, func() {
		out.Transform(ui.Scaling(scale, scale), x, y, draw)
	})
}

func (s *stageView) drawCG(out *ui.Painter, p *previewPane, frame ui.Rect) {
	cg := s.cg
	paint := func(pic stagePicture, alpha float32) {
		if pic.id == "" || alpha <= 0 {
			return
		}
		if alpha == 1 || pic.bitmap == nil {
			out.Fill(frame, stageBlack.Alpha(alpha), 0)
		}
		s.drawSprite(out, p, frame, 0, stageSprite{picture: pic}, alpha)
	}
	if cg.progress >= 1 {
		paint(cg.current, 1)
	} else if stageCurtain(cg.transition) {
		pic := cg.current
		if cg.progress < .5 {
			pic = cg.previous
		}
		paint(pic, 1)
		alpha := smoothstep(2 * min(cg.progress, 1-cg.progress))
		out.Fill(frame, stageCurtainInk(cg.transition).Alpha(alpha), 0)
	} else {
		oldAlpha := 1 - cg.progress
		if cg.current.id != "" {
			oldAlpha = 1
		}
		paint(cg.previous, oldAlpha)
		paint(cg.current, cg.progress)
	}
}

func (s *stageView) drawBackground(out *ui.Painter, p *previewPane, frame ui.Rect) {
	paint := func(out *ui.Painter, frame ui.Rect, layer stageLayer, alpha float32) {
		for _, sprite := range layer.sprites {
			s.drawSprite(out, p, frame, 0, sprite, alpha)
		}
	}
	switch {
	case !s.backgroundAt.IsZero() && s.target.Transition == "fade":
		paint(out, frame, s.outgoing, 1-s.backgroundProgress)
		paint(out, frame, s.layers[0], s.backgroundProgress)
	case !s.backgroundAt.IsZero() && s.target.Transition == "wipe":
		paint(out, frame, s.outgoing, 1)
		if s.backgroundProgress <= 0 {
			return
		}
		// Composite the picture and its matte before masking, so transparent
		// pixels and missing images cover the old background as one layer.
		scale := out.Scale()
		// Keep the same intermediate render target during live resize,
		// mapping the current crop into it and scaling its output.
		ref := s.overlaySize()
		w := max(1, int(math.Round(float64(ref.W*scale))))
		h := max(1, int(math.Round(float64(ref.H*scale))))
		canvasW, canvasH := 0, 0
		if s.wipeCanvas != nil {
			canvasW, canvasH = s.wipeCanvas.Size()
		}
		if canvasW != w || canvasH != h {
			s.wipeCanvas = ui.NewCanvas(w, h)
		}
		s.wipeCanvas.Draw(out, func(canvas *ui.Painter) {
			canvas.Fill(ui.Rect{W: float32(w), H: float32(h)}, stageBlack, 0)
			box := ui.Rect{W: frame.W, H: frame.H}
			canvas.Transform(ui.Scaling(float32(w)/box.W, float32(h)/box.H), 0, 0, func() {
				paint(canvas, box, s.layers[0], 1)
			})
		})
		out.ClipLinearGradient(frame, stageWipeGradient(s.target.From, s.backgroundProgress), func() {
			out.ImageRegion(s.wipeCanvas.Bitmap(), ui.Rect{}, frame, ui.ImageOptions{})
		})
	default:
		paint(out, frame, s.layers[0], 1)
	}
}

func (s *stageView) drawSprite(out *ui.Painter, p *previewPane, frame ui.Rect, i int, sprite stageSprite, alpha float32) {
	now := s.now
	if alpha <= 0 {
		return
	}
	pic := sprite.picture
	rect := frame
	brightness := float32(1)
	if i > 0 {
		aspect := float32(portraitSilhouetteAspect)
		if pic.bitmap != nil {
			w, h := pic.bitmap.Size()
			aspect = float32(w) / float32(h)
		}
		rect = portraitRect(rect, i-1, aspect, sprite.position(now))
		rect.Y += frame.H * sprite.rise * (1 - sprite.progress(now))
		d := s.portraitMotion[i-1]
		if d.scale > 0 && d.scale != 1 {
			rect.X += rect.W * (1 - d.scale) / 2
			rect.Y += rect.H * (1 - d.scale) / 2
			rect.W *= d.scale
			rect.H *= d.scale
		}
		rect.X += d.x
		rect.Y += d.y
		if s.speakerSide != "" && s.speakerSide != stage.SideName(i-1) {
			brightness = .8
		}
	}
	if pic.bitmap != nil {
		var crop ui.Rect
		if i == 0 {
			w, h := pic.bitmap.Size()
			crop, _ = sprite.pan.crop(frame, float32(w), float32(h), now, p.reduced)
		}
		b := uint8(255 * brightness)
		paint := func() {
			out.ImageRegion(pic.bitmap, crop, rect, ui.ImageOptions{Tint: ui.RGB(b, b, b).Alpha(alpha)})
		}
		if pic.flip {
			out.Transform(ui.Scaling(-1, 1), rect.X+rect.W/2, rect.Y, paint)
		} else {
			paint()
		}
		return
	}
	labelBox := rect
	if i > 0 {
		out.Fill(rect, stageInk.Alpha(.14*alpha*brightness), s.pixel(frame.H*placeholderRadius))
		// The dialogue overlaps the feet. Keep the ID above its upper edge.
		labelBox.Y = min(rect.Y+rect.H, frame.Y+frame.H) - frame.H*placeholderLabelInset
		if s.line != nil {
			labelBox.Y = min(labelBox.Y, frame.Y+s.caption.box.Y-frame.H*placeholderLabelInset)
		}
		labelBox.H = frame.H * placeholderLabelHeight
	}
	stageCentered(out, pic.id, labelBox, interfaceFont(frame.H*placeholderFontSize, frame.H*placeholderFontSize*stageLabelLeading, 400), stageInk.Alpha(.30*alpha*brightness))
}
func (s *stageView) drawDialogue(out *ui.Painter, frame ui.Rect) {
	c := s.caption
	alpha := s.visuals.dialogue.value(s.now, stageMix)
	if c.item == nil || alpha <= 0 {
		return
	}
	box := offsetRect(c.box, frame.X, frame.Y)
	out.FillGradient(box, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: stageShade.Alpha(0), At: 0}, {Color: stageShade.Alpha(.78 * alpha), At: .38}, {Color: stageShade.Alpha(.86 * alpha), At: 1},
	}}, 0)
	paintPreviewText(out, c.name, frame.X, frame.Y, stageGold.Alpha(alpha))
	out.Clip(offsetRect(c.bodyClip, frame.X, frame.Y), 0, func() {
		y := frame.Y - c.bodyScroll
		paintPreviewText(out, c.body, frame.X, y, stageInk.Alpha(alpha))
		c.badge.draw(out, frame.X, y, alpha, true)
	})
	if !s.typing {
		paintPreviewText(out, c.secondary, frame.X, frame.Y, stageInk.Alpha(.58*alpha))
	}
}

func (s *stageView) animateOptions(p *previewPane, dt time.Duration) bool {
	x, y := s.overlayPoint(s.hoverX, s.hoverY+s.scroll)
	shown := s.choice != nil && len(s.choice.Options) > 0
	if shown && s.optionsFade.Target == 0 && s.optionsFade.Value == 0 {
		s.optionsOffset.Snap(6)
	}
	moving := stepVisibility(&s.optionsFade, shown, dt, p.reduced)
	target, period := 6., motion.Control
	if shown {
		target, period = 0, motion.Layout
	}
	moving = step(&s.optionsOffset, target, dt, period, false, p.reduced) || moving
	if !shown && s.optionsFade.Value == 0 {
		s.options, s.optionItem, s.optionLimit = nil, nil, 0
		s.optionsScroll.reset()
		return moving
	}
	for i := range s.options {
		b := &s.options[i]
		target := 0.
		if shown && s.over && s.choice.Pending && s.choice.Options[i].CanSelect && !p.waiting && !p.errorBar.active &&
			s.optionView.Contains(x, y) && b.box.Contains(x, y+s.optionScroll-float32(s.optionsOffset.Value)) {
			target = 1
		}
		moving = stepVisibility(&b.hover, target > 0, dt, p.reduced) || moving
	}
	return moving
}

func (s *stageView) drawOptions(out *ui.Painter, frame ui.Rect) {
	if s.optionItem == nil || s.optionsFade.Value == 0 {
		return
	}
	out.Clip(offsetRect(s.optionView, frame.X, frame.Y), 0, func() {
		for i, b := range s.options {
			o := s.optionItem.Options[i]
			rect := offsetRect(b.box, frame.X, frame.Y-s.optionScroll+float32(s.optionsOffset.Value))
			opacity, hover := float32(s.optionsFade.Value), float32(b.hover.Value)
			ink, border := stageInk, ui.RGB(255, 255, 255).Alpha(.12+.10*hover)
			if !s.optionItem.Pending {
				if o.Chosen {
					ink, border = stageGold, stageGold
				} else {
					opacity *= .5
				}
			}
			out.Fill(rect, stageShade.Alpha((.58+.14*hover)*opacity), rect.H/2)
			out.Stroke(rect, border.Alpha(opacity), rect.H/2, 1/s.pixelScale())
			paintPreviewText(out, b.main, rect.X, rect.Y, ink.Alpha(opacity))
			b.badge.draw(out, rect.X, rect.Y, opacity, true)
			paintPreviewText(out, b.secondary, rect.X, rect.Y, ink.Alpha(.58*opacity))
		}
	})
}

func (s *stageView) layoutBacklog(p *previewPane) {
	if !s.backlogOpen {
		return
	}
	ref := s.overlaySize()
	w, h := ref.W, ref.H
	if w <= 0 || h <= 0 {
		s.backlog = stageBacklog{}
		return
	}
	lang := currentInterfaceLanguage()
	b := &s.backlog
	if b.reply == p.lastReply && b.current == p.current && b.width == w && b.height == h && b.scale == s.scale && b.language == lang {
		return
	}
	if b.reply != p.lastReply {
		s.backlogScrollToBottom = true
	}
	panelW := s.pixel(max(1, min(w-24, w*.78)))
	panelH := s.pixel(max(1, min(h-24, h*.82)))
	panel := ui.Rect{X: s.pixel((w - panelW) / 2), Y: s.pixel((h - panelH) / 2), W: panelW, H: panelH}
	padX := s.pixel(max(14, panelW*.05))
	padY := s.pixel(max(10, panelH*.04))
	headerSize := max(13/s.pixelScale(), h*.028)
	headerFont := interfaceFont(headerSize, headerSize*1.35, 500)
	header := previewSingleLine(tr("stageBacklog"), headerFont, max(1, panelW-2*padX), panel.X+padX, panel.Y+padY)
	headerBottom := panel.Y + padY + header.box.H + s.pixel(max(8, h*.018))
	content := ui.Rect{
		X: panel.X + padX,
		Y: headerBottom + s.pixel(padY*.6),
		W: max(1, panelW-2*padX),
		H: max(1, panel.Y+panel.H-headerBottom-s.pixel(padY*1.6)),
	}
	*b = stageBacklog{
		reply:    p.lastReply,
		current:  p.current,
		width:    w,
		height:   h,
		scale:    s.scale,
		language: lang,
		panel:    panel,
		header:   header,
		content:  content,
	}
	bodySize := max(dialogueMinFont/s.pixelScale(), h*.030)
	speakerSize := max(11/s.pixelScale(), h*.024)
	secondarySize := max(11/s.pixelScale(), h*.023)
	gap := s.pixel(max(10, h*.024))
	choicePadX := s.pixel(max(10, bodySize*.75))
	choicePadY := s.pixel(max(6, bodySize*.4))
	choiceIndent := s.pixel(max(14, bodySize*.9))

	y := float32(0)
	if p.lastReply != nil && p.current >= 0 && len(p.lastReply.Items) > 0 {
		end := min(p.current+1, len(p.lastReply.Items))
		for i := range end {
			item := &p.lastReply.Items[i]
			switch item.Kind {
			case "line":
				if len(b.entries) > 0 {
					y += gap
				}
				entry := stageBacklogEntry{text: item.Text, y: y}
				entryY := float32(0)
				if name, speakerLang := p.stageSpeakerName(item); name != "" {
					entry.speaker = name
					font := s.fonts.speakerFont(speakerLang, "", speakerSize)
					entry.name = fitPreviewLine(s.speakerText, name, font, content.W, 0, 0)
					entryY += entry.name.box.H + s.pixel(max(2, h*.005))
				}
				font := s.fonts.contentFont(item.ActualLocale, "", bodySize)
				font.LineHeight = dialogueLeading
				entry.body = newPreviewProse(item.Text, font, content.W, 0, entryY)
				entryY += entry.body.box.H
				if item.SecondaryText != nil && *item.SecondaryText != "" {
					entry.secondaryText = *item.SecondaryText
					secFont := s.fonts.contentFont(item.SecondaryLocale, p.activeSecondaryLocale(), secondarySize)
					secFont.LineHeight = translationLeading
					entryY += s.pixel(max(2, h*.006))
					entry.secondary = newPreviewProse(*item.SecondaryText, secFont, content.W, 0, entryY)
					entryY += entry.secondary.box.H
				}
				entry.height = entryY
				y += entry.height
				b.entries = append(b.entries, entry)
			case "choice":
				for _, opt := range item.Options {
					if !opt.Chosen {
						continue
					}
					if len(b.entries) > 0 {
						y += gap
					}
					entry := stageBacklogEntry{choice: true, text: opt.Text, y: y}
					textW := max(1, content.W-choicePadX*2-choiceIndent)
					entryY := choicePadY
					font := s.fonts.contentFont(opt.ActualLocale, "", bodySize)
					font.LineHeight = dialogueLeading
					entry.body = newPreviewProse(opt.Text, font, textW, choicePadX+choiceIndent, entryY)
					entryY += entry.body.box.H
					if opt.SecondaryText != nil && *opt.SecondaryText != "" {
						entry.secondaryText = *opt.SecondaryText
						secFont := s.fonts.contentFont(opt.SecondaryLocale, p.activeSecondaryLocale(), secondarySize)
						secFont.LineHeight = translationLeading
						entryY += s.pixel(max(2, h*.005))
						entry.secondary = newPreviewProse(*opt.SecondaryText, secFont, textW, choicePadX+choiceIndent, entryY)
						entryY += entry.secondary.box.H
					}
					entry.height = entryY + choicePadY
					y += entry.height
					b.entries = append(b.entries, entry)
				}
			}
		}
	}
	if len(b.entries) == 0 {
		b.empty = previewSingleLine(tr("stageBacklogEmpty"), interfaceFont(bodySize, bodySize*1.4, 400), content.W, 0, 0)
	}
	b.contentH = y
	b.limit = max(0, y-content.H)
}

func (s *stageView) drawBacklog(out *ui.Painter, frame ui.Rect) {
	b := &s.backlog
	if b.panel.W <= 0 || b.panel.H <= 0 {
		return
	}
	out.Fill(ui.Rect{X: frame.X, Y: frame.Y, W: b.width, H: b.height}, stageShade.Alpha(.72), 0)
	panel := offsetRect(b.panel, frame.X, frame.Y)
	radius := s.pixel(10)
	out.Fill(panel, stageBlack.Alpha(.94), radius)
	out.Stroke(panel, stageInk.Alpha(.14), radius, 1/s.pixelScale())
	paintPreviewText(out, b.header, frame.X, frame.Y, stageInk.Alpha(.92))
	dividerY := frame.Y + b.content.Y - s.pixel(max(4, b.height*.01))
	out.Fill(ui.Rect{X: panel.X + s.pixel(12), Y: dividerY, W: max(0, panel.W-s.pixel(24)), H: 1 / s.pixelScale()}, stageInk.Alpha(.10), 0)

	clip := offsetRect(b.content, frame.X, frame.Y)
	out.Clip(clip, 0, func() {
		if len(b.entries) == 0 {
			x := clip.X + (clip.W-b.empty.box.W)/2
			y := clip.Y + (clip.H-b.empty.box.H)/2
			paintPreviewText(out, b.empty, x, y, stageInk.Alpha(.52))
			return
		}
		originY := clip.Y - s.backlogScrollY
		for i := range b.entries {
			entry := &b.entries[i]
			ey := originY + entry.y
			if ey+entry.height < clip.Y || ey > clip.Y+clip.H {
				continue
			}
			if entry.choice {
				pill := ui.Rect{X: clip.X, Y: ey, W: clip.W, H: entry.height}
				out.Fill(pill, stageGold.Alpha(.10), s.pixel(6))
				out.Stroke(pill, stageGold.Alpha(.24), s.pixel(6), 1/s.pixelScale())
				dot := s.pixel(max(4, b.height*.009))
				dotX := clip.X + entry.body.box.X - s.pixel(max(10, b.height*.02))
				dotY := ey + entry.body.box.Y + min(entry.body.box.H, s.pixel(b.height*.04))/2 - dot/2
				out.Fill(ui.Rect{X: dotX, Y: dotY, W: dot, H: dot}, stageGold, dot/2)
				paintPreviewText(out, entry.body, clip.X, ey, stageGold)
				paintPreviewText(out, entry.secondary, clip.X, ey, stageGold.Alpha(.68))
				continue
			}
			paintPreviewText(out, entry.name, clip.X, ey, stageGold)
			paintPreviewText(out, entry.body, clip.X, ey, stageInk)
			paintPreviewText(out, entry.secondary, clip.X, ey, stageInk.Alpha(.58))
		}
	})
	if b.limit > 0 && b.contentH > 0 {
		trackH := clip.H
		thumbH := max(s.pixel(24), trackH*(clip.H/b.contentH))
		progress := min(1, max(0, s.backlogScrollY/b.limit))
		thumbY := clip.Y + progress*(trackH-thumbH)
		thumbW := s.pixel(3)
		thumbX := panel.X + panel.W - s.pixel(7)
		out.Fill(ui.Rect{X: thumbX, Y: thumbY, W: thumbW, H: thumbH}, stageInk.Alpha(.28), thumbW/2)
	}
}
