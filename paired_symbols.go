package ktory

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const pairOpeners = "（「『“【《〈([{\""
const pairClosers = "）」』”】》〉)]}\""

type symbolSpan struct {
	start, end int
}

type symbolPair struct {
	open, close symbolSpan
	closer      rune
}

type deletionConfirmation struct {
	pair     symbolPair
	key      Key
	atOpen   bool
	released bool
}

type pairCell struct {
	text           string
	cursor, anchor int
	confirmation   deletionConfirmation
	escaped        bool // Source offsets include option escapes such as \".
	escapeInput    bool
}

type pairAction uint8

const (
	pairUnhandled pairAction = iota
	pairMove
	pairInsert
	pairFrame
	pairRemove
	pairCancel
)

type pairInput struct {
	key    Key
	text   string
	repeat bool
	ime    bool
}

type pairResult struct {
	cell   pairCell
	action pairAction
	text   string // Corrected text for ordinary insertion.
}

func closingSymbol(r rune) rune {
	for i, opener := range []rune(pairOpeners) {
		if r == opener {
			return []rune(pairClosers)[i]
		}
	}
	return 0
}

type opening struct {
	span   symbolSpan
	closer rune
}

func (cell pairCell) runeAt(at int) (rune, int) {
	r, size := utf8.DecodeRuneInString(cell.text[at:])
	at += size
	if cell.escaped && r == '\\' && at < len(cell.text) {
		r, size = utf8.DecodeRuneInString(cell.text[at:])
		at += size
	}
	return r, at
}

func (cell pairCell) scanSymbols(end int) ([]symbolPair, []opening) {
	var stack []opening
	var pairs []symbolPair
	for at := 0; at < end; {
		r, next := cell.runeAt(at)
		span := symbolSpan{at, next}
		at = next
		straightClose := r == '"' && len(stack) > 0 && stack[len(stack)-1].closer == '"'
		if closer := closingSymbol(r); closer != 0 && !straightClose {
			stack = append(stack, opening{span, closer})
			continue
		}
		if !strings.ContainsRune(pairClosers, r) {
			continue
		}
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].closer == r {
				pairs = append(pairs, symbolPair{stack[i].span, span, r})
				stack = stack[:i]
				break
			}
		}
	}
	return pairs, stack
}

func (cell pairCell) pairs() []symbolPair {
	pairs, _ := cell.scanSymbols(len(cell.text))
	return pairs
}

func (cell pairCell) unmatchedOpener(closer rune, end int) bool {
	_, stack := cell.scanSymbols(end)
	for _, open := range stack {
		if open.closer == closer {
			return true
		}
	}
	return false
}

func (cell pairCell) tabPair() (symbolPair, bool) {
	if cell.anchor != cell.cursor || cell.confirmation.key != 0 {
		return symbolPair{}, false
	}
	// Pairs are in closing order, so the first match is the innermost.
	for _, pair := range cell.pairs() {
		if pair.open.end <= cell.cursor && cell.cursor <= pair.close.start {
			return pair, true
		}
	}
	return symbolPair{}, false
}

func (cell pairCell) adjacentPair(key Key) (symbolPair, bool) {
	for _, pair := range cell.pairs() {
		switch key {
		case Backspace:
			if cell.cursor == pair.open.end || cell.cursor == pair.close.end {
				return pair, true
			}
		case Delete:
			if cell.cursor == pair.open.start || cell.cursor == pair.close.start {
				return pair, true
			}
		}
	}
	return symbolPair{}, false
}

func (cell pairCell) encoded(text string) string {
	if cell.escapeInput {
		return optionTextEscapes.Replace(text)
	}
	return text
}

func (cell pairCell) insertPair(open string, close rune) pairResult {
	from, to := min(cell.cursor, cell.anchor), max(cell.cursor, cell.anchor)
	open = cell.encoded(open)
	cell.text = cell.text[:from] + open + cell.text[from:to] + cell.encoded(string(close)) + cell.text[to:]
	cell.cursor += len(open)
	cell.anchor += len(open)
	return pairResult{cell: cell, action: pairInsert}
}

func pairWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

func equivalentCloser(input, closer rune) bool {
	switch input {
	case ')':
		return closer == '）'
	case '）':
		return closer == ')'
	case '"':
		return closer == '”'
	case ']':
		return strings.ContainsRune("」』】", closer)
	case '>':
		return strings.ContainsRune("》〉", closer)
	}
	return false
}

// resolvePairs handles only paired-symbol actions. All offsets are UTF-8 byte
// boundaries in one editable cell. The caller handles ordinary input.
func resolvePairs(cell pairCell, input pairInput) pairResult {
	previous := cell.confirmation
	cell.confirmation = deletionConfirmation{}
	if input.key == Escape && previous.key != 0 {
		return pairResult{cell: cell, action: pairCancel}
	}
	if cell.cursor == cell.anchor {
		switch input.key {
		case Tab:
			if pair, ok := cell.tabPair(); ok {
				cell.cursor, cell.anchor = pair.close.end, pair.close.end
				return pairResult{cell: cell, action: pairMove}
			}
		case Backspace, Delete:
			if pair, ok := cell.adjacentPair(input.key); ok {
				atOpen := cell.cursor == pair.open.start || cell.cursor == pair.open.end && input.key == Backspace
				if pair.open.end != pair.close.start {
					if previous.pair != pair || previous.key != input.key || previous.atOpen != atOpen {
						cell.confirmation = deletionConfirmation{pair: pair, key: input.key, atOpen: atOpen}
						return pairResult{cell: cell, action: pairFrame}
					}
					if !previous.released || input.repeat {
						cell.confirmation = previous
						return pairResult{cell: cell, action: pairFrame}
					}
				}
				cell.text = cell.text[:pair.open.start] + cell.text[pair.open.end:pair.close.start] + cell.text[pair.close.end:]
				offset := pair.open.start
				if !atOpen {
					offset += pair.close.start - pair.open.end
				}
				cell.cursor, cell.anchor = offset, offset
				return pairResult{cell: cell, action: pairRemove}
			}
		}
	}
	return resolvePairText(cell, input)
}

func resolvePairText(cell pairCell, input pairInput) pairResult {
	first, size := utf8.DecodeRuneInString(input.text)
	if size == 0 || !input.ime && size != len(input.text) {
		return pairResult{cell: cell}
	}
	single := size == len(input.text)
	if cell.cursor != cell.anchor {
		if single {
			if input.ime && first == '”' && !cell.unmatchedOpener(first, min(cell.cursor, cell.anchor)) {
				first = '“'
			}
			if closer := closingSymbol(first); closer != 0 {
				return cell.insertPair(string(first), closer)
			}
		}
		return pairResult{cell: cell}
	}

	last, lastSize := utf8.DecodeLastRuneInString(input.text)
	lastStart := len(input.text) - lastSize
	closer := closingSymbol(first)
	canCross := strings.ContainsRune(pairClosers, last) || last == '>' || single && input.ime && last == '“'
	openingMatched, closingMatched := false, false
	if !single && (canCross || closer != 0) {
		for _, pair := range (pairCell{text: input.text}).pairs() {
			openingMatched = openingMatched || pair.open.start == 0
			closingMatched = closingMatched || pair.close.start == lastStart
		}
	}
	if canCross && !closingMatched {
		if pair, ok := cell.tabPair(); ok && pair.close.start == cell.cursor {
			corrected := input.ime && single && last == '“' && pair.closer == '”' && pair.open.end < pair.close.start
			if last == pair.closer || corrected || equivalentCloser(last, pair.closer) && !cell.unmatchedOpener(last, cell.cursor) {
				if single {
					cell.cursor, cell.anchor = pair.close.end, pair.close.end
					return pairResult{cell: cell, action: pairMove}
				}
				prefix := cell.encoded(input.text[:lastStart])
				cell.text = cell.text[:cell.cursor] + prefix + cell.text[cell.cursor:]
				cell.cursor = pair.close.end + len(prefix)
				cell.anchor = cell.cursor
				return pairResult{cell: cell, action: pairInsert}
			}
		}
	}
	var corrected string
	if input.ime && single && first == '”' && !cell.unmatchedOpener(first, cell.cursor) {
		closer = '”'
		corrected = "“"
		input.text = corrected
	}
	if closer == 0 || openingMatched {
		return pairResult{cell: cell, text: corrected}
	}
	next, _ := cell.runeAt(cell.cursor)
	previous, _ := utf8.DecodeLastRuneInString(cell.text[:cell.cursor])
	if pairWord(next) || single && first == '"' && pairWord(previous) {
		return pairResult{cell: cell, text: corrected}
	}
	result := cell.insertPair(input.text, closer)
	result.text = corrected
	return result
}
