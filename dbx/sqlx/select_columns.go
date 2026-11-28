package sqlx

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"

	"github.com/ml444/gkit/dbx"
)

var selectAlias = regexp.MustCompile(`(?i)\s+AS\s+`)

func modelSelectColumns(model any) ([]string, error) {
	v := reflect.ValueOf(model)
	for v.IsValid() && v.Kind() == reflect.Ptr {
		if v.IsNil() {
			v = reflect.New(v.Type().Elem()).Elem()
		} else {
			v = v.Elem()
		}
	}
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return nil, fmt.Errorf("%w: SELECT wildcard/Omit requires a struct model", dbx.ErrUnsupportedFeature)
	}
	cols, _, err := structColumns(v.Interface())
	return cols, err
}

// Omit is applied to individual columns, never to an unexpanded '*' or to a
// comma-separated SQL fragment. Expressions that cannot be filtered safely are
// rejected rather than silently returning data the caller asked to omit.
func selectColumns(b *dbx.QueryBuilder) ([]string, error) {
	if len(b.Omits) == 0 && (len(b.Selects) > 0 || len(b.Joins) == 0 || b.Model == nil) {
		return b.Selects, nil
	}
	cols := append([]string(nil), b.Selects...)
	inferred := len(cols) == 0
	fields := strings.Fields(tableName(b))
	basePath, _ := selectIdentifier(fields[len(fields)-1])
	qualifier := ""
	if len(b.Joins) > 0 {
		parts := strings.Fields(tableName(b))
		qualifier = parts[len(parts)-1]
	}
	if inferred && (len(b.Omits) > 0 || qualifier != "" && b.Model != nil) {
		var err error
		cols, err = modelSelectColumns(b.Model)
		if err != nil {
			return nil, err
		}
		if qualifier != "" {
			for i := range cols {
				cols[i] = qualifier + "." + cols[i]
			}
		}
	}
	if len(b.Omits) == 0 {
		return cols, nil
	}
	var omits [][]string
	for _, fragment := range b.Omits {
		parts, err := splitSelectList(fragment)
		if err != nil {
			return nil, err
		}
		for _, name := range parts {
			path, ok := selectIdentifier(name)
			if !ok {
				return nil, fmt.Errorf("%w: invalid Omit column %q", dbx.ErrUnsupportedFeature, name)
			}
			omits = append(omits, path)
		}
	}
	var selected []string
	for _, fragment := range cols {
		parts, err := splitSelectList(fragment)
		if err != nil {
			return nil, err
		}
		for _, column := range parts {
			expr := selectAlias.Split(column, -1)[0]
			path, ok := selectIdentifier(expr)
			if !ok {
				return nil, fmt.Errorf("%w: Omit cannot filter SELECT expression %q", dbx.ErrUnsupportedFeature, column)
			}
			if path[len(path)-1] == "*" {
				if len(path) > 1 {
					fields := strings.Fields(tableName(b))
					base, ok := selectIdentifier(fields[len(fields)-1])
					if !ok || strings.Join(base, ".") != strings.Join(path[:len(path)-1], ".") {
						return nil, fmt.Errorf("%w: Omit cannot expand wildcard from another table", dbx.ErrUnsupportedFeature)
					}
				}
				modelCols, err := modelSelectColumns(b.Model)
				if err != nil {
					return nil, err
				}
				prefix := strings.TrimSpace(expr)
				prefix = strings.TrimSuffix(prefix, "*")
				if prefix == "" && qualifier != "" {
					prefix = qualifier + "."
				}
				for _, name := range modelCols {
					column := append(path[:len(path)-1:len(path)-1], name)
					if !omittedSelectColumn(omits, qualifyOmitColumn(column, basePath)) {
						selected = append(selected, prefix+name)
					}
				}
			} else if !omittedSelectColumn(omits, qualifyOmitColumn(path, basePath)) {
				selected = append(selected, column)
			}
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("sqlx: no columns selected")
	}
	return selected, nil
}

func qualifyOmitColumn(column, base []string) []string {
	if len(column) == 1 {
		return append(append([]string(nil), base...), column[0])
	}
	return column
}

func omittedSelectColumn(omits [][]string, column []string) bool {
	for _, path := range omits {
		if len(path) == 1 && (path[0] == "*" || path[0] == column[len(column)-1]) {
			return true
		}
		if len(path) == len(column) && strings.Join(path[:len(path)-1], ".") == strings.Join(column[:len(column)-1], ".") && (path[len(path)-1] == "*" || path[len(path)-1] == column[len(column)-1]) {
			return true
		}
	}
	return false
}

func splitSelectList(s string) ([]string, error) {
	var out []string
	start, depth := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				if i+1 < len(s) && s[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '[':
			quote = ']'
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
		if depth < 0 {
			break
		}
	}
	if quote != 0 || depth != 0 {
		return nil, fmt.Errorf("%w: invalid SELECT list", dbx.ErrUnsupportedFeature)
	}
	return append(out, strings.TrimSpace(s[start:])), nil
}

func selectIdentifier(s string) ([]string, bool) {
	parts, err := splitIdentifier(s)
	return parts, err == nil && len(parts) > 0
}

func splitIdentifier(s string) ([]string, error) {
	var parts []string
	s = strings.TrimSpace(s)
	for len(s) > 0 {
		var name string
		if s[0] == '"' || s[0] == '`' || s[0] == '[' {
			var quoted strings.Builder
			quote := s[0]
			if quote == '[' {
				quote = ']'
			}
			i := 1
			for ; i < len(s); i++ {
				if s[i] == quote {
					if i+1 < len(s) && s[i+1] == quote {
						quoted.WriteByte(quote)
						i++
						continue
					}
					break
				}
				quoted.WriteByte(s[i])
			}
			if i == len(s) {
				return nil, fmt.Errorf("unclosed identifier")
			}
			name = quoted.String()
			if name == "*" {
				return nil, fmt.Errorf("quoted wildcard column is unsupported")
			}
			s = strings.TrimSpace(s[i+1:])
		} else {
			i := 0
			for i < len(s) && s[i] != '.' {
				i++
			}
			name = strings.TrimSpace(s[:i])
			s = strings.TrimSpace(s[i:])
			if name != "*" {
				for j, r := range name {
					if r != '_' && !unicode.IsLetter(r) && !(j > 0 && unicode.IsDigit(r)) {
						return nil, fmt.Errorf("not an identifier")
					}
				}
			}
		}
		if name == "" {
			return nil, fmt.Errorf("empty identifier")
		}
		parts = append(parts, name)
		if len(s) == 0 {
			break
		}
		if s[0] != '.' || name == "*" {
			return nil, fmt.Errorf("not an identifier")
		}
		s = strings.TrimSpace(s[1:])
		if s == "" {
			return nil, fmt.Errorf("empty identifier")
		}
	}
	return parts, nil
}
