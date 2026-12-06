package json

import "encoding/json"
import "reflect"
import "strings"

type Loader struct{}

func NewLoader() *Loader {
	return &Loader{}
}

func (l *Loader) Unmarshal(in []byte, out interface{}) (map[string]bool, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(in, &raw); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(in, out); err != nil {
		return nil, err
	}
	present := map[string]bool{}
	collectJSONPresence(reflect.TypeOf(out), raw, "", present)
	return present, nil
}

func collectJSONPresence(t reflect.Type, raw map[string]json.RawMessage, prefix string, out map[string]bool) {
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
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "" {
			name = f.Name
		}
		if name == "-" {
			continue
		}
		data, ok := raw[name]
		if !ok {
			continue
		}
		key := f.Name
		if prefix != "" {
			key = prefix + "__" + key
		}
		out[key] = true
		ft := f.Type
		for ft.Kind() == reflect.Ptr {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct {
			var child map[string]json.RawMessage
			if json.Unmarshal(data, &child) == nil {
				collectJSONPresence(ft, child, key, out)
			}
		}
	}
}
