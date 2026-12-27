package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/locale"
	"ktorium/internal/project"
	"ktorium/motion"
)

func (a *lab) renderNewProject(c *ui.Context, pal palette) {
	d := &a.files.newProject
	if !d.open && d.motion.fade.Value == 0 {
		return
	}
	_, height := c.Size()
	title := tr("newProjectTitle")
	if d.mode == wizardModeStart {
		title = tr("welcomeTitle")
	}
	style := scriptDialogStyle{pad: 22, gap: 14, maxHeight: height - 36, dismiss: a.dismissNewProject}
	a.scriptSettingsDialogLook(c, pal, &d.open, &d.motion, "new-project-dialog", title, 620, func(width float32) {
		if d.mode == wizardModeStart {
			a.renderFirstRunWizardBody(c, pal, width)
			return
		}
		a.renderNewProjectFormBody(c, pal, width)
	}, style)
}

func (a *lab) renderFirstRunWizardBody(c *ui.Context, pal palette, width float32) {
	busy := a.files.selecting
	ui.Column(c).Width(width).Gap(14).Shrink(0).Focusable().AutoFocus().FocusRing(false).HandleInput(a.applicationShortcut).Children(func() {
		ui.Text(c, tr("welcomeSubtitle")).FontSize(13).TextColor(pal.speaker).Width(width)

		type startAction struct {
			key, title, desc string
			primary          bool
			run              func()
		}
		rows := [2][2]startAction{
			{
				{"start-new-script", tr("welcomeNewScript"), tr("welcomeNewScriptDesc"), true, a.startUntitledScript},
				{"start-open-script", tr("welcomeOpenScript"), tr("welcomeOpenScriptDesc"), false, a.openScriptFromWizard},
			},
			{
				{"start-open-folder", tr("welcomeOpenFolder"), tr("welcomeOpenFolderDesc"), false, a.openFolderFromWizard},
				{"start-new-project", tr("welcomeNewProject"), tr("welcomeNewProjectDesc"), false, a.enterNewProjectMode},
			},
		}

		const cardGap float32 = 10
		cardWidth := (width - cardGap) / 2
		ui.Column(c).Width(width).Gap(cardGap).Shrink(0).Children(func() {
			for _, pair := range rows {
				ui.Row(c).Width(width).Gap(cardGap).Shrink(0).Children(func() {
					for _, item := range pair {
						card := ui.ButtonBase(c).Key(item.key).Label(item.title).
							Width(cardWidth).MinHeight(82).Padding(12).Radius(9).Column().Gap(5).AlignItems(ui.Start).
							Disabled(busy).OnClick(item.run)
						if item.primary {
							card.Background(pal.text.Alpha(.06)).Border(1.5, pal.text.Alpha(.45))
						} else {
							card.Border(1, pal.text.Alpha(.18))
						}
						if card.Hovered() && !busy {
							card.Background(pal.text.Alpha(.10))
						}
						card.Children(func() {
							ui.Text(c, item.title).FontSize(13.5).TextColor(pal.text).Width(cardWidth - 24)
							ui.Text(c, item.desc).FontSize(12).TextColor(pal.speaker).Width(cardWidth - 24)
						})
					}
				})
			}
		})

		ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)

		ui.Row(c).Width(width).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1)
			barButton(c, tr("welcomeDismiss"), pal, false, a.dismissNewProject).Disabled(busy)
		})
	})
}

func (a *lab) renderNewProjectFormBody(c *ui.Context, pal palette, width float32) {
	d := &a.files.newProject
	busy := d.pending != nil || a.files.selecting

	// Template selection cards
	ui.Column(c).Width(width).Gap(8).Shrink(0).Children(func() {
		ui.Text(c, tr("newProjectTemplateLabel")).FontSize(13).TextColor(pal.text)
		templates := []struct {
			kind  project.TemplateKind
			title string
			desc  string
		}{
			{project.TemplateBlank, tr("newProjectTemplateBlank"), tr("newProjectTemplateBlankDesc")},
			{project.TemplateVisualNovel, tr("newProjectTemplateVN"), tr("newProjectTemplateVNDesc")},
		}
		const cardGap float32 = 10
		cardWidth := (width - cardGap*float32(len(templates)-1)) / float32(len(templates))
		ui.Row(c).Width(width).Gap(cardGap).Shrink(0).Children(func() {
			for _, item := range templates {
				active := d.template == item.kind
				card := ui.ButtonBase(c).Key(string(item.kind)).Label(item.title).Role(ui.RoleRadio).Checked(active).
					Width(cardWidth).MinHeight(80).Padding(11).Radius(9).Column().Gap(5).AlignItems(ui.Start).
					Disabled(busy).OnClick(func() {
					a.selectNewProjectTemplate(item.kind)
				})
				if active {
					card.Background(pal.text.Alpha(.08)).Border(1.5, pal.text.Alpha(.80))
				} else {
					card.Border(1, pal.text.Alpha(.18))
					if card.Hovered() {
						card.Background(pal.text.Alpha(.05))
					}
				}
				card.Children(func() {
					ui.Text(c, item.title).FontSize(13.5).TextColor(pal.text).Width(cardWidth - 22)
					ui.Text(c, item.desc).FontSize(12).TextColor(pal.speaker).Width(cardWidth - 22)
				})
			}
		})
	})

	a.renderProjectPath(c, pal, width, busy)
	a.renderProjectAdvanced(c, pal, width, busy)

	if d.pending != nil {
		ui.Text(c, tr("newProjectCreating")).FontSize(12.5).TextColor(pal.speaker)
	}
	if d.problem != "" {
		ui.Text(c, d.problem).FontSize(12).TextColor(errorInk(pal.dark)).Width(width).MaxHeight(56)
	}

	ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)

	// Action buttons
	ui.Row(c).Width(width).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
		if d.fromStart {
			barButton(c, tr("newProjectBack"), pal, false, a.returnToFirstRunWizard).Disabled(busy)
		}
		ui.Box(c).Grow(1)
		barButton(c, tr("settingsCancel"), pal, false, a.dismissNewProject).Disabled(a.files.selecting)
		barButton(c, tr("newProjectCreate"), pal, true, a.createNewProject).PaddingX(16).
			Disabled(busy || d.preedit != "")
	})
}

func projectPathPrefix(parent string) string {
	if parent == "" {
		return ""
	}
	prefix := filepath.ToSlash(filepath.Clean(parent))
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix
}

func (a *lab) renderProjectPath(c *ui.Context, pal palette, width float32, busy bool) {
	d := &a.files.newProject
	title, change := tr("newProjectNameLabel"), tr("newProjectChangePath")
	prefix := projectPathPrefix(d.parent)
	fieldWidth := max(1, width-settingLabelWidth(c, change, 13)-24)
	ui.Column(c).Width(width).Gap(6).Shrink(0).Children(func() {
		ui.Text(c, title).FontSize(13).TextColor(pal.text)
		ui.Row(c).Width(width).Gap(8).AlignItems(ui.Center).Children(func() {
			field := ui.Row(c).Size(fieldWidth, 34).Padding(2).Radius(6).AlignItems(ui.Center).
				Background(pal.paper).Border(1, pal.text.Alpha(.30))
			field.Children(func() {
				path := ui.Row(c).MaxWidth(max(1, (fieldWidth-4)*.55)).Height(30).PaddingX(8).AlignItems(ui.Center).
					Background(pal.text.Alpha(.055)).Radius(4).Tooltip(d.parent).Cursor(ui.CursorText)
				path.Children(func() {
					ui.Text(c, prefix).FontSize(13.5).TextColor(pal.speaker).SingleLine().TruncateMiddle().MinWidth(0)
				})
				c.Key("project-name")
				input := ui.TextInputBase(c, &d.projectName).Label(title).Grow(1).MinWidth(0).Height(30).PaddingX(8).
					FontSize(13.5).TextColor(pal.text).CaretColor(pal.text).FocusRing(false).
					Placeholder(tr("newProjectNameHint")).PlaceholderColor(pal.speaker).Disabled(busy).
					ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, &d.preedit) }).
					OnChange(d.clearProblem).AutoFocus()
				path.OnClick(func() { input.Focus() })
				if input.Focused() {
					field.Border(1.5, pal.text.Alpha(.85))
				}
				if input.Submitted() && d.preedit == "" {
					a.createNewProject()
				}
			})
			barButton(c, change, pal, false, a.chooseNewProjectParent).Disabled(busy)
		})
	})
}

func (a *lab) renderProjectAdvanced(c *ui.Context, pal palette, width float32, busy bool) {
	d := &a.files.newProject
	title := tr("newProjectAdvanced")
	ui.Column(c).Width(width).Shrink(0).Children(func() {
		toggle := ui.ButtonBase(c).Key("project-advanced").Label(title).Expanded(d.advanced).Disabled(busy).
			Row().Height(24).Gap(6).AlignSelf(ui.Start).AlignItems(ui.Center)
		if toggle.Clicked() {
			d.advanced = !d.advanced
		}
		target := 0.
		if d.advanced {
			target = 1
		}
		if advanceSettingsSpring(&d.advancedMotion, target, a.frameDelta(), motion.Layout, true, a.reduceMotion(c)) {
			c.AnimationFrame()
		}
		progress := float32(d.advancedMotion.Value)
		ink := pal.speaker
		if toggle.Hovered() || d.advanced {
			ink = pal.text
		}
		toggle.Children(func() {
			ui.Box(c).Size(12, 14).Rotate(progress * 90).Draw(func(out *ui.Painter, box ui.Rect) {
				drawSettingsChevron(out, box.X+box.W/2, box.Y+box.H/2, ui.KeyRight, ink)
			})
			ui.Text(c, title).FontSize(13).TextColor(ink)
		})
		if progress > 0 {
			ui.Box(c).Size(width, 42*progress).Clip().Opacity(progress).IgnoreInput(!d.advanced).AccessHidden(!d.advanced).Children(func() {
				a.renderSourceLanguage(c, pal, width, busy)
			})
		}
	})
}

const newProjectLanguageMenu = "new-project-language"

func (a *lab) renderSourceLanguage(c *ui.Context, pal palette, width float32, busy bool) {
	d := &a.files.newProject
	title := tr("newProjectSourceLangLabel")
	current := scriptLanguageName(d.sourceLang)
	custom := d.sourceLang == ""
	if custom {
		current = tr("scriptLanguageOther")
	}
	ui.Row(c).Size(width, 34).Shrink(0).MarginTop(8).PaddingLeft(18).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
		room := max(1, width-26-settingLabelWidth(c, title, 13))
		buttonWidth := min(room, max(156, settingLabelWidth(c, current, 13)+42))
		if custom {
			buttonWidth = min(room*.45, settingsDropdownWidth(c, current))
		}
		button := a.dialogDropdown(c, pal, newProjectLanguageMenu, current, buttonWidth, busy, d.languageOptions)
		button.Label(title).Value(current)
		if !custom {
			return
		}
		searchWidth := max(1, min(230, room-buttonWidth-8))
		code, submitted := languageSearch(c, pal, &d.customLang, &d.preedit, searchWidth, d.focusCustom, busy, d.clearProblem)
		d.focusCustom = false
		if code != "" {
			d.sourceLang, d.customLang = code, ""
		} else if submitted {
			a.createNewProject()
		}
	})
}

func (d *newProjectDialog) languageOptions() []menuItem {
	var items []menuItem
	option := func(code, label string) {
		items = append(items, menuItem{label: label, radio: true, checked: d.sourceLang == code, action: func() {
			d.sourceLang, d.customLang, d.focusCustom = code, "", code == ""
			d.clearProblem()
		}})
	}
	for _, code := range commonScriptLanguages {
		option(code, scriptLanguageName(code))
	}
	if d.sourceLang != "" && !locale.LegacyChinese(d.sourceLang) && !slices.Contains(commonScriptLanguages, d.sourceLang) {
		option(d.sourceLang, scriptLanguageName(d.sourceLang))
	}
	option("", tr("scriptLanguageOther"))
	return items
}
