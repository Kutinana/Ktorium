package main

import (
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

const previewEditDelay = 250 * time.Millisecond

type previewSession struct {
	client   *coreClient
	started  bool
	observed bool
	base     coreRequest
	replay   *coreRequest
	lineID   int
	anchor   previewAnchor
	due      time.Time
	editing  bool

	locale, secondaryLocale string
	choicePath              []int
	extraSteps              int
}

type previewAnchor struct {
	cursor               ktory.Position
	line, depth, section int
}

func previewAnchorAt(e *ktory.Editor) previewAnchor {
	block, _ := e.CursorBlock()
	return previewAnchor{e.Cursor, block.LineIndex, block.Depth, block.Line.SectionStart}
}

func (a *lab) syncPreview(c *ui.Context, visible bool) {
	s := &a.previewSession
	if !visible {
		return
	}
	if !s.started {
		s.started = true
		if executable, err := os.Executable(); err == nil {
			if host := findCoreHost(executable); host != "" {
				s.client = startCoreClient(coreProcess(host), c.Services().Invalidate)
			}
		}
	}

	e := a.doc.Editor
	anchor := previewAnchorAt(e)
	if !s.observed || e.Text != s.base.Text || anchor != s.anchor {
		next := coreRequestAt(e)
		edited := s.observed && s.base.Text != next.Text
		targetChanged := !samePreviewTarget(s.base, next)
		moved := targetChanged && (!edited || e.Cursor.Block != s.anchor.cursor.Block)
		continued := s.replay != nil || s.extraSteps != 0 || len(s.choicePath) != 0
		s.base, s.anchor = next, anchor
		s.replay = nil
		s.choicePath, s.extraSteps = nil, 0
		switch {
		case !s.observed || moved:
			s.due = c.Now()
		case edited:
			s.due = c.Now().Add(previewEditDelay)
			if s.client != nil {
				s.client.invalidate()
				a.preview.waiting = true
				s.editing = true
			}
		case continued:
			s.due = c.Now()
		}
		s.observed = true
	}
	if !s.due.IsZero() {
		if wait := s.due.Sub(c.Now()); wait > 0 && s.client != nil {
			c.After(wait)
		} else {
			a.submitPreview()
		}
	}
	if s.client != nil {
		if reply, ok := s.client.poll(); ok {
			a.preview.apply(reply)
			if reply.OK {
				s.lineID = 0
				if item, ok := a.preview.currentItem(); ok {
					s.lineID = e.SourceLineID(previewItemLine(item) - 1)
				}
			}
		}
	}
}

func samePreviewTarget(a, b coreRequest) bool {
	return sameOptionalString(a.EntryBlock, b.EntryBlock) &&
		a.TargetLine == b.TargetLine && slices.Equal(a.ChoicePath, b.ChoicePath)
}

func (a *lab) submitPreview() {
	s := &a.previewSession
	s.due = time.Time{}
	req := s.base
	if s.replay != nil {
		req = *s.replay
	}
	if s.locale != "" {
		req.Locale = new(s.locale)
	}
	req.SecondaryLocale = nil
	if s.secondaryLocale != "" {
		req.SecondaryLocale = new(s.secondaryLocale)
	}
	req.ExtraSteps = s.extraSteps
	if len(s.choicePath) != 0 {
		req.ChoicePath = append(slices.Clone(req.ChoicePath), s.choicePath...)
	}
	if s.client == nil {
		a.preview.follow(req)
		a.preview.unavailable("找不到试读核心 ktory-core-host")
	} else if s.client.submit(req) {
		a.preview.follow(req)
	} else if s.editing || !sameCoreRequest(a.preview.request, req) {
		// Returning to the request already on screen can cancel an intermediate
		// request. Restore the pane's title and controls without sending again.
		a.preview.follow(req)
		a.preview.waiting = false
	}
	s.editing = false
}

func (a *lab) applyPreviewAction(action previewAction, now time.Time) {
	s := &a.previewSession
	if s.client == nil || !s.observed {
		return
	}
	switch {
	case action.locale != "":
		s.locale = action.locale
		if s.secondaryLocale == s.locale {
			s.secondaryLocale = ""
		}
	case action.changeSecondary:
		main := s.locale
		if main == "" {
			main = a.preview.activeLocale()
		}
		if action.secondaryLocale != "" && action.secondaryLocale == main {
			return
		}
		s.secondaryLocale = action.secondaryLocale
	case action.choiceLine > 0:
		s.choicePath = append(s.choicePath, action.choiceLine)
		s.extraSteps++
	case action.advance:
		s.extraSteps++
	default:
		return
	}
	if s.due.IsZero() || !now.Before(s.due) {
		a.submitPreview()
	}
}

func (a *lab) closePreview() {
	if client := a.previewSession.client; client != nil {
		client.close()
		a.previewSession.client = nil
	}
}
