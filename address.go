package masker

import "unicode/utf8"

// AddressMasker 是地址的 masker。
type AddressMasker struct {
	mask string
}

// Mask 遮罩地址，遮罩最後 6 個字元。
// Example:
//
//	(&AddressMasker{mask: "*"}).Mask("台北市內湖區內湖路一段737巷1號1樓") // returns "台北市內湖區******"
func (m *AddressMasker) Mask(value string) string {
	var buf [64]byte
	return string(m.AppendMask(buf[:0], value))
}

// AppendMask 實作 AppendMasker。
func (m *AddressMasker) AppendMask(dst []byte, value string) []byte {
	if value != "" && utf8.RuneCountInString(value) <= 6 {
		return appendRepeat(dst, m.mask, 6)
	}
	return appendWindow(dst, m.mask, 6, value, 6, toEnd)
}
