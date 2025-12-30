package copier_test

import (
	"testing"

	"github.com/epkgs/copier"
)

type Func struct {
	Foo func() string
}

func TestInvalidType(t *testing.T) {
	t.Parallel()

	input := map[string]any{
		"vstring": 42,
	}

	var result Basic
	err := copier.Copy(&result, input)
	if err == nil {
		t.Fatal("error should exist")
	}

	if err.Error() !=
		"'Vstring' expected type 'string', got unconvertible type 'int', value: '42'" {
		t.Errorf("got unexpected error: %s", err)
	}

	inputNegIntUint := map[string]any{
		"vuint": -42,
	}

	err = copier.Copy(&result, inputNegIntUint)
	if err == nil {
		t.Fatal("error should exist")
	}

	// Check the second error
	errs2, ok := err.(interface{ Unwrap() []error })
	if !ok {
		t.Fatalf("error should be kind of Error, instead: %#v", err)
	}
	unwrapedErrs2 := errs2.Unwrap()
	if unwrapedErrs2[0].Error() != "cannot parse 'Vuint', -42 overflows uint" {
		t.Errorf("got unexpected error: %s", err)
	}

	// Test valid negative int (should not error)
	inputNegIntInt := map[string]any{
		"vint": -42,
	}

	err = copier.Copy(&result, inputNegIntInt)
	if err != nil {
		t.Errorf("error should not exist for valid negative int: %s", err)
	}
}

func TestInvalidUint(t *testing.T) {
	t.Parallel()

	// 负整数转换为 uint 应该失败
	input := map[string]any{
		"vuint": -42,
	}

	type Basic struct {
		Vuint uint
	}

	var result Basic
	err := copier.Copy(&result, input)
	if err == nil {
		t.Fatal("error should exist")
	}
	errs, ok := err.(interface{ Unwrap() []error })
	if !ok {
		t.Fatalf("error should be kind of Error, instead: %#v", err)
	}

	// 检查错误信息
	if errs.Unwrap()[0].Error() != "cannot parse 'Vuint', -42 overflows uint" {
		t.Errorf("got unexpected error: %s", err)
	}
}
