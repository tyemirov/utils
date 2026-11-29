package accesstoken

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestGenerate(t *testing.T) {
	symbols := "0123456789abcdefghijklmnopqrstuvwxyz"
	for index := range len(symbols) {
		input := bytes.Repeat([]byte{byte(index)}, Length)
		expected := strings.Repeat(string(symbols[index]), Length)
		code, err := Generate(bytes.NewReader(input))
		if err != nil || code != expected || !Valid(code) {
			t.Fatalf("draw %d produced %q, %v; want %q", index, code, err, expected)
		}
	}
}

func TestGenerateRejectsOutOfRangeDraws(t *testing.T) {
	input := bytes.Repeat([]byte{36, 35}, Length)
	code, err := Generate(bytes.NewReader(input))
	if err != nil || code != "zzzzzzzz" {
		t.Fatalf("generated %q, %v; want zzzzzzzz", code, err)
	}
}

func TestGenerateReportsEntropyFailureWithoutPartialCode(t *testing.T) {
	code, err := Generate(bytes.NewReader([]byte{0}))
	if code != "" || !errors.Is(err, io.EOF) {
		t.Fatalf("generated %q, %v; want an empty code and EOF", code, err)
	}
}

func TestValidRequiresCanonicalBase36(t *testing.T) {
	for _, scenario := range []struct {
		code string
		want bool
	}{
		{"0a1b2c3z", true},
		{"00000000", true},
		{"zzzzzzzz", true},
		{"", false},
		{"1234567", false},
		{"123456789", false},
		{"1234567A", false},
		{"1234567-", false},
		{"123456_7", false},
		{"123456é", false},
		{"1234567\n", false},
	} {
		if got := Valid(scenario.code); got != scenario.want {
			t.Errorf("Valid(%q) = %t; want %t", scenario.code, got, scenario.want)
		}
	}
}
