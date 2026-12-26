package masker

// IDMasker 是身分證、護照等證號的 masker，遮罩第 7–10 位（1-indexed）。
type IDMasker struct {
	mask string
}

// Mask 遮罩證號，將第 7–10 位字元換成遮罩字元。
// Example:
//
//	(&IDMasker{mask: "*"}).Mask("A123456789") // returns "A12345****"
func (m *IDMasker) Mask(value string) string {
	var buf [64]byte
	return string(m.AppendMask(buf[:0], value))
}

// AppendMask 實作 AppendMasker。
func (m *IDMasker) AppendMask(dst []byte, value string) []byte {
	return appendWindow(dst, m.mask, 4, value, 6, 10)
}
