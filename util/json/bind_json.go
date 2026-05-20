package json

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"math"
	"reflect"
	"strconv"
	"strings"
)

var validate *validator.Validate

func init() {
	validate = validator.New()
}

// BindJSONWithConvert 将请求的 JSON 数据绑定到给定的对象，并进行类型转换。
//
// 该函数首先使用 c.ShouldBindJSON 将 JSON 数据绑定到一个 map[string]interface{}，
// 然后使用反射遍历对象的字段，根据字段的类型进行转换。
// 支持的转换包括 string 到 uint64，以及字符串形式的 uint64 切片和原生的json数组形式的uint64切片。
// 如果 json 中没有对应的 tag，则使用字段名的小写作为 tag。
//
// 参数：
//
//	c: *gin.Context - Gin 的上下文对象。
//	obj: interface{} - 用于存储绑定数据的对象。必须是指针类型。
//
// 返回值：
//
//	error: 如果绑定或转换过程中发生错误，则返回错误；否则返回 nil。
//
// 错误情况：
//   - JSON 数据格式不正确。
//   - 字段类型不匹配。
//   - 字符串无法转换为 uint64。
//
// -  字符串无法转换为 uint64 切片
// - json数组元素无法转换为uint64
func BindJSONWithConvert(c *gin.Context, obj interface{}) error {
	var data map[string]interface{}
	if err := c.ShouldBindJSON(&data); err != nil {
		return err
	}

	objValue := reflect.ValueOf(obj).Elem()
	objType := objValue.Type()

	for i := 0; i < objType.NumField(); i++ {
		field := objType.Field(i)
		jsonTag := field.Tag.Get("json")
		if jsonTag == "" {
			jsonTag = strings.ToLower(field.Name)
		}

		if val, ok := data[jsonTag]; ok {
			fieldValue := objValue.Field(i)
			fieldType := field.Type

			switch fieldType.Kind() {
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
				if err := setUint(fieldValue, val, jsonTag); err != nil {
					return err
				}
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				if err := setInt(fieldValue, val, jsonTag); err != nil {
					return err
				}
			case reflect.Float32, reflect.Float64:
				if err := setFloat(fieldValue, val, jsonTag); err != nil {
					return err
				}
			case reflect.Bool:
				if err := setBoolean(fieldValue, val, jsonTag); err != nil {
					return err
				}
			case reflect.String:
				strVal, ok := val.(string)
				if ok {
					fieldValue.SetString(strVal)
				} else {
					return fmt.Errorf("field %s is not a string", jsonTag)
				}
			case reflect.Slice:
				if err := setSlice(fieldValue, val, jsonTag); err != nil {
					return err
				}

			default:
				// 处理其他类型或返回错误
				fmt.Println("unhandled type", fieldType.Kind())
			}
		}
	}

	if err := validate.Struct(obj); err != nil {
		errs := err.(validator.ValidationErrors)
		return errs
	}

	return nil
}
func setUint(fieldValue reflect.Value, val interface{}, jsonTag string) error {
	if floatVal, ok := val.(float64); ok {
		if math.Mod(floatVal, 1) != 0 {
			return fmt.Errorf("field %s is not a valid uint, but a float number %f", jsonTag, floatVal)
		}
		val = strconv.FormatFloat(floatVal, 'f', 0, 64)
	}
	strVal, ok := val.(string)
	if !ok {
		return fmt.Errorf("field %s is not a string or valid float64", jsonTag)
	}
	bits := fieldValue.Type().Bits()
	uintVal, err := strconv.ParseUint(strVal, 10, bits)
	if err != nil {
		return fmt.Errorf("invalid uint format for field %s: %w", jsonTag, err)
	}
	fieldValue.SetUint(uintVal)
	return nil
}

func setInt(fieldValue reflect.Value, val interface{}, jsonTag string) error {
	if floatVal, ok := val.(float64); ok {
		if math.Mod(floatVal, 1) != 0 {
			return fmt.Errorf("field %s is not a valid int, but a float number %f", jsonTag, floatVal)
		}
		val = strconv.FormatFloat(floatVal, 'f', 0, 64)
	}
	strVal, ok := val.(string)
	if !ok {
		return fmt.Errorf("field %s is not a string or valid float64", jsonTag)
	}
	bits := fieldValue.Type().Bits()
	intVal, err := strconv.ParseInt(strVal, 10, bits)
	if err != nil {
		return fmt.Errorf("invalid int format for field %s: %w", jsonTag, err)
	}
	fieldValue.SetInt(intVal)
	return nil
}

func setFloat(fieldValue reflect.Value, val interface{}, jsonTag string) error {
	if floatVal, ok := val.(float64); ok {
		fieldValue.SetFloat(floatVal)
	} else if strVal, ok := val.(string); ok {
		floatVal, err := strconv.ParseFloat(strVal, fieldValue.Type().Bits())
		if err != nil {
			return fmt.Errorf("invalid float format for field %s: %w", jsonTag, err)
		}
		fieldValue.SetFloat(floatVal)
	} else {
		return fmt.Errorf("field %s is not a valid float number or string", jsonTag)
	}
	return nil
}

func setBoolean(fieldValue reflect.Value, val interface{}, jsonTag string) error {
	boolVal, ok := val.(bool)
	if !ok {
		// 尝试从字符串转换
		strVal, ok := val.(string)
		if ok {
			b, err := strconv.ParseBool(strVal)
			if err != nil {
				return fmt.Errorf("invalid boolean format for field %s: %w", jsonTag, err)
			}
			boolVal = b
		} else {
			return fmt.Errorf("field %s is not a boolean or string", jsonTag)
		}
	}
	fieldValue.SetBool(boolVal)
	return nil
}

func setSlice(fieldValue reflect.Value, val interface{}, jsonTag string) error {
	sliceType := fieldValue.Type()
	elemType := sliceType.Elem()

	switch reflect.TypeOf(val).Kind() {
	case reflect.Slice:
		valSlice := val.([]interface{})
		sliceValue := reflect.MakeSlice(sliceType, 0, len(valSlice)) // 创建目标类型的切片

		for i, item := range valSlice {
			elemValue := reflect.New(elemType).Elem() // 创建元素类型的零值

			switch elemType.Kind() {
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
				if err := setUint(elemValue, item, fmt.Sprintf("%s[%d]", jsonTag, i)); err != nil {
					return err
				}
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				if err := setInt(elemValue, item, fmt.Sprintf("%s[%d]", jsonTag, i)); err != nil {
					return err
				}
			case reflect.Float32, reflect.Float64:
				if err := setFloat(elemValue, item, fmt.Sprintf("%s[%d]", jsonTag, i)); err != nil {
					return err
				}
			case reflect.Bool:
				if err := setBoolean(elemValue, item, fmt.Sprintf("%s[%d]", jsonTag, i)); err != nil {
					return err
				}
			case reflect.String:
				strItem, ok := item.(string)
				if !ok {
					return fmt.Errorf("invalid string slice element format at index %d: expected string, got %T", i, item)
				}
				elemValue.SetString(strItem)
			default:
				return fmt.Errorf("unsupported slice element type: %v at index %d", elemType.Kind(), i)
			}

			sliceValue = reflect.Append(sliceValue, elemValue) // 将元素添加到切片
		}

		fieldValue.Set(sliceValue)
	default:
		return fmt.Errorf("invalid slice format for field %s: expected slice, got %T", jsonTag, val)
	}

	return nil
}
