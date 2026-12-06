package main

import (
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

type speakerPortraitChoice struct {
	id   string
	file stageFile
}

func speakerPortraitFiles(base string, config *stageConfig) ([]speakerPortraitChoice, bool) {
	if base == "" {
		return nil, false
	}
	found := false
	var choices []speakerPortraitChoice
	seen := make(map[string]bool)
	for _, directory := range config.Folders["portrait"] {
		folder := filepath.Join(base, directory)
		info, err := os.Stat(folder)
		if err != nil || !info.IsDir() {
			continue
		}
		found = true
		_ = filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			extension := filepath.Ext(path)
			switch strings.ToLower(extension) {
			case ".webp", ".png", ".jpg", ".jpeg":
			default:
				return nil
			}
			relative, err := filepath.Rel(folder, path)
			if err != nil {
				return nil
			}
			fullID := filepath.ToSlash(relative)
			id := strings.TrimSuffix(fullID, extension)
			file := locateStageResource(base, config, stageResource{"portrait", id}).file
			if file.path == "" {
				id = fullID
				file = locateStageResource(base, config, stageResource{"portrait", id}).file
			}
			if !seen[id] && file.path != "" {
				choices = append(choices, speakerPortraitChoice{id: id, file: file})
				seen[id] = true
			}
			return nil
		})
	}
	slices.SortFunc(choices, func(a, b speakerPortraitChoice) int { return strings.Compare(a.id, b.id) })
	return choices, found
}

func speakerAvatarBounds(b image.Rectangle) image.Rectangle {
	top := b.Min.Y + int(float64(b.Dy())*.08)
	side := max(1, int(float64(b.Dx())*.60))
	left := b.Min.X + (b.Dx()-side)/2
	return image.Rect(left, top, left+side, top+side)
}

func (a *lab) speakerAsset(c *ui.Context, file stageFile, kind string, width, height int) *ui.Bitmap {
	if file.path == "" {
		return nil
	}
	s := &a.settingsPage.speakers
	s.assets.onReady = c.Services().Invalidate
	img, ready := s.assets.get(stageAssetKey{file: file, kind: kind, width: width, height: height})
	if !ready {
		return nil
	}
	return img.image
}

func (a *lab) speakerPortraitBase() string {
	if a.doc.Path != "" {
		return filepath.Dir(a.doc.Path)
	}
	return ""
}

func (a *lab) speakerAvatar(c *ui.Context, pal palette, name, portrait string, size float32, preview bool) {
	var bitmap *ui.Bitmap
	if portrait != "" {
		file := locateStageResource(a.speakerPortraitBase(), a.stageConfig, stageResource{"portrait", portrait}).file
		bitmap = a.speakerAsset(c, file, "portrait-avatar", 112, 112)
	}
	node := ui.Box(c).Size(size, size).Shrink(0).Radius(6).Clip().Center()
	switch {
	case bitmap != nil:
		node.Children(func() { ui.Image(c, bitmap).Size(size, size).Fit(ui.Cover) })
	case preview:
		node.Border(1, pal.text.Alpha(.20)).BorderStyle(ui.BorderDashed).Children(func() {
			ui.Text(c, tr("scriptSpeakerNoPortrait")).FontSize(12).TextColor(pal.speaker)
		})
	default:
		node.Background(pal.speaker.Alpha(.12)).Children(func() {
			ui.Text(c, speakerInitial(name)).FontSize(13).TextColor(pal.text)
		})
	}
}

func speakerDropdown(c *ui.Context, pal palette, key, label string, width float32) ui.Element {
	button := ui.ButtonBase(c).Key(key).Label(label).Width(width).Height(28).PaddingX(12).Radius(8).
		Border(1, pal.text.Alpha(.15)).Row().AlignItems(ui.Center).Gap(8)
	if button.Hovered() {
		button.Background(pal.text.Alpha(.08))
	}
	settingDropdownChevron(button, pal.speaker)
	return button.Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
	})
}

func (a *lab) speakerPortraitControls(c *ui.Context, pal palette, s *speakerSettingsState, width float32, entry ktory.ScriptSpeaker) {
	ui.Row(c).Width(width).Height(56).AlignItems(ui.Center).Gap(10).Children(func() {
		a.speakerAvatar(c, pal, entry.ID, entry.PortraitID, 56, true)
		label := entry.PortraitID
		if label == "" {
			label = tr("scriptSpeakerUnsetPortrait")
		}
		button := speakerDropdown(c, pal, "script-speaker-portrait-picker", label, min(250, max(1, width-66))).
			HasPopup(ui.PopupDialog).Bind(a.settingsPage.control("script-speaker-portrait-picker")).
			HandleInput(a.speakerPortraitKey).
			OnClick(func() {
				a.finishSpeakerSettingsInput()
				s.portraitOpen = !s.portraitOpen
				if s.portraitOpen {
					s.portraitScroll.reset()
					s.portraitChoices, s.portraitFolder = speakerPortraitFiles(a.speakerPortraitBase(), a.stageConfig)
				}
			})
		alpha, offset := a.animateOverlay(c, &s.portraitMotion, s.portraitOpen, -4)
		visible := s.portraitOpen || alpha > 0
		ui.PopoverBase(c, button, &visible, func(panel ui.Element) {
			panel.Translate(0, offset).Opacity(alpha).IgnoreInput(!s.portraitOpen).AccessHidden(!s.portraitOpen)
			a.speakerPortraitPicker(c, pal, s, panel, entry)
		})
		if s.portraitOpen && !visible {
			s.portraitOpen = false
			c.AnimationFrame()
		}
	})
}

func (a *lab) speakerPortraitKey(event ui.InputEvent) bool {
	s := &a.settingsPage.speakers
	if s.portraitOpen && event.Kind == ui.InputKeyDown && event.Key == ui.KeyEscape && event.Mods == 0 {
		s.portraitOpen = false
		a.ui.Invalidate()
		return true
	}
	return a.handleApplicationOverlayKey(event)
}

func (a *lab) speakerPortraitPicker(c *ui.Context, pal palette, s *speakerSettingsState, panel ui.Element, entry ktory.ScriptSpeaker) {
	windowWidth, windowHeight := c.Size()
	panelWidth := min(float32(360), max(1, windowWidth-20))
	panel.Height(0).Width(panelWidth).Radius(8).Background(popupFill(pal)).
		Border(1, pal.text.Alpha(.10)).Shadow(0, 2, 14, 0, ui.RGBA(0, 0, 0, .14)).
		Children(func() {
			columns := max(1, int((panelWidth-16)/80))
			choices := len(s.portraitChoices) + 1
			rows := (choices + columns - 1) / columns
			height := float32(rows*104 + 16)
			if !s.portraitFolder {
				height += 38
			}
			scrollHeight := min(height, 320, max(96, windowHeight-30))
			panel.Height(scrollHeight)
			scroll := &s.portraitScroll
			scroll.height, scroll.limit = scrollHeight, float64(height-scrollHeight)
			scroll.clampEdges = true
			scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
			position := float32(scroll.viewport.Value)
			ui.Box(c).Size(panelWidth, scrollHeight).Clip().HandleInput(scroll.input).Children(func() {
				ui.Column(c).Absolute().Top(-position).Left(0).Width(panelWidth).Height(height).Padding(8).Gap(8).Children(func() {
					for start := 0; start < choices; start += columns {
						ui.Row(c).Height(96).Gap(8).Children(func() {
							for index := start; index < min(start+columns, choices); index++ {
								var portrait speakerPortraitChoice
								if index > 0 {
									portrait = s.portraitChoices[index-1]
								}
								top := float32(start / columns * 104)
								visible := top >= position-104 && top <= position+scrollHeight
								a.speakerPortraitTile(c, pal, s, entry, portrait, visible)
							}
						})
					}
					if !s.portraitFolder {
						ui.Text(c, tr("scriptSpeakerMissingPortraitFolder")).FontSize(12).TextColor(pal.speaker).
							Width(max(1, panelWidth-16))
					}
				})
			})
		})
}

func (a *lab) speakerPortraitTile(c *ui.Context, pal palette, s *speakerSettingsState, entry ktory.ScriptSpeaker,
	portrait speakerPortraitChoice, visible bool) {
	id := portrait.id
	label := id
	if id == "" {
		label = tr("scriptSpeakerUnsetPortrait")
	}
	cell := ui.ButtonBase(c).Key(id).Label(label).Size(72, 96).Radius(6).Clip().Padding(2).Column().
		AlignItems(ui.Center).AccessSelected(id == entry.PortraitID).HandleInput(a.speakerPortraitKey)
	if cell.Hovered() || id == entry.PortraitID {
		cell.Background(pal.text.Alpha(.10))
	}
	cell.Children(func() {
		ui.Box(c).Size(68, 74).Radius(4).Background(pal.text.Alpha(.04)).Clip().Center().Children(func() {
			if id == "" {
				ui.Text(c, tr("scriptSpeakerNoPortrait")).FontSize(13).TextColor(pal.speaker)
			} else if visible {
				if image := a.speakerAsset(c, portrait.file, "portrait-tile", 136, 148); image != nil {
					ui.Image(c, image).Size(68, 74).Fit(ui.Contain)
				}
			}
		})
		ui.Text(c, label).Width(68).MinWidth(0).SingleLine().FontSize(11).TextAlign(ui.Center).TextColor(pal.speaker)
	}).OnClick(func() {
		a.applySpeakerPortrait(entry.Key, id, entry.PortraitSide)
		s.portraitOpen = false
	})
}

func (a *lab) speakerPortraitSide(c *ui.Context, pal palette, entry ktory.ScriptSpeaker) {
	label := tr("scriptSpeakerPosition")
	side := entry.PortraitSide
	if side == "" {
		side = "center"
	}
	row := settingRow{id: "script-speaker-portrait-position"}
	for _, option := range []struct{ value, key string }{
		{"left", "scriptSpeakerPositionLeft"},
		{"center", "scriptSpeakerPositionCenter"},
		{"right", "scriptSpeakerPositionRight"},
	} {
		row.options = append(row.options, settingChoice{name: option.key, active: side == option.value,
			choose: func() { a.applySpeakerPortrait(entry.Key, entry.PortraitID, option.value) }})
	}
	ui.Row(c).Height(32).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(pal.text)
		group := ui.Box(c).Disabled(entry.PortraitID == "")
		if entry.PortraitID == "" {
			group.Opacity(.40)
		}
		group.Children(func() { a.settingControl(c, pal, row, measureSettingControl(c, row)) })
	})
}

func (a *lab) applySpeakerPortrait(key int, id, side string) {
	a.finishSpeakerSettingsInput()
	if _, ok := a.editableSpeaker(key); !ok {
		return
	}
	if err := a.doc.Editor.SetScriptSpeakerPortrait(key, id, side); err != nil {
		a.showFileToast(speakerEditError(err))
	}
	a.ui.Invalidate()
}
