package masker

import (
	"strings"
	"unicode/utf8"
)

// NameMasker 是姓名的 masker，遮罩第 2、3 個字元並保留首尾。
// 以空白分隔的字（例如全名）各自獨立遮罩。
type NameMasker struct {
	mask string
}

// Mask 遮罩姓名，將中間字元換成遮罩字元。
//
// 規則：
//   - 長度 1：回傳 2 個遮罩字元
//   - 長度 2–3：遮罩第 2 個字元
//   - 長度 4 以上：遮罩第 2、3 個字元
//   - 含空白：每個字各自獨立遮罩
//
// Example:
//
//	(&NameMasker{mask: "*"}).Mask("John")     // returns "J**n"
//	(&NameMasker{mask: "*"}).Mask("John Doe") // returns "J**n D**e"
func (m *NameMasker) Mask(value string) string {
	var buf [64]byte
	return string(m.AppendMask(buf[:0], value))
}

// AppendMask 實作 AppendMasker。
func (m *NameMasker) AppendMask(dst []byte, value string) []byte {
	value = validText(value)
	for {
		word, rest, more := strings.Cut(value, " ")
		dst = m.appendWord(dst, word)
		if !more {
			return dst
		}
		dst = append(dst, ' ')
		value = rest
	}
}

// appendWord 以兩個遮罩字元取代第 2 個字元；4 字以上取代第 2、3 個字元；單一字元時整個取代。
func (m *NameMasker) appendWord(dst []byte, word string) []byte {
	switch l := utf8.RuneCountInString(word); {
	case l == 1:
		return appendWindow(dst, m.mask, 2, word, 0, 1)
	case l > 3:
		return appendWindow(dst, m.mask, 2, word, 1, 3)
	}
	return appendWindow(dst, m.mask, 2, word, 1, 2)
}
