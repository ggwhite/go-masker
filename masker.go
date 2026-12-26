package masker

import (
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
)

const tagName = "mask"

// MaskerType 是遮罩型別的字串別名，對應 struct tag `mask:"..."` 的值。
type MaskerType string

// MaskerType 常數。v3 採用精簡命名（保留 Type prefix 以避免與其他識別字衝突）。
const (
	TypeNone      MaskerType = "none"
	TypePassword  MaskerType = "password"
	TypeName      MaskerType = "name"
	TypeAddress   MaskerType = "addr"
	TypeEmail     MaskerType = "email"
	TypeMobile    MaskerType = "mobile"
	TypeTel       MaskerType = "tel"
	TypeID        MaskerType = "id"
	TypeCredit    MaskerType = "credit"
	TypeURL       MaskerType = "url"
	TypeAbuse     MaskerType = "abuse"
	TypeStruct    MaskerType = "struct"
	TypeAll       MaskerType = "all"
	TypeMapStruct MaskerType = "mapstruct"
)

// Masker 是遮罩單一字串的介面。
// 遮罩字元已於建構時注入各實作，呼叫者只需提供待遮罩的值。
// 實作自訂 masker 時，實作此介面並透過 MaskerMarshaler.Register 註冊即可。
type Masker interface {
	Mask(value string) string
}

// Option 是 MaskerMarshaler 的建構選項，遵循 functional options 模式。
type Option func(*MaskerMarshaler)

// WithMaskChar 設定此 marshaler 使用的遮罩字元，預設為 '*'。
// 設定後僅影響由此 marshaler 建立的 masker 實例，不會污染 DefaultMaskerMarshaler。
// 注意：URLMasker（密碼段固定輸出 xxxxx）與 NoneMasker（原樣回傳）不受此設定影響。
func WithMaskChar(c rune) Option {
	return func(m *MaskerMarshaler) {
		m.maskChar = string(c)
	}
}

// MaskerMarshaler 管理一組 masker 並提供 Marshal 與 Struct 等遮罩操作。
// 所有 exported 方法皆可安全並行使用。
type MaskerMarshaler struct {
	mu         sync.Mutex // 只保護寫入；讀取直接載入 maskers 的目前版本
	maskers    atomic.Pointer[registry]
	maskChar   string
	maxDepth   int
	failClosed bool
}

// Marshal 依 masker 型別回傳遮罩後的值，找不到型別時回傳 error。
// 同時支援動態 tag first-N / last-N，這類 tag 不需事先註冊。
// Example:
//
//	m := masker.NewMaskerMarshaler()
//	s, _ := m.Marshal(masker.TypeMobile, "0987654321") // 0987***321
func (m *MaskerMarshaler) Marshal(t MaskerType, value string) (string, error) {
	var r rule
	_ = r.parse(t)
	return m.mask(&r, value)
}

// AppendMask 與 Marshal 相同，但將結果附加到 dst 後回傳；出錯時回傳未改動的 dst。
func (m *MaskerMarshaler) AppendMask(dst []byte, t MaskerType, value string) ([]byte, error) {
	var r rule
	_ = r.parse(t)
	return m.appendMask(dst, &r, value)
}

// MustMarshal 與 Marshal 相同，但找不到 masker 型別時直接 panic。
// 適用於呼叫者確信型別存在、不想處理 error 的場景。
// Example:
//
//	m := masker.NewMaskerMarshaler()
//	s := m.MustMarshal(masker.TypeMobile, "0987654321") // 0987***321
func (m *MaskerMarshaler) MustMarshal(t MaskerType, value string) string {
	result, err := m.Marshal(t, value)
	if err != nil {
		panic(err)
	}
	return result
}

// Register 以 masker 型別新增或覆寫一個 masker；masker 為 nil 時 panic。
func (m *MaskerMarshaler) Register(t MaskerType, masker Masker) {
	if masker == nil {
		panic(fmt.Sprintf("masker: Register(%q) called with a nil Masker", t))
	}
	m.update(func(all map[MaskerType]Masker) { all[t] = masker })
}

// Unregister 移除指定型別的 masker。
func (m *MaskerMarshaler) Unregister(t MaskerType) {
	m.update(func(all map[MaskerType]Masker) { delete(all, t) })
}

// update 複製目前的 masker 表、修改後整份換上，讓讀取端不需要鎖。
func (m *MaskerMarshaler) update(change func(map[MaskerType]Masker)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := map[MaskerType]Masker{}
	for t, f := range m.all() {
		next[t] = f.masker
	}
	change(next)
	m.store(next)
}

func (m *MaskerMarshaler) store(maskers map[MaskerType]Masker) {
	reg := make(registry, len(maskers))
	for t, mk := range maskers {
		reg[t] = &found{in: &reg, masker: mk}
	}
	m.maskers.Store(&reg)
}

// all 回傳目前的 masker 表，只能讀取。
func (m *MaskerMarshaler) all() registry {
	if p := m.maskers.Load(); p != nil {
		return *p
	}
	return nil
}

// Get 回傳指定型別的 masker，找不到時回傳 error。
func (m *MaskerMarshaler) Get(t MaskerType) (Masker, error) {
	f, ok := m.all()[t]
	if !ok {
		return nil, fmt.Errorf("masker %v not found", t)
	}
	return f.masker, nil
}

// List 回傳目前已註冊的所有 masker 型別。
func (m *MaskerMarshaler) List() []MaskerType {
	var list []MaskerType
	for t := range m.all() {
		list = append(list, t)
	}
	return list
}

// Struct 接收 struct 或 struct 指標，依欄位上的 `mask` tag 遮罩後回傳同型別的指標。
// 原輸入不會被修改。
//
// tag 對 pointer、slice、array、map 的 value 與 interface 裡的值同樣有效；map 的 key 不遮罩。
// 數值等無法遮罩的值照原樣複製，可用 Validate 在測試時找出來。
// 循環資料會回傳 ErrMaxDepth，層數上限見 WithMaxDepth。
//
// Example:
//
//	type Foo struct {
//		Name  string `mask:"name"`
//		Email string `mask:"email"`
//	}
//	m := masker.NewMaskerMarshaler()
//	out, _ := m.Struct(&Foo{Name: "John Doe", Email: "john@gmail.com"})
func (m *MaskerMarshaler) Struct(s interface{}) (interface{}, error) {
	if s == nil {
		return nil, fmt.Errorf("input is nil")
	}
	c := copier{m: m}
	sv := reflect.ValueOf(s)
	if sv.Kind() == reflect.Ptr {
		if sv.IsNil() {
			return nil, fmt.Errorf("input is nil pointer")
		}
		sv = sv.Elem()
		c.depth = 1
	}
	if sv.Kind() != reflect.Struct {
		return nil, errNotStruct(sv.Type())
	}
	out := reflect.New(sv.Type())
	if err := c.fields(out.Elem(), sv); err != nil {
		return nil, err
	}
	return out.Interface(), nil
}

// NewMaskerMarshaler 建立一個新的 MaskerMarshaler，並註冊全部預設 masker。
// 預設遮罩字元為 '*'，可透過 WithMaskChar 選項變更。
// 每次呼叫都會建立各自獨立的一組 masker 實例，因此設定 WithMaskChar 不會影響其他 marshaler。
// 動態 tag first-N / last-N 不需註冊即可使用。
func NewMaskerMarshaler(opts ...Option) *MaskerMarshaler {
	m := &MaskerMarshaler{maskChar: "*"}
	for _, opt := range opts {
		opt(m)
	}
	c := m.maskChar
	m.store(map[MaskerType]Masker{
		TypeNone:     &NoneMasker{},
		TypePassword: &PasswordMasker{mask: c},
		TypeName:     &NameMasker{mask: c},
		TypeAddress:  &AddressMasker{mask: c},
		TypeEmail:    &EmailMasker{mask: c},
		TypeMobile:   &MobileMasker{mask: c},
		TypeTel:      &TelephoneMasker{mask: c},
		TypeID:       &IDMasker{mask: c},
		TypeCredit:   &CreditMasker{mask: c},
		TypeURL:      &URLMasker{},
		TypeAbuse:    NewAbuseMasker(c),
		TypeAll:      &AllMasker{mask: c},
	})
	return m
}

// DefaultMaskerMarshaler 是預設的 MaskerMarshaler，遮罩字元為 '*'，供 package-level 便利函式使用。
var DefaultMaskerMarshaler = NewMaskerMarshaler()
