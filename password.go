package masker

// PasswordMasker 是密碼的 masker。
type PasswordMasker struct {
	mask string
}

// Mask 遮罩密碼，固定回傳 14 個遮罩字元，與原密碼長度無關。
// Example:
//
//	(&PasswordMasker{mask: "*"}).Mask("password") // returns "**************"
func (m *PasswordMasker) Mask(value string) string {
	var buf [64]byte
	return string(m.AppendMask(buf[:0], value))
}

// AppendMask 實作 AppendMasker。
func (m *PasswordMasker) AppendMask(dst []byte, value string) []byte {
	return appendRepeat(dst, m.mask, 14)
}
