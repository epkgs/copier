package copier_test

import (
	"testing"

	"github.com/epkgs/copier"
)

// 定义测试用的结构体

type BenchmarkUser struct {
	Name    string
	Age     int
	Email   string
	Address *BenchmarkAddress
	Hobbies []string
	Friends map[string]int
}

type BenchmarkAddress struct {
	City    string
	ZipCode string
	Street  string
}

// BenchmarkStructToMap 测试struct到map的转换性能
func BenchmarkStructToMap(b *testing.B) {
	// 创建测试数据
	user := BenchmarkUser{
		Name:  "John Doe",
		Age:   30,
		Email: "john@example.com",
		Address: &BenchmarkAddress{
			City:    "New York",
			ZipCode: "10001",
			Street:  "123 Main St",
		},
		Hobbies: []string{"reading", "gaming", "sports"},
		Friends: map[string]int{
			"Alice": 28,
			"Bob":   32,
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var result map[string]any
		copier.Copy(&result, user)
	}
}

// BenchmarkMapToStruct 测试map到struct的转换性能
func BenchmarkMapToStruct(b *testing.B) {
	// 创建测试数据
	userMap := map[string]any{
		"name":  "John Doe",
		"age":   30,
		"email": "john@example.com",
		"address": map[string]any{
			"city":    "New York",
			"zipCode": "10001",
			"street":  "123 Main St",
		},
		"hobbies": []string{"reading", "gaming", "sports"},
		"friends": map[string]int{
			"Alice": 28,
			"Bob":   32,
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var result BenchmarkUser
		copier.Copy(&result, userMap)
	}
}

// BenchmarkStructToStruct 测试struct到struct的转换性能
func BenchmarkStructToStruct(b *testing.B) {
	// 创建测试数据
	user := BenchmarkUser{
		Name:  "John Doe",
		Age:   30,
		Email: "john@example.com",
		Address: &BenchmarkAddress{
			City:    "New York",
			ZipCode: "10001",
			Street:  "123 Main St",
		},
		Hobbies: []string{"reading", "gaming", "sports"},
		Friends: map[string]int{
			"Alice": 28,
			"Bob":   32,
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var result BenchmarkUser
		copier.Copy(&result, user)
	}
}

// BenchmarkMapToMap 测试map到map的转换性能
func BenchmarkMapToMap(b *testing.B) {
	// 创建测试数据
	userMap := map[string]any{
		"name":  "John Doe",
		"age":   30,
		"email": "john@example.com",
		"address": map[string]any{
			"city":    "New York",
			"zipCode": "10001",
			"street":  "123 Main St",
		},
		"hobbies": []string{"reading", "gaming", "sports"},
		"friends": map[string]int{
			"Alice": 28,
			"Bob":   32,
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var result map[string]any
		copier.Copy(&result, userMap)
	}
}
