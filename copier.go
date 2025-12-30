package copier

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

// defaultCopier 是默认的 copier 实例，使用标准配置
var defaultCopier *copier

// weakCopier 是支持弱类型输入的 copier 实例
var weakCopier *copier

// 用于保护 structFieldsCache 的读写锁
var structFieldsCacheMutex sync.RWMutex

// 结构体扁平化结果缓存
// 使用类型作为键，扁平化后的字段元数据映射作为值
var structFieldsCache = make(map[reflect.Type]map[string]*structFieldType)

func init() {
	defaultCopier = newCopier(options{
		TagName: "json",
	})
	weakCopier = newCopier(options{
		TagName:          "json",
		WeaklyTypedInput: true,
	})
}

// Copy 从源对象解码值并将其复制到目标对象
// 此函数使用反射机制，可以处理任意类型的对象之间的复制
// 参数:
//
//	dst: 接收复制值的对象指针，必须是可寻址的
//	src: 提供源值的对象，可以是任意类型
//	opts: 可选的配置选项函数列表，用于自定义解码行为
//
// 返回:
//
//	error: 如果解码过程中发生错误，则返回错误对象
func Copy(dst any, src any, opts ...Option) error {
	return defaultCopier.Copy(dst, src, opts...)
}

type copier struct {
	opt *options
}

func newCopier(c options) *copier {
	return &copier{
		opt: &c,
	}
}

func (a *copier) withOptions(opts ...Option) *copier {
	opt := *a.opt // copy options

	for _, fn := range opts {
		fn(&opt)
	}

	// Create a new copier instance with the updated options
	return newCopier(opt)
}

// Copy 从源对象解码值并将其复制到目标对象。
// 目标对象必须是可寻址的值的指针。
// 如果目标不是指针或不可寻址，或者复制过程中发生任何错误，则返回错误。
func (a *copier) Copy(dst, src any, opts ...Option) error {
	// 检查目标是否为指针
	dstVal := reflect.ValueOf(dst)
	if dstVal.Kind() != reflect.Ptr {
		return errors.New("dst must be a pointer")
	}

	// 获取指针指向的元素
	dstVal = dstVal.Elem()
	if !dstVal.CanAddr() {
		return errors.New("dst must be addressable (a pointer)")
	}

	// 如果提供了自定义配置，则应用它们
	as := a
	if len(opts) > 0 {
		as = as.withOptions(opts...)
	}

	srcVal := reflect.ValueOf(src)

	// 执行复制操作
	err := as.copy(&copyObj{Val: dstVal, Key: &metaKey{}}, &copyObj{Val: srcVal, Key: &metaKey{}})
	if len(opts) > 0 {
		as = nil // 手动清空 copier 实例，避免内存泄漏
	}
	return err
}

// copy 将未知数据类型解码到特定的反射值中。
func (a *copier) copy(dst *copyObj, src *copyObj) error {

	// 处理类型化的nil值
	if src.Val.IsValid() {
		// 检查输入是否为类型化的nil。类型化的nil不会
		// 匹配下面的 "source == nil" 检查，因此我们在这里处理它们。
		if src.Val.Kind() == reflect.Ptr && src.Val.IsNil() {
			src.Val = reflect.Value{}
		}
	}

	// 处理无效的源值
	if !src.Val.IsValid() {
		return nil
	}

	if src.Val.Kind() == reflect.Interface {
		src.Val = src.Val.Elem()
	}

	if converter, exist := a.getTypeConverter(dst, src); exist {
		res, err := converter(src.Val.Interface())
		if err != nil {
			return err
		}
		dst.Val.Set(reflect.ValueOf(res))
		return nil
	}

	// 根据目标类型进行处理
	var err error
	dstKind := dst.Val.Kind()
	addMetaKey := true

	defer func() {
		// 如果我们正在跟踪元数据且赋值成功，则将键标记为已使用
		if addMetaKey && err == nil {
			a.opt.addMetaKey(dst.Key)
		}
	}()

	switch dstKind {
	case reflect.Bool:
		err = a.copyBool(dst, src)
	case reflect.Interface:
		err = a.copyInterface(dst, src)
	case reflect.String:
		err = a.copyString(dst, src)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		err = a.copyInt(dst, src)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		err = a.copyUint(dst, src)
	case reflect.Float32, reflect.Float64:
		err = a.copyFloat(dst, src)
	case reflect.Struct:
		err = a.copyStruct(dst, src)
	case reflect.Map:
		err = a.copyMap(dst, src)
	case reflect.Ptr:
		addMetaKey, err = a.copyPtr(dst, src)
	case reflect.Slice:
		err = a.copySlice(dst, src)
	case reflect.Array:
		err = a.copyArray(dst, src)
	case reflect.Func:
		err = a.copyFunc(dst, src)
	default:
		// 不支持的类型
		err = fmt.Errorf("%s: unsupported type: %s", dst.Key.String(), dstKind)
	}

	return err
}

// copyInterface 解码基本类型（bool、int、string等）并将值设置为该类型的数据。
func (a *copier) copyInterface(dst *copyObj, src *copyObj) error {
	// 处理 dst.Val 是有效指针指向有效元素的情况
	if dst.Val.IsValid() && dst.Val.Elem().IsValid() {
		elem := dst.Val.Elem()

		// 如果我们无法获取此元素的地址，则它不可写。
		// 相反，我们创建值的副本（它是指针，因此可写），解码到其中，然后替换整个值。
		copied := false
		if !elem.CanAddr() {
			copied = true

			// 创建指向元素类型的新指针
			copy := reflect.New(elem.Type())

			// 将副本的元素设置为原始元素的值
			copy.Elem().Set(elem)

			// 更新 elem 指向我们的副本，以便我们解码到其中
			elem = copy
		}

		// 解码值。如果有错误，立即返回。
		// 如果我们不是使用副本（这意味着我们直接解码），也立即返回。
		if err := a.copy(&copyObj{Val: elem, Key: dst.Key}, src); err != nil || !copied {
			return err
		}

		// 如果我们使用了副本，我们需要设置最终结果
		dst.Val.Set(elem.Elem())
		return nil
	}

	// 如果输入数据是指针，并且赋值类型是该指针的解引用类型，
	// 则间接引用它，以便我们可以赋值。
	// 示例：*string 到 string
	if src.Val.Kind() == reflect.Ptr && src.Type().Elem() == dst.Type() {
		src.Val = reflect.Indirect(src.Val)
	}

	// 通过使用目标类型的零值来处理无效的源值
	if !src.Val.IsValid() {
		src.Val = reflect.Zero(dst.Type())
	}

	// 检查我们是否可以将源值分配给目标
	srcType := src.Type()
	if !srcType.AssignableTo(dst.Type()) {
		return fmt.Errorf(
			"'%s' expected type '%s', got '%s'",
			dst.Key.String(), dst.Type(), srcType)
	}

	// 执行赋值
	dst.Val.Set(src.Val)
	return nil
}

// copyString 将值分配给字符串目标，根据需要执行类型转换。
func (a *copier) copyString(dst *copyObj, src *copyObj) error {
	// 获取源值，必要时解引用指针
	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()

	if isString(srcKind) {
		// 直接字符串赋值
		dst.Val.SetString(src.Val.String())
		return nil
	}

	if a.opt.WeaklyTypedInput {
		if isBool(srcKind) {
			// 将布尔值转换为字符串（true="1"，false="0"）
			if src.Val.Bool() {
				dst.Val.SetString("1")
			} else {
				dst.Val.SetString("0")
			}
			return nil
		}

		if isInt(srcKind) {
			// 将整数转换为字符串
			dst.Val.SetString(strconv.FormatInt(src.Val.Int(), 10))
			return nil
		}

		if isUint(srcKind) {
			// 将无符号整数转换为字符串
			dst.Val.SetString(strconv.FormatUint(src.Val.Uint(), 10))
			return nil
		}

		if isFloat(srcKind) {
			// 将浮点数转换为字符串
			dst.Val.SetString(strconv.FormatFloat(src.Val.Float(), 'f', -1, 64))
			return nil
		}

		if isArraySlice(srcKind) {
			// 处理切片和数组
			srcType := src.Type()
			elemKind := srcType.Elem().Kind()

			if elemKind == reflect.Uint8 {
				// 将字节切片/数组转换为字符串
				var uints []uint8
				if srcKind == reflect.Array {
					// 对于数组，将元素复制到切片
					uints = make([]uint8, src.Val.Len())
					for i := range uints {
						uints[i] = src.Val.Index(i).Interface().(uint8)
					}
				} else {
					// 对于切片，直接类型断言
					uints = src.Val.Interface().([]uint8)
				}
				dst.Val.SetString(string(uints))
				return nil
			}

		}
	}

	return fmt.Errorf(
		"'%s' expected type '%s', got unconvertible type '%s', value: '%v'",
		dst.Key.String(),
		dst.Type(),
		src.Type(),
		src.Val.Interface(),
	)
}

func (a *copier) copyInt(dst *copyObj, src *copyObj) error {
	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()
	srcType := src.Type()

	if isInt(srcKind) {
		dst.Val.SetInt(src.Val.Int())
		return nil
	}

	if isUint(srcKind) {
		dst.Val.SetInt(int64(src.Val.Uint()))
		return nil
	}

	if isFloat(srcKind) {
		dst.Val.SetInt(int64(src.Val.Float()))
		return nil
	}

	if a.opt.WeaklyTypedInput {
		if isBool(srcKind) {
			if src.Val.Bool() {
				dst.Val.SetInt(1)
			} else {
				dst.Val.SetInt(0)
			}
			return nil
		}

		if isString(srcKind) {
			str := src.Val.String()
			if str == "" {
				str = "0"
			}

			i, err := strconv.ParseInt(str, 0, dst.Type().Bits())
			if err == nil {
				dst.Val.SetInt(i)
			} else {
				return fmt.Errorf("cannot parse '%s' as int: %s", dst.Key.String(), err)
			}
			return nil
		}
	}

	if srcType.PkgPath() == "encoding/json" && srcType.Name() == "Number" {
		jn := src.Val.Interface().(json.Number)
		i, err := jn.Int64()
		if err != nil {
			return fmt.Errorf(
				"error parsing json.Number into %s: %s", dst.Key.String(), err)
		}
		dst.Val.SetInt(i)
		return nil
	}

	return fmt.Errorf(
		"'%s' expected type '%s', got unconvertible type '%s', value: '%v'",
		dst.Key.String(),
		dst.Type(),
		src.Type(),
		src.Val.Interface(),
	)
}

func (a *copier) copyUint(dst *copyObj, src *copyObj) error {
	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()
	srcType := src.Type()

	if isInt(srcKind) {
		i := src.Val.Int()
		if i < 0 && !a.opt.WeaklyTypedInput {
			return fmt.Errorf("cannot parse '%s', %d overflows uint",
				dst.Key.String(), i)
		}
		dst.Val.SetUint(uint64(i))
		return nil
	}

	if isUint(srcKind) {
		dst.Val.SetUint(src.Val.Uint())
		return nil
	}

	if isFloat(srcKind) {
		f := src.Val.Float()
		if f < 0 && !a.opt.WeaklyTypedInput {
			return fmt.Errorf("cannot parse '%s', %f overflows uint",
				dst.Key.String(), f)
		}
		dst.Val.SetUint(uint64(f))
		return nil
	}

	if a.opt.WeaklyTypedInput {
		if isBool(srcKind) {
			if src.Val.Bool() {
				dst.Val.SetUint(1)
			} else {
				dst.Val.SetUint(0)
			}
			return nil
		}

		if isString(srcKind) {
			str := src.Val.String()
			if str == "" {
				str = "0"
			}

			i, err := strconv.ParseUint(str, 0, dst.Type().Bits())
			if err == nil {
				dst.Val.SetUint(i)
			} else {
				return fmt.Errorf("cannot parse '%s' as uint: %s", dst.Key.String(), err)
			}
			return nil
		}
	}

	if isJsonNumber(srcType) {
		jn, ok := src.Val.Interface().(json.Number)
		if !ok {
			return fmt.Errorf("expected json.Number, got different type for '%s'", dst.Key.String())
		}
		i, err := strconv.ParseUint(string(jn), 0, 64)
		if err != nil {
			return fmt.Errorf(
				"error decoding json.Number into %s: %s", dst.Key.String(), err)
		}
		dst.Val.SetUint(i)
		return nil
	}

	return fmt.Errorf(
		"'%s' expected type '%s', got unconvertible type '%s', value: '%v'",
		dst.Key.String(),
		dst.Type(),
		src.Type(),
		src.Val.Interface(),
	)
}

func (a *copier) copyBool(dst *copyObj, src *copyObj) error {
	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()

	if isBool(srcKind) {
		dst.Val.SetBool(src.Val.Bool())
		return nil
	}

	if a.opt.WeaklyTypedInput {
		if isInt(srcKind) {
			dst.Val.SetBool(src.Val.Int() != 0)
			return nil
		}

		if isUint(srcKind) {
			dst.Val.SetBool(src.Val.Uint() != 0)
			return nil
		}

		if isFloat(srcKind) {
			dst.Val.SetBool(src.Val.Float() != 0)
			return nil
		}

		if isString(srcKind) {
			b, err := strconv.ParseBool(src.Val.String())
			if err == nil {
				dst.Val.SetBool(b)
			} else if src.Val.String() == "" {
				dst.Val.SetBool(false)
			} else {
				return fmt.Errorf("cannot parse '%s' as bool: %s", dst.Key.String(), err)
			}
			return nil
		}
	}

	return fmt.Errorf(
		"'%s' expected type '%s', got unconvertible type '%s', value: '%v'",
		dst.Key.String(),
		dst.Type(),
		src.Type(),
		src.Val.Interface(),
	)
}

func (a *copier) copyFloat(dst *copyObj, src *copyObj) error {
	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()
	srcType := src.Type()

	if isInt(srcKind) {
		dst.Val.SetFloat(float64(src.Val.Int()))
		return nil
	}

	if isUint(srcKind) {
		dst.Val.SetFloat(float64(src.Val.Uint()))
		return nil
	}

	if isFloat(srcKind) {
		f := src.Val.Float()
		if err := a.checkNaNAndInf(dst.Key, f); err != nil {
			if a.opt.WeaklyTypedInput {
				dst.Val.SetFloat(0)
			} else {
				return err
			}
		} else {
			dst.Val.SetFloat(f)
		}
		return nil
	}

	if a.opt.WeaklyTypedInput {
		if isBool(srcKind) {
			if src.Val.Bool() {
				dst.Val.SetFloat(1)
			} else {
				dst.Val.SetFloat(0)
			}
			return nil
		}

		if isString(srcKind) {
			str := src.Val.String()
			if str == "" {
				str = "0"
			}

			f, err := strconv.ParseFloat(str, dst.Type().Bits())
			if err != nil {
				return fmt.Errorf("cannot parse '%s' as float: %s", dst.Key.String(), err)
			}

			return a.setFloatValue(dst, f)
		}
	}

	if isJsonNumber(srcType) {
		// 我们需要获取接口来类型断言为 json.Number
		srcInterface := src.Val.Interface()
		jn, ok := srcInterface.(json.Number)
		if !ok {
			return fmt.Errorf("error decoding json.Number into %s: type assertion failed", dst.Key.String())
		}
		i, err := jn.Float64()
		if err != nil {
			return fmt.Errorf(
				"error decoding json.Number into %s: %s", dst.Key.String(), err)
		}
		return a.setFloatValue(dst, i)
	}

	return fmt.Errorf(
		"'%s' expected type '%s', got unconvertible type '%s', value: '%v'",
		dst.Key.String(),
		dst.Type(),
		src.Type(),
		src.Val.Interface(),
	)
}

// setFloatValue 在检查 NaN 和 Inf 后设置浮点值
func (a *copier) setFloatValue(dst *copyObj, f float64) error {
	if err := a.checkNaNAndInf(dst.Key, f); err != nil {
		return err
	}
	dst.Val.SetFloat(f)
	return nil
}

// checkNaNAndInf 检查浮点值是否为 NaN 或 Infinity，如果需要则返回相应错误
func (a *copier) checkNaNAndInf(dstKey *metaKey, f float64) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("error decoding '%s': NaN or Inf values are not allowed", dstKey.String())
	}
	return nil
}

func (a *copier) copyMap(dst *copyObj, src *copyObj) error {
	src.Val = reflect.Indirect(src.Val)

	// 显式处理 nil 情况
	if !src.Val.IsValid() {
		return fmt.Errorf("'%s' expected a map, got nil", dst.Key.String())
	}

	srcKind := src.Val.Kind()

	// 对于非映射类型，总是执行正常的转换逻辑（包括数组/切片到映射的转换）
	if !isMap(srcKind) {
		if isStruct(srcKind) {
			return a.copyMapFromStruct(dst, src)
		}
		if a.opt.WeaklyTypedInput && isArraySlice(srcKind) {
			return a.copyMapFromSlice(dst, src)
		}
		return fmt.Errorf("'%s' expected a map, got '%s'", dst.Key.String(), src.Val.Kind())
	}

	// 如果不是深层拷贝，确保复制所有第一层键值对
	if !a.opt.DeepCopy {
		if src.Type().AssignableTo(dst.Type()) {
			// 特殊处理：如果源 map 是 nil，保留目标 map 的原有值
			if !src.Val.IsNil() {
				dst.Val.Set(src.Val)
			}
			return nil
		}
		// 如果类型不可赋值，使用 copyMapFromMap 确保复制所有第一层键值对
		return a.copyMapFromMap(dst, src)
	}

	return a.copyMapFromMap(dst, src)
}

func (a *copier) copyMapFromSlice(dst *copyObj, src *copyObj) error {
	if src.Val.IsNil() {
		return nil
	}

	dstMapType := dst.Type()
	dstKeyType := dstMapType.Key()
	dstElemType := dstMapType.Elem()

	if src.Val.Len() == 0 {
		dst.Val.Set(reflect.MakeMap(reflect.MapOf(dstKeyType, dstElemType)))
		a.opt.addMetaKey(dst.Key)
		return nil
	}

	if dst.Val.IsNil() {
		dst.Val.Set(reflect.MakeMap(reflect.MapOf(dstKeyType, dstElemType)))
	}

	for i := 0; i < src.Val.Len(); i++ {
		k := strconv.Itoa(i)
		srcElem := src.Val.Index(i)

		if srcElem.Kind() == reflect.Map {
			// 如果 srcElem 是一个 map，依次将它合并到 dst.Val 中
			err := a.copyMapFromMap(dst, &copyObj{Val: srcElem, Key: src.Key.subKey(reflect.Slice, k)})
			if err != nil {
				return err
			}
		} else {
			// 如果 srcElem 不是 map，使用正常的 copyMap 逻辑
			err := a.copyMap(
				dst,
				&copyObj{Val: srcElem, Key: src.Key.subKey(reflect.Slice, k)},
			)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (a *copier) copyMapFromMap(dst *copyObj, src *copyObj) error {
	dstMapType := dst.Type()
	dstValKeyType := dstMapType.Key()
	dstValElemType := dstMapType.Elem()

	if src.Val.IsNil() {
		return nil
	}

	// 累积错误
	var errs []error

	// 如果输入数据为空，那么我们只需匹配输入数据的类型。
	if src.Val.Len() == 0 {
		dst.Val.Set(reflect.MakeMap(reflect.MapOf(dstValKeyType, dstValElemType)))
		a.opt.addMetaKey(dst.Key)
		return nil
	}

	if dst.Val.IsNil() {
		dst.Val.Set(reflect.MakeMap(reflect.MapOf(dstValKeyType, dstValElemType)))
	}

	for _, srcValKey := range src.Val.MapKeys() {
		kStr := fmt.Sprintf("%v", srcValKey.Interface())

		dstElem := reflect.Indirect(reflect.New(dstValElemType))
		srcElem := src.Val.MapIndex(srcValKey)

		dstChildKey := dst.Key.subKey(reflect.Map, kStr)
		srcChildKey := src.Key.subKey(reflect.Map, kStr)

		// 首先将键解码为正确的类型
		var currentKey reflect.Value
		// 针对相同的键类型进行优化，以避免不必要的反射和转换
		if srcValKey.Type() == dstValKeyType {
			currentKey = srcValKey
		} else {
			currentKey = reflect.Indirect(reflect.New(dstValKeyType))
			if err := weakCopier.copy(&copyObj{Val: currentKey, Key: &metaKey{}}, &copyObj{Val: srcValKey, Key: &metaKey{}}); err != nil {
				errs = append(errs, err)
				continue
			}
		}

		// 接下来将数据解码为正确的类型
		if err := a.copy(&copyObj{Val: dstElem, Key: dstChildKey}, &copyObj{Val: srcElem, Key: srcChildKey}); err != nil {
			errs = append(errs, err)
			continue
		}

		dst.Val.SetMapIndex(currentKey, dstElem)
	}

	// 如果有错误，返回这些错误
	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

func (a *copier) copyMapFromStruct(dst *copyObj, src *copyObj) error {
	dstMapType := dst.Type()
	dstKeyType := dstMapType.Key()
	dstElemType := dstMapType.Elem()

	if dst.Val.IsNil() {
		dst.Val.Set(reflect.MakeMap(reflect.MapOf(dstKeyType, dstElemType)))
	}

	srcFields := a.getFlattenStructFields(src.Type(), nil)

	for _, srcField := range srcFields {

		// if srcField.field.Anonymous {
		// 	continue // 匿名字段不处理
		// }

		mapKey := srcField.actualName

		srcFieldMetaKey := src.Key.subKey(reflect.Struct, srcField.field.Name)
		srcFieldVal, ok := srcField.FindFieldVal(src.Val)
		if srcField.omitempty && (!ok || isZeroValue(srcFieldVal)) {
			a.opt.addMetaUnused(srcFieldMetaKey)
			continue
		}

		dstFieldKey := dst.Key.subKey(reflect.Map, mapKey)

		// 检查字段值是否可以分配给map的元素类型
		if !srcField.field.Type.AssignableTo(dstElemType) {
			if !a.opt.WeaklyTypedInput {
				return fmt.Errorf("cannot assign type '%s' to map value field of type '%s'", srcFieldVal.Type(), dstElemType)
			}

			// TODO: 检测这里实际是否有效
			elem := reflect.Indirect(reflect.New(dstElemType)) // 新建一个和 map elem 类型一样的新的 elem
			if err := a.copy(&copyObj{Val: elem, Key: dstFieldKey}, &copyObj{Val: srcFieldVal, Key: srcFieldMetaKey}); err != nil {
				return fmt.Errorf("cannot assign type '%s' to map value field of type '%s': %w", srcFieldVal.Type(), dstElemType, err)
			}
			dst.Val.SetMapIndex(reflect.ValueOf(mapKey), elem)
		} else {

			// TODO: 判断 srcField 是否 struct，并处理 DeepCopy

			// 类型匹配，直接设置
			dst.Val.SetMapIndex(reflect.ValueOf(mapKey), srcFieldVal)
		}
		a.opt.addMetaKey(dstFieldKey)
	}

	return nil
}

func (a *copier) copyPtr(dst *copyObj, src *copyObj) (bool, error) {
	// 如果输入数据是 nil，那么我们也希望将输出指针设置为 nil。
	if isPtrAble(src.Val.Kind()) {
		isNil := src.Val.IsNil()
		if !isNil {
			switch v := reflect.Indirect(src.Val); v.Kind() {
			case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
				isNil = v.IsNil()
			}
		}
		if isNil {
			if !dst.Val.IsNil() && dst.Val.CanSet() {
				nilValue := reflect.New(dst.Type()).Elem()
				dst.Val.Set(nilValue)
			}

			return true, nil
		}
	}

	// 如果是浅层拷贝，尝试直接复制指针引用
	if !a.opt.DeepCopy {
		// 如果源是指针，目标也是指针，且它们的元素类型相同，直接复制指针
		if src.Val.Kind() == reflect.Ptr {
			srcElem := src.Val.Elem()
			dstValType := dst.Type()
			dstElemType := dstValType.Elem()

			// 如果源元素类型可以赋值给目标元素类型，直接复制指针
			if srcElem.Type().AssignableTo(dstElemType) {
				if dst.Val.CanSet() {
					dst.Val.Set(src.Val)
					return true, nil
				}
			}
		}
	}

	// 创建具体（非指针）类型的元素并解码到其中。然后将指针的值设置为此类型。
	dstValType := dst.Type()
	dstValElemType := dstValType.Elem()
	if dst.Val.CanSet() {
		realVal := dst.Val
		if dst.Val.IsNil() {
			realVal = reflect.New(dstValElemType)
		}

		if err := a.copy(&copyObj{Val: reflect.Indirect(realVal), Key: dst.Key}, src); err != nil {
			return false, err
		}

		dst.Val.Set(realVal)
	} else {
		if err := a.copy(&copyObj{Val: reflect.Indirect(dst.Val), Key: dst.Key}, src); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (a *copier) copyFunc(dst *copyObj, src *copyObj) error {
	// 创建具体（非指针）类型的元素并解码到该元素中。然后将指针的值设置为该类型。
	src.Val = reflect.Indirect(src.Val)
	if dst.Type() != src.Type() {
		return fmt.Errorf(
			"'%s' expected type '%s', got unconvertible type '%s', value: '%v'",
			dst.Key.String(),
			dst.Type(),
			src.Type(),
			src.Val.Interface(),
		)
	}
	dst.Val.Set(src.Val)
	return nil
}

func (a *copier) copySlice(dst *copyObj, src *copyObj) error {
	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()

	dstValType := dst.Type()
	dstValElemType := dstValType.Elem()
	sliceType := reflect.SliceOf(dstValElemType)

	// 如果不是深层拷贝，直接赋值
	if !a.opt.DeepCopy {
		if src.Type().AssignableTo(dst.Type()) {
			dst.Val.Set(src.Val)
			return nil
		}
		// 如果类型不可赋值，仍使用默认行为进行转换
	}

	// 如果我们有非数组/切片类型，则首先尝试转换。
	if !isArraySlice(srcKind) {
		if !a.opt.WeaklyTypedInput {
			return fmt.Errorf(
				"'%s': source data must be an array or slice, got %s",
				dst.Key.String(),
				srcKind,
			)
		}

		switch {
		// 切片和数组我们使用正常逻辑
		case srcKind == reflect.Slice, srcKind == reflect.Array:
			break

		// 空映射转换为空切片
		case srcKind == reflect.Map:
			if src.Val.Len() == 0 {
				dst.Val.Set(reflect.MakeSlice(sliceType, 0, 0))
				a.opt.addMetaKey(dst.Key)
				return nil
			}
			// 创建其他大小的映射切片
			return a.copySlice(dst, &copyObj{Val: a.wrapSlice(src.Val), Key: src.Key})

		case srcKind == reflect.String && dstValElemType.Kind() == reflect.Uint8:
			// 将 sourceVal 从字符串类型转换为 []byte 类型
			bytesVal := reflect.ValueOf([]byte(src.Val.String()))
			return a.copySlice(dst, &copyObj{Val: bytesVal, Key: src.Key})

		// 所有其他类型我们尝试转换为切片类型并将其"提升"到切片中。例如，字符串变成字符串切片。
		default:
			// 只需使用数据作为切片重试此函数。
			return a.copySlice(dst, &copyObj{Val: a.wrapSlice(src.Val), Key: src.Key})
		}
	}

	// 如果输入值为 nil，则不分配内存，因为空值不等于 nil
	if srcKind != reflect.Array && src.Val.IsNil() {
		return nil
	}

	srcLen := src.Val.Len()

	// 使用最佳大小和容量预分配目标切片
	var dstValSlice reflect.Value
	if dst.Val.IsNil() || dst.Val.Len() < srcLen {
		// 创建具有精确大小和容量的新切片以避免浪费
		dstValSlice = reflect.MakeSlice(sliceType, srcLen, srcLen)
	} else if dst.Val.Len() > srcLen {
		// 截断到源长度，容量保持不变
		dstValSlice = dst.Val.Slice(0, srcLen)
	} else {
		// 目标切片已经具有确切的所需大小
		dstValSlice = dst.Val
	}

	// 使用估计容量预分配错误切片
	var errs []error

	for i := 0; i < srcLen; i++ {
		srcElem := src.Val.Index(i)
		dstField := dstValSlice.Index(i)

		// 生成用于错误报告的键
		k := strconv.Itoa(i)
		dstFieldKey := dst.Key.subKey(reflect.Slice, k)
		srcFieldKey := src.Key.subKey(reflect.Slice, k)
		var skip bool

		if !skip {
			// 使用生成的键进行错误报告
			if err := a.copy(&copyObj{Val: dstField, Key: dstFieldKey}, &copyObj{Val: srcElem, Key: srcFieldKey}); err != nil {
				errs = append(errs, err)
			}
		}
	}

	// 最后，将值设置为我们构建的切片
	dst.Val.Set(dstValSlice)

	// 如果有错误，我们返回这些错误
	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

func (a *copier) wrapSlice(val reflect.Value) reflect.Value {
	valType := val.Type()
	sliceType := reflect.SliceOf(valType)
	sliceValue := reflect.MakeSlice(sliceType, 1, 1)
	sliceValue.Index(0).Set(val)
	return sliceValue
}

func (a *copier) copyArray(dst *copyObj, src *copyObj) error {
	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()
	dstValType := dst.Type()
	dstValElemType := dstValType.Elem()
	arrayType := reflect.ArrayOf(dstValType.Len(), dstValElemType)

	// 如果不是深层拷贝，直接赋值
	if !a.opt.DeepCopy {
		if src.Type().AssignableTo(dst.Type()) {
			dst.Val.Set(src.Val)
			return nil
		}
		// 如果类型不可赋值，仍使用默认行为进行转换
	}

	valArray := dst.Val

	if valArray.Interface() == reflect.Zero(valArray.Type()).Interface() {
		// 检查输入类型
		if srcKind != reflect.Array && srcKind != reflect.Slice {
			if a.opt.WeaklyTypedInput {
				switch {
				// 空映射转换为空数组
				case srcKind == reflect.Map:
					if src.Val.Len() == 0 {
						dst.Val.Set(reflect.Zero(arrayType))
						a.opt.addMetaKey(dst.Key)
						return nil
					}

				// 所有其他类型我们尝试转换为数组类型并将其"提升"到数组中。例如，字符串变成字符串数组。
				default:
					newSlice := reflect.MakeSlice(reflect.SliceOf(src.Type()), 1, 1)
					newSlice.Index(0).Set(src.Val)
					// 只需使用源作为切片重试此函数。
					return a.copyArray(dst, &copyObj{Val: newSlice, Key: src.Key})
				}
			}

			return fmt.Errorf(
				"'%s': source data must be an array or slice, got %s", dst.Key.String(), srcKind)

		}
		if src.Val.Len() > arrayType.Len() {
			return fmt.Errorf(
				"'%s': expected source data to have length less or equal to %d, got %d", dst.Key.String(), arrayType.Len(), src.Val.Len())

		}

		// 创建一个新数组来保存我们的结果，大小与原始数据相同。
		valArray = reflect.New(arrayType).Elem()
	}

	// 累积任何错误
	var errs []error

	for i := 0; i < src.Val.Len(); i++ {
		srcElem := src.Val.Index(i)
		dstField := valArray.Index(i)

		k := strconv.Itoa(i)

		dstFieldKey := dst.Key.subKey(reflect.Array, k)
		srcFieldKey := src.Key.subKey(reflect.Array, k)

		if err := a.copy(&copyObj{Val: dstField, Key: dstFieldKey}, &copyObj{Val: srcElem, Key: srcFieldKey}); err != nil {
			errs = append(errs, err)
		}
	}

	// 如果源比目标数组短，则将剩余元素初始化为零值
	if src.Val.Len() < arrayType.Len() {
		zeroVal := reflect.Zero(dstValElemType)
		for i := src.Val.Len(); i < arrayType.Len(); i++ {
			valArray.Index(i).Set(zeroVal)
		}
	}

	// 最后，将值设置为我们构建的数组
	dst.Val.Set(valArray)

	// 如果有错误，我们返回这些错误
	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

func (a *copier) copyStruct(dst *copyObj, src *copyObj) error {

	src.Val = reflect.Indirect(src.Val)
	srcKind := src.Val.Kind()

	switch srcKind {
	case reflect.Map:
		// 如果不是深层拷贝，直接使用默认行为（会进行类型转换）
		return a.copyStructFromMap(dst, src)
	case reflect.Struct:
		// 如果不是深层拷贝，确保复制所有第一层字段
		if !a.opt.DeepCopy {
			if src.Type().AssignableTo(dst.Type()) {
				dst.Val.Set(src.Val)
				return nil
			}
			// 如果类型不可赋值，仍使用字段映射，但确保复制所有第一层字段
			return a.copyStructFromStruct(dst, src)
		}
		return a.copyStructFromStruct(dst, src)
	}
	return fmt.Errorf("'%s' expected a map, got '%s'", dst.Key.String(), srcKind)
}

// structFieldType 仅包含结构体字段的元数据，不包含字段值，用于缓存
type structFieldType struct {
	field      reflect.StructField
	actualName string
	omitempty  bool
	parent     *structFieldType
}

func valueOrNew(field reflect.Value) reflect.Value {

	// 根据字段类型进行初始化
	switch field.Kind() {
	case reflect.Ptr:
		// 处理指针类型
		if field.IsNil() {
			// 创建新的指针指向的类型实例
			newPtr := reflect.New(field.Type().Elem())
			field.Set(newPtr)
		}
	case reflect.Slice, reflect.Map:
		if field.IsNil() {
			if field.Kind() == reflect.Slice {
				field.Set(reflect.MakeSlice(field.Type(), 0, 0))
			} else {
				field.Set(reflect.MakeMap(field.Type()))
			}
		}
		// 基本类型不需要特殊处理，Go会默认初始化
		// case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		// 	reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		// 	reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128,
		// 	reflect.String, reflect.Struct:
		// 基本类型已经由Go默认初始化，不需要额外处理
	}

	return field
}

func (f *structFieldType) FindFieldValOrZero(val reflect.Value) reflect.Value {

	val = valueOrNew(val)

	if f.parent != nil {
		f.parent.FindFieldValOrZero(val) // 获取父结构的 reflect.Value
	}

	// fmt.Printf("=== field: %s,  val: %#v\n", f.field.Name, val)

	fv := val.FieldByName(f.field.Name)

	return valueOrNew(fv)
}

func (f *structFieldType) FindFieldVal(val reflect.Value) (reflect.Value, bool) {
	if f.parent != nil {
		var ok bool
		val, ok = f.parent.FindFieldVal(val) // 递归处理父结构体
		if !ok {
			return reflect.Value{}, false
		}
	}

	// 解引用指针以获取结构体
	val = reflect.Indirect(val)

	fv := val.FieldByName(f.field.Name)
	if fv.Kind() == reflect.Ptr && fv.IsNil() {
		return fv, false
	}

	return fv, true
}

// copyObj 封装了复制操作所需的反射值和元数据键
type copyObj struct {
	Val   reflect.Value
	_type reflect.Type
	Key   *metaKey
}

func (c *copyObj) Type() reflect.Type {
	if c._type == nil || c._type.Kind() != c.Val.Kind() {
		c._type = c.Val.Type()
	}
	return c._type
}

// getFlattenStructFields 获取结构体的所有字段，包括嵌入式结构体字段，返回 actualName => 字段元数据的映射
func (a *copier) getFlattenStructFields(structType reflect.Type, parent *structFieldType) map[string]*structFieldType {
	// 首先检查缓存
	structFieldsCacheMutex.RLock()
	structFields, exist := structFieldsCache[structType]
	structFieldsCacheMutex.RUnlock()

	if !exist {
		structFields = make(map[string]*structFieldType)
		for i := 0; i < structType.NumField(); i++ {
			field := structType.Field(i)

			// 跳过未导出的字段
			if !field.IsExported() {
				continue
			}

			actualName, _omitempty, skip := a.parseTag(structType, field)
			if skip {
				continue
			}

			finalOmit := (parent != nil && parent.omitempty) || _omitempty

			structField := &structFieldType{
				field:      field,
				actualName: actualName,
				omitempty:  finalOmit,
				parent:     parent,
			}

			structFields[actualName] = structField

			if field.Anonymous {
				fieldType := field.Type
				if fieldType.Kind() == reflect.Ptr {
					if fieldElem := fieldType.Elem(); fieldElem.Kind() == reflect.Struct {
						fieldType = fieldElem // 更新字段类型为指针指向的元素类型，继续处理
					}
				}

				if fieldType.Kind() == reflect.Struct {
					// 递归处理嵌入式结构体字段
					embeddedFields := a.getFlattenStructFields(fieldType, structField)
					for name, embeddedField := range embeddedFields {
						structFields[name] = embeddedField
					}
					continue
				}
			}

		}
		// 将元数据存入缓存
		structFieldsCacheMutex.Lock()
		structFieldsCache[structType] = structFields
		structFieldsCacheMutex.Unlock()
	}

	return structFields
}

// isZeroValue 是 reflect.Value.IsZero 的更高效版本
// 它避免了对常见类型的昂贵 IsZero 调用
func isZeroValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Complex64, reflect.Complex128:
		return v.Complex() == 0
	case reflect.Array:
		// 对于数组，我们需要检查每个元素
		for i := 0; i < v.Len(); i++ {
			if !isZeroValue(v.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Ptr, reflect.UnsafePointer:
		return v.IsNil()
	case reflect.Map:
		return v.IsNil() || v.Len() == 0
	case reflect.Slice:
		return v.IsNil() || v.Len() == 0
	case reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		// 对于结构体，我们需要检查每个字段
		for i := 0; i < v.NumField(); i++ {
			if !isZeroValue(v.Field(i)) {
				return false
			}
		}
		return true
	default:
		// 对于任何其他类型，回退到标准 IsZero
		return v.IsZero()
	}
}

func (a *copier) copyStructFromMap(dst *copyObj, src *copyObj) error {
	srcType := src.Type()
	srcTypeKey := srcType.Key()
	if kind := srcTypeKey.Kind(); kind != reflect.String && kind != reflect.Interface {
		return fmt.Errorf(
			"'%s' needs a map with string keys, has '%s' keys",
			dst.Key.String(), srcTypeKey.Kind())
	}

	var unusedMapKeys map[string]struct{}
	if a.opt.Metadata != nil {
		unusedMapKeys = make(map[string]struct{})
		for _, k := range src.Val.MapKeys() {
			unusedMapKeys[k.String()] = struct{}{}
		}
	}

	dstFields := a.getFlattenStructFields(dst.Type(), nil)

	var errs []error

	// 优化：直接使用字符串键查找，避免反射转换
	// 只有当源键类型是字符串时才能优化
	srcKeyIsString := srcTypeKey.Kind() == reflect.String

	for _, dstField := range dstFields {

		// if dstField.field.Anonymous {
		// 	continue // 跳过匿名字段
		// }

		actualName := dstField.actualName
		actualNameVal := reflect.ValueOf(actualName)
		dstFieldKey := dst.Key.subKey(reflect.Struct, dstField.field.Name)

		var value reflect.Value
		if srcKeyIsString {
			// 优化：直接使用字符串键查找，避免反射转换
			value = src.Val.MapIndex(actualNameVal)
		} else {
			// 非字符串键类型，需要转换
			mapKey := reflect.New(srcTypeKey).Elem()

			// 内联键转换逻辑，避免函数调用开销
			if actualNameVal.Type().AssignableTo(mapKey.Type()) {
				mapKey.Set(actualNameVal)
			} else if weakCopier.opt.WeaklyTypedInput {
				// 只有在弱类型输入模式下才尝试转换
				if err := weakCopier.copy(&copyObj{Val: mapKey, Key: &metaKey{}}, &copyObj{Val: actualNameVal, Key: &metaKey{}}); err != nil {
					errs = append(errs, err)
					continue
				}
			} else {
				// 类型不匹配且不是弱类型输入，跳过
				a.opt.addMetaUnset(dstFieldKey)
				continue
			}

			value = src.Val.MapIndex(mapKey)
		}

		if !value.IsValid() {
			a.opt.addMetaUnset(dstFieldKey)
			continue
		}

		srcFieldKey := src.Key.subKey(reflect.Map, actualName)

		dstFieldVal := dstField.FindFieldValOrZero(dst.Val)
		if !dstFieldVal.CanSet() {
			a.opt.addMetaUnset(dstFieldKey)
			continue
		}

		// 移除已处理的键，如果需要跟踪未使用的键
		if a.opt.Metadata != nil {
			delete(unusedMapKeys, actualName)
		}

		// 执行复制，copy 方法会根据 DeepCopy 选项决定是否进行深层拷贝
		if err := a.copy(&copyObj{Val: dstFieldVal, Key: dstFieldKey}, &copyObj{Val: value, Key: srcFieldKey}); err != nil {
			errs = append(errs, err)
		}
	}

	// 处理未使用的键，如果需要
	if a.opt.Metadata != nil {
		for k := range unusedMapKeys {
			a.opt.addMetaUnused(src.Key.subKey(reflect.Map, k))
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

func (a *copier) copyStructFromStruct(dst *copyObj, src *copyObj) error {
	dstFields := a.getFlattenStructFields(dst.Type(), nil)
	srcFields := a.getFlattenStructFields(src.Type(), nil)

	// 预分配错误切片，带有估计的容量以减少动态调整大小
	var errs []error

	var dstFieldNames map[string]struct{}
	var srcFieldNames map[string]struct{}
	if a.opt.Metadata != nil {
		dstFieldNames = make(map[string]struct{}, len(dstFields))
		for actualName := range dstFields {
			dstFieldNames[actualName] = struct{}{}
		}
		srcFieldNames = make(map[string]struct{}, len(srcFields))
		for actualName := range srcFields {
			srcFieldNames[actualName] = struct{}{}
		}
	}

	for _, dstField := range dstFields {

		// if dstField.field.Anonymous {
		// 	continue // 跳过匿名字段
		// }

		dstFieldKey := dst.Key.subKey(reflect.Struct, dstField.field.Name)

		// 首先尝试使用实际名称匹配源字段
		srcField, exist := srcFields[dstField.actualName]
		if !exist {
			a.opt.addMetaUnset(dstFieldKey)
			if a.opt.Metadata != nil {
				delete(dstFieldNames, dstField.actualName)
			}
			continue
		}

		srcFieldKey := src.Key.subKey(reflect.Struct, srcField.field.Name)

		srcFieldVal, _ := srcField.FindFieldVal(src.Val)
		if !srcFieldVal.IsValid() {
			a.opt.addMetaUnused(srcFieldKey)
			if a.opt.Metadata != nil {
				delete(srcFieldNames, srcField.actualName)
			}
			continue
		}

		dstFieldVal := dstField.FindFieldValOrZero(dst.Val)
		if !dstFieldVal.CanSet() {
			a.opt.addMetaUnset(dstFieldKey)
			if a.opt.Metadata != nil {
				delete(dstFieldNames, dstField.actualName)
			}
			continue
		}

		// 执行复制
		if err := a.copy(&copyObj{Val: dstFieldVal, Key: dstFieldKey}, &copyObj{Val: srcFieldVal, Key: srcFieldKey}); err != nil {
			errs = append(errs, err)
		}

		// 通过收集键将其标记为已处理
		if a.opt.Metadata != nil {
			// TODO: 这里可能需要对有 err 区别对待
			a.opt.addMetaKey(dstFieldKey)
			delete(srcFieldNames, srcField.actualName)
			delete(dstFieldNames, dstField.actualName)
		}
	}

	// 现在批量标记所有剩余的源字段为未使用
	if a.opt.Metadata != nil {

		for actualName := range dstFieldNames {
			dstField := dstFields[actualName]
			a.opt.addMetaUnset(dst.Key.subKey(reflect.Struct, dstField.field.Name))
		}

		for actualName := range srcFieldNames {
			srcField := srcFields[actualName]
			a.opt.addMetaUnused(src.Key.subKey(reflect.Struct, srcField.field.Name))
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

func (a *copier) parseTag(structType reflect.Type, field reflect.StructField) (actualName string, omitempty, skip bool) {
	tagValue := field.Tag.Get(a.opt.TagName)

	converter, hasConverter := a.opt.FieldNameConverters[structType]
	if !hasConverter {
		converter = defaultFieldNameConverter
	}

	if tagValue != "" {
		if tagValue == "-" {
			skip = true
			if includeIgnored, exist := a.opt.IncludeIgnored[structType]; exist {
				skip = !includeIgnored[field.Name] // 包含忽略 '-' 标记的字段
			}
		} else {
			// 查找第一个逗号
			commaIndex := strings.IndexByte(tagValue, ',')
			if commaIndex == -1 {
				actualName = tagValue // 没有逗号，使用整个标签作为 actualName
			} else {
				actualName = tagValue[:commaIndex]
				// 检查逗号后的 omitempty
				if strings.Contains(tagValue[commaIndex+1:], "omitempty") {
					omitempty = true
				}
			}
		}
	}

	if actualName == "" {
		actualName = converter(field.Name)
	}
	return
}

func (a *copier) getTypeConverter(dst *copyObj, src *copyObj) (typeConverter, bool) {
	pair := typePair{
		DstType: dst.Type(),
		SrcType: src.Type(),
	}
	c, exist := a.opt.TypeConverters[pair]
	return c, exist
}
// Test comment
