package copier_test

import (
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/epkgs/copier"
)

type Tagged struct {
	Extra string `json:"bar,what,what"`
	Value string `json:"foo"`
}

type StructWithOmitEmpty struct {
	VisibleStringField string         `json:"visible-string"`
	OmitStringField    string         `json:"omittable-string,omitempty"`
	VisibleIntField    int            `json:"visible-int"`
	OmitIntField       int            `json:"omittable-int,omitempty"`
	VisibleFloatField  float64        `json:"visible-float"`
	OmitFloatField     float64        `json:"omittable-float,omitempty"`
	VisibleSliceField  []any          `json:"visible-slice"`
	OmitSliceField     []any          `json:"omittable-slice,omitempty"`
	VisibleMapField    map[string]any `json:"visible-map"`
	OmitMapField       map[string]any `json:"omittable-map,omitempty"`
	NestedField        *Nested        `json:"visible-nested"`
	OmitNestedField    *Nested        `json:"omittable-nested,omitempty"`
}

func TestTagged(t *testing.T) {
	t.Parallel()

	input := map[string]any{
		"foo": "bar",
		"bar": "value",
	}

	var result Tagged
	err := copier.Copy(&result, input)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	if result.Value != "bar" {
		t.Errorf("value should be 'bar', got: %#v", result.Value)
	}

	if result.Extra != "value" {
		t.Errorf("extra should be 'value', got: %#v", result.Extra)
	}
}

func TestWeakDecode(t *testing.T) {
	t.Parallel()

	input := map[string]any{
		"foo": "4",
		"bar": "value",
	}

	var result struct {
		Foo int
		Bar string
	}

	if err := copier.Copy(&result, input, copier.WithWeaklyTypedInput(true)); err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.Foo != 4 {
		t.Fatalf("bad: %#v", result)
	}
	if result.Bar != "value" {
		t.Fatalf("bad: %#v", result)
	}
}

func TestWeakDecodeMetadata(t *testing.T) {
	t.Parallel()

	input := map[string]any{
		"foo":        "4",
		"bar":        "value",
		"unused":     "value",
		"unexported": "value",
	}

	var md copier.Metadata
	var result struct {
		Foo        int
		Bar        string
		unexported string
	}

	err := copier.Copy(
		&result,
		input,
		copier.WithWeaklyTypedInput(true),
		copier.WithMetadata(&md),
	)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.Foo != 4 {
		t.Fatalf("bad: %#v", result)
	}
	if result.Bar != "value" {
		t.Fatalf("bad: %#v", result)
	}

	expectedKeys := []string{"Bar", "Foo"}
	sort.Strings(md.Keys)
	if !reflect.DeepEqual(md.Keys, expectedKeys) {
		t.Fatalf("bad keys: %#v", md.Keys)
	}

	expectedUnused := []string{"unexported", "unused"}
	sort.Strings(md.Unused)
	if !reflect.DeepEqual(md.Unused, expectedUnused) {
		t.Fatalf("bad unused: %#v", md.Unused)
	}
}

func TestDecode_IncludeIgnoreFields(t *testing.T) {
	type Input struct {
		UntaggedNumber int
		TaggedNumber   int    `json:"tagged_number"`
		UntaggedString string `json:"-"`
		TaggedString   string `json:"tagged_string"`
	}
	input := &Input{
		UntaggedNumber: 31,
		TaggedNumber:   42,
		UntaggedString: "hidden",
		TaggedString:   "visible",
	}

	actual := make(map[string]any)
	err := copier.Copy(&actual, input, copier.WithIncludeIgnored(Input{}, []string{"UntaggedString"}))
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	expected := map[string]any{
		"tagged_number":  42,
		"tagged_string":  "visible",
		"untaggedNumber": 31,
		"untaggedString": "hidden",
	}

	if !reflect.DeepEqual(expected, actual) {
		t.Fatalf("Decode() expected: %#v\ngot: %#v", expected, actual)
	}
}

func TestDecode_StructTaggedWithOmitempty_OmitEmptyValues(t *testing.T) {
	t.Parallel()

	input := &StructWithOmitEmpty{}

	var emptySlice []any
	var emptyMap map[string]any
	var emptyNested *Nested
	expected := &map[string]any{
		"visible-string": "",
		"visible-int":    0,
		"visible-float":  0.0,
		"visible-slice":  emptySlice,
		"visible-map":    emptyMap,
		"visible-nested": emptyNested,
	}

	actual := &map[string]any{}
	copier.Copy(actual, input)

	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("Decode() expected: %#v, got: %#v", expected, actual)
	}
}

func TestDecode_StructTaggedWithOmitempty_KeepNonEmptyValues(t *testing.T) {
	t.Parallel()

	input := &StructWithOmitEmpty{
		VisibleStringField: "",
		OmitStringField:    "string",
		VisibleIntField:    0,
		OmitIntField:       1,
		VisibleFloatField:  0.0,
		OmitFloatField:     1.0,
		VisibleSliceField:  nil,
		OmitSliceField:     []any{1},
		VisibleMapField:    nil,
		OmitMapField:       map[string]any{"k": "v"},
		NestedField:        nil,
		OmitNestedField:    &Nested{},
	}

	var emptySlice []any
	var emptyMap map[string]any
	var emptyNested *Nested
	expected := &map[string]any{
		"visible-string":   "",
		"omittable-string": "string",
		"visible-int":      0,
		"omittable-int":    1,
		"visible-float":    0.0,
		"omittable-float":  1.0,
		"visible-slice":    emptySlice,
		"omittable-slice":  []any{1},
		"visible-map":      emptyMap,
		"omittable-map":    map[string]any{"k": "v"},
		"visible-nested":   emptyNested,
		"omittable-nested": &Nested{},
	}

	actual := &map[string]any{}
	copier.Copy(actual, input)

	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("expected: %#v, got: %#v", expected, actual)
	}
}

func TestDeepCopy(t *testing.T) {
	// Test struct with nested struct pointers and slices for shallow copy testing
	type Address struct {
		City    string
		ZipCode string
	}

	type User struct {
		Name    string
		Age     int
		Address *Address // Use pointer for proper shallow copy testing
		Hobbies []string
		Friends map[string]int
	}

	// Helper function to create fresh source data
	createSrc := func() User {
		return User{
			Name: "John",
			Age:  30,
			Address: &Address{
				City:    "New York",
				ZipCode: "10001",
			},
			Hobbies: []string{"reading", "gaming"},
			Friends: map[string]int{
				"Alice": 28,
				"Bob":   32,
			},
		}
	}

	// Test case 1: Shallow copy (DeepCopy=false)
	t.Run("ShallowCopy", func(t *testing.T) {
		src := createSrc()
		var dst User
		err := copier.Copy(&dst, src, copier.WithDeepCopy(false))
		if err != nil {
			t.Fatal(err)
		}

		// Top-level fields should be copied
		if dst.Name != src.Name {
			t.Errorf("Expected dst.Name to be %s, got %s", src.Name, dst.Name)
		}
		if dst.Age != src.Age {
			t.Errorf("Expected dst.Age to be %d, got %d", src.Age, dst.Age)
		}

		// Nested struct pointer should be copied by reference (shallow copy)
		src.Address.City = "Los Angeles"
		if dst.Address.City != "Los Angeles" {
			t.Error("Expected shallow copy of Address pointer (same reference)")
		}

		// Slice should be copied by reference (shallow copy)
		src.Hobbies[0] = "coding"
		if dst.Hobbies[0] != "coding" {
			t.Error("Expected shallow copy of Hobbies (same reference)")
		}

		// Map should be copied by reference (shallow copy)
		src.Friends["Alice"] = 29
		if dst.Friends["Alice"] != 29 {
			t.Error("Expected shallow copy of Friends (same reference)")
		}
	})

	// Test case 2: Deep copy (DeepCopy=true)
	t.Run("DeepCopy", func(t *testing.T) {
		src := createSrc()
		var dst User
		err := copier.Copy(&dst, src, copier.WithDeepCopy(true))
		if err != nil {
			t.Fatal(err)
		}

		// Top-level fields should be copied
		if dst.Name != src.Name {
			t.Errorf("Expected dst.Name to be %s, got %s", src.Name, dst.Name)
		}
		if dst.Age != src.Age {
			t.Errorf("Expected dst.Age to be %d, got %d", src.Age, dst.Age)
		}

		// Nested struct pointer should be deeply copied (different reference)
		originalCity := dst.Address.City
		src.Address.City = "Chicago"
		if dst.Address.City != originalCity {
			t.Error("Expected deep copy of Address pointer (different reference)")
		}

		// Slice should be deeply copied (different reference)
		originalHobby := dst.Hobbies[0]
		src.Hobbies[0] = "painting"
		if dst.Hobbies[0] != originalHobby {
			t.Error("Expected deep copy of Hobbies (different reference)")
		}

		// Map should be deeply copied (different reference)
		originalAliceAge := dst.Friends["Alice"]
		src.Friends["Alice"] = 30
		if dst.Friends["Alice"] != originalAliceAge {
			t.Error("Expected deep copy of Friends (different reference)")
		}
	})

	// Test case 3: Default behavior (now shallow copy by default)
	t.Run("DefaultBehavior", func(t *testing.T) {
		src := createSrc()
		var dst User
		err := copier.Copy(&dst, src)
		if err != nil {
			t.Fatal(err)
		}

		// Top-level fields should be copied
		if dst.Name != src.Name {
			t.Errorf("Expected dst.Name to be %s, got %s", src.Name, dst.Name)
		}

		// Nested struct pointer should be shallow copied by default
		src.Address.City = "Houston"
		if dst.Address.City != "Houston" {
			t.Error("Default behavior should be shallow copy for nested struct pointers")
		}

		// Slice should be shallow copied by default
		src.Hobbies[0] = "swimming"
		if dst.Hobbies[0] != "swimming" {
			t.Error("Default behavior should be shallow copy for slices")
		}

		// Map should be shallow copied by default
		src.Friends["Alice"] = 31
		if dst.Friends["Alice"] != 31 {
			t.Error("Default behavior should be shallow copy for maps")
		}
	})
}

func TestShallowCopySpecifically(t *testing.T) {
	// Test struct with multiple levels of nesting for shallow copy
	type Inner struct {
		Value int
	}

	type Middle struct {
		Inner   *Inner
		Numbers []int
		Data    map[string]string
	}

	type Outer struct {
		Middle *Middle
		List   []string
	}

	// Create source data
	src := Outer{
		Middle: &Middle{
			Inner: &Inner{
				Value: 42,
			},
			Numbers: []int{1, 2, 3},
			Data:    map[string]string{"key": "value"},
		},
		List: []string{"a", "b", "c"},
	}

	// Perform shallow copy
	var dst Outer
	err := copier.Copy(&dst, src)
	if err != nil {
		t.Fatalf("Copy failed: %v", err)
	}

	// Explicitly check that pointers point to the same objects (memory addresses)
	// Note: We can't directly compare &src != &dst because they're different types
	// so we'll skip that check and focus on nested references

	// Check if Middle pointers point to the same object
	if src.Middle != dst.Middle {
		t.Error("Expected src.Middle and dst.Middle to point to the same object")
	}

	// Check if Inner pointers point to the same object
	if src.Middle.Inner != dst.Middle.Inner {
		t.Error("Expected src.Middle.Inner and dst.Middle.Inner to point to the same object")
	}

	// Check if slice pointers point to the same underlying array
	if &src.Middle.Numbers[0] != &dst.Middle.Numbers[0] {
		t.Error("Expected src.Middle.Numbers and dst.Middle.Numbers to share the same underlying array")
	}

	// Check if list pointers point to the same underlying array
	if &src.List[0] != &dst.List[0] {
		t.Error("Expected src.List and dst.List to share the same underlying array")
	}

	// For maps, we can't directly compare them with !=, but we can check
	// if they share the same reference by modifying one and checking if the other changes
	// (which we do later in the test)

	// Verify all nested structures share the same references by modification
	// Modify source and check if destination changes
	src.Middle.Inner.Value = 100
	if dst.Middle.Inner.Value != 100 {
		t.Error("Expected shallow copy: modifying src.Middle.Inner.Value should affect dst")
	}

	src.Middle.Numbers[0] = 999
	if dst.Middle.Numbers[0] != 999 {
		t.Error("Expected shallow copy: modifying src.Middle.Numbers[0] should affect dst")
	}

	src.Middle.Data["key"] = "modified"
	if dst.Middle.Data["key"] != "modified" {
		t.Error("Expected shallow copy: modifying src.Middle.Data should affect dst")
	}

	src.List[0] = "x"
	if dst.List[0] != "x" {
		t.Error("Expected shallow copy: modifying src.List[0] should affect dst")
	}
}

// Basic type conversion (string to int)
func TestBaseTypeConversion(t *testing.T) {
	type Input struct {
		Value string
	}

	type Output struct {
		Value int
	}

	input := Input{Value: "42"}
	var output Output

	// Register custom type converter for string to int
	err := copier.Copy(&output, input, copier.WithTypeConverter(func(src string) (dst int, err error) {
		return 100, nil // Always return 100, regardless of input
	}))

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	// Check if the custom converter was used
	if output.Value != 100 {
		t.Errorf("Expected output.Value to be 100 (from custom converter), got %d", output.Value)
	}
}

func TestCustomTypeConversion(t *testing.T) {
	type SourceStruct struct {
		Name string
		Age  int
	}

	type TargetStruct struct {
		FullName string
		YearsOld int
	}

	input := SourceStruct{Name: "John", Age: 30}
	var output TargetStruct

	// Register custom type converter for SourceStruct to TargetStruct
	err := copier.Copy(&output, input, copier.WithTypeConverter(func(src SourceStruct) (dst TargetStruct, err error) {
		return TargetStruct{
			FullName: "Mr. " + src.Name,
			YearsOld: src.Age,
		}, nil
	}))

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	// Check if the custom converter was used
	if output.FullName != "Mr. John" {
		t.Errorf("Expected output.FullName to be 'Mr. John', got '%s'", output.FullName)
	}
	if output.YearsOld != 30 {
		t.Errorf("Expected output.YearsOld to be 30, got %d", output.YearsOld)
	}
}

func TestTypeConverterErrorHandling(t *testing.T) {
	type Input struct {
		Value string
	}

	type Output struct {
		Value int
	}

	input := Input{Value: "invalid"}
	var output Output

	// Register custom type converter that returns an error
	err := copier.Copy(&output, input, copier.WithTypeConverter(func(src string) (dst int, err error) {
		return 0, fmt.Errorf("conversion error")
	}))

	// Check if the error was propagated correctly
	if err == nil {
		t.Error("Expected an error, got nil")
	} else if err.Error() != "conversion error" {
		t.Errorf("Expected error message 'conversion error', got '%s'", err.Error())
	}
}

func TestMultipleTypeConverters(t *testing.T) {
	type Input struct {
		Value1 string
		Value2 int
	}

	type Output struct {
		Value1 int
		Value2 string
	}

	input := Input{Value1: "42", Value2: 100}
	var output Output

	// Register multiple custom type converters
	err := copier.Copy(&output, input,
		copier.WithTypeConverter(func(src string) (dst int, err error) {
			return 50, nil // Always return 50 for string to int
		}),
		copier.WithTypeConverter(func(src int) (dst string, err error) {
			return "converted", nil // Always return "converted" for int to string
		}),
	)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	// Check if the custom converters were used
	if output.Value1 != 50 {
		t.Errorf("Expected output.Value1 to be 50, got %d", output.Value1)
	}
	if output.Value2 != "converted" {
		t.Errorf("Expected output.Value2 to be 'converted', got '%s'", output.Value2)
	}
}
