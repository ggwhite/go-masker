package masker

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// WithFailClosed 開啟「不確定就全遮」模式，預設關閉。
//
// 開啟後：
//   - 值不符合該遮罩預期的形狀時（例如太短的身分證、帶 - 的卡號、解析失敗的 URL），
//     每個字元都換成遮罩字元，而不是露出大部分原值。
//   - 帶遮罩類 tag 但無法遮罩的值（數值、time.Time 等）輸出 zero value。
//   - 此 marshaler 為 DefaultMaskerMarshaler 時，package-level 的 Mask 遇到未知型別會全遮。
//
// 以 Register 註冊的自訂 masker 自行負責，不套用形狀檢查。Struct 與 Marshal 遇到未知 tag 仍回 error。
func WithFailClosed() Option {
	return func(m *MaskerMarshaler) {
		m.failClosed = true
	}
}

// zeroed 回報帶 tag 但無法遮罩的值是否要以 zero value 取代。
func (m *MaskerMarshaler) zeroed(r *rule) bool {
	return m.failClosed && r != nil && !r.structural
}

// fits 回報 value 是否符合內建 masker 預期的形狀；自訂 masker 一律視為符合。
func fits(mk Masker, value string) bool {
	n := utf8.RuneCountInString(value)
	switch mk.(type) {
	case *IDMasker:
		return n >= 10
	case *MobileMasker:
		return n >= 7
	case *CreditMasker:
		return n >= 13 && n <= 19 && strings.Trim(value, "0123456789") == ""
	case *TelephoneMasker:
		n = utf8.RuneCountInString(telCleaner.Replace(value))
		return n == 8 || n == 10
	case *EmailMasker:
		account, _, ok := strings.Cut(value, "@")
		return ok && utf8.RuneCountInString(account) > 3
	case *URLMasker:
		u, err := url.Parse(value)
		return err == nil && !strings.Contains(u.Opaque, "@")
	}
	return true
}
