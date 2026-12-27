package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/locale"
	"ktorium/internal/project"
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

	// Source language selector (independent of UI locale)
	ui.Column(c).Width(width).Gap(6).Shrink(0).Children(func() {
		ui.Text(c, tr("newProjectSourceLangLabel")).FontSize(13).TextColor(pal.text)
		ui.Row(c).Width(width).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			for _, code := range commonScriptLanguages {
				active := locale.Equal(strings.TrimSpace(d.sourceLang), code)
				btn := ui.ButtonBase(c).Key("lang-"+code).Label(scriptLanguageLabel(code)).Tooltip(scriptLanguageName(code)).
					Role(ui.RoleRadio).Checked(active).
					Height(30).PaddingX(9).Radius(6).Center().Disabled(busy).OnClick(func() {
					a.selectNewProjectSourceLanguage(code)
				})
				ink := pal.text
				if active {
					btn.Background(pal.text)
					ink = pal.paper
				} else {
					btn.Border(1, pal.text.Alpha(.18))
					if btn.Hovered() {
						btn.Background(pal.text.Alpha(.07))
					}
				}
				btn.Children(func() {
					ui.Text(c, code).FontSize(12).SingleLine().TextColor(ink)
				})
			}
			langInput := ui.TextInputBase(c, &d.sourceLang).Label(tr("newProjectSourceLangLabel")).Height(30).Grow(1).MinWidth(96).PaddingX(9).
				Radius(6).FontSize(12.5).TextColor(pal.text).CaretColor(pal.text).Background(pal.paper).
				Border(1, pal.text.Alpha(.30)).Placeholder(tr("newProjectSourceLangHint")).PlaceholderColor(pal.speaker).
				Disabled(busy).
				ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, &d.preedit) }).
				OnChange(d.clearProblem)
			if langInput.Focused() {
				langInput.Border(1.5, pal.text.Alpha(.85))
			}
			if langInput.Submitted() && d.preedit == "" {
				a.createNewProject()
			}
		})
	})

	// Project name input
	ui.Column(c).Width(width).Gap(6).Shrink(0).Children(func() {
		ui.Text(c, tr("newProjectNameLabel")).FontSize(13).TextColor(pal.text)
		input := ui.TextInputBase(c, &d.projectName).Label(tr("newProjectNameLabel")).Size(width, 34).PaddingX(10).
			Radius(6).FontSize(13.5).TextColor(pal.text).CaretColor(pal.text).Background(pal.paper).
			Border(1, pal.text.Alpha(.30)).Placeholder(tr("newProjectNameHint")).PlaceholderColor(pal.speaker).
			Disabled(busy).
			ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, &d.preedit) }).
			OnChange(d.clearProblem)
		if input.Focused() {
			input.Border(1.5, pal.text.Alpha(.85))
		}
		if input.Submitted() && d.preedit == "" {
			a.createNewProject()
		}
	})

	// Parent folder picker
	ui.Column(c).Width(width).Gap(6).Shrink(0).Children(func() {
		ui.Text(c, tr("newProjectParentLabel")).FontSize(13).TextColor(pal.text)
		ui.Row(c).Width(width).Gap(8).AlignItems(ui.Center).Children(func() {
			parentDisplay := d.parent
			if parentDisplay == "" {
				parentDisplay = tr("newProjectParentMissing")
			}
			ui.Box(c).Height(32).Grow(1).MinWidth(0).PaddingX(10).Radius(6).Border(1, pal.text.Alpha(.16)).
				Row().AlignItems(ui.Center).Children(func() {
				ui.Text(c, parentDisplay).Tooltip(d.parent).SingleLine().TruncateMiddle().FontSize(12.5).TextColor(pal.speaker).MinWidth(0).Grow(1)
			})
			barButton(c, tr("importChangeLocation"), pal, false, a.chooseNewProjectParent).Disabled(busy)
		})
		if strings.TrimSpace(d.parent) != "" && strings.TrimSpace(d.projectName) != "" {
			target := filepath.Join(d.parent, d.projectName)
			ui.Text(c, formatLocale("newProjectTarget", map[string]any{"path": target})).Tooltip(target).
				SingleLine().TruncateMiddle().Width(width).FontSize(12).TextColor(pal.speaker)
		}
	})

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
