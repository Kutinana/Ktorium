package main

import (
	"github.com/egoist/mygo/ui"
	"ktorium/motion"
)

func (a *lab) renderFileDropHint(c *ui.Context, width, height float32, pal palette, over bool) {
	fade := &a.fileDropHint
	if a.transferBlocked() {
		fade.Snap(0)
		return
	}
	if !over && fade.Target == 0 && fade.Value == 0 {
		return
	}
	target := 0.
	if over {
		target = 1
	}
	dt := a.frameDelta()
	if target != fade.Target {
		// Time spent idle before entering the window isn't animation time.
		dt = 0
	}
	if step(fade, target, dt, motion.Control, true, a.reduceMotion(c)) {
		c.AnimationFrame()
	}
	if fade.Value == 0 {
		return
	}

	// Keep the editor visible for orientation. This layer must not become
	// a hit target or the root would lose the drag on the next pointer move.
	ui.Overlay(c, func() {
		ui.Column(c).Key("window-file-drop").Absolute().Left(0).Top(0).Size(width, height).
			IgnoreInput(true).Opacity(float32(fade.Value)).Background(pal.paper.Alpha(.78)).
			AlignItems(ui.Center).Justify(ui.Center).
			Draw(func(out *ui.Painter, box ui.Rect) {
				const inset, radius = 10, 12
				frame := ui.Rect{X: box.X + inset, Y: box.Y + inset, W: box.W - 2*inset, H: box.H - 2*inset}
				if frame.W > 0 && frame.H > 0 {
					out.Fill(frame, pal.speaker.Alpha(.05), radius)
					drawDashedOutline(out, frame, radius, 2, pal.speaker)
				}
			}).Children(func() {
			ui.Column(c).AlignItems(ui.Center).Gap(8).Padding(22, 32).Radius(16).
				Background(popupFill(pal)).Border(1, pal.rule).Shadow(0, 5, 24, 0, ui.Hex("#000000").Alpha(.12)).
				Children(func() {
					ui.Box(c).Size(36, 36).MarginBottom(4).Draw(func(out *ui.Painter, box ui.Rect) {
						x, y := box.X+18, box.Y+18
						var arrow ui.Path
						arrow.MoveTo(x, y-14).LineTo(x, y+4).
							MoveTo(x-7, y-3).LineTo(x, y+4).LineTo(x+7, y-3).
							MoveTo(x-14, y+3).LineTo(x-14, y+9).QuadTo(x-14, y+13, x-10, y+13).
							LineTo(x+10, y+13).QuadTo(x+14, y+13, x+14, y+9).LineTo(x+14, y+3).
							Cap(ui.RoundCap).Join(ui.RoundJoin)
						out.StrokePath(&arrow, 2.2, pal.speaker)
					})
					ui.Text(c, messages().ImportDropHint()).Role(ui.RoleStatus).FontSize(19).FontWeight(600).TextColor(pal.text)
					ui.Text(c, messages().ImportDropOpen()).FontSize(13).TextColor(pal.speaker)
				})
		})
	})
}
