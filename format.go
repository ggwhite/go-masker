package masker

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Format 回傳 s 遮罩後的確定性字串表示，過程中不配置新的 masked struct，
// 適合「只需遮罩後字串、不需遮罩後物件」的記 log／debug 情境。
//
// 與 Struct() 共用同一條遮罩路徑：對每個 string 欄位的遮罩結果與 Struct() byte-identical，
// 並對 slice／map／巢狀 struct／interface 欄位套用相同遮罩語意，不直印任何敏感原值。
//
// 輸出採 Go %v struct 風格 {v0 v1 ... vn}，欄位依宣告順序以單一空白分隔；
// ptr-to-struct 以 &{...} 遞迴 inline 展開（遮罩後、不含記憶體位址），nil pointer 顯示 <nil>。
// 行為約束：nil input 回空字串、任何 input 皆不 panic、輸出為確定性（多次呼叫結果相同）。
//
// Example:
//
//	type Foo struct {
//		Name string `mask:"name"`
//		Foo  *Foo   `mask:"struct"`
//	}
//	m := masker.NewMaskerMarshaler()
//	log.Println(m.Format(&Foo{Name: "John Doe", Foo: &Foo{Name: "Jane Doe"}}))
//	// &{J**n D**e &{J**e D**e <nil>}}
func (m *MaskerMarshaler) Format(s interface{}) string {
	if s == nil {
		return ""
	}
	// 預先配置一塊緩衝，減少漸進成長造成的多次 realloc。
	p := printer{m: m, buf: make([]byte, 0, 256)}
	p.value(reflect.ValueOf(s), TypeStruct)
	return string(p.buf)
}

// verbatim 是 printer 的「不遮罩」tag，用於沒有 mask tag 的欄位。
const verbatim MaskerType = ""

// printer 把值遮罩後以確定性的 %v 風格寫進 buf，是 Format 的走訪器。
type printer struct {
	m     *MaskerMarshaler
	buf   []byte
	depth int

	cut    bool // 已超過深度上限：之後的參照一律輸出 <max-depth>，避免循環加分支造成指數成長
	hide   bool // 目前欄位的 tag 在 Struct 會回 error：直接遇到的 string 全遮
	opaque bool // 目前在帶遮罩類 tag 的 interface 欄位裡：遮不了的值輸出 <nil>，不印原值
}

// fields 將 struct 以 {f0 f1 ...} 寫出，帶 tag 的欄位套用遮罩。
// 未匯出欄位輸出其 zero value，與 Struct 的結果一致。
func (p *printer) fields(sv reflect.Value, info *typeInfo) {
	hide, opaque := p.hide, p.opaque
	p.buf = append(p.buf, '{')
	for i := range info.fields {
		if i > 0 {
			p.buf = append(p.buf, ' ')
		}
		f := &info.fields[i]
		fv := sv.Field(f.index)
		if !f.exported {
			p.value(reflect.Zero(fv.Type()), verbatim)
			continue
		}
		if f.kind == reflect.Interface && f.tag == TypeMapStruct {
			p.buf = append(p.buf, "<nil>"...) // Struct 會原樣複製裡面的純量，這裡不印以免露出原值
			continue
		}
		p.hide = f.checkShape && p.m.shapeError(fv, f.tag) != nil
		p.opaque = f.kind == reflect.Interface && !structural(f.tag)
		if !f.maskable && p.m.zeroed(f.tag) {
			fv = reflect.Zero(fv.Type())
		}
		p.value(fv, f.tag)
	}
	p.buf = append(p.buf, '}')
	p.hide, p.opaque = hide, opaque
}

// value 將 v 依 tag 遮罩後寫出。
func (p *printer) value(v reflect.Value, tag MaskerType) {
	switch v.Kind() {
	case reflect.String:
		p.text(v.String(), tag)
		return
	case reflect.Struct:
		p.structValue(v, tag)
		return
	case reflect.Ptr, reflect.Interface:
		if v.IsNil() {
			p.buf = append(p.buf, "<nil>"...)
			return
		}
	case reflect.Slice:
		if v.IsNil() {
			p.buf = append(p.buf, "[]"...)
			return
		}
	case reflect.Map:
		if v.IsNil() {
			p.buf = append(p.buf, "map[]"...)
			return
		}
	case reflect.Array:
		p.elems(v, tag)
		return
	default:
		if p.hidden(tag) {
			p.buf = append(p.buf, "<nil>"...)
			return
		}
		if p.m.zeroed(tag) {
			v = reflect.Zero(v.Type())
		}
		p.scalar(v)
		return
	}

	if p.cut || p.depth >= p.m.depthLimit() {
		p.cut = true
		p.buf = append(p.buf, "<max-depth>"...)
		return
	}
	p.depth++
	switch v.Kind() {
	case reflect.Ptr:
		if p.hidden(tag) && !maskable(v.Type(), tag) {
			p.buf = append(p.buf, "<nil>"...)
			break
		}
		p.buf = append(p.buf, '&')
		p.value(v.Elem(), tag)
	case reflect.Interface:
		if p.hidden(tag) && !maskable(v.Elem().Type(), tag) {
			p.buf = append(p.buf, "<nil>"...)
			break
		}
		p.value(v.Elem(), tag)
	case reflect.Slice:
		if isBytes(v.Type()) && tag != verbatim && !structural(tag) {
			v = reflect.ValueOf(p.m.appendMaskOrHide(nil, tag, string(v.Bytes())))
			tag = verbatim
		}
		p.elems(v, tag)
	case reflect.Map:
		p.entries(v, tag)
	}
	p.depth--
}

// hidden 回報目前遇到的「遮不了的值」是否要以 <nil> 取代。
func (p *printer) hidden(tag MaskerType) bool {
	return p.opaque && tag != verbatim
}

// text 寫出 string：無 tag 照印；結構類 tag 沿用 Struct 的「原樣複製」，但 Struct 會回 error 時全遮。
func (p *printer) text(s string, tag MaskerType) {
	switch {
	case tag == verbatim, structural(tag) && !p.hide:
		p.buf = append(p.buf, s...)
	default:
		p.buf = p.m.appendMaskOrHide(p.buf, tag, s)
	}
}

// structValue 寫出 struct：Sensitive 只寫遮罩字串，結構類 tag 依欄位 tag 遮罩，其餘照印全部欄位。
func (p *printer) structValue(v reflect.Value, tag MaskerType) {
	info := cachedTypeInfo(v.Type())
	switch {
	case info.sensitive:
		p.buf = append(p.buf, sensitiveText(v)...)
	case structural(tag):
		p.fields(v, info)
	case p.hidden(tag):
		p.buf = append(p.buf, "<nil>"...)
	default:
		if p.m.zeroed(tag) {
			v = reflect.Zero(v.Type())
		}
		p.buf = append(p.buf, '{')
		for i := 0; i < v.NumField(); i++ {
			if i > 0 {
				p.buf = append(p.buf, ' ')
			}
			p.value(v.Field(i), verbatim)
		}
		p.buf = append(p.buf, '}')
	}
}

// elems 將 slice／array 以 [v0 v1 ...] 寫出。
func (p *printer) elems(v reflect.Value, tag MaskerType) {
	p.buf = append(p.buf, '[')
	for i := 0; i < v.Len(); i++ {
		if i > 0 {
			p.buf = append(p.buf, ' ')
		}
		p.value(v.Index(i), tag)
	}
	p.buf = append(p.buf, ']')
}

// entries 將 map 以 key 字串排序後的 map[k:v ...] 寫出；key 不遮罩。
func (p *printer) entries(v reflect.Value, tag MaskerType) {
	type entry struct {
		key string
		val reflect.Value
	}
	list := make([]entry, 0, v.Len())
	for iter := v.MapRange(); iter.Next(); {
		k := printer{m: p.m, depth: p.depth}
		k.value(iter.Key(), verbatim)
		if k.cut {
			// key 裡有循環：整個 map 只輸出標記。不輸出部分 key，否則結果會隨 map 的走訪順序改變。
			p.cut = true
			p.buf = append(p.buf, "map[<max-depth>]"...)
			return
		}
		list = append(list, entry{string(k.buf), iter.Value()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].key < list[j].key })
	p.buf = append(p.buf, "map["...)
	for i, e := range list {
		if i > 0 {
			p.buf = append(p.buf, ' ')
		}
		p.buf = append(p.buf, e.key...)
		p.buf = append(p.buf, ':')
		p.value(e.val, tag)
	}
	p.buf = append(p.buf, ']')
}

// scalar 寫出沒有內層的值。
func (p *printer) scalar(v reflect.Value) {
	switch v.Kind() {
	case reflect.Bool:
		p.buf = strconv.AppendBool(p.buf, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		p.buf = strconv.AppendInt(p.buf, v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		p.buf = strconv.AppendUint(p.buf, v.Uint(), 10)
	case reflect.Float32:
		p.buf = strconv.AppendFloat(p.buf, v.Float(), 'g', -1, 32)
	case reflect.Float64:
		p.buf = strconv.AppendFloat(p.buf, v.Float(), 'g', -1, 64)
	default:
		// 其餘罕見 kind（complex、chan、func 等）：傳入 reflect.Value，
		// fmt 會輸出其持有值，未匯出欄位亦不會 panic。
		p.buf = fmt.Append(p.buf, v)
	}
}

// appendMasker 是能直接寫進緩衝的內建 masker，省去中間字串。
type appendMasker interface {
	appendMask(dst []byte, value string) []byte
}

// appendMaskOrHide 遮罩 value 後附加到 dst；tag 無效時整串換成遮罩字元，絕不輸出原值。
func (m *MaskerMarshaler) appendMaskOrHide(dst []byte, tag MaskerType, value string) []byte {
	// 動態 tag（都含 -）優先於已註冊的 masker，交給 Marshal 判斷。
	if mk, err := m.Get(tag); err == nil && !strings.Contains(string(tag), "-") {
		if am, ok := mk.(appendMasker); ok {
			return am.appendMask(dst, value)
		}
	}
	v, err := m.Marshal(tag, value)
	if err != nil {
		v = m.hideAll(value)
	}
	return append(dst, v...)
}
