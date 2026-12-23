package preview

import ktory "ktorium"

// RequestAt builds a request for the source line and choices at the editor caret.
func RequestAt(editor *ktory.Editor) Request {
	if source, line, ok := editor.PreviewChoiceInput(); ok {
		snapshot := ktory.NewEditor(source)
		for _, block := range snapshot.Blocks {
			if block.LineIndex == line && block.Kind == ktory.Option {
				snapshot.SetCursor(ktory.Position{Block: block.ID, Field: ktory.OptionField}, false)
				return RequestAt(snapshot)
			}
		}
	}
	req := Request{Text: editor.SourceText(), TargetLine: 1, ChoicePath: []int{}}
	block, ok := editor.CursorBlock()
	if !ok {
		return req
	}
	if editor.Mode == ktory.TranslationMode && block.Kind == ktory.SpeakerDeclaration {
		// If there is no previous trial target yet, start at the first story item.
		for _, candidate := range editor.Blocks {
			if candidate.Line.IsBeat() || candidate.Kind == ktory.Option {
				block = candidate
				break
			}
		}
		if block.Kind == ktory.SpeakerDeclaration {
			return req
		}
	}
	if block.Line.Section != "" {
		section := block.Line.Section
		req.EntryBlock = &section
	}
	path := editor.ChoicePath(block)
	index := block.LineIndex
	switch {
	case block.Draft:
		// A draft occupies an insertion position, not a source line.
		for index--; index >= 0 && !editor.Script.Lines[index].IsBeat(); index-- {
		}
	case block.Line.Owner >= 0:
		index = block.Line.Owner
		if editor.Mode == ktory.ScriptMode {
			for editor.Script.Lines[index].Owner >= 0 {
				index = editor.Script.Lines[index].Owner
			}
		}
	}
	if !block.Draft && index >= 0 && editor.Script.Lines[index].Kind == ktory.Option &&
		len(path) > 0 && path[len(path)-1] == index {
		// Reach the choice without selecting the caret's option. Outer choices
		// still have to be selected to reach a nested choice.
		index, _ = editor.ChoiceGroupRange(index)
		path = path[:len(path)-1]
	}
	for _, option := range path {
		req.ChoicePath = append(req.ChoicePath, option+1)
	}
	if index >= 0 {
		req.TargetLine = index + 1
	}
	return req
}
