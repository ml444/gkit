package yaml

import (
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type Loader struct{}

func NewLoader() *Loader {
	return &Loader{}
}

func (l *Loader) Unmarshal(in []byte, out interface{}) (map[string]bool, error) {
	var raw map[string]interface{}
	if err := yaml.Unmarshal(in, &raw); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(in, out); err != nil {
		return nil, err
	}
	present := map[string]bool{}
	t := reflect.TypeOf(out)
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	collectPresence(t, raw, "", present)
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
		if !f.IsExported() {
			continue
		}
		name := strings.Split(f.Tag.Get("yaml"), ",")[0]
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
