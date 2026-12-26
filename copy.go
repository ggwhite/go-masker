package masker

import "reflect"

// copier 把值遮罩後寫進新建的目的地，是 Struct 的走訪器。輸入永遠不被修改。
type copier struct {
	m     *MaskerMarshaler
	depth int
}

// fields 依欄位 tag 把 src struct 遮罩後寫進 dst；未匯出欄位保持 zero value。
func (c *copier) fields(dst, src reflect.Value) error {
	info := cachedTypeInfo(src.Type())
	if info.sensitive {
		dst.Set(src)
		return nil
	}
	if info.flat {
		dst.Set(src)
	} else {
		// 不可整個複製：未匯出欄位可能正由呼叫端的鎖保護，連讀取都不行。
		for i := range info.fields {
			if f := &info.fields[i]; f.exported && !f.maskable {
				dst.Field(f.index).Set(src.Field(f.index))
			}
		}
	}
	for i := range info.masked {
		f := &info.masked[i]
		fv := src.Field(f.index)
		if f.checkShape {
			if err := c.m.shapeError(fv, f.rule); err != nil {
				return err
			}
		}
		if f.maskable {
			if err := c.value(dst.Field(f.index), fv, f.rule); err != nil {
				return err
			}
		} else if c.m.zeroed(f.rule) {
			dst.Field(f.index).SetZero()
		}
	}
	return nil
}

// value 把 src 依 r 遮罩後寫進 dst（與 src 同型別，內容為 zero value 或 src 的複本）。
func (c *copier) value(dst, src reflect.Value, r *rule) error {
	switch src.Kind() {
	case reflect.String:
		if r.structural {
			dst.Set(src)
			return nil
		}
		v, err := c.m.mask(r, src.String())
		if err != nil {
			return err
		}
		dst.SetString(v)
		return nil
	case reflect.Struct:
		if r.structural {
			return c.fields(dst, src)
		}
		if !c.m.zeroed(r) || isSensitiveType(src.Type()) {
			dst.Set(src)
		}
		return nil
	case reflect.Array:
		for i := 0; i < src.Len(); i++ {
			if err := c.value(dst.Index(i), src.Index(i), r); err != nil {
				return err
			}
		}
		return nil
	case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Interface:
		if src.IsNil() {
			return nil
		}
	default:
		if !c.m.zeroed(r) {
			dst.Set(src)
		}
		return nil
	}
	return c.follow(dst, src, r)
}

// follow 處理 value 遇到的非 nil pointer、map、slice、interface，並計算深度。
func (c *copier) follow(dst, src reflect.Value, r *rule) error {
	if c.depth++; c.depth > c.m.depthLimit() {
		return ErrMaxDepth
	}
	defer func() { c.depth-- }()

	switch src.Kind() {
	case reflect.Ptr:
		dst.Set(reflect.New(src.Type().Elem()))
		return c.value(dst.Elem(), src.Elem(), r)
	case reflect.Map:
		out := reflect.MakeMapWithSize(src.Type(), src.Len())
		v := reflect.New(src.Type().Elem()).Elem()
		for iter := src.MapRange(); iter.Next(); {
			v.SetZero()
			if err := c.value(v, iter.Value(), r); err != nil {
				return err
			}
			out.SetMapIndex(iter.Key(), v)
		}
		dst.Set(out)
	case reflect.Slice:
		if !r.structural && isBytes(src.Type()) {
			v, err := c.m.mask(r, string(src.Bytes()))
			if err != nil {
				return err
			}
			dst.SetBytes([]byte(v))
			return nil
		}
		dst.Set(reflect.MakeSlice(src.Type(), src.Len(), src.Len()))
		for i := 0; i < src.Len(); i++ {
			if err := c.value(dst.Index(i), src.Index(i), r); err != nil {
				return err
			}
		}
	case reflect.Interface:
		el := src.Elem()
		v := reflect.New(el.Type()).Elem()
		if err := c.value(v, el, r); err != nil {
			return err
		}
		// 具名 string 遮罩後放回普通 string；interface 要求方法而放不進時保留原型別。
		if plain := reflect.TypeOf(""); el.Kind() == reflect.String && !r.structural && plain.AssignableTo(dst.Type()) {
			v = v.Convert(plain)
		}
		dst.Set(v)
	}
	return nil
}
