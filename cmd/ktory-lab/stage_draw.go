package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

var (
	stageBlack = ui.Hex("#0E0D0C")
	stageBox   = ui.Hex("#12110F")
	stageInk   = ui.Hex("#F3EEE6")
	stageGold  = ui.Hex("#E9C98B")
)

type stageCaption struct {
	item                  *coreItem
	width, height, size   float32
	visible               int
	box, plate            ui.Rect
	body, name, secondary previewText
	badge                 previewBadge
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
	return styled(scriptFont(actual), size, size*1.35, 400)
}
func (s *stageView) layoutCaption(p *previewPane) {
	w, h := s.frame.W, s.frame.H
	c := &s.caption
	if s.line == nil {
		*c = stageCaption{}
		return
	}
	item := s.line
	if c.item != item || c.width != w || c.height != h {
		*c = stageCaption{item: item, width: w, height: h, visible: -1, size: h * 17 / 360,
			box: ui.Rect{X: w * .03, Y: h * .71, W: w * .94, H: h * .26}}
		width := c.box.W - w*.04
		if item.SecondaryText != nil {
			c.secondary = newPreviewProse(*item.SecondaryText, stageFont(item.SecondaryLocale, p.activeSecondaryLocale(), c.size*.82), width, 0, 0)
		}
		s.dialogueScroll = 0
		if item.SpeakerName != nil && *item.SpeakerName != "" {
			c.name = previewSingleLine(*item.SpeakerName, stageFont(item.ActualLocale, p.locale, c.size*.85), width, 0, 0)
			c.plate = ui.Rect{X: c.box.X + w*.017, Y: c.box.Y - c.name.box.H*.65, W: c.name.box.W + w*.028, H: c.name.box.H * 1.15}
			c.name.box.X, c.name.box.Y = c.plate.X+w*.014, c.plate.Y+c.name.box.H*.075
		}
	}
	if c.visible == s.visible {
		return
	}
	c.visible = s.visible
	width := c.box.W - w*.04
	c.body, c.badge = previewTextWithBadge(string(s.runes[:s.visible]), stageFont(item.ActualLocale, p.locale, c.size), width,
		c.box.X+w*.02, c.box.Y+h*.024, c.size/17, !s.typing && untranslatedLocale(item.ActualLocale, item.RequestedLocale))
	c.secondary.box.X, c.secondary.box.Y = c.body.box.X, c.body.box.Y+c.body.box.H
	s.dialogueLimit = max(0, c.secondary.box.Y+c.secondary.box.H-(c.box.Y+c.box.H-h*.014))
	if s.typing {
		s.dialogueScroll = max(0, c.body.box.Y+c.body.box.H-(c.box.Y+c.box.H-h*.014))
	}
	s.dialogueScroll = min(s.dialogueScroll, s.dialogueLimit)
}

func (s *stageView) layoutOptions(p *previewPane) {
	w, h := s.frame.W, s.frame.H
	area := ui.Rect{X: w * .22, Y: h * .035, W: w * .56, H: h * .62}
	if area == s.optionView && s.optionItem == s.choice {
		return
	}
	s.optionItem, s.optionView = s.choice, area
	s.options, s.optionLimit = nil, 0
	if s.choice == nil {
		return
	}
	y, gap, size := float32(0), h*.014, h*16/360
	for _, o := range s.choice.Options {
		width := max(1, area.W-w*.04)
		var b stageButton
		b.main, b.badge = previewTextWithBadge(o.Text, stageFont(o.ActualLocale, p.locale, size), width, w*.02, h*.012, size/17, untranslatedLocale(o.ActualLocale, o.RequestedLocale))
		if o.SecondaryText != nil {
			b.secondary = newPreviewProse(*o.SecondaryText, stageFont(o.SecondaryLocale, p.activeSecondaryLocale(), size*.82), width, w*.02, b.main.box.Y+b.main.box.H)
		}
		b.box = ui.Rect{X: area.X, Y: y, W: area.W, H: b.main.box.H + b.secondary.box.H + h*.024}
		y += b.box.H + gap
		s.options = append(s.options, b)
	}
	total := y - gap
	offset := area.Y + max(0, (area.H-total)/2)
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
	s.muteBox = ui.Rect{X: frame.X, Y: y, W: 44, H: 28}
	s.settingsBox = ui.Rect{X: frame.X + frame.W - 60, Y: y, W: 60, H: 28}
	music := s.musicLabel()
	musicW := float32(0)
	if music != "" {
		musicW = min(frame.W*.26, newPreviewText(music, font, 0, 0, 0).box.W+8)
	}
	start := s.muteBox.X + s.muteBox.W + musicW
	s.issuesBox = ui.Rect{X: start, Y: y, W: max(0, s.settingsBox.X-start), H: 28}
	bottom := y + 28
	if s.expanded && s.detail != "" {
		bottom += newPreviewText(s.detail, font, frame.W, 0, 0).box.H + 8
	}
	s.scrollLimit = max(0, bottom-p.historyBottom)
	s.scroll = min(s.scroll, s.scrollLimit)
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
	out.Clip(frame, 8, func() {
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
			stageCentered(out, end, frame, stageFont(p.locale, "", frame.H*.057), stageInk.Alpha(.65))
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
	musicBox := ui.Rect{X: s.muteBox.X + s.muteBox.W, Y: s.muteBox.Y, H: 28}
	musicBox.W = s.issuesBox.X - musicBox.X
	stageCentered(out, music, offsetRect(musicBox, x, y), font, color)
	stageCentered(out, s.summary, offsetRect(s.issuesBox, x, y), font, color)
	stageCentered(out, "舞台设置", offsetRect(s.settingsBox, x, y), font, color)
	if s.expanded {
		detail := newPreviewText(s.detail, font, frame.W, 0, 0)
		paintPreviewText(out, detail, frame.X, frame.Y+frame.H+28, color)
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
		rect.H = frame.H * .95
		rect.W = rect.H * .4
		if pic.bitmap != nil {
			w, h := pic.bitmap.Size()
			rect.W = rect.H * float32(w) / float32(h)
		}
		rect.X += frame.W*float32(i)/4 - rect.W/2
		rect.Y += frame.H - rect.H + sprite.rise*(1-sprite.progress(now))
		if s.target.SpeakerSide != "" && s.target.SpeakerSide != stageSides[i-1] {
			brightness = .8
		}
	}
	if pic.bitmap != nil {
		var crop ui.Rect
		if i == 0 {
			w, h := pic.bitmap.Size()
			k := max(frame.W/float32(w), frame.H/float32(h))
			crop.W, crop.H = frame.W/k, frame.H/k
			crop.X, crop.Y = (float32(w)-crop.W)/2, (float32(h)-crop.H)/2
		}
		b := uint8(255 * brightness)
		out.ImageRegion(pic.bitmap, crop, rect, ui.ImageOptions{Tint: ui.RGB(b, b, b).Alpha(alpha)})
		return
	}
	labelBox := rect
	if i > 0 {
		out.Fill(rect, stageInk.Alpha(.14*alpha*brightness), min(24, rect.W*.18))
		// The dialogue overlaps the feet. Keep the ID above its upper edge.
		labelBox.Y = rect.Y + rect.H - 26
		if s.line != nil {
			labelBox.Y = min(labelBox.Y, frame.Y+s.caption.box.Y-26)
		}
		labelBox.H = 24
	}
	stageCentered(out, pic.id, labelBox, interfaceFont(12, 16, 400), stageInk.Alpha(.30*alpha*brightness))
}
func (s *stageView) drawDialogue(out *ui.Painter, frame ui.Rect) {
	c := s.caption
	if c.item == nil {
		return
	}
	box := offsetRect(c.box, frame.X, frame.Y)
	out.Fill(box, stageBox.Alpha(.78), 10)
	if c.name.layout != nil {
		out.Fill(offsetRect(c.plate, frame.X, frame.Y), stageBox.Alpha(.78), 4)
		paintPreviewText(out, c.name, frame.X, frame.Y, stageGold)
	}
	bodyBox := ui.Rect{X: box.X, Y: frame.Y + c.body.box.Y, W: box.W, H: box.Y + box.H - (frame.Y + c.body.box.Y)}
	out.Clip(bodyBox, 0, func() {
		y := frame.Y - s.dialogueScroll
		paintPreviewText(out, c.body, frame.X, y, stageInk)
		c.badge.draw(out, frame.X, y, 1, true)
		paintPreviewText(out, c.secondary, frame.X, y, stageInk.Alpha(.6))
	})
}

func (s *stageView) drawOptions(out *ui.Painter, p *previewPane, frame ui.Rect) {
	out.Clip(offsetRect(s.optionView, frame.X, frame.Y), 0, func() {
		for i, b := range s.options {
			o := s.choice.Options[i]
			rect := offsetRect(b.box, frame.X, frame.Y-s.optionScroll)
			opacity, fill := float32(1), stageBox
			if !o.Chosen && !s.choice.Pending {
				opacity = .55
			}
			if s.over && o.CanSelect && s.choice.Pending && !p.waiting && !p.errorBar.active &&
				b.box.Contains(s.hoverX-s.frame.X, s.hoverY-s.frame.Y+s.scroll+s.optionScroll) {
				opacity = 1
				fill = stageBox.Mix(stageInk, .12)
			}
			out.Fill(rect, fill.Alpha(.72*opacity), 6)
			if o.Chosen {
				out.Stroke(rect, stageGold, 6, 1)
			}
			paintPreviewText(out, b.main, rect.X, rect.Y, stageInk.Alpha(opacity))
			b.badge.draw(out, rect.X, rect.Y, opacity, true)
			paintPreviewText(out, b.secondary, rect.X, rect.Y, stageInk.Alpha(.6*opacity))
		}
	})
}
