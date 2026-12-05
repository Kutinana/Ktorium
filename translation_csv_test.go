package ktory

import (
	"reflect"
	"testing"
)

func TestTranslationCSV(t *testing.T) {
	records := [][]string{
		{"id", "zh", "ja", "en"},
		{"root/1", "甲，乙", "甲,\"乙\"", "first\r\nsecond\nthird"},
		{"root/2", "", "  空白  ", ""},
		{"root/3", "short"},
	}
	const exported = "\ufeffid,zh,ja,en\r\nroot/1,甲，乙,\"甲,\"\"乙\"\"\",\"first\r\nsecond\nthird\"\r\nroot/2,,  空白  ,\r\nroot/3,short\r\n"
	const lf = "id,zh,ja,en\nroot/1,甲，乙,\"甲,\"\"乙\"\"\",\"first\r\nsecond\nthird\"\nroot/2,,  空白  ,\nroot/3,short"
	if got := writeTranslationCSV(records); got != exported {
		t.Fatalf("CSV = %q, want %q", got, exported)
	}
	for _, source := range []string{exported, lf} {
		got, err := readTranslationCSV(source)
		if err != nil || !reflect.DeepEqual(got, records) {
			t.Fatalf("read CSV = %q, %v", got, err)
		}
	}
	got, err := readTranslationCSV("a,")
	if err != nil || !reflect.DeepEqual(got, [][]string{{"a", ""}}) {
		t.Fatalf("missing final record newline lost an empty cell: %q, %v", got, err)
	}
	for _, malformed := range []string{`a,"unclosed`, `a,b"c`, `"a"x,b`, "a\rb"} {
		if _, err := readTranslationCSV(malformed); err == nil {
			t.Errorf("accepted malformed CSV %q", malformed)
		}
	}
}
