package toml

import (
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"
)

type Loader struct{}

func NewLoader() *Loader {
	return &Loader{}
}

func (l *Loader) Unmarshal(in []byte, out interface{}) (map[string]bool, error) {
	var raw map[string]interface{}
	if _, err := toml.Decode(string(in), &raw); err != nil {
		return nil, err
	}
	err := toml.Unmarshal(in, out)
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	collectPresence(reflect.TypeOf(out), raw, "", present)
	return present, nil
}

func collectPresence(t reflect.Type, raw map[string]interface{}, prefix string, present map[string]bool) {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.IsExported() {
			name := strings.Split(f.Tag.Get("toml"), ",")[0]
			if name == "" {
				name = f.Name
			}
			value, ok := raw[name]
			if ok {
				key := f.Name
				if prefix != "" {
					key = prefix + "__" + key
				}
				present[key] = true
				ft := f.Type
				for ft.Kind() == reflect.Ptr {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					if child, ok := value.(map[string]interface{}); ok {
						collectPresence(ft, child, key, present)
					}
				}
			}
		}
	}
}
