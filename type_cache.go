package masker

import (
	"reflect"
	"sync"
	"sync/atomic"
)

// fieldMask 是單一 struct 欄位解析後的遮罩計畫，由 buildTypeInfo 產生一次後快取。
type fieldMask struct {
	index      int
	exported   bool // 未匯出欄位在遮罩後的結果中一律為 zero value
	kind       reflect.Kind
	rule       *rule // nil 代表沒有 mask tag，照原樣處理
	maskable   bool  // 往下走可能遇到 rule 能作用的值；false 時整個欄位照原樣處理
	checkShape bool  // 需要在執行期以 shapeError 檢查結構類 tag 是否放錯值
}

// typeInfo 持有單一 struct type 的全部欄位計畫，依宣告順序排列。內容與 marshaler 無關，可共用。
type typeInfo struct {
	fields    []fieldMask
	masked    []fieldMask // fields 中需要處理 tag 的匯出欄位
	flat      bool        // 沒有需要歸零的未匯出欄位，可整個 struct 一次複製
	sensitive bool        // 型別為 Sensitive[T]：整個複製，輸出時只用它的遮罩字串
}

// typeCache 快取已解析的 struct type metadata。
// key 為 reflect.Type、value 為 *typeInfo，並以 LoadOrStore 處理 cache miss 競態，concurrency-safe。
var typeCache sync.Map

// buildTypeInfoCount 記錄 buildTypeInfo 實際執行次數，供同 package 測試驗證「同 type 只解析一次」。
// 以 atomic 操作避免與並行 -race 測試衝突。
var buildTypeInfoCount int64

// cachedTypeInfo 回傳 t 的欄位 metadata；cache miss 時呼叫 buildTypeInfo 解析一次並寫回，cache hit 直接回傳。
func cachedTypeInfo(t reflect.Type) *typeInfo {
	if v, ok := typeCache.Load(t); ok {
		return v.(*typeInfo)
	}
	info := buildTypeInfo(t)
	actual, _ := typeCache.LoadOrStore(t, info)
	return actual.(*typeInfo)
}

// buildTypeInfo 解析 t 每個欄位的 mask tag。空字串 tag（mask:""）視為無 tag。
func buildTypeInfo(t reflect.Type) *typeInfo {
	atomic.AddInt64(&buildTypeInfoCount, 1)
	info := &typeInfo{fields: make([]fieldMask, t.NumField()), flat: true, sensitive: isSensitiveType(t)}
	for i := range info.fields {
		sf := t.Field(i)
		f := &info.fields[i]
		*f = fieldMask{index: i, exported: sf.IsExported(), kind: sf.Type.Kind()}
		if tag := MaskerType(sf.Tag.Get(tagName)); tag != "" {
			r := &struct {
				rule
				slot atomic.Pointer[found]
			}{}
			r.last = &r.slot
			_ = r.parse(tag) // 參數錯誤的動態 tag 在使用時才回報：它可能是已註冊的自訂 masker
			f.rule = &r.rule
			f.maskable = maskable(sf.Type, tag)
			f.checkShape = needsShapeCheck(sf.Type, tag)
		}
		info.flat = info.flat && f.exported && (f.rule == nil || !f.rule.structural || flatValue(sf.Type))
		if f.exported && f.rule != nil {
			info.masked = append(info.masked, *f)
		}
	}
	return info
}

// flatValue 回報 t 直接內含（不經 pointer）的 struct 是否都可整個複製。
func flatValue(t reflect.Type) bool {
	for t.Kind() == reflect.Array {
		t = t.Elem()
	}
	return t.Kind() != reflect.Struct || isSensitiveType(t) || cachedTypeInfo(t).flat
}

// resetTypeCache 清空 type metadata cache 與解析計數，僅供同 package 測試／benchmark 使用，不對外匯出。
func resetTypeCache() {
	typeCache = sync.Map{}
	atomic.StoreInt64(&buildTypeInfoCount, 0)
}
