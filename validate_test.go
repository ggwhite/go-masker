package masker

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

type (
	vPerson struct {
		Phone string `mask:"mobile"`
	}
	vBuyerBad struct {
		Phone string `mask:"moblie"`
	}
	vNode struct {
		Name string            `mask:"name"`
		Next *vNode            `mask:"struct"`
		Kids map[string]*vNode `mask:"mapstruct"`
		Self vList
	}
	vList []vList
	Base  struct {
		Email string `mask:"email"`
	}
)

func TestValidateClean(t *testing.T) {
	type clean struct {
		Phone  *string            `mask:"mobile"`
		Tags   map[string]string  `mask:"mid-1-1"`
		Bytes  []byte             `mask:"all"`
		Any    any                `mask:"struct"`
		Buyer  *vPerson           `mask:"struct"`
		Items  map[string]vPerson `mask:"mapstruct"`
		Safe   Sensitive[string]
		SafeT  Sensitive[string] `mask:"mobile"`
		At     time.Time
		Count  int
		hidden int
	}
	if err := Validate[clean](); err != nil {
		t.Errorf("Validate = %v, want nil", err)
	}
	if err := Validate[*clean](); err != nil {
		t.Errorf("Validate pointer = %v, want nil", err)
	}
	if err := Validate[vNode](); err != nil {
		t.Errorf("Validate self-referencing type = %v, want nil", err)
	}
	m := NewMaskerMarshaler()
	if err := m.Validate(&clean{hidden: 1}); err != nil {
		t.Errorf("m.Validate(value) = %v, want nil", err)
	}
	if err := m.Validate(reflect.TypeOf(clean{})); err != nil {
		t.Errorf("m.Validate(reflect.Type) = %v, want nil", err)
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	type Order struct {
		Buyer   vBuyerBad         `mask:"struct"`
		Dyn     string            `mask:"mid-x-3"`
		Card    int64             `mask:"credit"`
		At      time.Time         `mask:"all"`
		Names   []string          `mask:"struct"`
		Deep    **vPerson         `mask:"struct"`
		Scalars map[string]string `mask:"mapstruct"`
		secret  string            `mask:"all"`
		Plain   vPerson
		List    []*vPerson
		ByID    map[int]vPerson
		Base
	}
	err := Validate[Order]()
	if err == nil {
		t.Fatal("Validate = nil, want errors")
	}
	want := []string{
		"Order.Buyer.Phone: masker moblie not found",
		`Order.Dyn: invalid mask tag "mid-x-3": keepFront must be a non-negative integer`,
		`Order.Card: mask:"credit" cannot mask a value of type int64`,
		`Order.At: mask:"all" cannot mask a value of type time.Time`,
		`Order.Names: mask:"struct" cannot be used on type []string`,
		`Order.Deep: mask:"struct" cannot be used on type **masker.vPerson`,
		`Order.Scalars: mask:"mapstruct" finds no struct inside type map[string]string`,
		"Order.secret: unexported field",
		`Order.Plain: type masker.vPerson has mask tags, but the field has no mask:"struct" tag`,
		"Order.List: ",
		"Order.ByID: ",
		"Order.Base: ",
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != len(want) {
		t.Errorf("got %d problems, want %d:\n%v", len(lines), len(want), err)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("missing %q in:\n%v", w, err)
		}
	}
}

func TestValidateUsesTheMarshalersMaskers(t *testing.T) {
	type rec struct {
		V string `mask:"id-card"`
	}
	m := NewMaskerMarshaler()
	if m.Validate(rec{}) == nil {
		t.Error("unregistered tag must be reported")
	}
	m.Register("id-card", fixedMasker{})
	if err := m.Validate(rec{}); err != nil {
		t.Errorf("registered custom tag: %v", err)
	}
}

func TestValidateRejectsNonStructs(t *testing.T) {
	m := NewMaskerMarshaler()
	for _, v := range []any{nil, 1, "x", []vPerson{}} {
		if m.Validate(v) == nil {
			t.Errorf("Validate(%T) = nil, want an error", v)
		}
	}
	if Validate[any]() == nil {
		t.Error("Validate[any] = nil, want an error")
	}
}
