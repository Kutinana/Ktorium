package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

type tagFieldDraft struct {
	value, original string
}

type tagSettingsPage struct {
	query, preedit, fieldPreedit string
	name                         string
	inputs                       map[string]*tagFieldDraft
}

func (a *lab) selectTagCatalog(path string) bool {
	changed := a.tagCatalog.path != path
	if changed {
		if a.tagCatalogs == nil {
			a.tagCatalogs = make(map[string]tagCatalogState)
		}
		if a.tagCatalog.path != "" {
			a.tagCatalogs[a.tagCatalog.path] = a.tagCatalog
		}
		a.tagCatalog = a.tagCatalogs[path]
		delete(a.tagCatalogs, path)
	}
	return a.tagCatalog.refresh(path) || changed
}

func (a *lab) tagsSummary() string {
	state := &a.tagCatalog
	switch {
	case state.file.err != nil:
		return tr("tagsBadFormat")
	case state.draft == nil:
		return tr("tagsNoCatalog")
	default:
		return counted("tagsCount", len(state.draft.tags))
	}
}

func (a *lab) tagCatalogChanged() {
	a.problems.scanPending = true
	a.problems.forceScan = true
	a.previewSession.recalculate = a.previewSession.client != nil
	a.ui.Invalidate()
}

func (a *lab) tagSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	s, state := a.settingsPage, &a.tagCatalog
	if a.projectContext().tagManifestPath() == "" {
		a.overviewEmpty(c, pal, width, content, tr("tagsNeedsSave"), settingAction{name: tr("tagsCreateCatalog")})
		return
	}
	if state.file.err != nil {
		f := state.file
		label := speakerMessage("tagsFormatError", map[string]any{"line": f.line, "reason": tagCatalogReason(f.err)})
		text := newPreviewText(label, interfaceFont(13, 19, 400), width-16, 0, 0)
		content.add("tags-error", text.box.H+16, func() {
			ui.Box(c).Width(width).Height(text.box.H + 16).Padding(8).Radius(8).
				Background(errorInk(pal.dark).Alpha(.08)).Children(func() {
				settingsFormText(c, label, text, width-16, errorInk(pal.dark))
			})
		})
		content.space(8)
		content.add("tags-reveal", 28, func() {
			a.settingButton(c, pal, "tags-reveal", settingAction{name: tr("assetsReveal"), run: func() {
				a.openOverviewPath(state.path, true)
			}})
		})
		return
	}
	if state.draft == nil {
		a.overviewEmpty(c, pal, width, content, tr("tagsMissing"), settingAction{name: tr("tagsCreateCatalog"), run: a.createTagCatalog})
		return
	}
	if s.child != 0 && state.draft.tags.index(s.tags.name) >= 0 {
		a.tagDetails(c, pal, width, content, state.draft, s.tags.name)
		return
	}
	a.tagList(c, pal, width, content, state.draft)
}

func (a *lab) tagList(c *ui.Context, pal palette, width float32, content *settingsContent, catalog *tagCatalog) {
	s := a.settingsPage
	if tagCheckOff(a.doc.Editor) {
		label, action := tr("tagsCheckDisabled"), tr("tagsEnableCheck")
		noteWidth := max(1, width-settingLabelWidth(c, action, 12)-12)
		note := newPreviewText(label, interfaceFont(11, 16, 400), noteWidth, 0, 0)
		height := max(24, note.box.H)
		content.add("tags-enable-check", height, func() {
			ui.Row(c).Width(width).Height(height).AlignItems(ui.Center).Gap(12).Children(func() {
				settingsFormText(c, label, note, noteWidth, pal.speaker)
				a.settingTextButton(c, pal, "tags-enable-check", action, a.enableTagCheck).AlignSelf(ui.Center)
			})
		})
		content.space(8)
	}
	if len(catalog.tags) == 0 {
		a.overviewEmpty(c, pal, width, content, tr("tagsEmpty"), settingAction{name: tr("tagsCreate"), run: func() { a.createTag("") }})
		return
	}
	content.add("tags-search-row", 32, func() {
		if s.collectFocus && s.focusFirst && s.pendingFocus == nil {
			s.pendingFocus = s.control("tags-search")
		}
		action := settingAction{name: tr("tagsCreate"), run: func() { a.createTag("") }}
		searchWidth := max(1, width-settingButtonWidth(c, action)-8)
		ui.Row(c).Width(width).Height(32).Gap(8).AlignItems(ui.Center).Children(func() {
			pageSearch(c, "tags-search", searchWidth, pal, &s.tags.query, tr("tagsSearch"),
				s.focusControl("tags-search"), &s.tags.preedit, new(bool), s.scroll.reset, a.handleApplicationOverlayKey)
			a.settingButton(c, pal, "tags-create", action).AlignSelf(ui.Center)
		})
	})
	content.space(8)
	query := strings.TrimSpace(searchQuery(s.tags.query, s.tags.preedit))
	var count int
	for _, tag := range catalog.tags {
		if !matchesSettingsText(query, tag.name) {
			continue
		}
		count++
		key := "tag-row-" + tag.name
		_, params := catalog.declaration(tag.name)
		uses := len(a.tagUses(tag.name))
		content.add(key, 36, func() {
			a.settingsNavigationRow(c, pal, width, key, tag.name, counted("tagsParameterCount", len(params))+
				" · "+assetUseLabel(uses), false, func() { a.openTagDetails(tag.name, key) })
		})
	}
	if count != 0 {
		return
	}
	if tagIdentifier.MatchString(query) && availableTagName(catalog.tags, query, "") {
		content.add("tags-create-query", 36, func() {
			label := speakerMessage("tagsCreateNamed", map[string]any{"name": query})
			a.settingsNavigationRow(c, pal, width, "tags-create-query", label, "", false, func() { a.createTag(query) })
		})
	} else {
		overviewNote(c, pal, width, content, tr("tagsNoMatches"))
	}
}

func availableTagName(tags tagObject, name, except string) bool {
	return !slices.ContainsFunc(tags, func(field tagField) bool {
		return field.name != except && strings.EqualFold(field.name, name)
	})
}

func (a *lab) tagUses(name string) []int {
	e, b := a.doc.Editor, &a.assetBrowser
	if b.editor != e || b.text != e.Text {
		return collectScriptReferences(e, "", a.stageConfig).tags[strings.ToLower(name)]
	}
	return b.references.tags[strings.ToLower(name)]
}

func (a *lab) openTagDetails(name, back string) {
	s := a.settingsPage
	a.navigateSettings(settingsTarget{category: "tags", child: 1}, 1, back)
	s.tags.name, s.tags.inputs = name, nil
	s.pendingFocus = s.control("tag-name")
}

func (a *lab) tagDetails(c *ui.Context, pal palette, width float32, content *settingsContent, catalog *tagCatalog, name string) {
	s := a.settingsPage
	_, params := catalog.declaration(name)
	content.heading(c, pal, tr("tagsName"))
	content.add("tag-name", 30, func() {
		a.tagNameInput(c, pal, "tag-name", tr("tagsName"), name, width, func(value string) string {
			return tagNameError(catalog.tags, name, value)
		}, func(value string) { a.renameTag(name, value) })
	})
	a.tagInputError(c, pal, content, "tag-name", func(value string) string {
		return tagNameError(catalog.tags, name, value)
	})
	content.space(4)
	content.add("tag-example", 23, func() {
		previewName := name
		if field := s.tags.inputs["tag-name"]; field != nil && tagNameError(catalog.tags, name, field.value) == "" {
			previewName = field.value
		}
		displayParams := slices.Clone(params)
		for i, param := range params {
			if field := s.tags.inputs[tagParamKey(i)]; field != nil && paramNameError(params, i, field.value) == "" {
				displayParams[i] = slices.Clone(param)
				displayParams[i].set("name", field.value)
			}
		}
		example := tagExample(previewName, displayParams, pal)
		ui.RichText(c, example...).Width(width).Font(sourceFont().Family).FontSize(12.5).TextColor(pal.text).
			SingleLine().Tooltip(tagExampleText(example))
	})
	content.space(12)
	content.heading(c, pal, tr("tagsParameters"))
	for i, param := range params {
		a.tagParameter(c, pal, width, content, name, params, i, param)
	}
	content.add("tag-add-parameter", 30, func() {
		a.settingButton(c, pal, "tag-add-parameter", settingAction{name: tr("tagsAddParameter"), run: func() {
			a.changeTagParameters(name, func(params []tagObject) ([]tagObject, error) {
				newName := nextTagName("param", func(value string) bool { return paramNameError(params, -1, value) == "" })
				var param tagObject
				param.set("name", newName)
				param.set("type", "string")
				param.set("positional", true)
				return append(params, param), nil
			})
		}})
	})
	content.space(14)
	lines := a.tagUses(name)
	content.add("tag-usage", 30, func() {
		ui.Row(c).Size(width, 30).AlignItems(ui.Center).Gap(10).Children(func() {
			if len(lines) == 0 {
				ui.Text(c, tr("tagsNeverUsed")).FontSize(12).TextColor(pal.speaker)
				return
			}
			jump := func() { a.jumpToOverviewUse("tag-"+strings.ToLower(name), lines) }
			ui.Text(c, tr("tagsInScript")).FontSize(12).TextColor(pal.speaker)
			a.settingTextButton(c, pal, "tag-jump", assetUseLabel(len(lines)), jump)
		})
	})
	content.space(12)
	content.add("tag-delete", 30, func() {
		a.settingButton(c, pal, "tag-delete", settingAction{name: tr("tagsDelete"), risk: true, run: func() { a.confirmTagDelete(name) }})
	})
}

func tagExample(name string, params []tagObject, pal palette) []ui.Span {
	spans := []ui.Span{{Text: "#." + name + "("}}
	for i, param := range params {
		if i != 0 {
			spans = append(spans, ui.Span{Text: ", "})
		}
		name := tagString(param, "name")
		value := name
		switch tagString(param, "type") {
		case "number":
			value = "1"
		case "boolean":
			value = "true"
		case "parameterized":
			value = name + "()"
		}
		if !tagBool(param, "positional") {
			value = name + "=" + value
		}
		ink := pal.text
		if !tagBool(param, "required") {
			ink = pal.speaker.Alpha(.60)
		}
		spans = append(spans, ui.Span{Text: value, Color: ink})
	}
	return append(spans, ui.Span{Text: ")"})
}

func tagExampleText(spans []ui.Span) string {
	var result strings.Builder
	for _, span := range spans {
		result.WriteString(span.Text)
	}
	return result.String()
}

func tagParamKey(index int) string { return "tag-param-name-" + strconv.Itoa(index) }

func (a *lab) tagParameter(c *ui.Context, pal palette, width float32, content *settingsContent,
	tag string, params []tagObject, index int, param tagObject) {
	name := tagString(param, "name")
	key := tagParamKey(index)
	validate := func(value string) string { return paramNameError(params, index, value) }
	change := func(field string, value any) {
		a.editTagParameter(tag, name, index, func(params []tagObject, at int) ([]tagObject, error) {
			if field == "name" && paramNameError(params, at, value.(string)) != "" {
				return nil, fmt.Errorf("%s", paramNameError(params, at, value.(string)))
			}
			params[at].set(field, value)
			return params, nil
		})
	}
	content.add(key, 32, func() {
		ui.Row(c).Width(width).Height(32).Gap(5).AlignItems(ui.Center).Children(func() {
			deleteLabel := tr("tagsDeleteParameter")
			const moveWidth = 24
			buttonWidths := settingLabelWidth(c, deleteLabel, 11) + 2*moveWidth + 12
			a.tagNameInput(c, pal, key, tr("tagsParameterName"), name, max(1, width-buttonWidths-15),
				validate, func(value string) { change("name", value) })
			for i, arrow := range []struct {
				direction ui.Key
				label     string
				delta     int
			}{
				{ui.KeyUp, tr("tagsMoveUp"), -1}, {ui.KeyDown, tr("tagsMoveDown"), 1},
			} {
				destination := index + arrow.delta
				disabled := destination < 0 || destination >= len(params)
				a.settingsArrow(c, pal, fmt.Sprintf("%s-move-%d", key, i), arrow.label, arrow.direction, disabled,
					func() {
						a.editTagParameter(tag, name, index, func(params []tagObject, at int) ([]tagObject, error) {
							to := at + arrow.delta
							if to >= 0 && to < len(params) {
								params[at], params[to] = params[to], params[at]
							}
							return params, nil
						})
					}).Size(moveWidth, 24).HandleInput(a.handleApplicationOverlayKey)
			}
			a.settingActionButton(c, pal, key+"-delete", settingAction{name: deleteLabel, run: func() {
				a.editTagParameter(tag, name, index, func(params []tagObject, at int) ([]tagObject, error) {
					return slices.Delete(params, at, at+1), nil
				})
			}}, 24, 5, 11)
		})
	})
	a.tagInputError(c, pal, content, key, validate)
	content.add(key+"-type", 34, func() {
		kind := tagString(param, "type")
		if kind == "" {
			kind = "any"
		}
		row := settingRow{id: key + "-type", name: tr("tagsType")}
		for _, option := range []settingOption{{"string", "tagsString"}, {"number", "tagsNumber"}, {"boolean", "tagsBoolean"}, {"parameterized", "tagsParameterized"}, {"any", "tagsAny"}} {
			row.options = append(row.options, settingChoice{option.name, kind == option.value, func() { change("type", option.value) }})
		}
		ui.Row(c).Width(width).Height(34).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, row.name).FontSize(12).TextColor(pal.speaker)
			available := max(1, width-settingLabelWidth(c, row.name, 12)-10)
			controlWidth := measureSettingControl(c, row)
			if controlWidth > available {
				a.settingChoiceDropdown(c, pal, row, min(available, settingsDropdownWidth(c, activeSettingChoice(row))))
			} else {
				a.settingControl(c, pal, row, controlWidth, false)
			}
		})
	})
	content.add(key+"-flags", 32, func() {
		ui.Row(c).Width(width).Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
			for _, flag := range []settingOption{{"required", "tagsRequired"}, {"positional", "tagsPositional"}} {
				on := tagBool(param, flag.value)
				ui.Box(c).Key(flag.value).Size(36, 20).Shrink(0).Children(func() {
					a.settingToggle(c, pal, settingRow{id: key + "-" + flag.value, name: tr(flag.name), on: on, toggle: func() { change(flag.value, !on) }})
				})
				ui.Text(c, tr(flag.name)).FontSize(12).TextColor(pal.speaker).MarginRight(6).SingleLine()
			}
		})
	})
	content.add(key+"-rule", 11, func() { ui.Box(c).Width(width).Height(1).MarginTop(4).Background(pal.text.Alpha(.08)) })
}

func tagNameError(tags tagObject, name, value string) string {
	switch {
	case !tagIdentifier.MatchString(value):
		return tr("tagsNameRule")
	case !availableTagName(tags, value, name):
		return tr("tagsDuplicateName")
	default:
		return ""
	}
}

func paramNameError(params []tagObject, index int, value string) string {
	if !tagIdentifier.MatchString(value) {
		return tr("tagsNameRule")
	}
	for i, param := range params {
		if i != index && strings.EqualFold(tagString(param, "name"), value) {
			return tr("tagsDuplicateParameter")
		}
	}
	return ""
}

func (a *lab) tagNameInput(c *ui.Context, pal palette, key, label, original string, width float32,
	validate func(string) string, save func(string)) ui.Element {
	s := &a.settingsPage.tags
	if s.inputs == nil {
		s.inputs = make(map[string]*tagFieldDraft)
	}
	draft := s.inputs[key]
	if draft == nil || draft.original != original && draft.value == draft.original {
		draft = &tagFieldDraft{value: original, original: original}
		s.inputs[key] = draft
	}
	commit := func() {
		value := draft.value
		if value == draft.original || validate(value) != "" {
			return
		}
		draft.original = value
		save(value)
	}
	c.Key(key)
	input := ui.TextInputBase(c, &draft.value).Label(label).Size(width, 28).MinWidth(0).PaddingX(8).Radius(6).
		Font(sourceFont().Family).FontSize(12.5).Background(popupFill(pal)).
		TextColor(pal.text).CaretColor(pal.text).FocusRing(false).
		Bind(a.settingsPage.focusControl(key)).HandleInput(a.handleApplicationOverlayKey).
		OnTextKey(func(event ui.TextKey) bool {
			if a.handleTagHistoryKey(event.Mods, event.Key) {
				return true
			}
			if event.Key != ui.KeyEnter || event.Mods != 0 || s.fieldPreedit != "" {
				return false
			}
			draft.value = event.Text()
			commit()
			return true
		}).ObserveInput(func(event ui.InputEvent) { trackSearchPreedit(event, &s.fieldPreedit) })
	if !a.settingsPage.paintingOutgoing && input.FocusLeft() {
		s.fieldPreedit = ""
		commit()
		c.AnimationFrame()
	}
	border := pal.text.Alpha(.12)
	if draft.value != original && validate(draft.value) != "" {
		border = errorInk(pal.dark)
	} else if input.Focused() {
		border = pal.text.Alpha(.40)
	}
	return input.Border(1, border)
}

func (a *lab) tagInputError(c *ui.Context, pal palette, content *settingsContent, key string, validate func(string) string) {
	if field := a.settingsPage.tags.inputs[key]; field != nil && field.original != field.value {
		if message := validate(field.value); message != "" {
			content.add("", 20, func() { ui.Text(c, message).FontSize(12).TextColor(errorInk(pal.dark)).SingleLine() })
		}
	}
}

func (a *lab) finishTagInput() {
	s := &a.settingsPage.tags
	catalog := a.tagCatalog.draft
	if catalog == nil || catalog.tags.index(s.name) < 0 || a.tagCatalog.file.err != nil || len(s.inputs) == 0 {
		return
	}
	_, params := catalog.declaration(s.name)
	for i, param := range params {
		if draft := s.inputs[tagParamKey(i)]; draft != nil && draft.value != draft.original && paramNameError(params, i, draft.value) == "" {
			value := draft.value
			draft.original = value
			a.editTagParameter(s.name, tagString(param, "name"), i, func(params []tagObject, at int) ([]tagObject, error) {
				params[at].set("name", value)
				return params, nil
			})
		}
	}
	if draft := s.inputs["tag-name"]; draft != nil && draft.value != draft.original && tagNameError(catalog.tags, s.name, draft.value) == "" {
		draft.original = draft.value
		a.renameTag(s.name, draft.value)
	}
	s.inputs, s.fieldPreedit = nil, ""
}

func nextTagName(prefix string, available func(string) bool) string {
	for i := 1; ; i++ {
		name := prefix
		if i > 1 {
			name += strconv.Itoa(i)
		}
		if available(name) {
			return name
		}
	}
}

func (a *lab) createTagCatalog() {
	if a.tagCatalog.path == "" || a.tagCatalog.path != a.projectContext().tagManifestPath() {
		return
	}
	err := a.tagCatalog.create()
	a.showTagSave(err)
	a.tagPoll = time.Time{}
}

func (a *lab) createTag(name string) {
	catalog := a.tagCatalog.draft
	if catalog == nil {
		return
	}
	if name == "" {
		name = nextTagName("tag", func(value string) bool { return availableTagName(catalog.tags, value, "") })
	}
	err := a.editTag(func(c *tagCatalog) error {
		if !availableTagName(c.tags, name, "") {
			return fmt.Errorf("%s", tr("tagsDuplicateName"))
		}
		c.tags.set(name, tagObject{})
		return nil
	}, "", name)
	if err == nil || a.tagCatalog.draft.tags.index(name) >= 0 {
		a.openTagDetails(name, "tag-row-"+name)
	}
}

func (a *lab) editTag(edit tagEdit, oldName, newName string) error {
	if a.tagCatalog.path != a.projectContext().tagManifestPath() || a.tagCatalog.file.err != nil {
		return fmt.Errorf("%s", tr("tagsChanged"))
	}
	err := a.tagCatalog.apply(edit, oldName, newName)
	a.showTagSave(err)
	return err
}

func (a *lab) changeTagParameters(tag string, change func([]tagObject) ([]tagObject, error)) {
	a.editTag(func(c *tagCatalog) error {
		object, params := c.declaration(tag)
		if object == nil {
			return fmt.Errorf("%s", tr("tagsChanged"))
		}
		params, err := change(params)
		if err != nil {
			return err
		}
		object.set("params", params)
		c.tags.set(tag, object)
		return nil
	}, tag, tag)
}

func (a *lab) editTagParameter(tag, name string, index int, change func([]tagObject, int) ([]tagObject, error)) {
	a.changeTagParameters(tag, func(params []tagObject) ([]tagObject, error) {
		if index >= len(params) || tagString(params[index], "name") != name {
			index = slices.IndexFunc(params, func(param tagObject) bool { return tagString(param, "name") == name })
			if index < 0 {
				return nil, fmt.Errorf("%s", tr("tagsChanged"))
			}
		}
		return change(params, index)
	})
}

func (a *lab) renameTag(old, name string) {
	path := a.tagCatalog.path
	rename := func() {
		if a.tagCatalog.path != path || a.projectContext().tagManifestPath() != path {
			return
		}
		a.editTag(func(c *tagCatalog) error {
			if message := tagNameError(c.tags, old, name); message != "" {
				return fmt.Errorf("%s", message)
			}
			if i := c.tags.index(old); i >= 0 {
				c.tags[i].name = name
				return nil
			}
			return fmt.Errorf("%s", tr("tagsChanged"))
		}, old, name)
		if a.settingsPage.tags.name == old && a.tagCatalog.draft.tags.index(name) >= 0 {
			a.settingsPage.tags.name, a.settingsPage.tags.inputs = name, nil
		}
	}
	if uses := len(a.tagUses(old)); uses != 0 {
		detail := "tagsRenameUses"
		if strings.EqualFold(old, name) {
			detail = "tagsRenameKeepChecks"
		}
		a.files.confirm = &fileConfirmation{
			Title:   speakerMessage("tagsRenameConfirm", map[string]any{"old": old, "name": name}),
			Detail:  speakerMessage(detail, map[string]any{"count": uses, "name": old}),
			Primary: tr("tagsRename"), run: rename,
			cancel: func() { delete(a.settingsPage.tags.inputs, "tag-name") },
		}
		a.ui.Invalidate()
		return
	}
	rename()
}

func (a *lab) confirmTagDelete(name string) {
	path := a.tagCatalog.path
	a.files.confirm = &fileConfirmation{
		Title:   speakerMessage("tagsDeleteConfirm", map[string]any{"name": name}),
		Detail:  speakerMessage("tagsDeleteNote", map[string]any{"name": name}),
		Primary: tr("tagsDeleteParameter"), run: func() {
			if a.tagCatalog.path != path {
				return
			}
			a.editTag(func(c *tagCatalog) error {
				if at := c.tags.index(name); at >= 0 {
					c.tags = slices.Delete(c.tags, at, at+1)
					return nil
				}
				return fmt.Errorf("%s", tr("tagsChanged"))
			}, name, "")
			if a.tagCatalog.draft.tags.index(name) < 0 {
				a.backSettingsPage()
			}
		},
	}
	a.ui.Invalidate()
}

func (a *lab) showTagSave(err error) {
	if err != nil {
		a.showFileToast(speakerMessage("tagsSaveFailed", map[string]any{"reason": tagCatalogReason(err)}))
		a.files.toast.aboveSettings = true
		if len(a.tagCatalog.pending) != 0 {
			path := a.tagCatalog.path
			a.files.toast.Actions = []fileNoticeAction{{tr("tagsRetry"), func() {
				if path == a.projectContext().tagManifestPath() && path == a.tagCatalog.path {
					a.showTagSave(a.tagCatalog.save())
				}
			}}}
		}
		return
	}
	a.tagCatalogChanged()
	label := tr("tagsSaved")
	if a.files.toast.Text != label || !a.files.toast.aboveSettings {
		a.showFileToastFor(label, actionToastHold)
	}
	a.files.toast.aboveSettings = true
	path := a.tagCatalog.path
	a.files.toast.Valid = func() bool {
		return a.tagCatalog.path == path && a.projectContext().tagManifestPath() == path && len(a.tagCatalog.past) != 0
	}
	a.files.toast.Actions = []fileNoticeAction{{tr("tagsUndo"), func() { a.tagHistory(false) }}}
}

func (a *lab) handleTagHistoryKey(mods ui.Modifiers, key ui.Key) bool {
	if (mods != ui.Ctrl && mods != ui.Super && mods != ui.Ctrl|ui.Shift && mods != ui.Super|ui.Shift) ||
		(key != ui.KeyZ && key != ui.KeyY) || a.overlayComposing() || a.files.confirm != nil ||
		!a.settingsPage.open || a.settingsPage.category != "tags" || a.commandPalette.open {
		return false
	}
	a.tagHistory(key == ui.KeyY || mods&ui.Shift != 0)
	return true
}

func (a *lab) tagHistory(redo bool) {
	if a.tagCatalog.path == "" || a.tagCatalog.path != a.projectContext().tagManifestPath() || a.tagCatalog.file.err != nil {
		return
	}
	entry, changed, err := a.tagCatalog.history(redo)
	if err != nil {
		a.showTagSave(err)
	} else if changed {
		a.showTagSave(nil)
	}
	if !changed {
		return
	}
	s := a.settingsPage
	from, to := entry.afterName, entry.beforeName
	if redo {
		from, to = to, from
	}
	s.tags.inputs = nil
	if s.category == "tags" && s.child != 0 && s.tags.name == from {
		if to == "" {
			a.backSettingsPage()
		} else {
			s.tags.name = to
		}
	}
}

func (a *lab) enableTagCheck() {
	if a.client.marked != nil {
		return
	}
	e := a.doc.Editor
	if line, start, end := tagCheckOffRange(e); line >= 0 {
		if e.ApplyScriptSettingsEdits(ktory.ScriptSettingsEdit{Start: start, End: end, Text: "on"}) {
			a.tagCatalogChanged()
		}
	}
}
