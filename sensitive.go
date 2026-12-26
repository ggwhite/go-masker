package masker

import (
	"encoding"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"
)

// 編譯期斷言：value type 必須滿足所有安全輸出介面，避免日後改動破壞自動遮罩路徑。
var (
	_ fmt.Formatter          = Sensitive[string]{}
	_ fmt.Stringer           = Sensitive[string]{}
	_ fmt.GoStringer         = Sensitive[string]{}
	_ json.Marshaler         = Sensitive[string]{}
	_ encoding.TextMarshaler = Sensitive[string]{}
	_ slog.LogValuer         = Sensitive[string]{}
)

// Sensitive 是泛型安全型別，把遮罩從「開發者記得做」變成「洩漏原值要刻意呼叫 Reveal」。
// 任何自動輸出路徑（fmt 列印、%#v、json.Marshal、encoding.TextMarshaler、slog）一律輸出遮罩值，
// 原始值只有透過 Reveal（與寫入 DB 的 Value）才能取得。建構時就算好 masked 並快取，之後取值零額外成本。
type Sensitive[T any] struct {
	raw        func() T       // 唯一原值來源；包成 closure，讓以 reflection 列印的工具只看得到函式位址
	masked     string         // 建構時算好並快取的遮罩字串
	mask       func(T) string // 綁定的遮罩函式，供 UnmarshalJSON 重算 masked 用
	redact     bool           // 完全替換模式：輸出 redactText 而非部分遮罩
	redactText string         // redact 模式下的替換文字（預設 [REDACTED]）
}

// NewSensitive 建立綁定指定遮罩函式的 Sensitive[T]，是所有內建建構子的共同底層。
// 建構時立即執行 maskFn(raw) 算出 masked 並快取，同時保存 maskFn 供 UnmarshalJSON 重算用。
// maskFn 為 nil 時 masked 設為空字串（安全預設，絕不回傳原值）。
// 傳入 WithRedact／WithRedactText 可啟用完全替換模式，redact 狀態建構時固定不可變。
// Example:
//
//	s := masker.NewSensitive("0987654321", masker.Mobile)
//	fmt.Println(s) // 0987***321
func NewSensitive[T any](raw T, maskFn func(T) string, opts ...SensitiveOption) Sensitive[T] {
	cfg := sensitiveConfig{redactText: DefaultRedactText}
	for _, opt := range opts {
		opt(&cfg)
	}
	masked := ""
	if maskFn != nil {
		masked = maskFn(raw)
	}
	return Sensitive[T]{
		raw:        func() T { return raw },
		masked:     masked,
		mask:       maskFn,
		redact:     cfg.redact,
		redactText: cfg.redactText,
	}
}

// display 回傳對外輸出的字串：redact 模式回傳替換文字，否則回傳部分遮罩值。
// 所有自動輸出介面（String／GoString／MarshalJSON／MarshalText／LogValue）都經此決定，
// 確保 redact 行為集中一處，且 UnmarshalJSON／Scan 重算 masked 後仍維持 redact 狀態。
func (s Sensitive[T]) display() string {
	if s.redact {
		return s.redactText
	}
	return s.masked
}

// Reveal 回傳原始值，是取得原值的唯一途徑。呼叫它即代表刻意洩漏原值。
// zero value 的 Sensitive 回傳 T 的 zero value。
func (s Sensitive[T]) Reveal() T {
	if s.raw == nil {
		var zero T
		return zero
	}
	return s.raw()
}

// setRaw 換上新的原值並重算遮罩值。每次都建立新的 closure，因此不影響先前複製出去的 Sensitive。
func (s *Sensitive[T]) setRaw(raw T) {
	s.raw = func() T { return raw }
	s.masked = ""
	if s.mask != nil {
		s.masked = s.mask(raw)
	}
}

// Format 實作 fmt.Formatter，讓所有 verb（含 %d、%x 等非字串 verb）都只作用在對外輸出的字串上。
func (s Sensitive[T]) Format(f fmt.State, verb rune) {
	if verb == 'v' && f.Flag('#') {
		_, _ = io.WriteString(f, s.display())
		return
	}
	_, _ = fmt.Fprintf(f, fmt.FormatString(f, verb), s.display())
}

// String 實作 fmt.Stringer，回傳遮罩值（絕不碰原值）；redact 模式回傳替換文字。
func (s Sensitive[T]) String() string {
	return s.display()
}

// GoString 實作 fmt.GoStringer，回傳遮罩值，防止 %#v 洩漏 struct 內部；redact 模式回傳替換文字。
func (s Sensitive[T]) GoString() string {
	return s.display()
}

// MarshalJSON 實作 encoding/json.Marshaler，把遮罩值做 JSON 編碼後輸出；redact 模式輸出替換文字。
func (s Sensitive[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.display())
}

// MarshalText 實作 encoding.TextMarshaler，回傳遮罩值的 byte 切片；redact 模式回傳替換文字。
func (s Sensitive[T]) MarshalText() ([]byte, error) {
	return []byte(s.display()), nil
}

// LogValue 實作 log/slog.LogValuer，讓結構化日誌輸出遮罩值；redact 模式輸出替換文字。
func (s Sensitive[T]) LogValue() slog.Value {
	return slog.StringValue(s.display())
}

// Equal 比較兩個 Sensitive[T] 的原始值是否相等，過程不暴露原值。
// 只比 raw（不比 masked／mask），因不同 raw 可能遮罩成相同字串。
// 使用 reflect.DeepEqual 以支援 slice／struct 等非 comparable 的 T。
func (s Sensitive[T]) Equal(other Sensitive[T]) bool {
	return reflect.DeepEqual(s.Reveal(), other.Reveal())
}

// UnmarshalJSON 實作 encoding/json.Unmarshaler，把 data 解碼進原值並用既有 mask 重算遮罩值。
// 依賴 receiver 已綁定 mask：常見用法是先用建構子預填欄位（綁定 maskFn），再 json.Unmarshal 進該 struct，
// 欄位既有的 mask 會被保留並用於重算。mask 為 nil 時回傳 error，避免靜默產生空遮罩值。
func (s *Sensitive[T]) UnmarshalJSON(data []byte) error {
	if s.mask == nil {
		return fmt.Errorf("masker: cannot unmarshal into Sensitive[T] without a bound mask function; use a constructor (e.g. NewPhone) first")
	}
	raw := s.Reveal()
	if err := json.Unmarshal(data, &raw); err != nil {
		// 不包裝原 error：encoding/json 的訊息可能帶有原值（如 "number 4111…"）。
		return fmt.Errorf("masker: cannot unmarshal JSON into Sensitive[%T]", raw)
	}
	s.setRaw(raw)
	return nil
}

var maskerPkgPath = reflect.TypeOf(MaskerMarshaler{}).PkgPath()

// isSensitiveType 回報 t 是否為本套件的 Sensitive[T]。
// 不以介面判斷：內嵌 Sensitive 的 struct 會繼承方法，但它還有自己的欄位要處理。
func isSensitiveType(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && t.PkgPath() == maskerPkgPath && strings.HasPrefix(t.Name(), "Sensitive[")
}

// sensitiveText 取得 Sensitive[T] 值的對外輸出字串，等同 display()。
// 以 reflection 讀欄位而不呼叫方法，因此對未匯出欄位取得的 reflect.Value 也有效。
func sensitiveText(v reflect.Value) string {
	if v.FieldByName("redact").Bool() {
		return v.FieldByName("redactText").String()
	}
	return v.FieldByName("masked").String()
}
