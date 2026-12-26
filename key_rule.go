package masker

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
)

// KeyRule 以 key 名稱決定如何遮罩 value，用於沒有 struct tag 可用的資料。
// Keywords 與 Patterns 任一命中即套用 MaskerType。
//
// 這是靠名稱猜測，必然會誤遮（phone_count）與漏遮（名稱不在規則裡）。
// 能改業務程式碼時，優先使用 struct tag 或 Sensitive[T]。
type KeyRule struct {
	// Keywords 為不分大小寫的子字串比對。空字串會命中所有 key。
	Keywords []string
	// Patterns 以 regex 比對原始 key，nil 會略過。
	Patterns []*regexp.Regexp
	// MaskerType 為命中時的遮罩型別；空值視為 TypeAll，不存在的型別一律全遮。
	MaskerType MaskerType
}

func (k *KeyRule) matches(key, lower string) bool {
	for _, kw := range k.Keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	for _, p := range k.Patterns {
		if p != nil && p.MatchString(key) {
			return true
		}
	}
	return false
}

// MaskKey 以第一條命中 key 的規則遮罩 value；沒有規則命中時回傳原值與 false。
func (m *MaskerMarshaler) MaskKey(key, value string, rules ...KeyRule) (string, bool) {
	lower := strings.ToLower(key)
	for i := range rules {
		if !rules[i].matches(key, lower) {
			continue
		}
		t := rules[i].MaskerType
		if t == "" {
			t = TypeAll
		}
		out, err := m.Marshal(t, value)
		if err != nil {
			out = m.hideAll(value)
		}
		return out, true
	}
	return value, false
}

// MaskMap 回傳依 rules 遮罩後的新 map，不修改輸入。命中的 string 依規則遮罩；
// 命中的其他值（包含整個 object 或 array）換成固定 4 個遮罩字元，不透露內容與型別。
// 沒有命中時往 map[string]any 與 []any 裡面繼續找，其他型別原樣保留。
// Example:
//
//	m.MaskMap(map[string]any{"phone": "0987654321", "page": 1},
//		masker.KeyRule{Keywords: []string{"phone"}, MaskerType: masker.TypeMobile})
//	// map[page:1 phone:0987***321]
func (m *MaskerMarshaler) MaskMap(v map[string]any, rules ...KeyRule) map[string]any {
	w := keyWalker{m: m, rules: rules}
	out, _ := w.value(v).(map[string]any)
	return out
}

// MaskJSON 以 MaskMap 的規則遮罩 JSON。object 的 key 會依字母排序，未命中的數字保留原本寫法。
// raw 不是單一合法的 JSON 值時回傳 error；error 不含 raw 的內容。
func (m *MaskerMarshaler) MaskJSON(raw []byte, rules ...KeyRule) ([]byte, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, errInvalidJSON
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errInvalidJSON
	}
	w := keyWalker{m: m, rules: rules}
	return json.Marshal(w.value(v))
}

var errInvalidJSON = errors.New("masker: input is not a single valid JSON value")

// keyWalker 走訪 MaskMap 與 MaskJSON 的值。超過深度上限的部分整個換成遮罩字元；
// 碰到上限後，之後遇到的 map 與 slice 也一律換掉，避免循環加分支造成指數成長。
type keyWalker struct {
	m     *MaskerMarshaler
	rules []KeyRule
	depth int
	cut   bool
}

func (w *keyWalker) value(v any) any {
	object, isMap := v.(map[string]any)
	list, _ := v.([]any)
	if object == nil && list == nil {
		return v
	}
	if w.cut || w.depth >= w.m.depthLimit() {
		w.cut = true
		return w.hidden()
	}
	w.depth++
	defer func() { w.depth-- }()
	if isMap {
		out := make(map[string]any, len(object))
		for key, val := range object {
			s, isString := val.(string)
			if masked, ok := w.m.MaskKey(key, s, w.rules...); !ok {
				out[key] = w.value(val)
			} else if isString {
				out[key] = masked
			} else {
				out[key] = w.hidden()
			}
		}
		return out
	}
	out := make([]any, len(list))
	for i, val := range list {
		out[i] = w.value(val)
	}
	return out
}

func (w *keyWalker) hidden() string { return strings.Repeat(w.m.maskChar, 4) }
