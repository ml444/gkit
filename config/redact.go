package config

import "reflect"

// Redact returns a copy of v with the same type and structure, masking exported
// fields tagged sensitive:"true". It does not modify v or require InitConfig.
//
// Marked strings, including named strings and strings reached through non-nil
// pointers or interfaces, become "***". Other marked values become the zero
// value of their field type. Nil pointers and interfaces remain nil.
//
// Exported fields, pointers, arrays, slices, and map values are copied
// recursively, preserving nils, shared references, and cycles. Unexported fields,
// map keys, functions, channels, and unsafe pointers retain their original values.
// No formatting or marshaling methods are called during copying. The returned
// value retains its methods and tags, which apply normally when it is printed
// or serialized, including ordinary encoder limitations such as cyclic values.
func Redact(v any) any {
	value := reflect.ValueOf(v)
	if !value.IsValid() {
		return nil
	}
	return redactValue(value, make(map[redactVisit]reflect.Value)).Interface()
}

type redactVisit struct {
	typ reflect.Type
	ptr uintptr
	len int // Different slice views can share a starting address.
}

func redactValue(v reflect.Value, copies map[redactVisit]reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
	}

	var visit redactVisit
	switch v.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Slice:
		visit = redactVisit{typ: v.Type(), ptr: uintptr(v.UnsafePointer())}
		if v.Kind() == reflect.Slice {
			visit.len = v.Len()
		}
		if copy, ok := copies[visit]; ok {
			return copy
		}
	}

	switch v.Kind() {
	case reflect.Ptr:
		out := redactPointer(v.Type())
		copies[visit] = out
		out.Elem().Set(redactValue(v.Elem(), copies))
		return out
	case reflect.Interface:
		out := reflect.New(v.Type()).Elem()
		out.Set(redactValue(v.Elem(), copies))
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		// Preserve opaque state such as time.Time's unexported fields.
		out.Set(v)
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			field := t.Field(i)
			if !field.IsExported() {
				continue
			}
			if field.Tag.Get("sensitive") == "true" {
				masked, ok := redactString(v.Field(i), make(map[redactVisit]bool))
				if !ok {
					masked = reflect.Zero(field.Type)
				}
				out.Field(i).Set(masked)
				continue
			}
			out.Field(i).Set(redactValue(v.Field(i), copies))
		}
		return out
	case reflect.Map:
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		copies[visit] = out
		iter := v.MapRange()
		for iter.Next() {
			out.SetMapIndex(iter.Key(), redactValue(iter.Value(), copies))
		}
		return out
	case reflect.Slice:
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		copies[visit] = out
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(redactValue(v.Index(i), copies))
		}
		return out
	case reflect.Array:
		out := reflect.New(v.Type()).Elem()
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(redactValue(v.Index(i), copies))
		}
		return out
	default:
		return v
	}
}

func redactPointer(t reflect.Type) reflect.Value {
	out := reflect.New(t.Elem())
	if out.Type() != t {
		out = out.Convert(t)
	}
	return out
}

// redactString preserves pointer and interface types only when their value
// ultimately holds a string. All other marked fields are zeroed by the caller.
func redactString(v reflect.Value, active map[redactVisit]bool) (reflect.Value, bool) {
	switch v.Kind() {
	case reflect.String:
		if v.IsZero() {
			return reflect.Value{}, false
		}
		out := reflect.New(v.Type()).Elem()
		out.SetString("***")
		return out, true
	case reflect.Ptr, reflect.Interface:
		if v.IsNil() {
			return reflect.Value{}, false
		}
		if v.Kind() == reflect.Ptr {
			visit := redactVisit{typ: v.Type(), ptr: uintptr(v.UnsafePointer())}
			if active[visit] {
				return reflect.Value{}, false
			}
			active[visit] = true
			defer delete(active, visit)
		}
		masked, ok := redactString(v.Elem(), active)
		if !ok {
			return reflect.Value{}, false
		}
		if v.Kind() == reflect.Ptr {
			out := redactPointer(v.Type())
			out.Elem().Set(masked)
			return out, true
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(masked)
		return out, true
	default:
		return reflect.Value{}, false
	}
}
