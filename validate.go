package masker

import (
	"errors"
	"fmt"
	"reflect"
)

// Validate 以 DefaultMaskerMarshaler 檢查 struct 型別 T 的 mask tag，用法見 MaskerMarshaler.Validate。
// Example:
//
//	func TestMaskTags(t *testing.T) {
//		if err := masker.Validate[Order](); err != nil {
//			t.Fatal(err)
//		}
//	}
func Validate[T any]() error {
	return DefaultMaskerMarshaler.Validate(reflect.TypeOf((*T)(nil)).Elem())
}

// Validate 找出 v 的型別裡「看起來有遮罩、實際上不會遮罩」的欄位，一次回報全部問題。
// v 可為 struct、struct 指標或 reflect.Type；只看型別不看值，適合放在單元測試或啟動時呼叫。
//
// 會回報：
//   - tag 沒有對應的 masker，或動態 tag 參數錯誤
//   - tag 放在無法遮罩的型別上（例如數值），或結構類 tag 底下沒有 struct
//   - 未匯出欄位帶 tag
//   - 內層 struct 有 mask tag，但欄位漏寫 mask:"struct"
//
// interface 欄位的內容無法從型別判斷，不檢查。
func (m *MaskerMarshaler) Validate(v interface{}) error {
	t, ok := v.(reflect.Type)
	if !ok {
		t = reflect.TypeOf(v)
	}
	if t == nil {
		return fmt.Errorf("input is nil")
	}
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return errNotStruct(t)
	}
	c := checker{m: m, seen: map[reflect.Type]bool{}}
	c.structType(t, t.Name())
	return errors.Join(c.errs...)
}

// checker 走訪型別圖並累積問題；每個 struct 型別只走一次，因此自我參照型別也會結束。
type checker struct {
	m    *MaskerMarshaler
	seen map[reflect.Type]bool
	errs []error
}

func (c *checker) structType(t reflect.Type, path string) {
	if c.seen[t] {
		return
	}
	c.seen[t] = true
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		name := path + "." + sf.Name
		tag := MaskerType(sf.Tag.Get(tagName))
		if !sf.IsExported() {
			if tag != "" {
				c.errs = append(c.errs, fmt.Errorf("%s: unexported field with a mask tag comes back as its zero value", name))
			}
			continue
		}
		inner := innerStruct(sf.Type)
		if err := c.field(sf.Type, inner, tag); err != nil {
			c.errs = append(c.errs, fmt.Errorf("%s: %w", name, err))
		}
		if inner != nil {
			c.structType(inner, name)
		}
	}
}

// field 檢查單一欄位的 tag 與型別是否相配。
func (c *checker) field(t, inner reflect.Type, tag MaskerType) error {
	switch {
	case tag == "":
		if inner != nil && hasTags(inner, map[reflect.Type]bool{}) {
			return fmt.Errorf(`type %v has mask tags, but the field has no mask:"struct" tag`, inner)
		}
	case structural(tag):
		if rejectsShape(t, tag) {
			return fmt.Errorf("mask:%q cannot be used on type %v", tag, t)
		}
		if !maskable(t, tag) {
			return fmt.Errorf("mask:%q finds no struct inside type %v", tag, t)
		}
	default:
		if err := c.m.checkTag(tag); err != nil {
			return err
		}
		if !maskable(t, tag) {
			return fmt.Errorf("mask:%q cannot mask a value of type %v", tag, t)
		}
	}
	return nil
}

// checkTag 回報 tag 是否能用；動態 tag 參數錯誤時回傳說明原因的 error。
func (m *MaskerMarshaler) checkTag(tag MaskerType) error {
	_, matched, parseErr := parseGenericMask(m.maskChar, string(tag), "")
	if matched {
		return nil
	}
	_, err := m.Get(tag)
	if err != nil && parseErr != nil {
		return parseErr
	}
	return err
}

// innerStruct 穿過 pointer、slice、array、map 找到內層的 struct 型別；找不到或為 Sensitive 時回傳 nil。
func innerStruct(t reflect.Type) reflect.Type {
	for i := 0; i < 64; i++ { // 上限只為了 type T []T 這類自我參照型別
		switch t.Kind() {
		case reflect.Ptr, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
		case reflect.Struct:
			if isSensitiveType(t) {
				return nil
			}
			return t
		default:
			return nil
		}
	}
	return nil
}

// hasTags 回報 t 或其內層 struct 的匯出欄位是否帶有 mask tag。
func hasTags(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		if sf.Tag.Get(tagName) != "" {
			return true
		}
		if inner := innerStruct(sf.Type); inner != nil && hasTags(inner, seen) {
			return true
		}
	}
	return false
}
