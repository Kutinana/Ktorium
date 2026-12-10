package main

import (
	"bytes"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/stage"
)

type stageManifest struct {
	path   string
	raw    []byte
	next   time.Time
	editor *ktory.Editor
}

func (a *lab) refreshStageManifest(now time.Time) {
	path := a.projectContext().tagManifestPath()
	m := &a.stageManifest
	if path == m.path && m.editor == a.doc.Editor && (path == "" || now.Before(m.next)) {
		return
	}
	file := readTagCatalog(path)
	changed := path != m.path || m.editor != a.doc.Editor || !bytes.Equal(file.raw, m.raw)
	*m = stageManifest{path, file.raw, now.Add(stagePoll), a.doc.Editor}
	if changed {
		a.preview.stageCatalog = file.catalog.stageCatalog()
		bare := make(map[string]bool)
		for _, tag := range a.preview.stageCatalog.Tags() {
			bare[strings.ToLower(tag.Name)] = tag.AllowsBare()
		}
		a.doc.Editor.SetStageBareTags(bare)
		a.preview.stageReply = nil
		if s := a.preview.stage; s != nil {
			s.settingsChanged = true
		}
	}
}

func (s *stageView) updateCues(c *ui.Context, p *previewPane) bool {
	if p.settings != nil && !p.settings.ShowStageCues {
		s.cues, s.cueAlpha = stage.CueState{}, 0
		return false
	}
	if p.waiting && (p.request.TargetLine != p.appliedRequest.TargetLine || p.request.ExtraSteps != p.appliedRequest.ExtraSteps) {
		s.cueAlpha = 0
		return false
	}
	s.cues.Set(s.target.CueBeat, s.target.Cues, p.active, s.now)
	alpha, moving, delay := s.cues.Presentation(s.now, p.reduced)
	s.cueAlpha = alpha
	if delay > 0 {
		c.After(delay)
	}
	return moving
}

func (s *stageView) cueDetails() string {
	if !s.cues.Expanded || s.cueAlpha <= 0 {
		return ""
	}
	var detail strings.Builder
	for _, cue := range s.cues.Items {
		if detail.Len() != 0 {
			detail.WriteByte('\n')
		}
		detail.WriteString(cue.Label())
		if cue.Class == stage.Undeclared {
			detail.WriteString(" · " + tr("stageCueUndeclared"))
		}
	}
	return detail.String()
}

func (s *stageView) drawCues(out *ui.Painter, frame ui.Rect) {
	s.cueMore = ui.Rect{}
	alpha := s.cueAlpha
	if alpha <= 0 || frame.W < 90 {
		return
	}
	font := interfaceFont(11, 16, 500)
	ink := ui.RGB(244, 239, 231)
	x, y, limit := frame.X+12, frame.Y+12, frame.W*.55
	draw := func(label, suffix string, mark stage.TagClass, showMark bool) ui.Rect {
		badge := ui.RGB(141, 180, 226)
		border := ui.RGB(255, 255, 255).Alpha(.14)
		left := float32(10)
		if showMark {
			left = 22
		}
		if mark == stage.Undeclared {
			badge = ui.RGB(240, 160, 80)
			border = badge.Alpha(.45)
		}
		end := newPreviewText(suffix, font, 0, 0, 0)
		available := max(0, limit-left-8-end.box.W)
		part := newPreviewText(label, font, 0, 0, 0)
		if part.box.W > available {
			part = newPreviewText("…", font, 0, 0, 0)
			for lo, hi := 0, utf8.RuneCountInString(label); lo < hi; {
				mid := (lo + hi + 1) / 2
				cut := 0
				for range mid {
					_, size := utf8.DecodeRuneInString(label[cut:])
					cut += size
				}
				probe := newPreviewText(label[:cut]+"…", font, 0, 0, 0)
				if probe.box.W <= available {
					lo, part = mid, probe
				} else {
					hi = mid - 1
				}
			}
		}
		box := ui.Rect{X: x, Y: y, W: min(limit, left+part.box.W+end.box.W+8), H: 24}
		out.Fill(box, ui.RGB(11, 10, 9).Alpha(.72*alpha), 12)
		out.Stroke(box, border.Alpha(alpha), 12, 1)
		out.Clip(box, 12, func() {
			if mark == stage.Undeclared {
				out.Stroke(ui.Rect{X: x + 7.5, Y: y + 8.5, W: 7, H: 7}, badge.Alpha(alpha), 3.5, 1.5)
			} else if showMark {
				out.Fill(ui.Rect{X: x + 8, Y: y + 9, W: 6, H: 6}, badge.Alpha(alpha), 3)
			}
			paintPreviewText(out, part, x+left, y+4, ink.Alpha(alpha))
			if suffix != "" {
				paintPreviewText(out, end, x+max(left, min(left+part.box.W, box.W-end.box.W-6)), y+4, badge.Alpha(alpha))
			}
		})
		y += 30
		return box
	}
	items, more := s.cues.Folded()
	for _, cue := range items {
		suffix := ""
		if cue.Class == stage.Undeclared {
			suffix = " · " + tr("stageCueUndeclared")
		}
		draw(cue.Label(), suffix, cue.Class, true)
	}
	if more > 0 {
		box := draw("+"+strconv.Itoa(more), "", stage.Standard, false)
		s.cueMore = offsetRect(box, s.frame.X-frame.X, s.frame.Y-frame.Y)
	}
}
