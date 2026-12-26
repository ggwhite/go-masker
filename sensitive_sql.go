package masker

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"strconv"
)

// 編譯期斷言：Sensitive[T] 必須能直接被 database/sql 當作參數寫入與欄位掃描，
// 讓 GORM 等 ORM 直接宣告敏感欄位即可自動 scan/value，不需手動轉換。
var (
	_ driver.Valuer = Sensitive[string]{}
	_ sql.Scanner   = (*Sensitive[string])(nil)
)

// Value 實作 database/sql/driver.Valuer，回傳原始值供 ORM 寫入 DB（存明文，不是遮罩值）。
// 透過 driver.DefaultParameterConverter 把 raw 轉成合法的 driver.Value（如 int→int64），
// 若 T 為 driver 無法處理的型別則回傳 error。
func (s Sensitive[T]) Value() (driver.Value, error) {
	return driver.DefaultParameterConverter.ConvertValue(s.Reveal())
}

// Scan 實作 database/sql.Scanner，把 DB 欄位值寫進原值並用既有 mask 重算遮罩值。
// src 為 nil（DB NULL）時把原值設為 zero value，不 panic。
// 與 UnmarshalJSON 不同，Scan 容忍未綁定 mask 的 receiver（ORM 常以 zero value struct 接收查詢結果）：
// 未綁定時仍安全儲存原值，masked 維持空字串而非洩漏原值；綁定後（建構子預填）則重算遮罩值。
func (s *Sensitive[T]) Scan(src any) error {
	var raw T
	if src != nil {
		raw = s.Reveal()
		if err := convertAssign(&raw, src); err != nil {
			return err
		}
	}
	s.setRaw(raw)
	return nil
}

// convertAssign 把 DB 驅動回傳的 src（int64/float64/bool/[]byte/string/time.Time 等）轉進 *dst。
// 先試直接賦值；型別不同時把數值與 bool 轉成文字，再以 strconv 解析成目的型別。
// error 一律不含 src 的內容。
func convertAssign[T any](dst *T, src any) error {
	if b, ok := src.([]byte); ok {
		src = bytes.Clone(b) // driver 會重用這塊記憶體
	}
	dv, sv := reflect.ValueOf(dst).Elem(), reflect.ValueOf(src)
	if sv.Type().AssignableTo(dv.Type()) {
		dv.Set(sv)
		return nil
	}

	var text string
	isBool := dv.Kind() == reflect.Bool
	switch v := src.(type) {
	case string:
		text = v
	case []byte:
		text = string(v)
	default:
		switch {
		case sv.CanInt() && isBool:
			text = strconv.FormatBool(sv.Int() != 0)
		case sv.CanInt():
			text = strconv.FormatInt(sv.Int(), 10)
		case sv.CanFloat() && dv.CanFloat():
			text = strconv.FormatFloat(sv.Float(), 'g', -1, 64)
		case sv.Kind() == reflect.Bool && (isBool || dv.CanInt() || dv.CanUint()):
			text = "0"
			if sv.Bool() {
				text = "1"
			}
		default:
			return errScan(dv, src)
		}
		if dv.Kind() == reflect.String || isBytes(dv.Type()) {
			return errScan(dv, src)
		}
	}

	var err error
	switch {
	case dv.Kind() == reflect.String:
		dv.SetString(text)
	case isBytes(dv.Type()):
		dv.SetBytes([]byte(text))
	case dv.CanInt():
		var n int64
		n, err = strconv.ParseInt(text, 10, dv.Type().Bits())
		dv.SetInt(n)
	case dv.CanUint():
		var n uint64
		n, err = strconv.ParseUint(text, 10, dv.Type().Bits())
		dv.SetUint(n)
	case dv.CanFloat():
		var f float64
		if f, err = strconv.ParseFloat(text, 64); err == nil && dv.OverflowFloat(f) {
			err = strconv.ErrRange
		}
		dv.SetFloat(f)
	case isBool:
		var b bool
		b, err = strconv.ParseBool(text)
		dv.SetBool(b)
	default:
		return errScan(dv, src)
	}
	if errors.Is(err, strconv.ErrRange) {
		return fmt.Errorf("masker: scan value overflows Sensitive[%s]", dv.Type())
	}
	if err != nil {
		return errScan(dv, src)
	}
	return nil
}

func errScan(dst reflect.Value, src any) error {
	return fmt.Errorf("masker: cannot scan %T into Sensitive[%s]", src, dst.Type())
}
