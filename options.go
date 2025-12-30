package copier

import (
	"fmt"
	"reflect"
)

var (
	defaultFieldNameConverter FieldNameConverter = toLowerCamel
)

type FieldNameConverter func(fieldName string) string

type typeConverter func(src any) (dst any, err error)

type typePair struct {
	DstType reflect.Type
	SrcType reflect.Type
}

// options 是用于创建新解码器的配置结构，允许自定义解码过程的各个方面。
type options struct {
	// 如果 WeaklyTypedInput 为 true，解码器将执行以下"弱"转换：
	//
	//   - bool 转 string (true = "1", false = "0")
	//   - 数字转 string (十进制)
	//   - bool 转 int/uint (true = 1, false = 0)
	//   - string 转 int/uint (基数由前缀暗示)
	//   - int 转 bool (值 != 0 时为 true)
	//   - string 转 bool (接受: 1, t, T, TRUE, true, True, 0, f, F, FALSE, false, False。其他值均为错误)
	//   - 空数组 = 空映射，反之亦然
	//   - 负数转溢出的 uint 值 (十进制)
	//   - 映射切片合并为单个映射
	//   - 单个值根据需要转换为切片。每个元素都进行弱解码。 例如: "4" 可以变为 []int{4} (如果目标类型是 int 切片)
	//
	WeaklyTypedInput bool

	// TagName 是对象读取字段名称时使用的标签名称。默认为 "json"
	TagName string

	// IncludeIgnored 包含被 '-' 标记忽略的结构体字段
	IncludeIgnored map[reflect.Type]map[string]bool

	// FieldNameConverter 是用于将结构体字段名称转换为映射键的函数。
	// 默认值为 `Lower Camel` (小驼峰命名)。
	FieldNameConverters map[reflect.Type]FieldNameConverter

	TypeConverters map[typePair]typeConverter

	// Metadata 是包含解码过程相关额外元数据的结构体。
	// 如果为 nil，则不会跟踪任何元数据。
	Metadata *Metadata

	// DeepCopy 如果为 true，将进行深层拷贝，否则仅拷贝第一层
	DeepCopy bool
}

func (o *options) addMetaKey(dstKey *metaKey) {
	// 如果未配置元数据，则提前返回
	if o.Metadata == nil {
		return
	}

	// 跳过空键
	if dstKey.IsEmpty() {
		return
	}

	// 将键追加到元数据键列表
	o.Metadata.Keys = append(o.Metadata.Keys, dstKey.String())
}

func (o *options) addMetaUnused(srcKey *metaKey) {
	if o.Metadata == nil {
		return
	}

	if srcKey.IsEmpty() {
		return
	}

	o.Metadata.Unused = append(o.Metadata.Unused, srcKey.String())
}

func (o *options) addMetaUnset(dstKey *metaKey) {
	if o.Metadata == nil {
		return
	}

	if dstKey.IsEmpty() {
		return
	}

	o.Metadata.Unset = append(o.Metadata.Unset, dstKey.String())
}

// Option 是配置解码器行为的函数类型
// 该类型的函数接收一个options指针，用于修改解码器的配置参数
// 使用Option模式可以灵活地配置解码器的各种行为，如弱类型输入、标签名称等
// 示例：Copy(dst, src, WithWeaklyTypedInput(true), WithTagName("xml"))
type Option func(*options)

// WithWeaklyTypedInput 设置是否启用弱类型输入转换
//   - bool 转 string (true = "1", false = "0")
//   - 数字转 string (十进制)
//   - bool 转 int/uint (true = 1, false = 0)
//   - string 转 int/uint (基数由前缀暗示)
//   - int 转 bool (值 != 0 时为 true)
//   - string 转 bool (接受: 1, t, T, TRUE, true, True, 0, f, F, FALSE, false, False。其他值均为错误)
//   - 空数组 = 空映射，反之亦然
//   - 负数转溢出的 uint 值 (十进制)
//   - 映射切片合并为单个映射
//   - 单个值根据需要转换为切片。每个元素都进行弱解码。 例如: "4" 可以变为 []int{4} (如果目标类型是 int 切片)
//
// 参数:
//
//	weakly: 是否启用弱类型输入转换，true启用，false禁用
//
// 返回:
//
//	Option: 配置选项函数
func WithWeaklyTypedInput(weakly bool) Option {
	return func(c *options) {
		c.WeaklyTypedInput = weakly
	}
}

// WithTagName 设置结构体字段读取的标签名称
// 解码器将使用指定的标签名称来匹配结构体字段和源数据中的键
// 参数:
//
//	tagName: 要使用的标签名称，如 "json"、"xml" 等
//
// 返回:
//
//	Option: 配置选项函数
func WithTagName(tagName string) Option {
	return func(c *options) {
		c.TagName = tagName
	}
}

// WithIncludeIgnored 设置是否包含被忽略的字段
// 默认情况下，使用 "-" 标记的字段会被忽略，启用此选项后会包含这些字段
// 参数:
//
//	include: 是否包含被忽略的字段，true包含，false忽略
//
// 返回:
//
//	Option: 配置选项函数
func WithIncludeIgnored(structObj any, fieldNames []string) Option {
	return func(c *options) {
		if c.IncludeIgnored == nil {
			c.IncludeIgnored = make(map[reflect.Type]map[string]bool)
		}

		typ := reflect.TypeOf(structObj)

		m := make(map[string]bool)
		for _, name := range fieldNames {
			m[name] = true
		}
		c.IncludeIgnored[typ] = m
	}
}

// WithFieldNameConverter 设置结构体字段名称转换器
// 该函数用于将结构体字段名称转换为源数据中的键名称，默认使用小驼峰命名转换
// 参数:
//
//	converter: 字段名称转换函数，接收结构体字段名称，返回源数据中的键名称
//
// 返回:
//
//	Option: 配置选项函数
func WithFieldNameConverter(structObj any, converter func(fieldName string) string) Option {
	return func(c *options) {
		if c.FieldNameConverters == nil {
			c.FieldNameConverters = make(map[reflect.Type]FieldNameConverter)
		}
		typ := reflect.Indirect(reflect.ValueOf(structObj)).Type()
		c.FieldNameConverters[typ] = converter
	}
}

// WithTypeConverter 设置类型转换器
// 该函数用于注册自定义的类型转换器，用于在解码过程中转换特定类型的字段
// 参数:
//
//	fn: 类型转换函数，接收源类型值，返回目标类型值和可能的错误
//
// 返回:
//
//	Option: 配置选项函数
func WithTypeConverter[Dst any, Src any](fn func(src Src) (dst Dst, err error)) Option {
	return func(c *options) {
		if c.TypeConverters == nil {
			c.TypeConverters = make(map[typePair]typeConverter)
		}
		dstType := reflect.TypeOf((*Dst)(nil)).Elem()
		srcType := reflect.TypeOf((*Src)(nil)).Elem()
		pair := typePair{
			DstType: dstType,
			SrcType: srcType,
		}
		c.TypeConverters[pair] = func(src any) (dst any, err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("type converter panicked: %v", r)
				}
			}()
			return fn(src.(Src))
		}
	}
}

// WithMetadata 设置解码过程的元数据记录器
// 使用此选项可以收集解码过程中的额外信息，如成功赋值的键、未使用的键等
// 参数:
//
//	metadata: 元数据结构体指针，用于存储解码过程的元数据
//
// 返回:
//
//	Option: 配置选项函数
func WithMetadata(metadata *Metadata) Option {
	return func(c *options) {
		c.Metadata = metadata
	}
}

// WithDeepCopy 设置是否进行深层拷贝
// 当启用时，解码器会递归拷贝所有嵌套结构体、切片和映射
// 否则仅拷贝第一层字段
// 参数:
//
//	deep: 是否进行深层拷贝，true进行深层拷贝，false仅拷贝第一层
//
// 返回:
//
//	Option: 配置选项函数
func WithDeepCopy(deep bool) Option {
	return func(c *options) {
		c.DeepCopy = deep
	}
}

// Metadata 包含解码过程的相关信息，这些信息通常难以直接获取。
type Metadata struct {
	// Keys 是成功赋值的目标对象结构键列表
	Keys []string

	// Unused 是在源对象中找到但由于目标对象中没有匹配字段而未解码的键列表
	Unused []string

	// Unset 是在目标对象中找到但由于输入中没有匹配值而未在解码过程中设置的字段名列表
	Unset []string
}

type metaKey struct {
	parent     *metaKey
	parentKind reflect.Kind
	key        string
	_fullKey   *string
}

func (k *metaKey) String() string {
	return k.fullKey()
}

func (k *metaKey) IsEmpty() bool {
	return k.key == ""
}

func (k *metaKey) subKey(parentKind reflect.Kind, fieldName string) *metaKey {
	return &metaKey{
		parent:     k,
		parentKind: parentKind,
		key:        fieldName,
	}
}

func (k metaKey) fullKey() string {
	if k._fullKey != nil {
		return *k._fullKey
	}

	if k.parent == nil || k.parentKind == 0 {
		k._fullKey = &k.key
		return k.key
	}

	parentKey := k.parent.fullKey()
	if parentKey == "" {
		return k.key
	}

	if k.key == "" {
		return parentKey
	}

	// 根据 parentKind 类型确定连接器
	switch k.parentKind {
	case reflect.Map, reflect.Array, reflect.Slice:
		fullKey := parentKey + "[" + k.key + "]"
		k._fullKey = &fullKey
		return fullKey
	default:
		fullKey := parentKey + "." + k.key
		k._fullKey = &fullKey
		return fullKey
	}
}
