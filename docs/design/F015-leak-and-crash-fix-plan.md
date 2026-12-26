# F015 外洩與 crash 修正 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 帶 tag 的欄位不再靜默外洩，任何輸入都不會弄垮 process，並提供 `Validate`、`WithFailClosed`、`WithMaxDepth`。

**Architecture:** 新增兩個遞迴走訪器：`copier`（寫進新 struct）與 `printer`（寫進字串），都以「值 + tag」為參數，取代 `Struct`、`maskMapStructValue`、`Format` 裡按 kind 重複的分支。型別判斷集中在 `kinds.go`，走訪器與 `Validate` 共用。

**Tech Stack:** Go 1.22、標準庫。

**Spec:** `docs/design/F015-F018-leak-fix-and-engine-spec.md`（F015 節）

## Global Constraints

- core 不加外部依賴；Go 1.22 可編譯。
- 除 spec 列出的外洩修正外，輸出逐 byte 不變。既有測試只准改 `struct_parity_test.go` 的「map without mapstruct tag」。
- `WithMaskChar`、`WithFailClosed`、`WithMaxDepth` 不影響 `DefaultMaskerMarshaler`。
- 不修改輸入；新建的 pointer、map、slice 不與輸入共用已遮罩的內容。
- commit 訊息用英文、不加 emoji。不 push、不打 tag。

## Review Focus

- 自我參照型別（`type T []T`、`type Node struct{ Next *Node }`）：`Validate` 與走訪都要結束。（Task 2、4）
- 並行呼叫同一個 marshaler，含第一次建立 type cache：無 race。（Task 2）
- 自訂 masker 覆寫內建 tag 且開 fail-closed：以自訂 masker 為準。（Task 3）
- `Format` 直接收 slice 或 map（`m.Format([]User{…})`）：帶 tag 的欄位要遮罩。（Task 2）
- 泛型 `Sensitive[T]` 的 T 不是 string（int、`[]byte`、struct）：任何 verb 都不露原值。（Task 1）

---

### Task 1: `Sensitive[T]` 隱藏原值

**Files:** Modify `sensitive.go`、`sensitive_sql.go`；Test: Create `sensitive_leak_test.go`

**Interfaces — Produces:** `func isSensitiveType(t reflect.Type) bool`；`func sensitiveText(v reflect.Value) string`（可用於未匯出欄位的 reflect.Value）。`Sensitive[T]` 欄位 `raw func() T`。

- [ ] **Step 1: 寫失敗測試**
  - `TestSensitiveNeverPrintsRaw`：`NewPhone("0987654321")`、`NewSensitive(4111111111111111, …)`、`NewSensitive([]byte("0987654321"), …)`，verb `%v %+v %#v %s %q %x %X %d %t %p %o`，三種位置（直接、匯出欄位、未匯出欄位），輸出不得含原值（十進位、十六進位、bytes 清單）。
  - `TestSensitiveFormatVerbs`：`%s`＝`0987***321`、`%#v`＝`0987***321`、`%q`＝`"0987***321"`、`%12s`＝`  0987***321`、`%d`＝`%!d(string=0987***321)`；redact 時 `%v`＝`[REDACTED]`。
  - `TestSensitiveCopiesAreIndependent`：複本 `Scan`／`UnmarshalJSON` 後原件 `Reveal` 不變；zero value 的 `Reveal()` 為 `""`。
- [ ] **Step 2:** `go test -run 'TestSensitive(Never|Format|Copies)' .` → FAIL（輸出含原值）
- [ ] **Step 3:** 實作 closure 與 `func (s Sensitive[T]) Format(f fmt.State, verb rune)`；`%#v` 直接寫 `display()`，其餘用 `fmt.FormatString` 轉交。`isSensitiveType` 以 `PkgPath` 相同且 `Name()` 以 `Sensitive[` 開頭判斷，內嵌 `Sensitive` 的 struct 不算。
- [ ] **Step 4:** `go test ./...` → PASS，並在 slogfield、zapfield 各跑一次。
- [ ] **Step 5:** Commit `fix: hide the raw value of Sensitive from every fmt verb and from reflection`

### Task 2: `Struct` 與 `Format` 走訪所有 kind，加深度上限

**Files:** Create `kinds.go`、`copy.go`、`walk_test.go`；Modify `masker.go`、`format.go`、`type_cache.go`、`struct_parity_test.go:289-299`

**Interfaces — Produces:**
- `func structural(t MaskerType) bool`：`struct`、`mapstruct`
- `func maskable(t reflect.Type, tag MaskerType) bool`：該型別底下是否有此 tag 能作用的葉節點
- `func rejectsShape(t reflect.Type, tag MaskerType) bool`：`Struct` 只看型別就會回 error 的形狀
- `func WithMaxDepth(n int) Option`、`var ErrMaxDepth error`、`MaskerMarshaler.maxDepth int`（預設 1000）
- 葉節點遮罩一律走 `m.Marshal`

- [ ] **Step 1: 寫失敗測試**（同一組 table 同時驗 `Struct` 的 JSON 與 `Format` 字串）
  - 遮罩：`*string`、`**string`、`map[string]string`、`[2]string`、`[]*string`、`[]Phone`、`[][]string`、`[]byte`（JSON 解碼後比對）、`interface{}` 裝 string／`[]string`、`fmt.Stringer` 裝具名 string（不 panic，型別不變）。
  - `mask:"struct"`：`map[string]In`、`[1]In`、`[][]In`。
  - `Sensitive[string]` 帶 `mask:"struct"` 與在 `mapstruct` value 內：`Reveal()` 保留，`Format` 印 `0987***321`。
  - 維持 error：`mask:"struct"` 於 `string`、`[]string`、`*string`、`**In`、`*[]In`、interface 裝 string；同樣輸入的 `Format` 不含原值。
  - `*string` + `mask:"typo"`：`Struct` error、`Format` 為 `&**********`。
  - `map[string]Bad`（`Bad` 內有打錯的 tag）+ `mapstruct`：`Format` 不含原值。
  - `Format([]In{…})`、`Format(map[string]In{…})`：遮罩。
  - `Format` 遇未匯出欄位的 `Sensitive`（在沒有 tag 的 struct 內）：印遮罩值／`[REDACTED]`。
  - 輸入不變：遮罩後原 `*string`、map、slice 內容不變。nil pointer／map／slice 維持 nil。
  - 循環：tagged pointer 環、tagged map 環、untagged pointer 環、`[]any` 自我包含、每節點兩條自環；`Struct` 為 `errors.Is(err, ErrMaxDepth)` 或成功（untagged），`Format` 含 `<max-depth>`，且各在 1 秒內結束。900 節點 linked list 預設成功；`WithMaxDepth(5)` 時 10 節點失敗。
  - 並行：32 個 goroutine 在 `resetTypeCache()` 後同時 `Struct` 與 `Format`，`-race` 乾淨。
- [ ] **Step 2:** `go test -run TestWalk .` → FAIL
- [ ] **Step 3:** 實作。`struct_parity_test.go`「map without mapstruct tag」預期值改 `A12345****`，case 名改「struct tag on a map masks its values」。
- [ ] **Step 4:** `go test -race ./...` → PASS；三個 sub-module → PASS
- [ ] **Step 5:** Commit `fix: apply mask tags to every kind and stop on cyclic data`

### Task 3: `WithFailClosed` 與 `Register(nil)`

**Files:** Create `fail_closed.go`、`fail_closed_test.go`；Modify `masker.go`、`generic.go`、`copy.go`、`format.go`、`convenience.go`

**Interfaces — Consumes:** Task 2 的 `maskable`。**Produces:** `func WithFailClosed() Option`；`MaskerMarshaler.failClosed bool`。`parseGenericMask` 簽章不變（測試有釘住）。

- [ ] **Step 1: 寫失敗測試**：spec §5 表格每列各一個「不符合」與一個「符合」樣本，開與關各驗一次；空字串仍為空；`first-0`、`none` 不變；自訂 masker 覆寫 `id` 時不套用；`int64` + `mask:"credit"`、`time.Time` + `mask:"all"` 在 `Struct`／`Format` 為 zero value；`WithMaskChar('#')` 併用；`Mask("typo", v)` 在預設為 `v`、`DefaultMaskerMarshaler` 換成 fail-closed 時全遮；`Register("x", nil)` panic 訊息含 `x`。
- [ ] **Step 2:** `go test -run 'TestFailClosed|TestRegisterNil' .` → FAIL
- [ ] **Step 3:** 實作。`url` 除解析失敗外，`Opaque` 含 `@`（`demo:pw@tcp(…)/db` 會被解析成這種）也算不符合。
- [ ] **Step 4:** `go test -race ./...` → PASS
- [ ] **Step 5:** Commit `feat: add WithFailClosed and reject nil maskers`

### Task 4: `Validate`

**Files:** Create `validate.go`、`validate_test.go`

**Interfaces — Consumes:** `maskable`、`rejectsShape`、`structural`、`isSensitiveType`。**Produces:** `func Validate[T any]() error`、`func (m *MaskerMarshaler) Validate(v interface{}) error`。

- [ ] **Step 1: 寫失敗測試**：乾淨的 struct 回 nil；各類問題各一 case，比對含路徑 `Order.Buyer.Phone` 的訊息片段：未知 tag、`mid-x-3`（含 `keepFront` 原因）、`int64` + `credit`、`[]string` + `struct`、`**In` + `struct`、`map[string]string` + `mapstruct`、未匯出帶 tag、漏寫 `struct` tag（直接、slice、map、內嵌）；多個問題一次全回報；自我參照型別會結束；`Register` 過的自訂 tag 不報；非 struct 與 nil 回 error。
- [ ] **Step 2:** FAIL → **Step 3:** 實作 → **Step 4:** `go test -race ./...` PASS
- [ ] **Step 5:** Commit `feat: add Validate to report tags that cannot mask`

### Task 5: 文件

**Files:** Modify `docs/api.md`、`docs/masker-types.md`、`README.md`、`CHANGELOG.md`、`CLAUDE.md`（檔案表）；spec 補上 `Format` 頂層 slice／map 與 `url` Opaque 兩點

- [ ] 範例輸出以實際執行為準；CHANGELOG `[Unreleased]` 以「安全修正」逐條列出輸出改變。
- [ ] Commit `docs: describe the leak fixes, Validate, fail-closed mode and depth limit`

### Task 6: 整體驗收

- [ ] 差異測試：以 `1e6b62e` 為對照，隨機 struct 只用「原本就有效」的 tag／kind 組合，`Struct`、`Format`、`Marshal` 逐 byte 相同。工具放 scratch。
- [ ] benchmark 與 `1e6b62e` 交錯比較，`Struct`／`Format` 不得變慢超過 10%。
- [ ] 以 Go 1.22 toolchain 跑 `go test ./...`。
- [ ] 全 branch 獨立 review。
