package copier

import (
	"fmt"
	"sort"
	"strings"
)

func ExampleCopy() {
	type Person struct {
		Name   string
		Age    int
		Emails []string
		Extra  map[string]string
	}

	// 这个输入可以来自任何地方，但通常来自像解码JSON这样的操作，
	// 此时我们最初不太确定结构体的具体内容。
	input := map[string]any{
		"name":   "Edwin",
		"age":    91,
		"emails": []string{"one", "two", "three"},
		"extra": map[string]string{
			"twitter": "mitchellh",
		},
	}

	var result Person
	err := Copy(&result, input)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%#v", result)
	// Output:
	// copier.Person{Name:"Edwin", Age:91, Emails:[]string{"one", "two", "three"}, Extra:map[string]string{"twitter":"mitchellh"}}
}

func ExampleCopy_errors() {
	type Person struct {
		Name   string
		Age    int
		Emails []string
		Extra  map[string]string
	}

	// 这个输入可以来自任何地方，但通常来自像解码JSON这样的操作，
	// 此时我们最初不太确定结构体的具体内容。
	input := map[string]any{
		"name":   123,
		"age":    "bad value",
		"emails": []int{1, 2, 3},
	}

	var result Person
	err := Copy(&result, input)
	if err == nil {
		panic("should have an error")
	}

	// 对错误进行排序后输出，确保测试稳定
	errStr := err.Error()
	lines := strings.Split(errStr, "\n")
	// 对错误行进行排序
	sort.Strings(lines)
	for _, line := range lines {
		fmt.Println(line)
	}
	// Output:
	// 'Age' expected type 'int', got unconvertible type 'string', value: 'bad value'
	// 'Emails[0]' expected type 'string', got unconvertible type 'int', value: '1'
	// 'Emails[1]' expected type 'string', got unconvertible type 'int', value: '2'
	// 'Emails[2]' expected type 'string', got unconvertible type 'int', value: '3'
	// 'Name' expected type 'string', got unconvertible type 'int', value: '123'
}

func ExampleCopy_metadata() {
	type Person struct {
		Name string
		Age  int
	}

	// 这个输入可以来自任何地方，但通常来自像解码JSON这样的操作，
	// 此时我们最初不太确定结构体的具体内容。
	input := map[string]any{
		"name":  "Edwin",
		"age":   91,
		"email": "foo@bar.com",
	}

	// 对于元数据，我们创建一个更高级的DecoderConfig，以便能够
	// 更精细地配置所使用的解码器。在这种情况下，我们只是告诉解码器我们想要跟踪元数据。
	var md Metadata
	var result Person
	if err := Copy(&result, input, WithMetadata(&md)); err != nil {
		panic(err)
	}

	fmt.Printf("Unused keys: %#v", md.Unused)
	// Output:
	// Unused keys: []string{"email"}
}

func ExampleCopy_weaklyTypedInput() {
	type Person struct {
		Name   string
		Age    int
		Emails []string
	}

	// 这个输入可以来自任何地方，但通常来自像解码JSON这样的操作，
	// 这些JSON由弱类型语言（如PHP）生成。
	input := map[string]any{
		"name":   123,              // number => string
		"age":    "42",             // string => number
		"emails": map[string]any{}, // empty map => empty array
	}

	var result Person
	err := Copy(&result, input, WithWeaklyTypedInput(true))
	if err != nil {
		panic(err)
	}

	fmt.Printf("%#v", result)
	// Output: copier.Person{Name:"123", Age:42, Emails:[]string{}}
}

func ExampleCopy_tags() {
	type Person struct {
		Name string `json:"person_name"`
		Age  int    `json:"person_age"`
	}

	input := map[string]any{
		"person_name": "Edwin",
		"person_age":  91,
	}

	var result Person
	err := Copy(&result, input)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%#v", result)
	// Output:
	// copier.Person{Name:"Edwin", Age:91}
}

func ExampleCopy_embeddedStruct() {
	// 使用squash标签允许合并多个嵌入的结构体。
	// 这通过创建多个类型的复合结构体并解码到其中来演示。
	// 在这种情况下，一个人可以同时携带Family和Location信息，以及自己的FirstName。
	type Family struct {
		LastName string
	}
	type Location struct {
		City string
	}
	type Person struct {
		Family
		Location
		FirstName string
	}

	input := map[string]any{
		"firstName": "Edwin",
		"lastName":  "Hashimoto",
		"city":      "San Francisco",
	}

	var result Person
	err := Copy(&result, input)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s %s, %s", result.FirstName, result.LastName, result.City)
	// Output:
	// Edwin Hashimoto, San Francisco
}

// func ExampleCopy_remainingData() {
// 	type Person struct {
// 		Name  string
// 		Age   int
// 		Other map[string]any
// 	}

// 	input := map[string]any{
// 		"name":  "Edwin",
// 		"age":   91,
// 		"email": "mitchell@example.com",
// 	}

// 	var result Person
// 	err := Copy(&result, input)
// 	if err != nil {
// 		panic(err)
// 	}

// 	fmt.Printf("%#v", result)
// 	// Output:
// 	// Person{Name:"Edwin", Age:91, Other:map[string]interface {}{"email":"mitchell@example.com"}}
// }

func ExampleCopy_omitempty() {
	// 添加omitempty注解以避免为空值生成映射键
	type Family struct {
		LastName string
	}
	type Location struct {
		City string
	}
	type Person struct {
		*Family   `json:",omitempty"`
		*Location `json:",omitempty"`
		Age       int
		FirstName string
	}

	result := &map[string]any{}
	input := Person{FirstName: "Somebody"}
	err := Copy(&result, input)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%+v", result)
	// Output:
	// &map[age:0 firstName:Somebody]
}
