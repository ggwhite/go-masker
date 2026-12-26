package ginmasker

import (
	"net/http"
	"net/url"
	"sort"
	"strings"

	masker "github.com/ggwhite/go-masker/v3"
)

// maskJSONBody 以 keywords 遮罩 raw JSON，語意見 masker.MaskJSON。
// 解析失敗時回 ("", false)，呼叫端據此跳過遮罩、改記原始標記。
func maskJSONBody(raw []byte, keywords []string, maskChar string) (string, bool) {
	m := masker.DefaultMaskerMarshaler
	if maskChar != defaultMaskChar {
		m = masker.NewMaskerMarshaler(masker.WithMaskChar([]rune(maskChar)[0]))
	}
	out, err := m.MaskJSON(raw, masker.KeyRule{Keywords: keywords})
	return string(out), err == nil
}

// maskString 對字串做全遮：maskChar 為預設 "*" 時委派 masker.All 確保與 v3 core 逐字一致，
// 自訂 maskChar 時則依 rune 數重複該字元。
func maskString(s, maskChar string) string {
	if maskChar == defaultMaskChar {
		return masker.All(s)
	}
	return strings.Repeat(maskChar, len([]rune(s)))
}

// maskedQuery 回傳遮罩後的 query 字串：對 keys 命中的參數（精確比對）全遮其值，
// 其餘原樣保留。操作於 values 的副本上，不影響原 request。
func maskedQuery(values url.Values, keys []string, maskChar string) string {
	masked := make(url.Values, len(values))
	for k, vs := range values {
		masked[k] = append([]string(nil), vs...)
	}
	for _, key := range keys {
		vs, ok := masked[key]
		if !ok {
			continue
		}
		for i, v := range vs {
			vs[i] = maskString(v, maskChar)
		}
	}
	return masked.Encode()
}

// maskedHeaders 回傳遮罩後的 header 字串：對 keys 命中的 header（精確比對、case-insensitive）
// 全遮其值，其餘原樣保留。操作於 header 的副本上，不修改 c.Request.Header 本體。
// 輸出依 header 名稱排序，格式為 "Key=v1,v2"，以分號分隔，確保結果穩定可測。
func maskedHeaders(h http.Header, keys []string, maskChar string) string {
	cloned := h.Clone()
	if cloned == nil {
		cloned = http.Header{}
	}
	for _, key := range keys {
		ck := http.CanonicalHeaderKey(key)
		vs, ok := cloned[ck]
		if !ok {
			continue
		}
		for i, v := range vs {
			vs[i] = maskString(v, maskChar)
		}
	}
	names := make([]string, 0, len(cloned))
	for name := range cloned {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for i, name := range names {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(name)
		b.WriteString("=")
		b.WriteString(strings.Join(cloned[name], ","))
	}
	return b.String()
}
