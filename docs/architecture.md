# Architecture

## Module

```
github.com/ggwhite/go-masker/v3
```

Go 1.22+. Zero external dependencies.

## Design

go-masker is a single-package library. Each masker type lives in its own file, implementing a shared `Masker` interface. `MaskerMarshaler` is the central orchestrator that maps struct tags to maskers and uses reflection to produce masked copies.

```
User struct (with `mask` tags)
        │
        ▼
MaskerMarshaler.Struct()
        │
        ├─ reflect: iterate fields
        │   ├─ read `mask:"<type>"` tag
        │   ├─ lookup Masker by type
        │   └─ call Masker.Marshal(maskChar, value)
        │
        └─ return new struct (masked copy)
```

## Key Types

| Type | File | Role |
|------|------|------|
| `Masker` | `masker.go` | Interface — `Mask(value string) string` |
| `MaskerMarshaler` | `masker.go` | Registry + reflection engine |
| `MaskerType` | `masker.go` | String alias for tag values |
| `AbuseMasker` | `abuse.go` | Trie-based word masker (stateful, needs word list) |
| `AbuseWordLoader` | `abuse_loader.go` | Loads word lists from file or `io.Reader` |

## File Layout

```
├── masker.go              # Core: MaskerMarshaler, Struct(), Marshal(), interface
├── rule.go                # Parsed tags, dynamic patterns, masker lookup, AppendMasker
├── copy.go                # Struct() walker
├── format.go              # Format() / AppendFormat() walker
├── type_cache.go          # Per-type field plans
├── key_rule.go            # MaskKey(), MaskMap(), MaskJSON()
├── all.go                 # AllMasker
├── password.go            # PasswordMasker
├── name.go                # NameMasker
├── address.go             # AddressMasker
├── email.go               # EmailMasker
├── mobile.go              # MobileMasker
├── telephone.go           # TelephoneMasker
├── id.go                  # IDMasker
├── credit.go              # CreditMasker
├── url.go                 # URLMasker
├── none.go                # NoneMasker
├── abuse.go               # AbuseMasker (trie)
├── abuse_loader.go        # AbuseWordLoader
├── examples/
│   ├── simple/            # Basic struct masking
│   └── customize/         # Custom masker + override
└── docs/
    └── design/            # Design proposals
```

## Concurrency

`MaskerMarshaler` is safe for concurrent use. The masker table is copy-on-write: `Register` and `Unregister` replace the whole table under a mutex, and readers load the current table without a lock.

## Extension Point

Implement `Masker` interface → `Register()` with a custom `MaskerType` string → use in struct tags.
