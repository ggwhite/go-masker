# F015–F018 外洩修正、共用引擎、append API、key 規則引擎

狀態：使用者已核准（2026-12-26），map 的決定採甲案。基準：master `1e6b62e`、v3.3.0。

## 為什麼做

遮罩 library 的底線是不外洩、不弄垮呼叫端，現在兩條都沒守住。使用者另外要求快 10 倍、程式碼減 3 倍；實測後兩者在現有公開 API 下都到不了，使用者選擇：先修外洩，再用共用引擎同時換速度與精簡。

## 目標與驗收門檻

| 項目 | 門檻 |
|---|---|
| 外洩與 crash | 「現況問題」每一條都有測試，修正前失敗、修正後通過 |
| 速度 | `Struct`、`Format` 在同一台機器交錯跑 baseline 與新版各 10 次，中位數至少快 3 倍；`StructCold` 不得慢超過 25% |
| `AppendFormat` | 傳入 struct 指標、buffer 夠大、只含內建遮罩的 string 欄位時 0–1 alloc（`url` 除外，它依賴 `net/url` 解析）；與 v3.3.0 `Format` 的倍數照實測回報，10 倍是希望值，不是承諾 |
| 程式碼 | F016 單獨讓 core 少至少 350 行（非空白、非註解、不含測試）；四個 feature 全做完後，全部非測試程式碼不多於今天的 2364 行 |
| 既有測試 | 全過，不得改預期輸出（唯一例外：`struct_parity_test.go` 的「map without mapstruct tag」，見「已決定」）；不得改既有 benchmark。直接呼叫被移除的內部函式的測試（ginmasker 的 `walkAndMask`／`keyMatches`／`maskValue`、core 的 `parseGenericMask`／type cache）可改寫成呼叫新函式，但輸入與預期值一個都不能少 |

## 不做

- 自由文字掃描、`ip`／`iban`／`jwt`／`hash` tag（沒有需求證據）；`dsn` tag、`WithDeep`、`masker.Of`、`slogfield.NewHandler`（這輪沒選）。
- `unsafe`、程式碼產生器、core 外部依賴。
- 把 fail-closed 變成預設（留給 v4）。
- 改變「`mask:"struct"` 之下未匯出欄位回 zero value」的既有行為。

## 現況問題（全部以虛構資料重現過）

| # | 問題 | 位置 |
|---|---|---|
| L1 | `*string`、`map[K]string`、`[N]string`、`[]byte`、`[]*string` 的 tag 被忽略，輸出原值、不報錯 | `masker.go` Struct 的 default／Ptr／Map／Slice 分支 |
| L1b | `mask:"struct"` 放在 `map[K]T`、`[N]T` 上也被忽略 | 同上 |
| L1c | 數值欄位（`int64` + `mask:"credit"`）的 tag 被忽略 | Struct 的 default 分支 |
| L3 | `Format` 以 reflection 走進 `Sensitive[T]`，印出 `raw` | `format.go` `writeVerbatim` |
| L4 | `Sensitive[T]` 用 `%d` 等 verb，或放在未匯出欄位時以 `%v` 列印，會印出 `raw` | `sensitive.go` |
| L5 | 太短或長度不合的值原樣或幾乎原樣輸出（`ID("A1234")` → `A1234****`） | 各 masker、`generic.go` |
| L6 | `masker.Mask` 遇到未知 tag 回原值（文件有寫） | `convenience.go` |
| P1 | `[]Phone`（具名 string）+ tag 讓 `Struct` panic | `masker.go:242` |
| P2 | `Register(t, nil)` 之後 `Marshal` panic | `masker.go` |
| P3 | 循環資料造成 stack overflow，整個 process 死掉。`Format` 連「沒有 tag」的循環指標也會，與「任何 input 皆不 panic」的文件矛盾 | `Struct`、`maskMapStructValue`、`writeVerbatim` |
| B2 | `interface{}` 裝 string + 遮罩 tag：`Struct` 有遮罩，`Format` 印 `<nil>` | `format.go` |

| P4 | 非空 interface（如 `fmt.Stringer`）裝具名 string + 遮罩 tag，`Struct` panic | `masker.go` Interface 分支 |
| L8 | `mapstruct` 的 value 型別裡有打錯的 tag 時，`Struct` 回 error，`Format` 印出原值 | `format.go` `writeMaskedMap` 的 error 退路 |
| L9 | 結構類 tag 用在 `Struct` 會回 error 的形狀時（如 `mask:"struct"` 放在 `*string`、`**T`、`*[]T`、裝 string 的 interface），`Format` 印出原值 | `format.go` |

## 已決定：map 上的 `mask:"struct"`

`mask:"struct"` 放在 `map[K]T` 上（L1b 的 map 部分）。今天不遮罩，而且 `struct_parity_test.go` 的「map without mapstruct tag」明確要求輸出原值，可見當初是刻意的：map 要用 `mapstruct`。

- **甲（採用）**：改成遮罩，並修改這一條測試的預期值。寫了 `struct` 的人就是想遮罩，沒有人會用這個 tag 表示「請印出原值」。
- 乙（不採用）：維持不遮罩，只由 `Validate` 報告。不動任何測試，但沒跑 `Validate` 的人繼續外洩。

## 做法比較

| 做法 | 得到 | 代價 |
|---|---|---|
| A. 兩套走訪器各自修、各自加速 | 風險最小 | 每條修正寫兩次；速度 spike 淨增約 120 行 |
| B. `Format` 改成「先 `Struct` 再印」 | 刪最多程式碼 | `Format` 多配置一整份 struct；spike 後這條路仍慢 1.6 倍（1811 對 1112 ns） |
| **C. 每個 type 編譯一次遮罩計畫，`Struct` 與 `Format` 共用（採用）** | 速度與精簡唯一同向的做法 | 重寫核心，靠差異測試防止輸出漂移 |

使用者已同意 C，且同意先修外洩再換引擎。先修的理由：修正可以先發版，不必等重寫。F015 的遞迴函式直接成為 F016 引擎的起點，所以不是白工。

## F015：外洩與 crash 修正（v3.4.0）

### 1. tag 對所有 kind 生效

規則：帶 tag 的欄位往下走 pointer、slice、array、map 的 value、interface，直到葉節點。

| 葉節點 | 遮罩類 tag（`mobile`、`mid-3-3`…） | 結構類 tag（`struct`、`mapstruct`） |
|---|---|---|
| string（含具名型別） | 遮罩 | 維持今天的結果：今天回 error 的仍回 error，今天原樣複製的仍原樣複製（由 `Validate` 報告） |
| `[]byte`（含具名型別） | 當字串遮罩後轉回 bytes | 原樣複製 |
| struct（含 `time.Time`） | 原樣複製，由 `Validate` 報告；fail-closed 時為 zero value | 依該 struct 的 tag 遮罩 |
| `Sensitive[T]` | 整個複製（它自己會輸出遮罩值） | 同左。今天 `Struct` 會把它清空，這是行為改變 |
| 數值、bool、其他 | 原樣複製，由 `Validate` 報告；fail-closed 時為 zero value | 原樣複製 |

- 新的 pointer、map、slice、array 一律新建，NEVER 改到輸入。nil 維持 nil。map 的 key 不遮罩。
- 結構類 tag 今天會讓 `Struct` 回 error 的所有形狀都維持 error，不只上表的 string。
- 結構類 tag 的 `Struct` error 情境（L8、L9）中，`Format` 仍往下走到葉節點：有 tag 的欄位照 tag 遮罩（tag 無效則全遮），直接遇到的 string 全遮，其他純量照印。NEVER 印出未遮罩的 string。
- interface 內的 string 遮罩後放回普通 `string`，與今天相同；普通 `string` 放不進該 interface 時（P4）轉回原本的具名型別再放。
- 未知 tag：新支援的 kind 與 `string` 欄位一致，`Struct` 回 error、`Format` 全遮。這是行為改變：`*string` 加上打錯的 tag 今天靜默外洩，之後回 error。
- `Format` 與 `Struct` 對齊（含 B2）。唯一例外：interface 內裝著遮罩類 tag 遮不了的值（數值、struct）時，`Format` 維持印 `<nil>`，NEVER 為了對齊而印出今天沒印的原值。`interface{}` 欄位帶 `mapstruct` 時 `Format` 一律維持 `<nil>`。
- `Format` 直接收 slice、map（`m.Format([]User{…})`）時，裡面的 struct 也依 tag 遮罩；今天會印出原值。
- `[]byte` 在 `Format` 的外觀維持 `%v` 的數字清單，內容換成遮罩後的 bytes。

### 2. `Validate`

```go
func Validate[T any]() error                           // 用 DefaultMaskerMarshaler
func (m *MaskerMarshaler) Validate(v interface{}) error // v 為 struct、struct 指標或 reflect.Type
```

放在使用者的單元測試或啟動時呼叫。只看型別、不看值，沿 pointer、slice、array、map、struct 走完整個型別圖（每個 type 只走一次，自我參照型別要能結束），一次用 `errors.Join` 回報全部問題，每條寫明欄位路徑（`Order.Buyer.Phone`）：

- tag 未註冊，或動態 tag 參數錯誤（附原本的詳細原因）；
- tag 放在遮不了的型別上（L1c）；結構類 tag 底下沒有 struct；
- 未匯出欄位帶 tag；
- 欄位沒有 tag、但其 struct 型別裡有帶 tag 的欄位（漏寫 `mask:"struct"`）。

interface 欄位的內容無法靜態判斷，不報。

### 3. `Register(t, nil)`

直接 panic，訊息寫明 tag 名稱。`Register` 沒有回傳值，不能改簽章；在註冊當下失敗比在記 log 時失敗好找。只檢查 nil interface，不檢查 typed nil。

### 4. `Sensitive[T]` 隱藏原值

- `raw T` 改成 `raw func() T`（closure）。reflection 只能印出函式位址，看不到內容；已用 `%v`、`%+v`、`%#v` 驗證未匯出欄位的情境。選 closure 不選 pointer，因為會追 pointer 的列印工具（包含本 library 的 `Format`）仍會印出 pointer 內容。
- 加 `Format(fmt.State, rune)`：所有 verb 都作用在遮罩後字串；`%#v` 維持今天的輸出（不加引號）。寬度等 flag 照常有效。
- `UnmarshalJSON`、`Scan` 每次建立新的 closure，複本之間不共享狀態。zero value 的 `Reveal` 回傳 `T` 的 zero value。
- `MaskerMarshaler.Format` 遇到 `Sensitive[T]` 一律輸出其遮罩後字串，包括它位於「沒有 tag 的巢狀 struct」的未匯出欄位時（今天會印出原值）。此時不能呼叫方法，改以 reflection 讀內部欄位，並須照 redact 設定輸出 `[REDACTED]` 或自訂文字。帶結構類 tag 的 struct，其未匯出欄位照舊印 zero value。以套件內未匯出的 marker 判斷型別。NEVER 推廣到所有 `fmt.Stringer`，那會改變 `time.Time` 等型別今天的輸出。
- 相容性：`Sensitive[T]` 本來就含 func 欄位，不能用 `==`，因此沒有相等性的破壞。代價是每次建構多一次配置。

### 5. `WithFailClosed()`

```go
m := masker.NewMaskerMarshaler(masker.WithFailClosed())
```

預設關閉。開啟後，值不符合該遮罩預期的形狀時，全部字元換成遮罩字元：

| 遮罩 | 視為不符合 |
|---|---|
| `id` | 少於 10 字元 |
| `mobile` | 少於 7 字元 |
| `credit` | 不是 13–19 位純數字（帶 `-` 或空白的卡號因此全遮） |
| `tel`、`tel-…` | 清理後長度不符，今天會原樣回傳的情況 |
| `email` | 沒有 `@`，或 `@` 前不超過 3 字元（今天整段帳號會露出） |
| `url` | 解析失敗，或解析成帶 `@` 的 opaque URL（`user:pw@tcp(host)/db` 這種 DSN） |
| `mid-`、`mobile-F-E`、`id-F-E` | `F+E >= 長度` |

- 空字串維持空字串。`none`、`password`、`name`、`addr`、`all`、`abuse`、`first-N`、`last-N` 不變。
- 使用者以自訂 masker 覆寫內建 tag 時不套用上表；自訂 masker 自行負責。
- 遮不了的葉節點（數值等）回 zero value。
- `Struct` 遇未知 tag 仍回 error，不改成靜默全遮。
- `masker.Mask` 只在 `DefaultMaskerMarshaler` 是 fail-closed 時，未知 tag 才全遮。使用者以 `masker.DefaultMaskerMarshaler = masker.NewMaskerMarshaler(masker.WithFailClosed())` 切換，須在啟動時、並行使用之前設定。

### 6. `WithMaxDepth(n)` 與 `ErrMaxDepth`

- 計數單位：每穿過一層 pointer、map、slice、interface 加 1。struct 與 array 本身不能形成循環，不計。預設 1000；`n <= 0` 忽略。
- `Struct` 超過時回傳可用 `errors.Is(err, ErrMaxDepth)` 判斷的 error。
- `Format` 超過時寫 `<max-depth>`，且同一次呼叫之後遇到的參照層一律直接寫 `<max-depth>`，避免循環加分支造成指數成長。`writeVerbatim` 走同一個計數。
- 行為改變：深度超過 1000 的非循環資料（例如 1000 個節點以上的 linked list）今天會成功，之後要自行調高 n。

## F016：共用引擎（v3.4.0 之後，公開 API 不變）

- 每個 `reflect.Type` 編譯一次計畫：欄位 index、該做的動作、已解析的 tag。計畫不含 marshaler 狀態（遮罩字元、已註冊的 masker），因為 cache 由所有 marshaler 共用。
- 一個遞迴走訪規則，兩種輸出：寫進新 struct（`Struct`）、寫進 `[]byte`（`Format`）。`maskMapStructValue`、重複的 slice 分支與兩份 map 輸出都併入。
- 動態 tag 的「解析」與「套用」分開：解析在編譯計畫時做一次，`Validate` 共用同一個解析函式。`mobile-`／`id-`／`mid-` 合成一份。
- 必須保留的陷阱：動態 tag 參數不合法時，今天會退回查已註冊的 masker，所以 `Register("id-card", …)` 可用；合法的動態 tag 優先於同名註冊。
- `appendMaskOrHide` 直接呼叫 `appendMask`，沒有經過 fail-closed 的 `fits` 檢查；目前只有 `NameMasker` 實作所以無害，其他 masker 加入前必須補上。
- 內建 masker 以 append 方式直接寫入 buffer；自訂 masker 走 `Mask`。spike 的 ASCII 快速路徑可沿用，非 ASCII 與不合法 UTF-8 走原本邏輯。
- 只有匯出欄位的 struct 可整份複製再改寫帶 tag 的欄位；含未匯出欄位者維持 zero value 行為。
- masker 註冊表改成 copy-on-write（寫入時複製新表，讀取不加鎖）。`Unregister`、`Get`、`List` 行為不變。

防漂移：以 v3.4.0 的程式碼當對照組，隨機 struct（ASCII、CJK、emoji、不合法 UTF-8、三種遮罩字元、fail-closed 開與關、含 error 情境）比對 `Struct`、`Format`、`Marshal` 輸出必須逐 byte 相同。對照工具放 scratch，repo 內只留固定樣本的 golden test。

## F017：append API

```go
func (m *MaskerMarshaler) AppendFormat(dst []byte, v interface{}) []byte
func (m *MaskerMarshaler) AppendMask(dst []byte, t MaskerType, value string) ([]byte, error)

// 選用：自訂 masker 實作後可省去中間字串
type AppendMasker interface {
	Masker
	AppendMask(dst []byte, value string) []byte
}
```

- `string(m.AppendFormat(nil, v)) == m.Format(v)` 恆成立。
- `AppendMask` 出錯時回傳未改動的 `dst` 與 error。
- 補上單值函式、`AppendFormat` 的 benchmark。

## F018：key 規則引擎

```go
type KeyRule struct {
	Keywords   []string         // key 小寫化後的子字串比對
	Patterns   []*regexp.Regexp
	MaskerType MaskerType       // 空值視為 TypeAll
}

func (m *MaskerMarshaler) MaskMap(v map[string]any, rules ...KeyRule) map[string]any
func (m *MaskerMarshaler) MaskJSON(raw []byte, rules ...KeyRule) ([]byte, error)
```

- 依序比對，第一條命中者生效。命中的 string 依型別遮罩；命中的非 string（含整個 object／array）換成 4 個遮罩字元，與 ginmasker 今天相同。未命中則往下遞迴 `map[string]any` 與 `[]any`，其他型別原樣保留。
- `MaskMap` 回傳新 map，不改輸入。規則的 `MaskerType` 未知時全遮，不回原值。
- `MaskJSON` 解析失敗回 error，且 error 不含內容片段。數字以 `json.Number` 處理，避免大整數失真。
- `zapfield.Rule` 改為 `= masker.KeyRule` alias，`InterceptRules` 與其比對順序不變。zapfield 今天遇未知 `MaskerType` 會輸出原值，改用新引擎後變成全遮。
- `ginmasker` 的 JSON 遮罩改呼叫 `MaskJSON`。行為改變：未命中的數字保留原文，因此大整數不再失真，`1.0` 不再變 `1`、`1e3` 不再變 `1000`；`1e400` 這類超出 float64 的數字不再讓整個 body 被判為無法解析。
- 發版順序：sub-module 的 go.mod require 已發佈的 core `v3.1.0`，沒有 `replace`，所以本 repo 與 CI 的 sub-module 測試跑的都是 v3.1.0，不是 repo 內的 core（CLAUDE.md 的描述有誤）。必須先發含 `KeyRule` 的 core 版本，再升 sub-module 的 require 並發版。在那之前以暫時的 `go.work` 測試兩者的組合。

## 順序與發版

| 順序 | 內容 | 版本 |
|---|---|---|
| 1 | F015 | v3.4.0；CHANGELOG 以「安全修正」列出每個輸出改變 |
| 2 | F016 | v3.4.1 |
| 3 | F017、F018（core） | v3.5.0 |
| 4 | zapfield、ginmasker 改用 core | 各 v0.2.0 |

每個 feature 各自一條 branch、各自驗收後才進下一個。push、tag、release 一律等使用者開口。文件（`docs/api.md`、`docs/masker-types.md`、README、CHANGELOG）隨各 feature 更新，範例輸出以實際執行為準。維持 Go 1.22 相容。

## 交給實作者決定

檔案怎麼切、內部型別命名、計畫的資料結構、是否使用 `sync.Pool`、測試分檔。
