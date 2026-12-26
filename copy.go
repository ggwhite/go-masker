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
	for i := range info.fields {
		f := &info.fields[i]
		if !f.exported {
			continue
		}
		fv := src.Field(f.index)
		if f.checkShape {
			if err := c.m.shapeError(fv, f.tag); err != nil {
				return err
			}
		}
		if !f.maskable {
			if !c.m.zeroed(f.tag) {
				dst.Field(f.index).Set(fv)
			}
			continue
		}
		if err := c.value(dst.Field(f.index), fv, f.tag); err != nil {
			return err
		}
	}
	return nil
}

// value 把 src 依 tag 遮罩後寫進 dst（與 src 同型別、可設定的 zero value）。
func (c *copier) value(dst, src reflect.Value, tag MaskerType) error {
	switch src.Kind() {
	case reflect.String:
		if structural(tag) {
			dst.Set(src)
			return nil
		}
		v, err := c.m.Marshal(tag, src.String())
		if err != nil {
			return err
		}
		dst.SetString(v)
		return nil
	case reflect.Struct:
		if structural(tag) {
			return c.fields(dst, src)
		}
		if !c.m.zeroed(tag) || isSensitiveType(src.Type()) {
			dst.Set(src)
		}
		return nil
	case reflect.Array:
		for i := 0; i < src.Len(); i++ {
			if err := c.value(dst.Index(i), src.Index(i), tag); err != nil {
				return err
			}
		}
		return nil
	case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Interface:
		if src.IsNil() {
			return nil
		}
	default:
		if !c.m.zeroed(tag) {
			dst.Set(src)
		}
		return nil
	}

	if c.depth++; c.depth > c.m.depthLimit() {
		return ErrMaxDepth
	}
	defer func() { c.depth-- }()

	switch src.Kind() {
	case reflect.Ptr:
		dst.Set(reflect.New(src.Type().Elem()))
		return c.value(dst.Elem(), src.Elem(), tag)
	case reflect.Map:
		out := reflect.MakeMapWithSize(src.Type(), src.Len())
		for iter := src.MapRange(); iter.Next(); {
			v := reflect.New(src.Type().Elem()).Elem()
			if err := c.value(v, iter.Value(), tag); err != nil {
				return err
			}
			out.SetMapIndex(iter.Key(), v)
		}
		dst.Set(out)
	case reflect.Slice:
		if isBytes(src.Type()) && !structural(tag) {
			v, err := c.m.Marshal(tag, string(src.Bytes()))
			if err != nil {
				return err
			}
			dst.SetBytes([]byte(v))
			return nil
		}
		dst.Set(reflect.MakeSlice(src.Type(), src.Len(), src.Len()))
		for i := 0; i < src.Len(); i++ {
			if err := c.value(dst.Index(i), src.Index(i), tag); err != nil {
				return err
			}
		}
	case reflect.Interface:
		el := src.Elem()
		v := reflect.New(el.Type()).Elem()
		if err := c.value(v, el, tag); err != nil {
			return err
		}
		// 具名 string 遮罩後放回普通 string；interface 要求方法而放不進時保留原型別。
		if plain := reflect.TypeOf(""); el.Kind() == reflect.String && !structural(tag) && plain.AssignableTo(dst.Type()) {
			v = v.Convert(plain)
		}
		dst.Set(v)
	}
	return nil
}
