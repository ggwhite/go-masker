package masker

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// AppendMasker 是可將結果直接附加到緩衝的 Masker，Format 與 AppendMask 會優先使用，省去中間字串。
// 自訂 masker 可選擇實作；AppendMask(nil, v) 的內容必須與 Mask(v) 相同。
type AppendMasker interface {
	Masker
	AppendMask(dst []byte, value string) []byte
}

// rule 是解析後的 mask tag。建立 type cache 時解析一次，走訪時不再處理 tag 字串。
type rule struct {
	tag        MaskerType
	structural bool // struct／mapstruct：依內層 struct 自己的 tag 遮罩
	dyn        dynamicTag
	last       *atomic.Pointer[found] // 記住上次查到的 masker；只有 type cache 裡的 rule 才有
}

// registry 是一個 marshaler 的 masker 表。建立後不再修改，Register 會整份換新。
type registry map[MaskerType]*found

// found 是表中的一筆；in 指回所屬的表，讓 rule 能確認記住的那筆仍然有效。
type found struct {
	in     *registry
	masker Masker
}

// dynamicTag 是帶參數的 tag；kind 為空字串代表不是動態 tag。
type dynamicTag struct {
	kind string // first、last、mid（含 mobile-F-E 與 id-F-E）、tel
	n    [3]int // first／last：[N]；mid：[keepFront, keepEnd]；tel：[國際碼, 區碼, 號碼] 長度
	sep  byte   // tel 的分隔字元
}

// parse 解析 tag。動態 tag 參數錯誤時回傳 error，但 r 仍可用：
// 使用者可能以相同前綴註冊了自訂 masker（例如 id-card）。
func (r *rule) parse(tag MaskerType) error {
	r.tag, r.structural = tag, structural(tag)
	kind, args, ok := strings.Cut(string(tag), "-")
	if !ok {
		return nil
	}
	dyn, err := parseDynamic(kind, args)
	if err != nil {
		return fmt.Errorf("invalid mask tag %q: %w", tag, err)
	}
	r.dyn = dyn
	return nil
}

// parseDynamic 解析動態 tag 前綴之後的參數：
//   - first-N、last-N：遮罩前／後 N 個字元
//   - mobile-F-E、id-F-E、mid-F-E：保留前 F 與後 E 個字元，中間遮罩
//   - tel-[國際碼-]區碼-號碼[-dash|-space]：依長度分段，遮罩最後 4 碼
//
// 不認得的前綴回傳 zero value 且沒有 error。
func parseDynamic(kind, args string) (d dynamicTag, err error) {
	names := []string{"N"}
	least := []int{0}
	parts := strings.Split(args, "-")
	switch kind {
	case "first", "last":
	case "mobile", "id", "mid":
		kind, names, least = "mid", []string{"keepFront", "keepEnd"}, []int{0, 0}
	case "tel":
		d.sep = '-'
		if last := parts[len(parts)-1]; last == "dash" || last == "space" {
			parts = parts[:len(parts)-1]
			if last == "space" {
				d.sep = ' '
			}
		}
		if len(parts) == 2 {
			parts = append([]string{"1"}, parts...) // 沒有國際碼：先補位，解析後歸零
			defer func() { d.n[0] = 0 }()
		}
		names, least = []string{"intlLen", "regionLen", "numberLen"}, []int{1, 1, 4}
	default:
		return d, nil
	}
	if len(parts) != len(names) {
		return d, fmt.Errorf("wrong number of parameters")
	}
	for i, p := range parts {
		if d.n[i], err = strconv.Atoi(p); err != nil || d.n[i] < least[i] {
			if least[i] == 0 {
				return d, fmt.Errorf("%s must be a non-negative integer", names[i])
			}
			return d, fmt.Errorf("%s must be an integer >= %d", names[i], least[i])
		}
	}
	if kind == "mid" && d.n[0] == 0 && d.n[1] == 0 {
		return d, fmt.Errorf("keepFront and keepEnd cannot both be 0")
	}
	d.kind = kind
	return d, nil
}

// append 將 value 遮罩後附加到 dst。value 長度不合而原樣放行時回傳 false。
func (d *dynamicTag) append(dst []byte, maskChar, value string) ([]byte, bool) {
	if d.kind == "tel" {
		return d.appendTel(dst, maskChar, value)
	}
	l := utf8.RuneCountInString(value)
	start, end := 0, l
	switch d.kind {
	case "first":
		end = min(d.n[0], l)
	case "last":
		start = max(l-d.n[0], 0)
	case "mid":
		if front, back := d.n[0], d.n[1]; front >= l || back >= l-front {
			return append(dst, value...), l == 0
		}
		start, end = d.n[0], l-d.n[1]
	}
	return appendWindow(dst, maskChar, end-start, value, start, end), true
}

func (d *dynamicTag) appendTel(dst []byte, maskChar, value string) ([]byte, bool) {
	empty := value == ""
	value = strings.TrimPrefix(telCleaner.Replace(value), "+")
	intl, region, prefix := d.n[0], d.n[1], d.n[2]-4
	if l := utf8.RuneCountInString(value); l != intl+region+prefix+4 {
		return append(dst, value...), empty
	}
	value = validText(value)
	if intl > 0 {
		dst = append(dst, '+')
	}
	for _, n := range []int{intl, region, prefix} {
		if n > 0 {
			i := runeIndex(value, n)
			dst = append(append(dst, value[:i]...), d.sep)
			value = value[i:]
		}
	}
	return appendRepeat(dst, maskChar, 4), true
}

// telCleaner 移除電話號碼中的格式字元。
var telCleaner = strings.NewReplacer(" ", "", "(", "", ")", "", "-", "")

// toEnd 作為 appendWindow 的 end，代表遮罩到字串結尾。
const toEnd = math.MaxInt

// appendWindow 將 value 的第 start 到 end 個字元換成 n 個遮罩字元後附加到 dst；空字串維持空字串。
func appendWindow(dst []byte, maskChar string, n int, value string, start, end int) []byte {
	if value == "" {
		return dst
	}
	i, j := min(start, len(value)), min(end, len(value))
	if !isASCII(value) {
		value = validText(value)
		i = runeIndex(value, start)
		j = i + runeIndex(value[i:], end-start)
	}
	dst = appendRepeat(append(dst, value[:i]...), maskChar, n)
	return append(dst, value[j:]...)
}

func appendRepeat(dst []byte, s string, n int) []byte {
	if len(s) == 1 { // 預設的 '*'：逐 byte 附加比逐字串附加快
		for c := s[0]; n > 0; n-- {
			dst = append(dst, c)
		}
	}
	for ; n > 0; n-- {
		dst = append(dst, s...)
	}
	return dst
}

// runeIndex 回傳第 n 個字元的 byte 位置，超過長度時為 len(s)。
func runeIndex(s string, n int) int {
	for i := range s {
		if n <= 0 {
			return i
		}
		n--
	}
	return len(s)
}

// validText 將每個不合法的 UTF-8 byte 換成 U+FFFD。
func validText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return string([]rune(s))
}

// find 取得 r 對應的 masker；動態 tag 回傳 nil 且沒有 error。
func (m *MaskerMarshaler) find(r *rule) (Masker, error) {
	if r.dyn.kind != "" {
		return nil, nil
	}
	reg := m.maskers.Load()
	if r.last != nil {
		if f := r.last.Load(); f != nil && f.in == reg {
			return f.masker, nil
		}
	}
	mk, err := m.Get(r.tag)
	if err == nil && r.last != nil {
		r.last.Store((*reg)[r.tag])
	}
	return mk, err
}

// mask 依 r 遮罩 value；tag 無效時回傳 error。
func (m *MaskerMarshaler) mask(r *rule, value string) (string, error) {
	mk, err := m.find(r)
	switch {
	case err != nil:
		return "", err
	case mk == nil:
		var buf [64]byte
		out, fit := r.dyn.append(buf[:0], m.maskChar, value)
		if fit || !m.failClosed {
			return string(out), nil
		}
	case !m.failClosed || fits(mk, value):
		return mk.Mask(value), nil
	}
	return m.hideAll(value), nil
}

// appendMask 與 mask 相同，但結果附加到 dst；出錯時回傳未改動的 dst。
func (m *MaskerMarshaler) appendMask(dst []byte, r *rule, value string) ([]byte, error) {
	mk, err := m.find(r)
	switch {
	case err != nil:
		return dst, err
	case mk == nil:
		out, fit := r.dyn.append(dst, m.maskChar, value)
		if fit || !m.failClosed {
			return out, nil
		}
	case !m.failClosed || fits(mk, value):
		if am, ok := mk.(AppendMasker); ok {
			return am.AppendMask(dst, value), nil
		}
		return append(dst, mk.Mask(value)...), nil
	}
	return m.appendHidden(dst, value), nil
}

// appendHidden 將 value 的每個字元換成遮罩字元後附加到 dst。
func (m *MaskerMarshaler) appendHidden(dst []byte, value string) []byte {
	return appendRepeat(dst, m.maskChar, utf8.RuneCountInString(value))
}

func (m *MaskerMarshaler) hideAll(value string) string {
	return string(m.appendHidden(nil, value))
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
