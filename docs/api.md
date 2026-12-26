# Public API Reference (v3)

```go
import masker "github.com/ggwhite/go-masker/v3"
```

## MaskerMarshaler

```go
func NewMaskerMarshaler(opts ...Option) *MaskerMarshaler
var DefaultMaskerMarshaler = NewMaskerMarshaler()
```

Creates an instance with all built-in maskers registered. `DefaultMaskerMarshaler` is the package-level instance used by the convenience functions.

### Options

| Option | Description |
|--------|-------------|
| `WithMaskChar(c rune)` | Mask character for maskers created by this marshaler (default `'*'`). Does not affect `DefaultMaskerMarshaler`. `URLMasker` (fixed `xxxxx` password) and `NoneMasker` ignore it. |
| `WithFailClosed()` | Off by default. A value that does not have the shape its masker expects is masked completely instead of partly shown. A tagged value that cannot be masked (number, `time.Time`, ...) becomes its zero value. See [Fail-closed mode](masker-types.md#fail-closed-mode). |
| `WithMaxDepth(n int)` | How many pointer / map / slice / interface levels `Struct` and `Format` follow (default 1000). Beyond it `Struct` returns `ErrMaxDepth` and `Format` prints `<max-depth>`. `n <= 0` is ignored. |

### Methods

| Method | Signature | Description |
|--------|-----------|-------------|
| `Struct` | `(s interface{}) (interface{}, error)` | Masks a struct or struct pointer by its `mask` tags and returns a pointer to a masked copy. The input is not modified. A tag works on strings and `[]byte` at any depth of pointers, slices, arrays, map values and interfaces. |
| `Format` | `(s interface{}) string` | Deterministic masked string of `s` (Go `%v` style, `&{...}` for pointers, `<nil>` for nil pointers) without allocating a masked struct. Same masking as `Struct`; a slice or map passed directly is masked too. An invalid tag prints mask characters, never the raw value. Never panics; nil input returns `""`. |
| `AppendFormat` | `(dst []byte, s interface{}) []byte` | Appends the `Format` text to `dst`. It does not allocate for a struct pointer with string fields and a large enough buffer, except with the `url`, `abuse` and custom tags. `[]byte` fields and maps also allocate. |
| `Marshal` | `(t MaskerType, value string) (string, error)` | Masks one value by masker type; error if the type is not registered. |
| `MustMarshal` | `(t MaskerType, value string) string` | Like `Marshal`, but panics if the type is not registered. |
| `AppendMask` | `(dst []byte, t MaskerType, value string) ([]byte, error)` | Like `Marshal`, but appends to `dst`. On error it returns `dst` unchanged. |
| `MaskKey` | `(key, value string, rules ...KeyRule) (string, bool)` | Masks `value` with the first rule that matches `key`; `false` if no rule matches. See [Key rules](#key-rules). |
| `MaskMap` | `(v map[string]any, rules ...KeyRule) map[string]any` | Returns a masked copy of a map. |
| `MaskJSON` | `(raw []byte, rules ...KeyRule) ([]byte, error)` | Masks a JSON document. |
| `Validate` | `(v interface{}) error` | Reports every field of the type that looks masked but is not. See below. |
| `Register` | `(t MaskerType, masker Masker)` | Adds or overrides a masker. Panics if `masker` is nil. |
| `Unregister` | `(t MaskerType)` | Removes a masker. |
| `Get` | `(t MaskerType) (Masker, error)` | Returns a registered masker. |
| `List` | `() []MaskerType` | Lists registered masker types. |

All exported methods are safe for concurrent use.

Cyclic data stops at the depth limit: check the `Struct` error with `errors.Is(err, masker.ErrMaxDepth)`.

### Validate

```go
func Validate[T any]() error                             // uses DefaultMaskerMarshaler
func (m *MaskerMarshaler) Validate(v interface{}) error  // struct, struct pointer or reflect.Type
```

Checks the type, not a value, so one unit test covers a whole type tree:

```go
type Buyer struct {
    Phone string `mask:"mobile"`
}

type Order struct {
    Buyer Buyer                // forgot mask:"struct"
    Card  int64 `mask:"credit"` // a number cannot be masked
    Email string `mask:"emial"` // typo
}

fmt.Println(masker.Validate[Order]())
// Order.Buyer: type main.Buyer has mask tags, but the field has no mask:"struct" tag
// Order.Card: mask:"credit" cannot mask a value of type int64
// Order.Email: masker emial not found
```

It also reports malformed dynamic tags, tags on unexported fields, and structural tags with no struct inside. It cannot see what an interface field will hold.

### Key rules

For data that has no struct tags: maps, JSON bodies, log fields. The key name decides how the value is masked.

```go
type KeyRule struct {
    Keywords   []string         // case-insensitive substring of the key; "" matches every key
    Patterns   []*regexp.Regexp // matched against the key as written
    MaskerType MaskerType       // empty means TypeAll; an unknown type masks every character
}
```

```go
rules := []masker.KeyRule{
    {Keywords: []string{"phone"}, MaskerType: masker.TypeMobile},
    {Keywords: []string{"password", "token"}},
}

out, err := m.MaskJSON([]byte(`{"userPhone":"0987654321","token":{"id":7},"page":1}`), rules...)
fmt.Println(string(out), err) // {"page":1,"token":"****","userPhone":"0987***321"} <nil>
```

- The first matching rule wins.
- A matching string is masked by the rule. Any other matching value, including a whole object or array, becomes 4 mask characters.
- Without a match, `MaskMap` looks inside `map[string]any` and `[]any` only. Other types, such as `map[string]string` or a struct, stay as they are.
- `MaskJSON` sorts object keys, keeps numbers as written and escapes `<`, `>` and `&` like `encoding/json`. Its error never contains the input.
- Levels below the depth limit (1000, see `WithMaxDepth`) become 4 mask characters. This also stops cyclic maps. `MaskJSON` returns an error above 10,000 levels.
- Matching by name is a guess: it masks too much (`phone_count`) and misses keys that no rule names. Prefer struct tags or `Sensitive[T]` when you can change the code.

## Convenience functions

Single-value helpers backed by `DefaultMaskerMarshaler`:

```go
func Mask(t MaskerType, value string) string // unknown type returns value unchanged (fully masked if DefaultMaskerMarshaler is fail-closed); supports dynamic tags
func None(value string) string
func Password(value string) string
func Name(value string) string
func Address(value string) string
func Email(value string) string
func Mobile(value string) string
func Tel(value string) string
func ID(value string) string
func Credit(value string) string
func URL(value string) string
func Abuse(value string) string
func All(value string) string
```

## Masker interface

```go
type Masker interface {
    Mask(value string) string
}
```

The mask character is injected when a masker is built, so `Mask` takes only the value. Implement this interface for a custom masker and register it with `MaskerMarshaler.Register`.

A masker may also implement `AppendMasker`. `Format`, `AppendFormat` and `AppendMask` then write its result without an extra string:

```go
type AppendMasker interface {
    Masker
    AppendMask(dst []byte, value string) []byte // must append exactly what Mask returns
}
```

Built-in maskers: `NoneMasker`, `PasswordMasker`, `NameMasker`, `AddressMasker`, `EmailMasker`, `MobileMasker`, `TelephoneMasker`, `IDMasker`, `CreditMasker`, `URLMasker`, `AbuseMasker`, `AllMasker`. All of them except `NoneMasker`, `URLMasker` and `AbuseMasker` also implement `AppendMasker`.

## MaskerType constants

```go
const (
    TypeNone      MaskerType = "none"
    TypePassword  MaskerType = "password"
    TypeName      MaskerType = "name"
    TypeAddress   MaskerType = "addr"
    TypeEmail     MaskerType = "email"
    TypeMobile    MaskerType = "mobile"
    TypeTel       MaskerType = "tel"
    TypeID        MaskerType = "id"
    TypeCredit    MaskerType = "credit"
    TypeURL       MaskerType = "url"
    TypeAbuse     MaskerType = "abuse"
    TypeStruct    MaskerType = "struct"
    TypeAll       MaskerType = "all"
    TypeMapStruct MaskerType = "mapstruct"
)
```

Dynamic tags (`first-N`, `last-N`, `mobile-`, `id-`, `mid-`, `tel-`) are described in [masker-types.md](masker-types.md).

## Sensitive[T]

A generic wrapper that masks on every automatic output path. The raw value is only available through `Reveal` and the database `Value`. It is held in a closure, so printers that use reflection cannot reach it, even from an unexported field.

```go
func NewSensitive[T any](raw T, maskFn func(T) string, opts ...SensitiveOption) Sensitive[T]

func NewPassword(v string, opts ...SensitiveOption) Sensitive[string]
func NewName(v string, opts ...SensitiveOption) Sensitive[string]
func NewAddress(v string, opts ...SensitiveOption) Sensitive[string]
func NewEmail(v string, opts ...SensitiveOption) Sensitive[string]
func NewPhone(v string, opts ...SensitiveOption) Sensitive[string]
func NewTel(v string, opts ...SensitiveOption) Sensitive[string]
func NewID(v string, opts ...SensitiveOption) Sensitive[string]
func NewCredit(v string, opts ...SensitiveOption) Sensitive[string]
func NewURL(v string, opts ...SensitiveOption) Sensitive[string]
```

| Method | Output |
|--------|--------|
| `String`, `GoString`, `Format` | masked value for every `fmt` verb |
| `MarshalJSON`, `MarshalText` | masked value |
| `LogValue` | masked value (`log/slog`) |
| `Reveal() T` | raw value — the only way out |
| `Equal(other) bool` | compares raw values |
| `UnmarshalJSON` | stores the raw value and recomputes the mask; errors never contain the value |
| `Value() (driver.Value, error)` | raw value for `database/sql` writes |
| `Scan(src any) error` | reads a DB value; `NULL` gives the zero value; an unbound zero-value receiver keeps the mask empty instead of leaking the raw value |

The masked value is computed once at construction and cached.

### SensitiveOption

| Option | Description |
|--------|-------------|
| `WithRedact()` | Every automatic output returns `DefaultRedactText` (`[REDACTED]`) instead of a partial mask. `Reveal` and `Value` still return the raw value. |
| `WithRedactText(text string)` | Same as `WithRedact`, with custom replacement text. |

## Abuse words

```go
func NewAbuseMasker(maskChar string) *AbuseMasker
func NewAbuseMaskerWithWords(maskChar string, words []string) *AbuseMasker
```

| Method | Description |
|--------|-------------|
| `AddWord(word string)` / `AddWords(words []string)` | Add dictionary words. With an empty dictionary, text is returned unchanged. |
| `Mask(text string) string` | Masks dictionary hits. |
| `ContainsAbuse(text string) bool` | Reports whether any word matches. |
| `GetAbuseWords(text string) []string` | Returns the matched words. |

`AbuseTrie` (`NewAbuseTrie`, `Insert`, `InsertAll`, `Contains`) is the underlying trie.

```go
func NewAbuseWordLoader() *AbuseWordLoader
func (l *AbuseWordLoader) LoadFromFile(filename string) ([]string, error)
func (l *AbuseWordLoader) LoadFromReader(reader io.Reader) ([]string, error)
func (l *AbuseWordLoader) LoadFromString(content string) ([]string, error)
func (l *AbuseWordLoader) LoadFromSlice(words []string) []string
```

## Integrations

### slogfield — `github.com/ggwhite/go-masker/v3/slogfield`

`slog.Attr` helpers that mask before logging:

```go
func Masked(key string, maskerType masker.MaskerType, value string) slog.Attr
func SensitiveAttr[T any](key string, s masker.Sensitive[T]) slog.Attr
// plus Password, Name, Address, Email, Phone, Tel, ID, Credit, URL, Abuse, All, None (key, value string)
```

### zapfield — `github.com/ggwhite/go-masker/v3/zapfield`

`zap.Field` helpers with the same names (`Phone`, `Email`, ..., `Sensitive[T]`), plus a core wrapper that masks fields by key:

```go
func WrapCore(core zapcore.Core, rules InterceptRules) zapcore.Core

type InterceptRules struct {
    Keywords []string          // case-insensitive substring match on the field key → TypeAll
    Patterns []*regexp.Regexp  // regex match on the field key → TypeAll
    Rules    []Rule            // checked after Keywords/Patterns; first match wins
}

type Rule struct {
    Keywords   []string
    Patterns   []*regexp.Regexp
    MaskerType masker.MaskerType // zero value means TypeAll
}
```

Key-name matching guesses which fields are sensitive, so it has false positives and false negatives. Use it as a fallback when business code cannot change; prefer `Sensitive[T]` or the explicit field helpers.

### ginmasker — `github.com/ggwhite/go-masker/v3/ginmasker`

```go
func Middleware(opts ...Option) gin.HandlerFunc
```

Masks sensitive fields in request/response bodies, query and headers before writing the access log. The real request and response are not changed. Bodies are read only when the logger's Info level is enabled.

| Option | Description |
|--------|-------------|
| `WithLogger(logger *zap.Logger)` | Logger for the access log. |
| `WithKeywords(keywords ...string)` | Body field keys to mask. |
| `WithQueryMask(keys ...string)` | Query parameters to mask. |
| `WithHeaderMask(keys ...string)` | Headers to mask. |
| `WithMaxBodySize(n int64)` | Maximum body size to read for logging. |
