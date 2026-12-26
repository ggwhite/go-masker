package masker

import (
	"errors"
	"testing"
	"unicode/utf8"
)

var appendValues = []string{
	"", "a", "John", "John Doe", "  x  y ", "王小明", "😀😁😂😃😄", "A123456789", "0987654321", "0227993078",
	"4111111111111111", "john@gmail.com", "@x", "a@", "a@b@c", "a\xffb c\xfe", "+886 2 2799-3078", "https://u:p@h/x",
}

var appendTags = []MaskerType{
	TypeNone, TypePassword, TypeName, TypeAddress, TypeEmail, TypeMobile, TypeTel, TypeID, TypeCredit, TypeURL, TypeAbuse, TypeAll,
	"first-3", "last-2", "mid-1-2", "mobile-3-4", "tel-2-8", "tel-3-2-8-space", "typo", "mid-x-1",
}

// upper 只實作 Mask；direct 另外實作 AppendMask，用來確認它有被採用。
type upper struct{}

func (upper) Mask(string) string { return "UP" }

type direct struct{ upper }

func (direct) AppendMask(dst []byte, _ string) []byte { return append(dst, "DIRECT"...) }

// TestAppendMaskMatchesMarshal：AppendMask 在每種模式下都與 Marshal 相同，並保留 dst 原有內容。
func TestAppendMaskMatchesMarshal(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithFailClosed()}, {WithMaskChar('○')}, {WithFailClosed(), WithMaskChar('○')}} {
		m := NewMaskerMarshaler(opts...)
		for _, tag := range appendTags {
			for _, v := range appendValues {
				want, wantErr := m.Marshal(tag, v)
				got, err := m.AppendMask([]byte("pre:"), tag, v)
				if string(got) != "pre:"+want || (err == nil) != (wantErr == nil) {
					t.Errorf("AppendMask(%s, %q) = %q, %v; Marshal = %q, %v", tag, v, got, err, want, wantErr)
				}
			}
		}
	}
}

func TestAppendMaskCustomMaskers(t *testing.T) {
	m := NewMaskerMarshaler()
	m.Register("up", upper{})
	m.Register("direct", direct{})
	if got, _ := m.AppendMask(nil, "up", "x"); string(got) != "UP" {
		t.Errorf("up = %q", got)
	}
	if got, _ := m.AppendMask(nil, "direct", "x"); string(got) != "DIRECT" {
		t.Errorf("direct = %q", got)
	}
}

func TestAppendFormatMatchesFormat(t *testing.T) {
	type inner struct {
		N string `mask:"name"`
	}
	p := inner{"John"}
	for _, m := range []*MaskerMarshaler{NewMaskerMarshaler(), NewMaskerMarshaler(WithFailClosed())} {
		for _, v := range []interface{}{
			nil, "text", 42, inner{"John Doe"}, &p, []inner{{"a"}, {"王小明"}}, map[string]inner{"b": {"x"}, "a": {"y"}},
			errors.New("e"), []byte("raw"), benchFixture(), benchFmtFixture(), NewPhone(rawPhone),
		} {
			want := m.Format(v)
			if got := string(m.AppendFormat(nil, v)); got != want {
				t.Errorf("AppendFormat(nil, %T) = %q, want %q", v, got, want)
			}
			if got := string(m.AppendFormat([]byte("pre:"), v)); got != "pre:"+want {
				t.Errorf("AppendFormat(pre, %T) = %q, want %q", v, got, "pre:"+want)
			}
		}
	}
}

func TestAppendDoesNotAllocate(t *testing.T) {
	m := NewMaskerMarshaler()
	in := benchFmtFixture()
	buf := make([]byte, 0, 1024)
	if n := testing.AllocsPerRun(100, func() { buf = m.AppendFormat(buf[:0], &in) }); n > 1 {
		t.Errorf("AppendFormat allocs = %v, want <= 1", n)
	}
	for _, tag := range []MaskerType{TypeName, TypeEmail, TypeMobile, TypeID, TypeCredit, TypeAddress, TypeTel, TypePassword, TypeAll} {
		if n := testing.AllocsPerRun(100, func() { buf, _ = m.AppendMask(buf[:0], tag, "0987654321") }); n > 0 {
			t.Errorf("AppendMask(%s) allocs = %v, want 0", tag, n)
		}
	}
}

// TestRegisterTakesEffectAfterFormat：查找結果有快取，換掉或移除 masker 後必須立刻生效。
func TestRegisterTakesEffectAfterFormat(t *testing.T) {
	type user struct {
		V string `mask:"swap"`
	}
	m, other := NewMaskerMarshaler(), NewMaskerMarshaler()
	m.Register("swap", upper{})
	other.Register("swap", direct{})
	if got := m.Format(user{"x"}) + other.Format(user{"x"}); got != "{UP}{DIRECT}" {
		t.Fatalf("two marshalers = %s", got)
	}
	m.Register("swap", direct{})
	if got := m.Format(user{"x"}); got != "{DIRECT}" {
		t.Errorf("after Register = %s", got)
	}
	m.Unregister("swap")
	if got := m.Format(user{"x"}); got != "{*}" {
		t.Errorf("after Unregister = %s", got)
	}
}

func TestZeroMarshalerRegister(t *testing.T) {
	var m MaskerMarshaler
	m.Register("up", upper{})
	if got, err := m.Marshal("up", "x"); err != nil || got != "UP" {
		t.Errorf("got %q, %v", got, err)
	}
}

func FuzzMaskersKeepValidUTF8(f *testing.F) {
	for _, v := range appendValues {
		f.Add(v)
	}
	m := NewMaskerMarshaler()
	f.Fuzz(func(t *testing.T, v string) {
		for _, tag := range appendTags[:18] {
			out, err := m.Marshal(tag, v)
			if err != nil {
				t.Fatal(err)
			}
			if utf8.ValidString(v) && tag != TypeURL && !utf8.ValidString(out) {
				t.Errorf("%s(%q) = %q is not valid UTF-8", tag, v, out)
			}
		}
	})
}

// TestSecondMarshalerDoesNotAllocateMore：type cache 由所有 marshaler 共用，輪流使用不得每次都配置記憶體。
func TestSecondMarshalerDoesNotAllocateMore(t *testing.T) {
	a, b := NewMaskerMarshaler(), NewMaskerMarshaler()
	in := benchFmtFixture()
	buf := make([]byte, 0, 1024)
	n := testing.AllocsPerRun(100, func() {
		buf = a.AppendFormat(buf[:0], &in)
		buf = b.AppendFormat(buf[:0], &in)
	})
	if n > 2 {
		t.Errorf("allocs = %v, want <= 2", n)
	}
}
