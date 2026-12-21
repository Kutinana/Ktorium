package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
)

// The import sheet owns its decode jobs. A path is unique within one
// selection. Closing the sheet drops even the completed thumbnails.
func (a *lab) stopImportPreview() {
	d := &a.files.transfer
	if d.previews.cancel != nil {
		d.previews.cancel()
	}
	if len(d.rows) > 0 {
		a.assetBrowser.stopAudio()
	}
}

func (a *lab) importPreview(c *ui.Context, pal palette, row *importRow, width, height float32) {
	d := &a.files.transfer
	file := stageFile{path: row.Path}
	frame := ui.Box(c).Size(width, height).Shrink(0).Radius(8).Clip().Description(row.Path).
		Background(pal.text.Alpha(.06)).Border(1, pal.text.Alpha(.08)).AlignItems(ui.Center).Justify(ui.Center)
	if !row.included {
		frame.Opacity(.55)
	}
	if row.audio {
		frame.Tooltip(row.Path).Children(func() { a.importAudio(c, pal, file, row.Kind, width > 130) })
		return
	}
	key := thumbnailKey(c, file, "asset-preview", width, height)
	asset, ready := d.previews.get(key)
	frame.Children(func() {
		if ready && asset.image != nil {
			ui.Image(c, asset.image).Size(width, height).Fit(ui.Contain)
		} else if ready {
			ui.Text(c, tr("importNoPreview")).FontSize(12).TextColor(pal.speaker)
		}
	})
	if !ready || asset.image == nil {
		frame.Tooltip(row.Path)
		return
	}
	ui.TooltipBase(c, frame, func(tip ui.Element) {
		// Enlarge only the hovered item. Reuse the small bitmap until the
		// second decode completes, keeping the popover's geometry stable.
		w, h := asset.image.Size()
		const imageWidth = 320
		imageHeight := min(float32(288), imageWidth*float32(h)/float32(w))
		bitmap := asset.image
		if large, ok := d.previews.get(thumbnailKey(c, file, "asset-preview", imageWidth, imageHeight)); ok && large.image != nil {
			bitmap = large.image
		}
		tip.AttachTo(frame, ui.AnchorEnd, ui.AnchorStart).MarginStart(8).Padding(8).Radius(10).
			Width(imageWidth+16).Gap(6).Background(popupFill(pal)).Border(1, pal.rule).Shadow(0, 3, 14, 0, ui.Hex("#000000").Alpha(.20)).Children(func() {
			ui.Image(c, bitmap).Size(imageWidth, imageHeight).Fit(ui.Contain)
			ui.Text(c, filepath.Base(row.Path)).SingleLine().TruncateMiddle().Width(imageWidth).FontSize(12).TextColor(pal.text)
			ui.Text(c, filepath.Dir(row.Path)).SingleLine().TruncateMiddle().Width(imageWidth).FontSize(11).TextColor(pal.speaker)
		})
	})
}

func (a *lab) importAudio(c *ui.Context, pal palette, file stageFile, kind string, large bool) {
	playing := a.assetBrowser.previewFile.path == file.path
	label := tr("assetsListen")
	if playing {
		label = tr("assetsStop")
	}
	size := float32(32)
	if large {
		size = 44
	}
	ui.Column(c).Gap(5).AlignItems(ui.Center).Children(func() {
		button := ui.ButtonBase(c).Size(size, size).Radius(size / 2).Label(label).Tooltip(label).
			Background(pal.text.Alpha(.10)).OnClick(func() {
			a.toggleAssetAudio(scriptAsset{file: file, music: kind == "music"})
		})
		if button.Hovered() {
			button.Background(pal.text.Alpha(.16))
		}
		button.Draw(func(p *ui.Painter, box ui.Rect) {
			x, y := box.X+box.W/2, box.Y+box.H/2
			if playing {
				p.Fill(ui.Rect{X: x - 5, Y: y - 5, W: 10, H: 10}, pal.text, 1.5)
			} else {
				p.StrokePolyline([][2]float32{{x - 4, y - 6}, {x + 6, y}, {x - 4, y + 6}, {x - 4, y - 6}}, 1.6, pal.text)
			}
		})
		if item, ready := a.files.transfer.previews.get(stageAssetKey{file: file, kind: "duration"}); ready {
			if item.duration > 0 {
				seconds := int(item.duration / time.Second)
				label = fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
			} else if item.err != nil {
				label = tr("importNoPreview")
			}
		}
		ui.Text(c, label).FontSize(12).TextColor(pal.speaker).SingleLine()
	})
}
