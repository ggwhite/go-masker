package masker

import (
	"strings"
	"testing"
	"time"
)

func TestFailClosed(t *testing.T) {
	open, closed := NewMaskerMarshaler(), NewMaskerMarshaler(WithFailClosed())
	all := func(s string) string { return strings.Repeat("*", len([]rune(s))) }
	tests := []struct {
		tag       MaskerType
		value     string
		wantOpen  string
		wantClose string // 空字串代表全遮
	}{
		// 不符合預期形狀：全遮
		{TypeID, "A1234", "A1234****", ""},
		{TypeMobile, "098765", "0987***", ""},
		{TypeCredit, "41111", "41111******", ""},
		{TypeCredit, "4111-1111-1111-1111", "4111-1******11-1111", ""},
		{TypeCredit, "41111111111111111111", "411111******11111111", ""},
		{TypeTel, "+886227993078", "+886227993078", ""},
		{TypeEmail, "noatsign", "noa****n", ""},
		{TypeEmail, "abc@x.com", "abc****@x.com", ""},
		{TypeURL, "postgres://demo:pa%zz@h/x", "postgres://demo:pa%zz@h/x", ""},
		{TypeURL, "demo:pw@tcp(127.0.0.1:3306)/db", "demo:pw@tcp(127.0.0.1:3306)/db", ""},
		{"mid-3-3", "123456", "123456", ""},
		{"mobile-5-5", "12345", "12345", ""},
		{"id-3-0", "123", "123", ""},
		{"tel-2-8", "022-7993", "0227993", ""},
		// 符合預期形狀：輸出不變
		{TypeID, "A123456789", "A12345****", "A12345****"},
		{TypeMobile, "0987654", "0987***", "0987***"},
		{TypeCredit, "4111111111111", "411111******1", "411111******1"},
		{TypeTel, "(02)2799-3078", "(02)2799-****", "(02)2799-****"},
		{TypeEmail, "john@gmail.com", "joh****@gmail.com", "joh****@gmail.com"},
		{TypeURL, "https://u:p@h/x", "https://u:xxxxx@h/x", "https://u:xxxxx@h/x"},
		{TypeURL, "https://h/x", "https://h/x", "https://h/x"},
		{"mid-3-3", "1234567", "123*567", "123*567"},
		{"tel-2-8", "0227993078", "02-2799-****", "02-2799-****"},
		// 不受影響的 tag
		{TypeNone, "raw", "raw", "raw"},
		{TypeName, "Jo", "J**", "J**"},
		{TypeAbuse, "text", "text", "text"},
		{"first-0", "abc", "abc", "abc"},
		{"last-9", "abc", "***", "***"},
		{TypeID, "", "", ""},
		{"mid-3-3", "", "", ""},
	}
	for _, tt := range tests {
		if got, err := open.Marshal(tt.tag, tt.value); err != nil || got != tt.wantOpen {
			t.Errorf("default Marshal(%s, %q) = %q, %v, want %q", tt.tag, tt.value, got, err, tt.wantOpen)
		}
		want := tt.wantClose
		if want == "" {
			want = all(tt.value)
		}
		if got, err := closed.Marshal(tt.tag, tt.value); err != nil || got != want {
			t.Errorf("fail-closed Marshal(%s, %q) = %q, %v, want %q", tt.tag, tt.value, got, err, want)
		}
	}
	if _, err := closed.Marshal("typo", "x"); err == nil {
		t.Error("unknown tag must stay an error")
	}
	if got, _ := NewMaskerMarshaler(WithFailClosed(), WithMaskChar('#')).Marshal(TypeID, "A1"); got != "##" {
		t.Errorf("with '#': %q, want ##", got)
	}
}

type fixedMasker struct{}

func (fixedMasker) Mask(string) string { return "custom" }

func TestFailClosedLeavesCustomMaskersAlone(t *testing.T) {
	m := NewMaskerMarshaler(WithFailClosed())
	m.Register(TypeID, fixedMasker{})
	if got, _ := m.Marshal(TypeID, "A1"); got != "custom" {
		t.Errorf("Marshal = %q, want custom", got)
	}
}

func TestFailClosedZeroesUnmaskableValues(t *testing.T) {
	type rec struct {
		Card  int64          `mask:"credit"`
		At    time.Time      `mask:"all"`
		Nums  []int          `mask:"all"`
		Mixed map[string]any `mask:"all"`
		Safe  Sensitive[int] `mask:"all"`
		Deep  walkIn         `mask:"struct"`
		Plain int
	}
	in := rec{
		Card: 4111111111111111, At: time.Unix(1, 0), Nums: []int{7}, Mixed: map[string]any{"n": 42, "s": "ab"},
		Safe: NewSensitive(5, func(int) string { return "*" }), Deep: walkIn{"09"}, Plain: 9,
	}
	m := NewMaskerMarshaler(WithFailClosed())
	v, err := m.Struct(in)
	if err != nil {
		t.Fatal(err)
	}
	out := v.(*rec)
	if out.Card != 0 || !out.At.IsZero() || out.Nums != nil || out.Mixed["n"] != 0 || out.Mixed["s"] != "**" {
		t.Errorf("Struct kept a value it cannot mask: %+v", out)
	}
	if out.Safe.Reveal() != 5 || out.Deep.P != "**" || out.Plain != 9 {
		t.Errorf("Struct changed a value it should keep: %+v", out)
	}
	if got, want := m.Format(in), "{0 {0 0 <nil>} [] map[n:0 s:**] * {**} 9}"; got != want {
		t.Errorf("Format = %s, want %s", got, want)
	}
	if got := NewMaskerMarshaler().Format(struct {
		V int64 `mask:"credit"`
	}{42}); got != "{42}" {
		t.Errorf("default Format = %s, want {42}", got)
	}
}

func TestFailClosedPackageMask(t *testing.T) {
	if got := Mask("typo", "secret"); got != "secret" {
		t.Errorf("default Mask = %q, want the value unchanged", got)
	}
	old := DefaultMaskerMarshaler
	defer func() { DefaultMaskerMarshaler = old }()
	DefaultMaskerMarshaler = NewMaskerMarshaler(WithFailClosed())
	if got := Mask("typo", "secret"); got != "******" {
		t.Errorf("fail-closed Mask = %q, want ******", got)
	}
}

func TestRegisterNilPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), `"broken"`) {
			t.Errorf("panic = %v, want a message naming the tag", r)
		}
	}()
	NewMaskerMarshaler().Register("broken", nil)
}
