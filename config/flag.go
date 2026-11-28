package config

import (
	"flag"
	"fmt"
	"reflect"
	"strings"
)

func GetTagValues(tag reflect.StructTag, key string) (bool, []string) {
	tagValue, ok := tag.Lookup(key)
	if !ok {
		return false, nil
	}
	parts := strings.Split(tagValue, ";")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return true, out
}

type tagOptions struct {
	name       string
	defaultStr string
	usage      string
}

// parseStructTagOptions parses tag segments in two forms:
// 1) shorthand name: "PREDICTION_TG_BOT_TOKEN"
// 2) key=value pairs: "name=PREDICTION_TG_BOT_TOKEN; default=abc"
func parseStructTagOptions(tagValues []string) (tagOptions, error) {
	var opts tagOptions
	for _, value := range tagValues {
		key, val, hasKey := strings.Cut(value, "=")
		if !hasKey {
			if opts.name == "" {
				opts.name = value
			}
			continue
		}
		switch strings.TrimSpace(key) {
		case "name":
			opts.name = strings.TrimSpace(val)
		case "default":
			opts.defaultStr = strings.TrimSpace(val)
		case "usage":
			opts.usage = strings.TrimSpace(val)
		default:
			return opts, fmt.Errorf("invalid tag key: %s", strings.TrimSpace(key))
		}
	}
	return opts, nil
}

func (c *Processor) parseFieldTagWithFlag(field reflect.StructField, v reflect.Value, mValue *Value) error {
	fs := c.flagSet
	tag := field.Tag
	// Parse the tag of the field
	ok, tagValues := GetTagValues(tag, "flag")
	if ok {
		c.useFlag = true
		opts, err := parseStructTagOptions(tagValues)
		if err != nil {
			return err
		}
		name, usage := opts.name, opts.usage
		// name must have a value, because the upper-level logic
		// will determine whether the name is empty or not.
		if name == "" {
			name = field.Name
		}
		mValue.nameInFlag = name
		mValue.flagDefault = opts.defaultStr
		if c.boundFlags == nil {
			c.boundFlags = make(map[string]bool)
		}
		if c.boundFlags[name] {
			return nil
		}
		c.boundFlags[name] = true
		if existing := fs.Lookup(name); existing != nil {
			if bound, ok := existing.Value.(*reflectFlag); ok {
				bound.value, bound.explicit = v, false
				mValue.flagValue = bound
			}
			return nil
		}
		if v.CanAddr() {
			err = setFlag(fs, name, usage, mValue.value, field.Type, v.Addr())
		} else {
			err = setFlag(fs, name, usage, mValue.value, field.Type, v)
		}
		if err != nil {
			return err
		}
		mValue.flagValue = fs.Lookup(name).Value.(*reflectFlag)
	}
	return nil
}

// reflectFlag preserves named types and writes into the same field as env loading.
type reflectFlag struct {
	value    reflect.Value
	explicit bool
}

func (f *reflectFlag) String() string {
	if f == nil || !f.value.IsValid() {
		return ""
	}
	return fmt.Sprint(f.value.Interface())
}
func (f *reflectFlag) Set(s string) error {
	value, err := str2Any(s, f.value.Type())
	if err != nil {
		return err
	}
	f.value.Set(reflect.ValueOf(value))
	f.explicit = true
	return nil
}
func (f *reflectFlag) Get() any         { return f.value.Interface() }
func (f *reflectFlag) IsBoolFlag() bool { return f.value.Kind() == reflect.Bool }
func setFlag(fs *flag.FlagSet, name, usage string, _ interface{}, _ reflect.Type, ptr reflect.Value) error {
	if ptr.Kind() != reflect.Ptr || ptr.IsNil() || !ptr.Elem().CanSet() {
		return fmt.Errorf("flag %s: field is not writable", name)
	}
	v := ptr.Elem()
	switch v.Kind() {
	case reflect.Bool, reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		fs.Var(&reflectFlag{value: v}, name, usage)
		return nil
	default:
		return fmt.Errorf("flag %s: unsupported type %s", name, v.Type())
	}
}
