package masker

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var testRules = []KeyRule{
	{Keywords: []string{"PHONE"}, MaskerType: TypeMobile},
	{Patterns: []*regexp.Regexp{nil, regexp.MustCompile(`^pw_`)}, MaskerType: TypePassword},
	{Keywords: []string{"phone", "token"}},
	{Keywords: []string{"typo"}, MaskerType: "no-such-type"},
}

func TestMaskKey(t *testing.T) {
	m := NewMaskerMarshaler()
	tests := []struct {
		key, want string
		matched   bool
	}{
		{"userPhone", maskedPhone, true}, // 第一條命中者生效
		{"pw_login", strings.Repeat("*", 14), true},
		{"PW_login", rawPhone, false}, // Patterns 照原樣比對，不轉小寫
		{"AccessToken", "**********", true},
		{"typo", "**********", true}, // 型別不存在時全遮，不回原值
		{"name", rawPhone, false},
	}
	for _, tt := range tests {
		if got, matched := m.MaskKey(tt.key, rawPhone, testRules...); got != tt.want || matched != tt.matched {
			t.Errorf("MaskKey(%s) = %q, %v, want %q, %v", tt.key, got, matched, tt.want, tt.matched)
		}
	}
	if got, matched := m.MaskKey("phone", rawPhone); got != rawPhone || matched {
		t.Errorf("no rules = %q, %v", got, matched)
	}
	if got, matched := m.MaskKey("any", "ab", KeyRule{Keywords: []string{""}}); got != "**" || !matched {
		t.Errorf("empty keyword = %q, %v, want everything masked", got, matched)
	}
}

func TestMaskMap(t *testing.T) {
	type named string
	in := map[string]any{
		"phone": rawPhone,
		"token": 42,
		"name":  "bob",
		"count": 7,
		"list":  []any{map[string]any{"token": map[string]any{"a": 1}}, "x", nil},
		"deep":  map[string]any{"phone": named(rawPhone), "token": nil, "empty": map[string]any(nil)},
	}
	before, _ := json.Marshal(in)
	got := NewMaskerMarshaler(WithMaskChar('#')).MaskMap(in, testRules...)
	want := map[string]any{
		"phone": "0987###321",
		"token": "####",
		"name":  "bob",
		"count": 7,
		"list":  []any{map[string]any{"token": "####"}, "x", nil},
		"deep":  map[string]any{"phone": "####", "token": "####", "empty": map[string]any(nil)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
	if after, _ := json.Marshal(in); string(after) != string(before) {
		t.Errorf("input was modified: %s", after)
	}
	got["list"].([]any)[1] = "changed"
	if in["list"].([]any)[1] != "x" {
		t.Error("result shares a slice with the input")
	}
	if NewMaskerMarshaler().MaskMap(nil, testRules...) != nil {
		t.Error("MaskMap(nil) != nil")
	}
}

func TestMaskMapStopsCycles(t *testing.T) {
	in := map[string]any{"name": "bob"}
	in["self"] = in
	got := NewMaskerMarshaler(WithMaxDepth(2)).MaskMap(in, testRules...)
	want := map[string]any{"name": "bob", "self": map[string]any{"name": "bob", "self": "****"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMaskJSON(t *testing.T) {
	m := NewMaskerMarshaler()
	tests := []struct{ in, want string }{
		{`{"phone":"0987654321","n":1}`, `{"n":1,"phone":"0987***321"}`},
		{` [{"token":[1,2]},{"a":{"token":true}}] `, `[{"token":"****"},{"a":{"token":"****"}}]`},
		{`{"id":12345678901234567890,"f":1.0,"e":1e3,"big":1e400}`, `{"big":1e400,"e":1e3,"f":1.0,"id":12345678901234567890}`},
		{`"plain"`, `"plain"`},
		{`null`, `null`},
	}
	for _, tt := range tests {
		got, err := m.MaskJSON([]byte(tt.in), testRules...)
		if err != nil || string(got) != tt.want {
			t.Errorf("MaskJSON(%s) = %s, %v, want %s", tt.in, got, err, tt.want)
		}
	}
}

func TestMaskJSONErrorsHideContent(t *testing.T) {
	m := NewMaskerMarshaler()
	for _, in := range []string{"", "secret", `{"phone":"0987654321"`, `{"a":1} secret`, `{"a":1}{"b":2}`, `{"a":Zecret}`} {
		got, err := m.MaskJSON([]byte(in), testRules...)
		if err == nil || got != nil {
			t.Errorf("MaskJSON(%q) = %s, %v, want an error", in, got, err)
			continue
		}
		for _, part := range []string{"0987", "secret", "ecret", "Z", "'"} {
			if strings.Contains(err.Error(), part) {
				t.Errorf("error for %q shows the input: %v", in, err)
			}
		}
	}
}

// TestMaskMapBranchingCycle：循環加上分支時，碰到深度上限後必須整個停下，否則時間隨深度指數成長。
func TestMaskMapBranchingCycle(t *testing.T) {
	in := map[string]any{"token": "secret"}
	in["self"] = in
	in["list"] = []any{in, in}
	done := make(chan map[string]any, 1)
	go func() { done <- NewMaskerMarshaler(WithMaxDepth(60)).MaskMap(in, testRules...) }()
	select {
	case out := <-done:
		if out["token"] != "******" {
			t.Errorf("token = %v", out["token"])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("MaskMap did not finish")
	}
}

// TestFailClosedTelSeparatorsOnly：清理後變空的電話仍算不符合格式，不得當成空字串。
func TestFailClosedTelSeparatorsOnly(t *testing.T) {
	for _, c := range []rune{'*', '○'} {
		m := NewMaskerMarshaler(WithFailClosed(), WithMaskChar(c))
		for _, tag := range []MaskerType{TypeTel, "tel-2-8"} {
			want := strings.Repeat(string(c), 2)
			if got, _ := m.Marshal(tag, " -"); got != want {
				t.Errorf("Marshal(%s) = %q, want %q", tag, got, want)
			}
			if got, _ := m.Marshal(tag, ""); got != "" {
				t.Errorf("Marshal(%s, empty) = %q", tag, got)
			}
		}
	}
}
