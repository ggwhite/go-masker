# F016–F018 共用引擎、append API、key 規則 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** 同樣輸出下，`Struct`／`Format` 比 `1e6b62e` 快 3 倍以上、core 程式碼變短，並提供 `AppendFormat`／`AppendMask`、`MaskMap`／`MaskJSON`。

**Architecture:** tag 在建立 type cache 時解析成 `rule`（含動態 tag 參數），走訪時不再解析字串。內建 masker 以 `AppendMask` 直接寫進緩衝。masker 註冊表為 copy-on-write，讀取不加鎖。

**Spec:** `docs/design/F015-F018-leak-fix-and-engine-spec.md`

## Global Constraints

- 輸出與 F015（`4c86ec7`）逐 byte 相同；既有測試預期值不改，既有 benchmark 不改。
- `NEVER` 讀取帶結構類 tag 的 struct 的未匯出欄位（例如 mutex），否則呼叫端並行使用時會出現新的 data race。
- Go 1.22；core 無外部依賴；不用 `unsafe`。

## Review Focus

- 含 `sync.Mutex` 的 struct 在別的 goroutine 上鎖時呼叫 `Struct`：`-race` 乾淨。（Task 1）
- 極大的動態 tag 數字（`mid-9223372036854775807-1`）：不 panic。（Task 1）
- `Sensitive[[]byte].Scan` 之後 driver 重用 buffer：原值不變。（Task 1）
- fail-closed 在 `Marshal`、`Struct`、`Format`、`AppendMask` 四條路徑結果一致。（Task 2）
- `MaskMap`／`MaskJSON` 的規則型別打錯：全遮，不回原值。（Task 3）

### Task 1: 共用引擎（F016）

**Produces:** `type rule struct`、`func newRule(tag MaskerType) (rule, error)`、`func (m *MaskerMarshaler) mask(r *rule, value string) (string, error)`、`func (m *MaskerMarshaler) appendMask(dst []byte, r *rule, value string) ([]byte, error)`、`func appendWindow(dst []byte, maskChar string, n int, value string, start, end int) []byte`

- [ ] Review Focus 前三條的測試 → FAIL（mutex 測試是防回歸，允許一開始就過）
- [ ] 實作；`generic_test.go` 的 `parseGenericMask` 改成測試檔內的 helper，輸入與預期值不動
- [ ] 全部測試、差異測試 3 seeds、benchmark 對 `1e6b62e`
- [ ] Commit

### Task 2: append API（F017）

**Produces:** `AppendMasker`、`(*MaskerMarshaler).AppendMask`、`(*MaskerMarshaler).AppendFormat`

- [ ] 測試：`string(AppendFormat(nil, v)) == Format(v)`（沿用 walk_test 的案例）、保留 `dst` 前綴、出錯回未改動的 `dst`、fail-closed 四條路徑一致、自訂 `AppendMasker` 被採用、buffer 夠大時 `AppendFormat` ≤ 1 alloc
- [ ] 實作、benchmark（`AppendFormat`、單值函式）、Commit

### Task 3: key 規則（F018 core）

**Produces:** `KeyRule`、`MaskKey(key, value string, rules ...KeyRule) (string, bool)`（zapfield 一次只遮一個欄位，需要它）、`MaskMap`、`MaskJSON`

- [ ] 測試：spec F018 各條；另加 key 大小寫、`Keywords` 本身大寫、空 keyword 命中所有 key（沿用兩個 sub-module 現況，寧可多遮）、循環的 map 不會無限遞迴、巢狀 slice、輸入不變、JSON 錯誤訊息不含內容、大整數保留
- [ ] 實作、文件、Commit

### Task 4: sub-module（獨立 branch，等 core 發版）

- [ ] `zapfield`、`ginmasker` 改用 core 規則，以 `go.work` 測試。require 需等 core 發版才能升，所以不併入 master。
