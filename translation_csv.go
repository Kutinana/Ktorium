package ktory

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var errMalformedCSV = errors.New("malformed CSV quoting")

// readTranslationCSV accepts both record separators and preserves line endings
// inside quoted fields. A short record keeps its original length.
func readTranslationCSV(text string) ([][]string, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, ErrNotText
	}
	text = strings.TrimPrefix(text, "\ufeff")
	var records [][]string
	for len(text) > 0 {
		var record []string
		for {
			var value string
			if text[0] == '"' {
				var field strings.Builder
				text = text[1:]
				for {
					end := strings.IndexByte(text, '"')
					if end < 0 {
						return nil, errMalformedCSV
					}
					field.WriteString(text[:end])
					text = text[end+1:]
					if !strings.HasPrefix(text, "\"") {
						break
					}
					field.WriteByte('"')
					text = text[1:]
				}
				value = field.String()
			} else {
				end := strings.IndexAny(text, ",\r\n")
				if end < 0 {
					end = len(text)
				}
				value, text = text[:end], text[end:]
				if strings.ContainsRune(value, '"') {
					return nil, errMalformedCSV
				}
			}
			record = append(record, value)
			switch {
			case text == "":
			case text[0] == ',':
				text = text[1:]
				if text != "" {
					continue
				}
				record = append(record, "")
			case strings.HasPrefix(text, "\r\n"):
				text = text[2:]
			case text[0] == '\n':
				text = text[1:]
			default:
				return nil, errMalformedCSV
			}
			break
		}
		records = append(records, record)
	}
	return records, nil
}

func writeTranslationCSV(records [][]string) string {
	var out strings.Builder
	out.WriteString("\ufeff")
	for _, record := range records {
		for i, value := range record {
			if i != 0 {
				out.WriteByte(',')
			}
			if strings.ContainsAny(value, ",\"\r\n") {
				out.WriteByte('"')
				out.WriteString(strings.ReplaceAll(value, "\"", "\"\""))
				out.WriteByte('"')
			} else {
				out.WriteString(value)
			}
		}
		out.WriteString("\r\n")
	}
	return out.String()
}
