package masker

import (
	"errors"
	"fmt"
	"reflect"
)

// defaultMaxDepth 是未以 WithMaxDepth 指定時的走訪深度上限。
const defaultMaxDepth = 1000

// ErrMaxDepth 表示資料的參照層數超過上限，通常代表資料含有循環。
// Struct 回傳的 error 可用 errors.Is(err, ErrMaxDepth) 判斷。
var ErrMaxDepth = errors.New("masker: max depth exceeded")

// WithMaxDepth 設定 Struct 與 Format 往下走訪的層數上限，預設 1000；n <= 0 時忽略。
// 每穿過一層 pointer、map、slice 或 interface 計為一層。
// 超過時 Struct 回傳 ErrMaxDepth，Format 在該處輸出 <max-depth>。
// 不要設到數百萬以上：循環資料會在到達上限前先耗盡 goroutine stack，讓整個 process 結束。
func WithMaxDepth(n int) Option {
	return func(m *MaskerMarshaler) {
		if n > 0 {
			m.maxDepth = n
		}
	}
}

func (m *MaskerMarshaler) depthLimit() int {
	if m.maxDepth > 0 {
		return m.maxDepth
	}
	return defaultMaxDepth
}

// structural 回報 tag 是否為「依內層 struct 自己的 tag 遮罩」的結構類 tag。
func structural(tag MaskerType) bool {
	return tag == TypeStruct || tag == TypeMapStruct
}

func isBytes(t reflect.Type) bool {
	return t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8
}

// maskable 回報 t 往下走是否可能遇到 tag 能作用的值：
// 遮罩類 tag 作用於 string 與 []byte，結構類 tag 作用於 struct；interface 要看實際內容，視為可能。
// Sensitive[T] 自己負責遮罩，對任何 tag 都算可作用。
func maskable(t reflect.Type, tag MaskerType) bool {
	// 只有 type T []T 這類自我參照型別會走到迴圈上限，交給走訪時的深度上限處理。
	for i := 0; i < 64; i++ {
		if isBytes(t) {
			return !structural(tag)
		}
		switch t.Kind() {
		case reflect.String:
			return !structural(tag)
		case reflect.Struct:
			return structural(tag) || isSensitiveType(t)
		case reflect.Interface:
			return true
		case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Array:
			t = t.Elem()
		default:
			return false
		}
	}
	return true
}

// rejectsShape 回報結構類 tag 直接放在型別 t 上時，Struct 是否只看型別就必須回 error。
func rejectsShape(t reflect.Type, tag MaskerType) bool {
	switch t.Kind() {
	case reflect.String:
		return true
	case reflect.Ptr:
		return tag == TypeStruct && t.Elem().Kind() != reflect.Struct
	case reflect.Slice:
		k := t.Elem().Kind()
		return (k == reflect.String || k == reflect.Ptr) && rejectsShape(t.Elem(), tag)
	}
	return false
}

// needsShapeCheck 回報帶結構類 tag 的欄位是否需要在執行期以 shapeError 檢查。
func needsShapeCheck(t reflect.Type, tag MaskerType) bool {
	return structural(tag) && (rejectsShape(t, tag) || t.Kind() == reflect.Interface ||
		tag == TypeStruct && t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Interface)
}

// shapeError 在結構類 tag 放錯值時回傳 Struct 應回報的 error：
// 直接遇到 string，或 mask:"struct" 的 pointer／interface 裡不是 struct。
func (m *MaskerMarshaler) shapeError(v reflect.Value, tag MaskerType) error {
	switch v.Kind() {
	case reflect.String:
		_, err := m.Marshal(tag, v.String())
		return err
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			el := v.Index(i)
			if el.Kind() == reflect.Interface && el.IsNil() {
				return fmt.Errorf("input is nil")
			}
			if err := m.shapeError(el, tag); err != nil {
				return err
			}
		}
	case reflect.Ptr:
		if !v.IsNil() && rejectsShape(v.Type(), tag) {
			return errNotStruct(v.Type().Elem())
		}
	case reflect.Interface:
		el := v.Elem()
		switch {
		case !el.IsValid():
			return nil
		case tag == TypeMapStruct && el.Kind() == reflect.String:
			return m.shapeError(el, tag)
		case tag != TypeStruct || el.Kind() == reflect.Struct:
			return nil
		case el.Kind() != reflect.Ptr:
			return errNotStruct(el.Type())
		case el.IsNil():
			return fmt.Errorf("input is nil pointer")
		}
		return m.shapeError(el, tag)
	}
	return nil
}

func errNotStruct(t reflect.Type) error {
	return fmt.Errorf("input must be a struct or pointer to struct, got %v", t.Kind())
}
