package masker

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

type leakHolder[T any] struct {
	Exported Sensitive[T]
	hidden   Sensitive[T]
}

// assertNoRaw 以每一種 fmt verb 與三種擺放位置列印 s，確認輸出不含 raw 的任何一種寫法。
func assertNoRaw[T any](t *testing.T, name string, s Sensitive[T], raws ...string) {
	t.Helper()
	verbs := []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%t", "%p", "%o", "%e", "%20v"}
	inputs := map[string]any{
		"direct":  s,
		"pointer": &s,
		"field":   leakHolder[T]{Exported: s, hidden: s},
		"slice":   []Sensitive[T]{s},
	}
	for where, in := range inputs {
		for _, verb := range verbs {
			got := strings.ToLower(fmt.Sprintf(verb, in))
			for _, raw := range raws {
				if strings.Contains(got, strings.ToLower(raw)) {
					t.Errorf("%s: Sprintf(%q) of %s leaked %q: %s", name, verb, where, raw, got)
				}
			}
		}
	}
}

func TestSensitiveNeverPrintsRaw(t *testing.T) {
	const phone = "0987654321"
	hexPhone := fmt.Sprintf("%x", phone)
	const card = 4111111111111111

	assertNoRaw(t, "string", NewPhone(phone), phone, hexPhone)
	assertNoRaw(t, "redact", NewPhone(phone, WithRedact()), phone, hexPhone)
	assertNoRaw(t, "int", NewSensitive(card, func(int) string { return "****" }),
		strconv.Itoa(card), strconv.FormatInt(card, 16), strconv.FormatInt(card, 8))
	assertNoRaw(t, "bytes", NewSensitive([]byte(phone), func([]byte) string { return "****" }),
		phone, hexPhone, "48 57 56", "0x30, 0x39")
	assertNoRaw(t, "struct", NewSensitive(struct{ Name string }{phone}, func(struct{ Name string }) string { return "****" }),
		phone, hexPhone)
}

func TestSensitiveFormatVerbs(t *testing.T) {
	s := NewPhone("0987654321")
	tests := []struct{ verb, want string }{
		{"%s", "0987***321"},
		{"%v", "0987***321"},
		{"%+v", "0987***321"},
		{"%#v", "0987***321"},
		{"%q", `"0987***321"`},
		{"%12s", "  0987***321"},
		{"%-12s|", "0987***321  |"},
		{"%d", "%!d(string=0987***321)"},
	}
	for _, tt := range tests {
		if got := fmt.Sprintf(tt.verb, s); got != tt.want {
			t.Errorf("Sprintf(%q) = %q, want %q", tt.verb, got, tt.want)
		}
	}
	if got := fmt.Sprintf("%v", NewPhone("0987654321", WithRedact())); got != "[REDACTED]" {
		t.Errorf("redact %%v = %q, want [REDACTED]", got)
	}
}

func TestSensitiveCopiesAreIndependent(t *testing.T) {
	orig := NewPhone("0987654321")

	scanned := orig
	if err := scanned.Scan("0911222333"); err != nil {
		t.Fatal(err)
	}
	decoded := orig
	if err := json.Unmarshal([]byte(`"0955666777"`), &decoded); err != nil {
		t.Fatal(err)
	}
	if orig.Reveal() != "0987654321" || scanned.Reveal() != "0911222333" || decoded.Reveal() != "0955666777" {
		t.Errorf("Reveal = %q, %q, %q", orig.Reveal(), scanned.Reveal(), decoded.Reveal())
	}

	var zero Sensitive[string]
	if got := zero.Reveal(); got != "" {
		t.Errorf("zero value Reveal() = %q, want empty", got)
	}
	if !zero.Equal(NewPhone("")) {
		t.Error("zero value must equal an empty phone")
	}
}

func TestSensitiveErrorsNeverContainRaw(t *testing.T) {
	small := NewSensitive(int8(0), func(int8) string { return "**" })
	if err := small.Scan(int64(98765)); err == nil || strings.Contains(err.Error(), "98765") {
		t.Errorf("Scan overflow error = %v, want an error without the value", err)
	}
	if err := json.Unmarshal([]byte("98765"), &small); err == nil || strings.Contains(err.Error(), "98765") {
		t.Errorf("Unmarshal overflow error = %v, want an error without the value", err)
	}
}
