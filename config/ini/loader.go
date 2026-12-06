package ini

import (
	"reflect"
	"strings"

	"gopkg.in/ini.v1"
)

type Loader struct{}

func NewLoader() *Loader {
	return &Loader{}
}

func (l *Loader) Unmarshal(in []byte, out interface{}) (map[string]bool, error) {
	cfg, err := ini.Load(in)
	if err != nil {
		return nil, err
	}
	err = cfg.MapTo(out)
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	t := reflect.TypeOf(out)
	collectPresence(t, cfg, "", "", present)
	return present, nil
}

func collectPresence(t reflect.Type, cfg *ini.File, section, prefix string, present map[string]bool) {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	s := cfg.Section(section)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		keyName := strings.Split(f.Tag.Get("ini"), ",")[0]
		if keyName == "" {
			keyName = f.Name
		}
		fieldKey := f.Name
		if prefix != "" {
			fieldKey = prefix + "__" + fieldKey
		}
		ft := f.Type
		for ft.Kind() == reflect.Ptr {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct {
			childSection := keyName
			if section != "" {
				childSection = section + "." + keyName
			}
			if cfg.HasSection(childSection) {
				present[fieldKey] = true
				collectPresence(ft, cfg, childSection, fieldKey, present)
			}
		} else if s.HasKey(keyName) {
			present[fieldKey] = true
		}
	}
}
