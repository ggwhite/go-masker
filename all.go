package masker

import "unicode/utf8"

// AllMasker 是把每個字元都換成遮罩字元的 masker。
type AllMasker struct {
	mask string
}

// Mask 將值中的每個字元都換成遮罩字元。
// Example:
//
//	(&AllMasker{mask: "*"}).Mask("secret") // returns "******"
func (m *AllMasker) Mask(value string) string {
	var buf [64]byte
	return string(m.AppendMask(buf[:0], value))
}

// AppendMask 實作 AppendMasker。
func (m *AllMasker) AppendMask(dst []byte, value string) []byte {
	return appendRepeat(dst, m.mask, utf8.RuneCountInString(value))
}
