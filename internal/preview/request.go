package preview

import ktory "ktorium"

// RequestAt builds a request for the source line and choices at the editor caret.
func RequestAt(editor *ktory.Editor) Request {
	req := Request{Text: editor.Text, TargetLine: 1, ChoicePath: []int{}}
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
	for _, option := range editor.ChoicePath(block) {
		req.ChoicePath = append(req.ChoicePath, option+1)
	}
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
	if index >= 0 {
		req.TargetLine = index + 1
	}
	return req
}
