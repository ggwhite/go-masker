package masker

import "strings"

// EmailMasker 是 email 的 masker。
type EmailMasker struct {
	mask string
}

// Mask 遮罩 email，保留網域與前 3 個字元。
// Example:
//
//	(&EmailMasker{mask: "*"}).Mask("ggw.chang@gmail.com") // returns "ggw****@gmail.com"
func (m *EmailMasker) Mask(value string) string {
	var buf [64]byte
	return string(m.AppendMask(buf[:0], value))
}

// AppendMask 實作 AppendMasker。
func (m *EmailMasker) AppendMask(dst []byte, value string) []byte {
	account, domain, ok := strings.Cut(value, "@")
	if !ok {
		return appendWindow(dst, m.mask, 4, value, 3, 7)
	}
	dst = append(appendWindow(dst, m.mask, 4, account, 3, toEnd), '@')
	return append(dst, domain...)
}
