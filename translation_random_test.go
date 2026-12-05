package ktory

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func protectedTranslationLines(text, target string) []protectedFragment {
	var fragments []protectedFragment
	for _, line := range Parse(text).Lines {
		raw := text[line.Start:line.End]
		if !strings.EqualFold(line.OriginalLocale, target) && strings.EqualFold(line.Language, target) &&
			(line.Kind == Translation || line.Kind == OptionTranslation) {
			continue
		}
		if line.Kind == SpeakerDeclaration && strings.HasPrefix(text[line.ContentStart:line.End], "@speaker ") {
			parts := strings.Split(raw, "|")
			for i := 1; i < len(parts); i++ {
				code, _, ok := strings.Cut(parts[i], "=")
				if ok && strings.EqualFold(strings.TrimSpace(code), target) {
					left := strings.TrimRight(parts[i-1], " \t")
					right := parts[i][len(strings.TrimRight(parts[i], " \t")):]
					parts[i-1] = left + right
					parts = slices.Delete(parts, i, i+1)
					i--
				}
			}
			raw = strings.Join(parts, "|")
		}
		fragments = append(fragments, protectedFragment{line.Kind, raw + text[line.End:line.Next]})
	}
	return fragments
}

type translationOperation struct {
	action, a, b int
	at           time.Time
}

var translationInput = []string{"話", " translated ", "\r\n#choice\n  @fr: protected", "\"quote] and slash \\", "👩‍🚀", "a|b", "'''", " .bg(x) "}

func (op translationOperation) perform(e *Editor) {
	switch op.action {
	case 0:
		entry := writingKeys[op.a%len(writingKeys)]
		repeats := 1
		if entry.burst {
			repeats = 10 + op.b%41
		}
		for range repeats {
			e.Handle(KeyInput{Key: entry.key, Shift: entry.shift, Ctrl: entry.ctrl, Alt: entry.alt, At: op.at})
		}
	case 1, 2:
		if len(e.slots) == 0 {
			return
		}
		p := e.slots[op.a%len(e.slots)]
		cell, _ := e.positionCell(p)
		p.Offset = op.b % (1 + len(cell.Text))
		e.SetCursor(p, op.action == 2)
	case 3:
		e.Paste(translationInput[op.a%len(translationInput)])
	case 4:
		e.Type(translationInput[op.a%len(translationInput)], op.at)
	case 5:
		e.SelectAll()
	case 6:
		e.Cut()
	case 7:
		e.Undo()
	case 8:
		e.Redo()
	case 9:
		e.Copy()
	case 10:
		e.NextUntranslated(op.a%2 == 0)
	case 11:
		e.SetMode(Writing)
		e.SetMode(TranslationMode)
	case 12:
		data, _ := e.ExportTranslationTable()
		rows, err := readTranslationCSV(data)
		if err != nil {
			panic(err)
		}
		if len(rows) <= 1 {
			return
		}
		_, target := e.TranslationLanguages()
		column := slices.Index(rows[0], target)
		if column < 0 {
			column = len(rows[0])
			for i := range rows {
				rows[i] = append(rows[i], "")
			}
			rows[0][column] = target
		}
		for i := range 1 + op.b%3 {
			row := rows[1+(op.a+i)%(len(rows)-1)]
			row[column] = translationInput[(op.b+i)%len(translationInput)]
		}
		if _, err := e.ImportTranslationTable(writeTranslationCSV(rows)); err != nil {
			panic(err)
		}
	}
}

func (op translationOperation) String() string {
	switch op.action {
	case 0:
		return writingKeys[op.a%len(writingKeys)].label
	case 1, 2:
		return fmt.Sprintf("%s cell %d at byte %d", []string{"click", "shift-click"}[op.action-1], op.a, op.b)
	case 3, 4:
		return fmt.Sprintf("%s %q", []string{"paste", "type"}[op.action-3], translationInput[op.a%len(translationInput)])
	}
	return []string{"select all", "cut", "undo", "redo", "copy", "F8", "switch modes", "import randomized table"}[op.action-5]
}

func replayTranslation(source, target string, protected []protectedFragment, ops []translationOperation) (string, int) {
	editor := translationEditor(source, "", target)
	for i, op := range ops {
		before := editor.Text
		op.perform(editor)
		if before != editor.Text {
			if op.action == 9 || !utf8.ValidString(editor.Text) {
				return "copy changed text or an edit produced invalid UTF-8", i
			}
			if failure := changedFragment(protected, protectedTranslationLines(editor.Text, target)); failure != "" {
				return failure, i
			}
		}
	}
	for count := 0; editor.Undo(); count++ {
		if count > max(1, len(ops))*120 {
			return "undo did not exhaust the translation history", len(ops) - 1
		}
	}
	if editor.Text != source {
		return "undo did not restore the source bytes", len(ops) - 1
	}
	return "", -1
}

func TestRandomTranslationProtection(t *testing.T) {
	const seed, sequenceCount = 101802, 1024
	for _, sample := range []string{"lab", "scarborough"} {
		t.Run(sample, func(t *testing.T) {
			random := rand.New(rand.NewSource(seed))
			source := loadSample(t, sample)
			for sequence := range sequenceCount {
				target := []string{"en", "ko"}[sequence%2]
				protected := protectedTranslationLines(source, target)
				ops := make([]translationOperation, 16+random.Intn(33))
				at := time.Unix(1, 0)
				for i := range ops {
					at = at.Add(time.Duration(1+random.Intn(700)) * time.Millisecond)
					action := random.Intn(13)
					if random.Intn(3) == 0 {
						action = 0
					}
					ops[i] = translationOperation{action, random.Intn(997), random.Intn(997), at}
				}
				failure, index := replayTranslation(source, target, protected, ops)
				if failure == "" {
					continue
				}
				ops = ops[:index+1]
				for size := len(ops) / 2; size > 0; size /= 2 {
					for i := 0; i+size <= len(ops); {
						candidate := slices.Concat(ops[:i], ops[i+size:])
						if found, _ := replayTranslation(source, target, protected, candidate); found == failure {
							ops = candidate
						} else {
							i++
						}
					}
				}
				var reproduction []string
				for i, op := range ops {
					reproduction = append(reproduction, fmt.Sprintf("  %d. %s at %s", i+1, op, op.at.Sub(time.Unix(1, 0))))
				}
				t.Fatalf("seed %d sequence %d target %s: %s\n%s", seed, sequence, target, failure, strings.Join(reproduction, "\n"))
			}
		})
	}
}
