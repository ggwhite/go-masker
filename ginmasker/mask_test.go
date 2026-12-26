package ginmasker

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	masker "github.com/ggwhite/go-masker/v3"
)

func TestMaskJSONBody(t *testing.T) {
	raw := []byte(`{"user":"alice","password":"secret123","nested":{"token":"abcdef"}}`)
	got, ok := maskJSONBody(raw, []string{"password", "token"}, "*")
	if !ok {
		t.Fatalf("maskJSONBody ok = false, want true")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(got), &m); err != nil {
		t.Fatalf("unmarshal masked: %v", err)
	}
	if m["user"] != "alice" {
		t.Errorf("user = %v, want alice", m["user"])
	}
	if m["password"] != "*********" {
		t.Errorf("password = %v, want 9 stars", m["password"])
	}
	nested := m["nested"].(map[string]any)
	if nested["token"] != "******" {
		t.Errorf("nested.token = %v, want 6 stars", nested["token"])
	}
}

func TestMaskJSONBodyInvalid(t *testing.T) {
	got, ok := maskJSONBody([]byte("not json"), []string{"password"}, "*")
	if ok || got != "" {
		t.Errorf("maskJSONBody(invalid) = (%q, %v), want (\"\", false)", got, ok)
	}
}

func TestMaskJSONBodyArray(t *testing.T) {
	got, ok := maskJSONBody([]byte(`[{"password":"a"},{"name":"bob"}]`), []string{"password"}, "*")
	if want := `[{"password":"*"},{"name":"bob"}]`; !ok || got != want {
		t.Errorf("got %s, %v, want %s", got, ok, want)
	}
}

func TestMaskJSONBodyKeyMatching(t *testing.T) {
	cases := []struct {
		key      string
		keywords []string
		want     bool
	}{
		{"Password", []string{"password"}, true},
		{"access_token", []string{"TOKEN"}, true},
		{"username", []string{"password"}, false},
		{"anything", nil, false},
	}
	for _, c := range cases {
		got, _ := maskJSONBody([]byte(`{"`+c.key+`":"v"}`), c.keywords, "*")
		if masked := got == `{"`+c.key+`":"*"}`; masked != c.want {
			t.Errorf("key %q with %v: got %s, want masked = %v", c.key, c.keywords, got, c.want)
		}
	}
}

func TestMaskJSONBodyKeepsNumbers(t *testing.T) {
	in := `{"amount":1.0,"id":12345678901234567890}`
	if got, ok := maskJSONBody([]byte(in), []string{"password"}, "*"); !ok || got != in {
		t.Errorf("got %s, %v, want %s", got, ok, in)
	}
}

// TestMaskStringMatchesCore 驗證預設 maskChar 的 string 全遮與 v3 core 的 masker.All 逐字一致。
func TestMaskStringMatchesCore(t *testing.T) {
	for _, s := range []string{"secret", "", "中文密碼", "a"} {
		if got, want := maskString(s, "*"), masker.All(s); got != want {
			t.Errorf("maskString(%q, *) = %q, want %q (masker.All)", s, got, want)
		}
	}
}

func TestMaskStringCustomChar(t *testing.T) {
	if got := maskString("abc", "#"); got != "###" {
		t.Errorf("maskString(abc, #) = %q, want ###", got)
	}
	// rune 數而非 byte 數
	if got := maskString("中", "#"); got != "#" {
		t.Errorf("maskString(中, #) = %q, want #", got)
	}
}

func TestMaskJSONBodyNonString(t *testing.T) {
	for _, v := range []string{`42`, `true`, `{"a":1}`, `[1,2]`} {
		if got, _ := maskJSONBody([]byte(`{"k":`+v+`}`), []string{"k"}, "*"); got != `{"k":"****"}` {
			t.Errorf("value %s = %s, want fixed redaction", v, got)
		}
	}
}

func TestMaskedQuery(t *testing.T) {
	values := url.Values{"token": {"abcdef"}, "page": {"1"}}
	got := maskedQuery(values, []string{"token"}, "*")
	parsed, _ := url.ParseQuery(got)
	if parsed.Get("token") != "******" {
		t.Errorf("token = %q, want 6 stars", parsed.Get("token"))
	}
	if parsed.Get("page") != "1" {
		t.Errorf("page = %q, want 1 (untouched)", parsed.Get("page"))
	}
}

func TestMaskedQueryDoesNotMutateInput(t *testing.T) {
	values := url.Values{"token": {"abcdef"}}
	_ = maskedQuery(values, []string{"token"}, "*")
	if values.Get("token") != "abcdef" {
		t.Errorf("input mutated: token = %q, want abcdef", values.Get("token"))
	}
}

func TestMaskedHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer xyz")
	h.Set("X-Request-Id", "req-1")
	// case-insensitive 精確比對命中 Authorization
	got := maskedHeaders(h, []string{"authorization"}, "*")
	want := "Authorization=**********; X-Request-Id=req-1"
	if got != want {
		t.Errorf("maskedHeaders = %q, want %q", got, want)
	}
	// 不可修改原 header
	if h.Get("Authorization") != "Bearer xyz" {
		t.Errorf("original header mutated: %q", h.Get("Authorization"))
	}
}

func TestMaskedHeadersNilSafe(t *testing.T) {
	if got := maskedHeaders(nil, []string{"authorization"}, "*"); got != "" {
		t.Errorf("maskedHeaders(nil) = %q, want empty", got)
	}
}

func TestMaskJSONBodyScalarRoot(t *testing.T) {
	if got, ok := maskJSONBody([]byte(`"plain"`), []string{"password"}, "*"); !ok || got != `"plain"` {
		t.Errorf("scalar root = %s, %v, want unchanged", got, ok)
	}
}
