package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

var (
	stageBlack = ui.Hex("#0E0D0C")
	stageInk   = ui.Hex("#F3EEE6")
	stageGold  = ui.Hex("#E9C98B")
)

type stageCaption struct {
	item                       *coreItem
	width, height, size, scale float32
	visible                    int
	box, plate                 ui.Rect
	body, name, secondary      previewText
	badge                      previewBadge
}
type stageButton struct {
	box             ui.Rect
	main, secondary previewText
	badge           previewBadge
}

func stageFont(actual, fallback string, size float32) ui.Font {
	if actual == "" {
		actual = fallback
	}
	return styled(scriptFont(actual), size, size*stageLabelLeading, 400)
}
func (s *stageView) layoutCaption(p *previewPane) {
	w, h := s.frame.W, s.frame.H
	c := &s.caption
	item := s.line
	if item == nil {
		*c = stageCaption{}
		return
	}
	inset := s.pixel(h * dialogueInsetX)
	if c.item != item || c.width != w || c.height != h || c.scale != s.scale {
		*c = stageCaption{item: item, width: w, height: h, scale: s.scale, visible: -1, size: max(dialogueMinFont/s.pixelScale(), h*dialogueFontSize), box: s.dialogueRect()}
		width := max(1, c.box.W-2*inset)
		if item.SecondaryText != nil {
			font := stageFont(item.SecondaryLocale, p.activeSecondaryLocale(), c.size*translationScale)
			font.LineHeight = translationLeading
			c.secondary = newPreviewText(*item.SecondaryText, font, width, 0, 0)
		}
		if item.SpeakerName != nil && *item.SpeakerName != "" {
			font := stageFont(item.ActualLocale, p.locale, h*plateFontSize)
			font.Weight = 500
			pad, height := s.pixel(h*platePadding), s.pixel(h*plateHeight)
			// Reserve the tracked width when truncating long names.
			shape := func(value string, _ ui.Font, _, x, y float32) previewText {
				span := ui.Span{Text: value, LetterSpacing: font.Size * plateTrackingEm}
				return positionPreviewText(ui.ShapeRichText([]ui.Span{span}, font, 0), x, y)
			}
			c.name = fitPreviewLine(shape, *item.SpeakerName, font, max(1, width-2*pad), 0, 0)
			c.plate = ui.Rect{X: c.box.X + inset, Y: c.box.Y - height/2, W: c.name.box.W + 2*pad, H: height}
			c.name.box.X, c.name.box.Y = c.plate.X+pad, c.plate.Y+(height-c.name.box.H)/2
		}
	}
	if c.visible == s.visible {
		return
	}
	c.visible = s.visible
	font := stageFont(item.ActualLocale, p.locale, c.size)
	font.LineHeight = dialogueLeading
	c.body, c.badge = layoutTextWithBadge(newPreviewText, string(s.runes[:s.visible]), font, max(1, c.box.W-2*inset),
		c.box.X+inset, c.box.Y+s.pixel(h*dialogueInsetTop), c.size/17, !s.typing && untranslatedLocale(item.ActualLocale, item.RequestedLocale))
	bottom := c.body.box.Y + c.body.box.H
	if !s.typing && c.secondary.layout != nil {
		c.secondary.box.X, c.secondary.box.Y = c.body.box.X, bottom+s.pixel(h*translationGap)
		bottom = c.secondary.box.Y + c.secondary.box.H
	}
	s.dialogueLimit = max(0, bottom-(c.box.Y+c.box.H))
	s.dialogueScroll = s.dialogueLimit
}

func (s *stageView) layoutOptions(p *previewPane) {
	w, h := s.frame.W, s.frame.H
	width := s.pixel(w * optionWidthW)
	area := ui.Rect{X: (w - width) / 2, W: width, H: s.dialogueRect().Y}
	if area == s.optionView && s.optionItem == s.choice && s.optionScale == s.scale {
		return
	}
	s.optionItem, s.optionView, s.optionScale = s.choice, area, s.scale
	s.options, s.optionLimit = nil, 0
	if s.choice == nil {
		return
	}
	y, gap, size := float32(0), s.pixel(h*optionGap), h*optionFontSize
	textWidth := max(1, width-2*s.pixel(h*platePadding))
	for _, o := range s.choice.Options {
		var b stageButton
		b.main, b.badge = layoutTextWithBadge(previewSingleLine, o.Text, stageFont(o.ActualLocale, p.locale, size), textWidth, 0, 0, size/17, untranslatedLocale(o.ActualLocale, o.RequestedLocale))
		if o.SecondaryText != nil {
			b.secondary = previewSingleLine(*o.SecondaryText, stageFont(o.SecondaryLocale, p.activeSecondaryLocale(), size*translationScale), textWidth, 0, 0)
		}
		b.box = ui.Rect{X: area.X, Y: y, W: width, H: s.pixel(h*optionHeight) + b.secondary.box.H}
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
	s.optionScroll = min(s.optionScroll, s.optionLimit)
}

func (s *stageView) musicLabel() string {
	if s.audio.voice.player == nil || !s.audio.voice.player.Playing() {
		return ""
	}
	id := s.target.Music.Track
	return "♪ " + strings.TrimSuffix(id, filepath.Ext(id))
}

func (s *stageView) layout(p *previewPane) {
	s.layoutCaption(p)
	s.layoutOptions(p)
	frame := s.frame
	font := interfaceFont(12, 16, 400)
	y := frame.Y + frame.H
	s.muteBox = ui.Rect{X: frame.X, Y: y, W: 44, H: stageStatusHeight}
	s.settingsBox = ui.Rect{X: frame.X + frame.W - 60, Y: y, W: 60, H: stageStatusHeight}
	music := s.musicLabel()
	musicW := float32(0)
	if music != "" {
		musicW = min(frame.W*.26, newPreviewText(music, font, 0, 0, 0).box.W+8)
	}
	start := s.muteBox.X + s.muteBox.W + musicW
	s.issuesBox = ui.Rect{X: start, Y: y, W: max(0, s.settingsBox.X-start), H: stageStatusHeight}
	bottom := y + stageStatusHeight
	if s.expanded && s.detail != "" {
		bottom += newPreviewText(s.detail, font, frame.W, 0, 0).box.H + 8
	}
	s.panelBox = ui.Rect{}
	if s.panelOpen {
		// In a short window the outer stage can still scroll far enough to
		// reach the panel. Normally only the panel contents scroll.
		s.panelBox = ui.Rect{X: frame.X, Y: bottom, W: frame.W, H: max(150, p.historyBottom-bottom)}
		bottom += s.panelBox.H
	}
	s.scrollLimit = max(0, bottom-p.historyBottom)
	s.scroll = min(s.scroll, s.scrollLimit)
	if s.revealPanel {
		s.scroll = s.scrollLimit
		s.revealPanel = false
	}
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
		for i, layer := range s.layers {
			for _, sprite := range layer.sprites {
				s.drawSprite(out, p, frame, i, sprite)
			}
		}
		s.drawDialogue(out, frame)
		s.drawOptions(out, p, frame)
		if p.ended {
			end := "— 完 —"
			switch strings.ToLower(strings.Split(p.locale, "-")[0]) {
			case "ja":
				end = "— 終 —"
			case "en":
				end = "— The End —"
			}
			stageCentered(out, end, frame, stageFont(p.locale, "", frame.H*endFontSize), stageInk.Alpha(.65))
		}
		if s.flash > 0 {
			out.Fill(frame, ui.RGB(255, 255, 255).Alpha(s.flash), 0)
		}
	})
	font := interfaceFont(12, 16, 400)
	color := p.palette.speaker
	mute := "静音"
	if s.muted {
		mute = "已静音"
	}
	stageCentered(out, mute, offsetRect(s.muteBox, x, y), font, color)
	music := s.musicLabel()
	musicBox := ui.Rect{X: s.muteBox.X + s.muteBox.W, Y: s.muteBox.Y, H: stageStatusHeight}
	musicBox.W = s.issuesBox.X - musicBox.X
	stageCentered(out, music, offsetRect(musicBox, x, y), font, color)
	stageCentered(out, s.summary, offsetRect(s.issuesBox, x, y), font, color)
	stageCentered(out, "舞台设置", offsetRect(s.settingsBox, x, y), font, color)
	if s.expanded {
		detail := newPreviewText(s.detail, font, frame.W, 0, 0)
		paintPreviewText(out, detail, frame.X, frame.Y+frame.H+stageStatusHeight, color)
	}
}

func (s *stageView) drawSprite(out *ui.Painter, p *previewPane, frame ui.Rect, i int, sprite stageSprite) {
	now := p.lastFrame
	alpha := sprite.alpha(now)
	if alpha <= 0 {
		return
	}
	pic := sprite.picture
	rect := offsetRect(frame, s.shakeX, s.shakeY)
	brightness := float32(1)
	if i > 0 {
		aspect := float32(portraitSilhouetteAspect)
		if pic.bitmap != nil {
			w, h := pic.bitmap.Size()
			aspect = float32(w) / float32(h)
		}
		rect = portraitRect(rect, i-1, pic.id, aspect, s.cfg)
		rect.Y += frame.H * sprite.rise * (1 - sprite.progress(now))
		if s.target.SpeakerSide != "" && s.target.SpeakerSide != stageSides[i-1] {
			brightness = .8
		}
	}
	if pic.bitmap != nil {
		var crop ui.Rect
		if i == 0 {
			w, h := pic.bitmap.Size()
			crop, _ = backgroundCrop(frame, float32(w), float32(h), s.cfg.pan, now.Sub(sprite.entered), p.reduced)
		}
		b := uint8(255 * brightness)
		out.ImageRegion(pic.bitmap, crop, rect, ui.ImageOptions{Tint: ui.RGB(b, b, b).Alpha(alpha)})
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
	if c.item == nil {
		return
	}
	box := offsetRect(c.box, frame.X, frame.Y)
	outline := ui.RGB(255, 255, 255).Alpha(.07)
	out.Fill(box, stageBlack.Alpha(.74), s.pixel(frame.H*dialogueRadius))
	out.Stroke(box, outline, s.pixel(frame.H*dialogueRadius), 1/s.pixelScale())
	if c.name.layout != nil {
		plate := offsetRect(c.plate, frame.X, frame.Y)
		out.Fill(plate, stageBlack.Alpha(.86), s.pixel(frame.H*plateRadius))
		out.Stroke(plate, outline, s.pixel(frame.H*plateRadius), 1/s.pixelScale())
		paintPreviewText(out, c.name, frame.X, frame.Y, stageGold)
	}
	bodyBox := ui.Rect{X: box.X, Y: frame.Y + c.body.box.Y, W: box.W, H: box.Y + box.H - (frame.Y + c.body.box.Y)}
	out.Clip(bodyBox, 0, func() {
		y := frame.Y - s.dialogueScroll
		paintPreviewText(out, c.body, frame.X, y, stageInk)
		c.badge.draw(out, frame.X, y, 1, true)
		if !s.typing {
			paintPreviewText(out, c.secondary, frame.X, y, stageInk.Alpha(.6))
		}
	})
}

func (s *stageView) drawOptions(out *ui.Painter, p *previewPane, frame ui.Rect) {
	out.Clip(offsetRect(s.optionView, frame.X, frame.Y), 0, func() {
		for i, b := range s.options {
			o := s.choice.Options[i]
			rect := offsetRect(b.box, frame.X, frame.Y-s.optionScroll)
			opacity, fill := float32(1), stageBlack
			if !o.Chosen && !s.choice.Pending {
				opacity = .55
			}
			if s.over && o.CanSelect && s.choice.Pending && !p.waiting && !p.errorBar.active &&
				b.box.Contains(s.hoverX-s.frame.X, s.hoverY-s.frame.Y+s.scroll+s.optionScroll) {
				opacity = 1
				fill = stageBlack.Mix(stageInk, .12)
			}
			out.Fill(rect, fill.Alpha(.72*opacity), s.pixel(frame.H*optionRadius))
			if o.Chosen {
				out.Stroke(rect, stageGold, s.pixel(frame.H*optionRadius), 1/s.pixelScale())
			}
			paintPreviewText(out, b.main, rect.X, rect.Y, stageInk.Alpha(opacity))
			b.badge.draw(out, rect.X, rect.Y, opacity, true)
			paintPreviewText(out, b.secondary, rect.X, rect.Y, stageInk.Alpha(.6*opacity))
		}
	})
}
