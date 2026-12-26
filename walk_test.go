package masker

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	rawPhone    = "0987654321"
	maskedPhone = "0987***321"
)

type (
	walkIn struct {
		P string `mask:"mobile"`
	}
	walkBad struct {
		P string `mask:"typo"`
	}
	phoneT  string
	secretB []byte
)

func (p phoneT) String() string { return string(p) }

// walkCase 以同一份輸入同時驗證 Struct 的 JSON 與 Format 字串。
type walkCase struct {
	name       string
	in         any
	wantJSON   string
	wantFormat string
}

func runWalkCases(t *testing.T, cases []walkCase) {
	t.Helper()
	m := NewMaskerMarshaler()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			before := fmt.Sprintf("%#v", tt.in)
			out, err := m.Struct(tt.in)
			if err != nil {
				t.Fatalf("Struct error: %v", err)
			}
			b, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tt.wantJSON {
				t.Errorf("Struct = %s, want %s", b, tt.wantJSON)
			}
			if got := m.Format(tt.in); got != tt.wantFormat {
				t.Errorf("Format = %s, want %s", got, tt.wantFormat)
			}
			if after := fmt.Sprintf("%#v", tt.in); after != before {
				t.Errorf("input was modified: %s -> %s", before, after)
			}
		})
	}
}

func TestWalkMasksEveryKind(t *testing.T) {
	s := rawPhone
	ps := &s
	runWalkCases(t, []walkCase{
		{"pointer", struct {
			V *string `mask:"mobile"`
		}{ps}, `{"V":"0987***321"}`, `{&0987***321}`},
		{"pointer to pointer", struct {
			V **string `mask:"mobile"`
		}{&ps}, `{"V":"0987***321"}`, `{&&0987***321}`},
		{"nil pointer", struct {
			V *string `mask:"mobile"`
		}{}, `{"V":null}`, `{<nil>}`},
		{"map", struct {
			V map[string]string `mask:"mobile"`
		}{map[string]string{"b": s, "a": s}}, `{"V":{"a":"0987***321","b":"0987***321"}}`, `{map[a:0987***321 b:0987***321]}`},
		{"nil map", struct {
			V map[string]string `mask:"mobile"`
		}{}, `{"V":null}`, `{map[]}`},
		{"array", struct {
			V [2]string `mask:"mobile"`
		}{[2]string{s, ""}}, `{"V":["0987***321",""]}`, `{[0987***321 ]}`},
		{"slice of pointers", struct {
			V []*string `mask:"mobile"`
		}{[]*string{ps, nil}}, `{"V":["0987***321",null]}`, `{[&0987***321 <nil>]}`},
		{"slice of named strings", struct {
			V []phoneT `mask:"mobile"`
		}{[]phoneT{rawPhone}}, `{"V":["0987***321"]}`, `{[0987***321]}`},
		{"nested slices", struct {
			V [][]string `mask:"mobile"`
		}{[][]string{{s}, nil}}, `{"V":[["0987***321"],null]}`, `{[[0987***321] []]}`},
		{"bytes", struct {
			V []byte `mask:"last-2"`
		}{[]byte("abcd")}, `{"V":"YWIqKg=="}`, `{[97 98 42 42]}`},
		{"named bytes", struct {
			V secretB `mask:"last-2"`
		}{secretB("abcd")}, `{"V":"YWIqKg=="}`, `{[97 98 42 42]}`},
		{"nil bytes", struct {
			V []byte `mask:"all"`
		}{}, `{"V":null}`, `{[]}`},
		{"interface string", struct {
			V any `mask:"mobile"`
		}{s}, `{"V":"0987***321"}`, `{0987***321}`},
		{"interface slice", struct {
			V any `mask:"mobile"`
		}{[]string{s}}, `{"V":["0987***321"]}`, `{[0987***321]}`},
		{"interface map", struct {
			V map[string]any `mask:"mobile"`
		}{map[string]any{"a": s, "n": 1}}, `{"V":{"a":"0987***321","n":1}}`, `{map[a:0987***321 n:1]}`},
		{"stringer", struct {
			V fmt.Stringer `mask:"mobile"`
		}{phoneT(s)}, `{"V":"0987***321"}`, `{0987***321}`},
		{"struct tag on map", struct {
			V map[string]walkIn `mask:"struct"`
		}{map[string]walkIn{"a": {s}}}, `{"V":{"a":{"P":"0987***321"}}}`, `{map[a:{0987***321}]}`},
		{"struct tag on array", struct {
			V [1]walkIn `mask:"struct"`
		}{[1]walkIn{{s}}}, `{"V":[{"P":"0987***321"}]}`, `{[{0987***321}]}`},
		{"struct tag on nested slices", struct {
			V [][]walkIn `mask:"struct"`
		}{[][]walkIn{{{s}}}}, `{"V":[[{"P":"0987***321"}]]}`, `{[[{0987***321}]]}`},
		{"mapstruct tag on struct", struct {
			V *walkIn `mask:"mapstruct"`
		}{&walkIn{s}}, `{"V":{"P":"0987***321"}}`, `{&{0987***321}}`},
		{"unmaskable stays as is", struct {
			V []int `mask:"all"`
		}{[]int{1, 2}}, `{"V":[1,2]}`, `{[1 2]}`},
	})
	if s != rawPhone {
		t.Errorf("the string behind the input pointer changed to %q", s)
	}
}

// TestWalkFormatNeverShowsMore：interface 內裝著遮不了的值時，Format 維持 <nil>，不得為了與 Struct 一致而印出原值。
func TestWalkFormatNeverShowsMore(t *testing.T) {
	m := NewMaskerMarshaler()
	type holder struct {
		V any `mask:"mobile"`
	}
	for _, v := range []any{4111111111111111, walkIn{rawPhone}, &walkIn{rawPhone}, []int{41111111}} {
		if got := m.Format(holder{v}); got != "{<nil>}" {
			t.Errorf("Format(%T) = %s, want {<nil>}", v, got)
		}
	}
	// mapstruct 放在 interface 欄位：Format 一向只印 <nil>，不得因為走訪範圍變大而印出原值。
	s := rawPhone
	for _, v := range []any{s, &s, []string{s}, []any{s}, map[string]string{"a": s}, []byte(s), struct{ V string }{s}} {
		if got := m.Format(struct {
			V any `mask:"mapstruct"`
		}{v}); got != "{<nil>}" {
			t.Errorf("Format(mapstruct on %T) = %s, want {<nil>}", v, got)
		}
	}
	if got := m.Format(holder{[]any{walkIn{rawPhone}, rawPhone}}); got != "{[<nil> 0987***321]}" {
		t.Errorf("Format([]any) = %s", got)
	}
}

func TestWalkStringerKeepsNamedType(t *testing.T) {
	out, err := NewMaskerMarshaler().Struct(struct {
		V fmt.Stringer `mask:"mobile"`
	}{phoneT(rawPhone)})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.(*struct {
		V fmt.Stringer `mask:"mobile"`
	}).V; got != phoneT(maskedPhone) {
		t.Errorf("V = %#v, want phoneT(%s)", got, maskedPhone)
	}
}

func TestWalkSensitive(t *testing.T) {
	m := NewMaskerMarshaler()
	type holder struct {
		F Sensitive[string]            `mask:"struct"`
		M map[string]Sensitive[string] `mask:"mapstruct"`
		T Sensitive[string]            `mask:"mobile"`
	}
	in := holder{NewPhone(rawPhone), map[string]Sensitive[string]{"a": NewPhone(rawPhone)}, NewPhone(rawPhone)}
	out, err := m.Struct(in)
	if err != nil {
		t.Fatal(err)
	}
	h := out.(*holder)
	if h.F.Reveal() != rawPhone || h.M["a"].Reveal() != rawPhone || h.T.Reveal() != rawPhone {
		t.Errorf("Struct lost the Sensitive value: %q %q %q", h.F.Reveal(), h.M["a"].Reveal(), h.T.Reveal())
	}
	if got, want := m.Format(in), "{0987***321 map[a:0987***321] 0987***321}"; got != want {
		t.Errorf("Format = %s, want %s", got, want)
	}

	type inner struct{ a, b Sensitive[string] }
	type outer struct {
		Plain Sensitive[string]
		Ptr   *Sensitive[string]
		In    inner
	}
	p := NewPhone(rawPhone)
	got := m.Format(outer{p, &p, inner{p, NewPhone(rawPhone, WithRedact())}})
	if want := "{0987***321 &0987***321 {0987***321 [REDACTED]}}"; got != want {
		t.Errorf("Format untagged = %s, want %s", got, want)
	}

	// 內嵌 Sensitive 的 struct 仍要輸出自己的其他欄位。
	type embedded struct {
		Sensitive[string]
		N int
	}
	if got, want := m.Format(embedded{p, 7}), "{0987***321 7}"; got != want {
		t.Errorf("Format embedded = %s, want %s", got, want)
	}
}

// TestWalkRejectedShapes：Struct 原本就回 error 的形狀維持 error，而 Format 不得印出原值。
func TestWalkRejectedShapes(t *testing.T) {
	m := NewMaskerMarshaler()
	s := rawPhone
	in := &walkIn{s}
	ins := []walkIn{{s}}
	tests := []struct {
		name       string
		in         any
		wantFormat string
	}{
		{"string", struct {
			V string `mask:"struct"`
		}{s}, "{**********}"},
		{"string slice", struct {
			V []string `mask:"struct"`
		}{[]string{s}}, "{[**********]}"},
		{"string slice mapstruct", struct {
			V []string `mask:"mapstruct"`
		}{[]string{s}}, "{[**********]}"},
		{"string pointer", struct {
			V *string `mask:"struct"`
		}{&s}, "{&**********}"},
		{"pointer to pointer", struct {
			V **walkIn `mask:"struct"`
		}{&in}, "{&&{0987***321}}"},
		{"pointer to slice", struct {
			V *[]walkIn `mask:"struct"`
		}{&ins}, "{&[{0987***321}]}"},
		{"interface string", struct {
			V any `mask:"struct"`
		}{s}, "{**********}"},
		{"interface string mapstruct", struct {
			V any `mask:"mapstruct"`
		}{s}, "{<nil>}"},
		{"interface slice", struct {
			V any `mask:"struct"`
		}{ins}, "{[{0987***321}]}"},
		{"nil in interface slice", struct {
			V []any `mask:"struct"`
		}{[]any{nil, walkIn{s}}}, "{[<nil> {0987***321}]}"},
		{"unknown tag on pointer", struct {
			V *string `mask:"typo"`
		}{&s}, "{&**********}"},
		{"unknown tag on map", struct {
			V map[string]string `mask:"typo"`
		}{map[string]string{"a": s}}, "{map[a:**********]}"},
		{"unknown tag inside mapstruct", struct {
			V map[string]walkBad `mask:"mapstruct"`
		}{map[string]walkBad{"a": {s}}}, "{map[a:{**********}]}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if out, err := m.Struct(tt.in); err == nil {
				t.Errorf("Struct = %+v, want an error", out)
			}
			if got := m.Format(tt.in); got != tt.wantFormat {
				t.Errorf("Format = %s, want %s", got, tt.wantFormat)
			}
		})
	}
}

// TestWalkStructuralLeavesStayAsIs：map／array 底下的純量在結構類 tag 下沿用原樣輸出的既有行為。
func TestWalkStructuralLeavesStayAsIs(t *testing.T) {
	runWalkCases(t, []walkCase{
		{"mapstruct", struct {
			V map[string]string `mask:"mapstruct"`
		}{map[string]string{"a": "x"}}, `{"V":{"a":"x"}}`, `{map[a:x]}`},
		{"struct on map", struct {
			V map[string]string `mask:"struct"`
		}{map[string]string{"a": "x"}}, `{"V":{"a":"x"}}`, `{map[a:x]}`},
		{"struct on array", struct {
			V [1]string `mask:"struct"`
		}{[1]string{"x"}}, `{"V":["x"]}`, `{[x]}`},
	})
}

func TestFormatRootContainers(t *testing.T) {
	m := NewMaskerMarshaler()
	tests := []struct {
		in   any
		want string
	}{
		{[]walkIn{{rawPhone}}, "[{0987***321}]"},
		{[]*walkIn{{rawPhone}, nil}, "[&{0987***321} <nil>]"},
		{map[string]walkIn{"a": {rawPhone}}, "map[a:{0987***321}]"},
		{[]any{walkIn{rawPhone}, 1, "x"}, "[{0987***321} 1 x]"},
		{NewPhone(rawPhone), "0987***321"},
		{"plain", "plain"},
	}
	for _, tt := range tests {
		if got := m.Format(tt.in); got != tt.want {
			t.Errorf("Format(%T) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

type (
	ringTagged struct {
		Name string      `mask:"name"`
		Next *ringTagged `mask:"struct"`
	}
	ringMap struct {
		Kids map[string]*ringMap `mask:"mapstruct"`
	}
	ringTwo struct {
		A, B *ringTwo `mask:"struct"`
	}
	ringFree struct{ Next *ringFree }
	ringAny  struct {
		V []any `mask:"all"`
	}
)

func TestMaxDepthStopsCycles(t *testing.T) {
	tagged := &ringTagged{Name: "John Doe"}
	tagged.Next = tagged
	viaMap := &ringMap{Kids: map[string]*ringMap{}}
	viaMap.Kids["a"], viaMap.Kids["b"] = viaMap, viaMap
	two := &ringTwo{}
	two.A, two.B = two, two
	free := &ringFree{}
	free.Next = free
	list := []any{nil, "x"}
	list[0] = list

	m := NewMaskerMarshaler()
	for _, tt := range []struct {
		name     string
		in       any
		structOK bool
	}{
		{"tagged pointer", tagged, false},
		{"tagged map", viaMap, false},
		{"two edges", two, false},
		{"untagged pointer", free, true},
		{"slice of any", &ringAny{list}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			_, err := m.Struct(tt.in)
			if tt.structOK && err != nil {
				t.Errorf("Struct error = %v, want nil", err)
			}
			if !tt.structOK && !errors.Is(err, ErrMaxDepth) {
				t.Errorf("Struct error = %v, want ErrMaxDepth", err)
			}
			got := m.Format(tt.in)
			if !strings.Contains(got, "<max-depth>") {
				t.Errorf("Format has no <max-depth> marker (len %d)", len(got))
			}
			if again := m.Format(tt.in); again != got {
				t.Error("Format of cyclic data is not deterministic")
			}
			if d := time.Since(start); d > time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

type ringKey struct{ M map[*ringKey]int }

// TestMaxDepthStopsCyclesInMapKeys：循環經過 map key 時，Format 要在時限內結束且輸出固定。
func TestMaxDepthStopsCyclesInMapKeys(t *testing.T) {
	a, b := &ringKey{}, &ringKey{}
	a.M = map[*ringKey]int{a: 1, b: 2}
	b.M = a.M
	done := make(chan string, 1)
	go func() {
		m := NewMaskerMarshaler()
		first := m.Format(a)
		for i := 0; i < 20; i++ {
			if again := m.Format(a); again != first {
				first = "not deterministic"
			}
		}
		done <- first
	}()
	select {
	case got := <-done:
		if want := "&{map[<max-depth>]}"; got != want {
			t.Errorf("Format = %.200s, want %s", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Format did not finish")
	}
}

func TestStructErrorForStringInInterface(t *testing.T) {
	_, err := NewMaskerMarshaler().Struct(struct {
		V any `mask:"struct"`
	}{"x"})
	if want := "input must be a struct or pointer to struct, got string"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %s", err, want)
	}
}

func TestWithMaxDepth(t *testing.T) {
	chain := func(n int) *ringTagged {
		var head *ringTagged
		for i := 0; i < n; i++ {
			head = &ringTagged{Name: "John Doe", Next: head}
		}
		return head
	}
	def := NewMaskerMarshaler()
	if _, err := def.Struct(chain(900)); err != nil {
		t.Errorf("900 nodes with the default limit: %v", err)
	}
	if got := def.Format(chain(900)); strings.Contains(got, "<max-depth>") {
		t.Error("Format cut a 900-node list with the default limit")
	}

	small := NewMaskerMarshaler(WithMaxDepth(5))
	if _, err := small.Struct(chain(10)); !errors.Is(err, ErrMaxDepth) {
		t.Errorf("limit 5, 10 nodes: err = %v, want ErrMaxDepth", err)
	}
	if got, want := NewMaskerMarshaler(WithMaxDepth(2)).Format(chain(4)), "&{J**n D**e &{J**n D**e <max-depth>}}"; got != want {
		t.Errorf("Format = %s, want %s", got, want)
	}
	if _, err := NewMaskerMarshaler(WithMaxDepth(0)).Struct(chain(10)); err != nil {
		t.Errorf("WithMaxDepth(0) must keep the default: %v", err)
	}
}

func TestWalkConcurrent(t *testing.T) {
	resetTypeCache()
	m := NewMaskerMarshaler()
	in := struct {
		V map[string][]*walkIn `mask:"struct"`
	}{map[string][]*walkIn{"a": {{rawPhone}}}}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Struct(in); err != nil {
				t.Error(err)
			}
			if got := m.Format(in); got != "{map[a:[&{0987***321}]]}" {
				t.Errorf("Format = %s", got)
			}
		}()
	}
	wg.Wait()
}
