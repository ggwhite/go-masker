package masker

import (
	"sync"
	"testing"
)

func TestScanCopiesDriverBuffer(t *testing.T) {
	s := NewSensitive([]byte(nil), func([]byte) string { return "****" })
	buf := []byte("0987654321")
	if err := s.Scan(buf); err != nil {
		t.Fatal(err)
	}
	copy(buf, "XXXXXXXXXX") // database/sql 的 driver 會重用這塊記憶體
	if got := string(s.Reveal()); got != "0987654321" {
		t.Errorf("Reveal() = %q after the driver reused its buffer", got)
	}
}

func TestHugeDynamicTagNumbers(t *testing.T) {
	m := NewMaskerMarshaler()
	for _, tag := range []MaskerType{"mid-9223372036854775807-1", "mid-1-9223372036854775807", "mobile-9223372036854775807-9223372036854775807"} {
		if got, err := m.Marshal(tag, "abc"); err != nil || got != "abc" {
			t.Errorf("Marshal(%s) = %q, %v, want abc", tag, got, err)
		}
	}
	if got, _ := m.Marshal("first-9223372036854775807", "abc"); got != "***" {
		t.Errorf("first = %q", got)
	}
	if got, _ := m.Marshal("last-9223372036854775807", "abc"); got != "***" {
		t.Errorf("last = %q", got)
	}
}

type lockedInner struct {
	mu   sync.Mutex
	hits int
	P    string `mask:"mobile"`
}

type lockedOuter struct {
	In  lockedInner  `mask:"struct"`
	Ptr *lockedInner `mask:"struct"`
}

// TestStructDoesNotReadUnexportedFields：未匯出欄位由呼叫端自己的鎖保護，Struct 不得讀取，否則 -race 會回報。
func TestStructDoesNotReadUnexportedFields(t *testing.T) {
	in := &lockedOuter{In: lockedInner{P: rawPhone}, Ptr: &lockedInner{P: rawPhone}}
	m := NewMaskerMarshaler()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			in.In.mu.Lock()
			in.In.hits++
			in.In.mu.Unlock()
			in.Ptr.mu.Lock()
			in.Ptr.hits++
			in.Ptr.mu.Unlock()
		}
	}()
	for i := 0; i < 1000; i++ {
		out, err := m.Struct(in)
		if err != nil {
			t.Fatal(err)
		}
		if o := out.(*lockedOuter); o.In.P != maskedPhone || o.Ptr.P != maskedPhone || o.Ptr.hits != 0 {
			t.Fatal("wrong result")
		}
		_ = m.Format(in)
	}
	wg.Wait()
}
