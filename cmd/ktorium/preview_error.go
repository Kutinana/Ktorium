package main

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/preview"
	"ktorium/motion"
)

const (
	previewErrorHeader float32 = 32
	previewErrorInset  float32 = 8
	previewErrorMax    float32 = .4
	previewCopiedFor           = 1500 * time.Millisecond
)

type previewErrorBar struct {
	issue                         coreError
	active, expanded              bool
	copiedUntil                   time.Time
	height, opacity, expandedFade motion.Spring
	scroll                        panelScroll
	summary, detail               previewText
	closedArrow, openArrow        previewText
	copyLabel, copiedLabel        previewText
	jumpLabel, retryLabel         previewText
	copyBox, jumpBox, retryBox    ui.Rect
	canJump                       bool
}

func errorInk(dark bool) ui.Color {
	if dark {
		return ui.Hex("#E07A6B")
	}
	return ui.Hex("#B4473A")
}

func (b *previewErrorBar) set(issue coreError) {
	if !b.active || issue != b.issue {
		b.scroll.reset()
		b.copiedUntil = time.Time{}
	}
	b.issue, b.active = issue, true
}

func (b *previewErrorBar) dismiss() {
	b.active, b.expanded = false, false
	b.copiedUntil = time.Time{}
}

func (b *previewErrorBar) fullMessage() string {
	message := b.message()
	if b.issue.Line > 0 {
		message = messages().PreviewErrorLineColumn(strconv.Itoa(b.issue.Line), strconv.Itoa(b.issue.Column), message)
	}
	if b.issue.Code == preview.SyntaxError && b.issue.Message != "" {
		message += "\n" + b.issue.Message
	}
	return message
}

func (b *previewErrorBar) message() string {
	return coreDiagnosticMessage(b.issue)
}

func coreDiagnosticMessage(issue coreError) string {
	m := messages()
	target := issue.Params.Target
	switch issue.Code {
	case preview.MissingSection:
		switch issue.Params.Action {
		case "jump":
			return m.ProblemMissingJump(target)
		case "call":
			return m.ProblemMissingCall(target)
		case "track":
			return m.ProblemMissingTrackSection(target)
		case "entry":
			return m.ProblemMissingEntrySection(target)
		}
	case preview.DuplicateSection:
		return m.StructureDuplicateProblem(target)
	case preview.ExternalSection:
		return m.ProjectPreviewExternalSection(issue.Params.Path)
	case preview.AmbiguousSection:
		return m.ProjectAmbiguousSection(target)
	case preview.AmbiguousSpeaker:
		return m.ProjectAmbiguousSpeaker(target)
	case preview.UndeclaredSpeaker:
		return m.ProblemSpeaker(target, issue.Params.Count)
	case preview.UnreachableSection:
		return m.StructureUnreachableProblem(target)
	case preview.InvalidSectionName:
		if issue.Params.Action == "reserved" {
			return m.ProblemReservedSectionName(target)
		}
		return m.ProblemInvalidSectionName(target)
	case preview.SyntaxError:
		return m.ProblemSyntaxError()
	}
	if issue.Message != "" {
		return issue.Message
	}
	return m.PreviewFailed()
}

func (b *previewErrorBar) canJumpIssue(resolveExternal func(string) bool) bool {
	if b.issue.Line <= 0 {
		return false
	}
	if b.issue.Code == preview.ExternalSection {
		return b.issue.Params.Path != "" && resolveExternal != nil && resolveExternal(b.issue.Params.Path)
	}
	return true
}

func (b *previewErrorBar) layout(left, width float32, canJump bool) {
	b.canJump = canJump
	font := interfaceFont(12, 16, 400)
	arrowFont := interfaceFont(16, 20, 400)
	b.closedArrow = newPreviewText("›", arrowFont, 0, left, 5)
	b.openArrow = newPreviewText("⌄", arrowFont, 0, left, 5)
	textLeft := left + 18

	const buttonGap float32 = 6
	rightEdge := left + width

	b.retryLabel = newPreviewText(messages().PreviewErrorRetry(), font, 0, 0, 8)
	retryWidth := b.retryLabel.box.W + 2*previewErrorInset
	b.retryBox = ui.Rect{X: rightEdge - retryWidth, Y: 4, W: retryWidth, H: 24}
	b.retryLabel.box.X = b.retryBox.X + previewErrorInset
	actionsLeft := b.retryBox.X

	if canJump {
		b.jumpLabel = newPreviewText(messages().PreviewErrorJump(), font, 0, 0, 8)
		jumpWidth := b.jumpLabel.box.W + 2*previewErrorInset
		b.jumpBox = ui.Rect{X: actionsLeft - buttonGap - jumpWidth, Y: 4, W: jumpWidth, H: 24}
		b.jumpLabel.box.X = b.jumpBox.X + previewErrorInset
		actionsLeft = b.jumpBox.X
	} else {
		b.jumpLabel = previewText{}
		b.jumpBox = ui.Rect{}
	}

	b.copyLabel = newPreviewText(messages().PreviewErrorCopy(), font, 0, 0, 8)
	b.copiedLabel = newPreviewText(messages().PreviewErrorCopied(), font, 0, 0, 8)
	copyWidth := max(b.copyLabel.box.W, b.copiedLabel.box.W) + 2*previewErrorInset
	b.copyBox = ui.Rect{X: actionsLeft - buttonGap - copyWidth, Y: 4, W: copyWidth, H: 24}
	b.copyLabel.box.X = b.copyBox.X + (copyWidth-b.copyLabel.box.W)/2
	b.copiedLabel.box.X = b.copyBox.X + (copyWidth-b.copiedLabel.box.W)/2

	message := b.message()
	if b.issue.Line > 0 {
		message = messages().PreviewErrorLine(strconv.Itoa(b.issue.Line), message)
	}
	b.summary = previewSingleLine(message, font, max(1, actionsLeft-buttonGap-textLeft), textLeft, 8)
	b.detail = newPreviewText(b.fullMessage(), font, max(1, width-18), textLeft, 0)
}

func (b *previewErrorBar) rect(width, height float32) ui.Rect {
	cap := min(height, max(previewErrorHeader, height*previewErrorMax))
	h := min(cap, float32(max(0, b.height.Value)))
	return ui.Rect{Y: height - h, W: width, H: h}
}

func (b *previewErrorBar) animate(c *ui.Context, paneHeight float32, dt time.Duration, reduced bool) bool {
	height := 0.0
	if b.active {
		height = float64(min(paneHeight, previewErrorHeader))
		if b.expanded {
			height = float64(min(paneHeight*previewErrorMax, previewErrorHeader+b.detail.box.H+previewErrorInset))
		}
	}
	moving := step(&b.height, height, dt, motion.Layout, false, reduced)
	moving = stepVisibility(&b.opacity, b.active, dt, reduced) || moving
	moving = stepVisibility(&b.expandedFade, b.active && b.expanded, dt, reduced) || moving
	b.scroll.height = max(0, b.rect(0, paneHeight).H-previewErrorHeader)
	b.scroll.limit = float64(max(0, b.detail.box.H+previewErrorInset-b.scroll.height))
	b.scroll.clampEdges = true
	if !b.expanded && b.expandedFade.Value == 0 {
		b.scroll.reset()
	}
	b.scroll.update(c, c.Now(), dt, reduced)
	if !b.copiedUntil.IsZero() {
		if wait := b.copiedUntil.Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else {
			b.copiedUntil = time.Time{}
		}
	}
	return moving
}

func (b *previewErrorBar) draw(out *ui.Painter, viewport ui.Rect, dark bool) {
	bar := offsetRect(b.rect(viewport.W, viewport.H), viewport.X, viewport.Y)
	alpha := float32(b.opacity.Value)
	if bar.H <= 0 || alpha <= 0 {
		return
	}
	color := errorInk(dark)
	if b.issue.Code == preview.ExternalSection {
		color = colors(dark).speaker
	}
	out.Clip(bar, 0, func() {
		out.Fill(bar, color.Alpha(.08*alpha), 0)
		out.Fill(ui.Rect{X: bar.X, Y: bar.Y, W: bar.W, H: 1}, color.Alpha(.25*alpha), 0)
		expanded := float32(b.expandedFade.Value)
		if expanded < 1 {
			summary := color.Alpha(alpha * (1 - expanded))
			paintPreviewText(out, b.closedArrow, bar.X, bar.Y, summary)
			paintPreviewText(out, b.summary, bar.X, bar.Y, summary)
		}
		if b.canJump {
			out.Fill(offsetRect(b.jumpBox, bar.X, bar.Y), color.Alpha(.08*alpha), 4)
			paintPreviewText(out, b.jumpLabel, bar.X, bar.Y, color.Alpha(alpha))
		}
		out.Fill(offsetRect(b.retryBox, bar.X, bar.Y), color.Alpha(.08*alpha), 4)
		paintPreviewText(out, b.retryLabel, bar.X, bar.Y, color.Alpha(alpha))
		if expanded == 0 {
			return
		}
		alpha *= expanded
		paintPreviewText(out, b.openArrow, bar.X, bar.Y, color.Alpha(alpha))
		button := b.copyLabel
		if !b.copiedUntil.IsZero() {
			button = b.copiedLabel
		}
		out.Fill(offsetRect(b.copyBox, bar.X, bar.Y), color.Alpha(.08*alpha), 4)
		paintPreviewText(out, button, bar.X, bar.Y, color.Alpha(alpha))
		if bar.H > previewErrorHeader {
			body := ui.Rect{X: bar.X, Y: bar.Y + previewErrorHeader, W: bar.W, H: bar.H - previewErrorHeader}
			out.Clip(body, 0, func() {
				paintPreviewText(out, b.detail, body.X, body.Y-float32(b.scroll.viewport.Value), color.Alpha(alpha))
			})
		}
	})
}
