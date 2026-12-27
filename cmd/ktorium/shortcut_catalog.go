package main

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

type shortcutCommand struct {
	ID, NameKey, GroupKey, Keywords string
	Defaults                        []shortcutChord
}

func (c shortcutCommand) Name() string  { return tr(c.NameKey) }
func (c shortcutCommand) Group() string { return tr(c.GroupKey) }

var shortcutCommands = []shortcutCommand{
	{"file.new", "commandFileNew", "chromeFile", "new document script", []shortcutChord{{ui.Ctrl, ui.KeyN}}},
	{"file.newProject", "commandFileNewProject", "chromeFile", "new project workspace template wizard folder", []shortcutChord{{ui.Ctrl | ui.Shift, ui.KeyN}}},
	{"file.open", "commandFileOpen", "chromeFile", "open document script", []shortcutChord{{ui.Ctrl, ui.KeyO}}},
	{"file.openProject", "commandFileOpenProject", "chromeFile", "open project workspace folder", []shortcutChord{{ui.Ctrl | ui.Shift, ui.KeyO}}},
	{"file.projectFiles", "commandFileProjectFiles", "chromeFile", "project files workspace sidebar", nil},
	{"file.closeProject", "commandFileCloseProject", "chromeFile", "close project workspace folder", nil},
	{"file.save", "commandFileSave", "chromeFile", "save write document", []shortcutChord{{ui.Ctrl, ui.KeyS}}},
	{"file.saveAs", "commandFileSaveAs", "chromeFile", "save as copy document", []shortcutChord{{ui.Ctrl | ui.Shift, ui.KeyS}}},
	{"file.history", "commandFileHistory", "chromeScript", "history snapshots backups", nil},
	{"file.snapshot", "commandFileSnapshot", "chromeScript", "take snapshot save history", nil},
	{"file.exportTranslations", "commandFileExportTranslations", "chromeFile", "export translation csv", nil},
	{"file.exportProjectTranslations", "commandFileExportProjectTranslations", "chromeFile", "export project translation csv", nil},
	{"file.exportWeb", "commandFileExportWeb", "chromeFile", "export html h5 web", nil},
	{"file.exportZip", "commandFileExportZip", "chromeFile", "export project archive zip", nil},
	{"file.importAssets", "commandFileImportAssets", "chromeFile", "import assets images audio files", nil},
	{"file.importAssetFolder", "commandFileImportAssetFolder", "chromeFile", "import assets folder directory", nil},
	{"file.importTranslations", "commandFileImportTranslations", "chromeFile", "import translation csv", nil},
	{"file.translationRecovery", "commandFileTranslationRecovery", "chromeFile", "translation csv recovery rollback backup report", nil},
	{"file.clearRecent", "commandFileClearRecent", "chromeFile", "recent files history clear", nil},
	{"file.reveal", "commandFileReveal", "chromeFile", "reveal explorer finder folder file path", nil},
	{"edit.undo", "commandEditUndo", "chromeEdit", "undo revert history", []shortcutChord{{ui.Ctrl, ui.KeyZ}}},
	{"edit.redo", "commandEditRedo", "chromeEdit", "redo history", []shortcutChord{{ui.Ctrl, ui.KeyY}, {ui.Ctrl | ui.Shift, ui.KeyZ}}},
	{"edit.cut", "commandEditCut", "chromeEdit", "cut clipboard", []shortcutChord{{ui.Ctrl, ui.KeyX}}},
	{"edit.copy", "commandEditCopy", "chromeEdit", "copy clipboard", []shortcutChord{{ui.Ctrl, ui.KeyC}}},
	{"edit.paste", "commandEditPaste", "chromeEdit", "paste clipboard", []shortcutChord{{ui.Ctrl, ui.KeyV}}},
	{"edit.selectAll", "commandEditSelectAll", "chromeEdit", "select all", []shortcutChord{{ui.Ctrl, ui.KeyA}}},
	{"edit.find", "commandEditFind", "chromeEdit", "find search", []shortcutChord{{ui.Ctrl, ui.KeyF}}},
	{"edit.findInFiles", "commandEditFindInFiles", "chromeEdit", "find in files project search workspace", []shortcutChord{{ui.Ctrl | ui.Alt, ui.KeyF}}},
	{"edit.replace", "commandEditReplace", "chromeEdit", "replace search", []shortcutChord{{ui.Ctrl, ui.KeyH}}},
	{"edit.choiceLoop", "commandEditChoiceLoop", "chromeEdit", "choice option loop", []shortcutChord{{ui.Ctrl | ui.Shift, ui.KeyL}}},
	{"edit.repeatOption", "commandEditRepeatOption", "chromeEdit", "repeat choice option", []shortcutChord{{ui.Ctrl | ui.Shift, ui.KeyR}}},
	{"edit.deleteOption", "commandEditDeleteOption", "chromeEdit", "delete remove choice option", nil},
	{"edit.deleteChoice", "commandEditDeleteChoice", "chromeEdit", "delete remove choice group", nil},
	{"edit.insertOption", "commandEditInsertOption", "chromeEdit", "insert add choice option", nil},
	{"edit.insertRepeatOption", "commandEditInsertRepeatOption", "chromeEdit", "insert add repeat choice option", nil},
	{"edit.insertChoice", "commandEditInsertChoice", "chromeEdit", "insert new choice group", nil},
	{"edit.insertLoopChoice", "commandEditInsertLoopChoice", "chromeEdit", "insert new loop choice group", nil},
	{"edit.insertSection", "commandEditInsertSection", "chromeEdit", "insert new section", nil},
	{"edit.insertBreak", "commandEditInsertBreak", "chromeEdit", "break exit loop", nil},
	{"edit.insertJump", "commandEditInsertJump", "chromeEdit", "jump goto section", nil},
	{"edit.insertCall", "commandEditInsertCall", "chromeEdit", "call section", nil},
	{"edit.indent", "commandEditIndent", "chromeEdit", "indent increase nesting", []shortcutChord{{ui.Ctrl, ui.KeyBracketRight}}},
	{"edit.outdent", "commandEditOutdent", "chromeEdit", "outdent decrease nesting", []shortcutChord{{ui.Ctrl, ui.KeyBracketLeft}}},
	{"nav.preview", "commandNavPreview", "chromeNavigation", "jump goto preview cursor", []shortcutChord{{ui.Ctrl, ui.KeyJ}}},
	{"nav.start", "commandNavStart", "chromeNavigation", "start beginning outline", nil},
	{"script.speakers", "commandScriptSpeakers", "chromeScript", "speaker character names cast", nil},
	{"script.languages", "commandScriptLanguages", "chromeScript", "language locale translation", nil},
	{"script.problems", "commandScriptProblems", "chromeScript", "problems errors warnings", nil},
	{"script.assets", "commandScriptAssets", "chromeScript", "asset media image background portrait audio", nil},
	{"script.statistics", "commandScriptStatistics", "chromeScript", "statistics word count sections", nil},
	{"script.tags", "commandScriptTags", "chromeScript", "tag catalog manifest parameters", nil},
	{"script.nextProblem", "commandScriptNextProblem", "chromeScript", "next problem error", nil},
	{"script.previousProblem", "commandScriptPreviousProblem", "chromeScript", "previous problem error", nil},
	{"script.newSpeaker", "commandScriptNewSpeaker", "chromeScript", "new speaker character", nil},
	{"script.declareSpeakers", "commandScriptDeclareSpeakers", "chromeScript", "declare missing speakers character", nil},
	{"view.writing", "commandViewWriting", "chromeDisplay", "writing view prose", []shortcutChord{{ui.Ctrl, ui.Key1}}},
	{"view.performance", "commandViewPerformance", "chromeDisplay", "performance view", []shortcutChord{{ui.Ctrl, ui.Key2}}},
	{"view.translation", "commandViewTranslation", "chromeDisplay", "translation view", []shortcutChord{{ui.Ctrl, ui.Key3}}},
	{"view.script", "commandViewScript", "chromeDisplay", "script source view", []shortcutChord{{ui.Ctrl, ui.Key4}}},
	{"view.structure", "commandViewStructure", "chromeDisplay", "structure graph branch view", []shortcutChord{{ui.Ctrl, ui.Key5}}},
	{"view.preview", "commandViewPreview", "chromeDisplay", "toggle preview panel", []shortcutChord{{ui.Ctrl, ui.KeyBackslash}}},
	{"view.previewText", "commandViewPreviewText", "chromeDisplay", "preview text mode", nil},
	{"view.previewStage", "commandViewPreviewStage", "chromeDisplay", "preview stage mode", []shortcutChord{{ui.Ctrl | ui.Shift, ui.KeyBackslash}}},
	{"view.typewriter", "commandViewTypewriter", "chromeDisplay", "typewriter scroll", []shortcutChord{{ui.Ctrl, ui.KeyT}}},
	{"view.focus", "commandViewFocus", "chromeDisplay", "focus mode", []shortcutChord{{ui.Ctrl | ui.Shift, ui.KeyF}}},
	{"view.zoomIn", "commandViewZoomIn", "chromeDisplay", "zoom in increase size", []shortcutChord{{ui.Ctrl, ui.KeyEqual}, {ui.Ctrl | ui.Shift, ui.KeyEqual}}},
	{"view.zoomOut", "commandViewZoomOut", "chromeDisplay", "zoom out decrease size", []shortcutChord{{ui.Ctrl, ui.KeyMinus}}},
	{"view.zoomReset", "commandViewZoomReset", "chromeDisplay", "reset zoom size", []shortcutChord{{ui.Ctrl, ui.Key0}}},
	{"app.commandPalette", "commandAppCommandPalette", "shortcutGroupApp", "command palette action", []shortcutChord{{ui.Ctrl, ui.KeyP}, {ui.Ctrl | ui.Shift, ui.KeyP}}},
	{"app.docs", "commandAppDocs", "shortcutGroupApp", "documentation docs guide manual help website", []shortcutChord{{0, ui.KeyF1}}},
	{"app.syntaxReference", "commandAppSyntaxReference", "shortcutGroupApp", "syntax reference ktory language", nil},
	{"app.reportIssue", "commandAppReportIssue", "shortcutGroupApp", "report issue bug feedback github", nil},
	{"app.about", "commandAppAbout", "shortcutGroupApp", "about version license", nil},
	{"app.settings", "commandAppSettings", "shortcutGroupApp", "settings preferences configuration", []shortcutChord{{ui.Ctrl, ui.KeyComma}}},
	{"app.menuFile", "commandAppMenuFile", "shortcutGroupApp", "file menu", []shortcutChord{{ui.Alt, ui.Key1}}},
	{"app.menuEdit", "commandAppMenuEdit", "shortcutGroupApp", "edit menu", []shortcutChord{{ui.Alt, ui.Key2}}},
	{"app.menuNavigation", "commandAppMenuNavigation", "shortcutGroupApp", "navigation menu", []shortcutChord{{ui.Alt, ui.Key3}}},
	{"app.menuScript", "commandAppMenuScript", "shortcutGroupApp", "script inspector document", []shortcutChord{{ui.Alt, ui.Key4}}},
	{"app.menuDisplay", "commandAppMenuDisplay", "shortcutGroupApp", "display view menu", []shortcutChord{{ui.Alt, ui.Key5}}},
	{"app.menuHelp", "commandAppMenuHelp", "shortcutGroupApp", "help menu", nil},
}

type fixedShortcut struct {
	NameKey, GroupKey string
	Keys              []shortcutChord
	TextKey           string
}

func (s fixedShortcut) Name() string  { return tr(s.NameKey) }
func (s fixedShortcut) Group() string { return tr(s.GroupKey) }

func (s fixedShortcut) Bindings() [][]string {
	keys := make([][]string, 0, len(s.Keys)+1)
	for _, chord := range s.Keys {
		keys = append(keys, chord.Parts())
	}
	if s.TextKey != "" {
		if s.TextKey == "shortcutClick" {
			modifier := "Ctrl"
			if runtime.GOOS == "darwin" {
				modifier = "⌘"
			}
			return append(keys, []string{modifier, tr(s.TextKey)})
		}
		keys = append(keys, []string{s.TextKey})
	}
	return keys
}

var fixedShortcuts = platformFixedShortcuts([]fixedShortcut{
	{"shortcutEditMove", "chromeEdit", []shortcutChord{{0, ui.KeyLeft}, {0, ui.KeyRight}, {0, ui.KeyUp}, {0, ui.KeyDown}}, ""},
	{"shortcutEditSelect", "chromeEdit", []shortcutChord{{ui.Shift, ui.KeyLeft}, {ui.Shift, ui.KeyRight}, {ui.Shift, ui.KeyUp}, {ui.Shift, ui.KeyDown}}, ""},
	{"shortcutEditWord", "chromeEdit", []shortcutChord{{ui.Ctrl, ui.KeyLeft}, {ui.Ctrl, ui.KeyRight}}, ""},
	{"shortcutEditLineEdge", "chromeEdit", []shortcutChord{{0, ui.KeyHome}, {0, ui.KeyEnd}}, ""},
	{"shortcutEditDocumentEdge", "chromeEdit", []shortcutChord{{ui.Ctrl, ui.KeyHome}, {ui.Ctrl, ui.KeyEnd}}, ""},
	{"shortcutEditDeleteCharacter", "chromeEdit", []shortcutChord{{0, ui.KeyBackspace}, {0, ui.KeyDelete}}, ""},
	{"shortcutEditDeleteWord", "chromeEdit", []shortcutChord{{ui.Ctrl, ui.KeyBackspace}, {ui.Ctrl, ui.KeyDelete}}, ""},
	{"shortcutEditPairJump", "chromeEdit", []shortcutChord{{0, ui.KeyTab}}, ""},
	{"shortcutEditSingleDelete", "chromeEdit", []shortcutChord{{ui.Shift, ui.KeyBackspace}, {ui.Shift, ui.KeyDelete}}, ""},
	{"shortcutEditCancelDeletion", "chromeEdit", []shortcutChord{{0, ui.KeyEscape}}, ""},
	{"shortcutEditFindNext", "chromeEdit", []shortcutChord{{0, ui.KeyEnter}}, ""},
	{"shortcutEditFindPrevious", "chromeEdit", []shortcutChord{{ui.Shift, ui.KeyEnter}}, ""},
	{"shortcutEditFindClose", "chromeEdit", []shortcutChord{{0, ui.KeyEscape}}, ""},
	{"shortcutWriteSpeakerBody", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyTab}, {0, ui.KeyEnter}}, ""},
	{"shortcutWriteBodySpeaker", "shortcutGroupWriting", []shortcutChord{{ui.Shift, ui.KeyTab}}, ""},
	{"shortcutWriteSpeakerList", "shortcutGroupWriting", []shortcutChord{{ui.Alt, ui.KeyDown}}, ""},
	{"shortcutWriteSpeakerNavigate", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyUp}, {0, ui.KeyDown}}, ""},
	{"shortcutWriteAcceptCandidate", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyTab}, {0, ui.KeyEnter}}, ""},
	{"shortcutWriteCloseCandidates", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyEscape}}, ""},
	{"shortcutWriteAddBeat", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyEnter}}, ""},
	{"shortcutWriteKeepSpeaker", "shortcutGroupWriting", []shortcutChord{{ui.Ctrl, ui.KeyEnter}}, ""},
	{"shortcutWriteAcceptGhost", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyTab}}, ""},
	{"shortcutWriteLeaveBranch", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyEnter}, {ui.Shift, ui.KeyTab}}, ""},
	{"shortcutWriteSlash", "shortcutGroupWriting", []shortcutChord{{0, ui.KeySlash}}, ""},
	{"shortcutWriteCreateSection", "shortcutGroupWriting", nil, "==="},
	{"shortcutWriteCreateJump", "shortcutGroupWriting", nil, "->"},
	{"shortcutWriteCreateCall", "shortcutGroupWriting", nil, "=>"},
	{"shortcutWriteAddOption", "shortcutGroupWriting", nil, "*"},
	{"shortcutWriteAddRepeat", "shortcutGroupWriting", nil, "+"},
	{"shortcutWriteEditJump", "shortcutGroupWriting", []shortcutChord{{0, ui.KeyF2}}, ""},
	{"shortcutScriptNewLine", "shortcutGroupScript", []shortcutChord{{0, ui.KeyEnter}}, ""},
	{"shortcutScriptIndent", "shortcutGroupScript", []shortcutChord{{0, ui.KeyTab}}, ""},
	{"shortcutScriptOutdent", "shortcutGroupScript", []shortcutChord{{ui.Shift, ui.KeyTab}}, ""},
	{"shortcutScriptFollowLink", "shortcutGroupScript", nil, "shortcutClick"},
	{"shortcutTranslationNext", "shortcutGroupTranslation", []shortcutChord{{0, ui.KeyEnter}, {0, ui.KeyTab}}, ""},
	{"shortcutTranslationPrevious", "shortcutGroupTranslation", []shortcutChord{{ui.Shift, ui.KeyEnter}, {ui.Shift, ui.KeyTab}}, ""},
	{"shortcutTranslationNavigate", "shortcutGroupTranslation", []shortcutChord{{0, ui.KeyUp}, {0, ui.KeyDown}}, ""},
	{"shortcutTranslationNextUntranslated", "shortcutGroupTranslation", []shortcutChord{{0, ui.KeyF8}}, ""},
	{"shortcutTranslationPreviousUntranslated", "shortcutGroupTranslation", []shortcutChord{{ui.Shift, ui.KeyF8}}, ""},
	{"shortcutPreviewAdvance", "shortcutGroupPreview", []shortcutChord{{0, ui.KeySpace}, {0, ui.KeyEnter}}, ""},
	{"shortcutPreviewChoose", "shortcutGroupPreview", nil, "1–9"},
	{"shortcutPreviewReturn", "shortcutGroupPreview", []shortcutChord{{0, ui.KeyEscape}}, ""},
	{"shortcutAppMenuSelect", "shortcutGroupApp", []shortcutChord{{0, ui.KeyUp}, {0, ui.KeyDown}}, ""},
	{"shortcutAppMenuSwitch", "shortcutGroupApp", []shortcutChord{{0, ui.KeyLeft}, {0, ui.KeyRight}}, ""},
	{"shortcutAppMenuInvoke", "shortcutGroupApp", []shortcutChord{{0, ui.KeyEnter}, {0, ui.KeySpace}}, ""},
	{"shortcutAppPaletteInvoke", "shortcutGroupApp", []shortcutChord{{0, ui.KeyEnter}}, ""},
	{"shortcutAppConfirm", "shortcutGroupApp", []shortcutChord{{0, ui.KeyEnter}}, ""},
	{"shortcutAppCancelConfirmation", "shortcutGroupApp", []shortcutChord{{0, ui.KeyEscape}}, ""},
	{"shortcutAppClearRecordedBinding", "shortcutGroupApp", []shortcutChord{{0, ui.KeyBackspace}, {0, ui.KeyDelete}}, ""},
	{"shortcutAppCloseOverlay", "shortcutGroupApp", []shortcutChord{{0, ui.KeyEscape}}, ""},
	{"shortcutAppSlider", "shortcutGroupApp", []shortcutChord{{0, ui.KeyLeft}, {0, ui.KeyRight}}, ""},
	{"shortcutAppFullscreenNavigation", "shortcutGroupApp", []shortcutChord{{0, ui.KeyTab}, {ui.Shift, ui.KeyTab}}, ""},
})

func platformFixedShortcuts(rows []fixedShortcut) []fixedShortcut {
	if runtime.GOOS == "darwin" {
		return append(rows, fixedShortcut{"shortcutCloseWindow", "shortcutGroupApp", []shortcutChord{{ui.Ctrl, ui.KeyW}}, ""},
			fixedShortcut{"shortcutQuit", "shortcutGroupApp", []shortcutChord{{ui.Ctrl, ui.KeyQ}}, ""})
	}
	return append(rows, fixedShortcut{"shortcutCloseWindow", "shortcutGroupApp", []shortcutChord{{ui.Alt, ui.KeyF4}}, ""})
}
