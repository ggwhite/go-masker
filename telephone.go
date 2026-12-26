package masker

import "unicode/utf8"

// TelephoneMasker 是市話的 masker。
type TelephoneMasker struct {
	mask string
}

// Mask 遮罩市話，移除 "("、")"、" "、"-" 後遮罩最後 4 碼，格式化為 "(XX)XXXX-****"。
// Example:
//
//	(&TelephoneMasker{mask: "*"}).Mask("0227993078") // returns "(02)2799-****"
func (m *TelephoneMasker) Mask(value string) string {
	var buf [64]byte
	return string(m.AppendMask(buf[:0], value))
}

// AppendMask 實作 AppendMasker。
func (m *TelephoneMasker) AppendMask(dst []byte, value string) []byte {
	value = telCleaner.Replace(value)
	l := utf8.RuneCountInString(value)
	if l != 8 && l != 10 {
		return append(dst, value...)
	}
	value = validText(value)
	if l == 10 {
		area := runeIndex(value, 2)
		dst = append(dst, '(')
		dst = append(dst, value[:area]...)
		dst = append(dst, ')')
		value = value[area:]
	}
	dst = append(dst, value[:runeIndex(value, 4)]...)
	return appendRepeat(append(dst, '-'), m.mask, 4)
}
