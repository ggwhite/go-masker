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
	if value == "" {
		return ""
	}
	return string(m.appendMask(make([]byte, 0, len(value)+8), value))
}

func (m *NameMasker) appendMask(dst []byte, value string) []byte {
	if !utf8.ValidString(value) {
		value = string([]rune(value)) // 不合法的 byte 各換成一個 U+FFFD
	}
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

// appendWord 保留第一個字元，以兩個遮罩字元取代第 2 個（3 字以內）或第 2、3 個字元。
func (m *NameMasker) appendWord(dst []byte, word string) []byte {
	if word == "" {
		return dst
	}
	_, n := utf8.DecodeRuneInString(word)
	first, tail := word[:n], word[n:]
	if tail != "" {
		dst = append(dst, first...)
	}
	drop := 1
	if utf8.RuneCountInString(tail) > 2 {
		drop = 2
	}
	for ; drop > 0 && tail != ""; drop-- {
		_, n = utf8.DecodeRuneInString(tail)
		tail = tail[n:]
	}
	dst = append(dst, m.mask...)
	dst = append(dst, m.mask...)
	return append(dst, tail...)
}
