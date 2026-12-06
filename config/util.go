package config

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// parseDuration accepts a Go duration string (e.g. "30s", "1h30m") and falls
// back to interpreting a bare integer as nanoseconds.
func parseDuration(s string) (time.Duration, error) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", s, err)
	}
	return time.Duration(n), nil
}

// str2Any Only the type of the base is processed and converted
func str2Any(s string, t reflect.Type) (any, error) {
	v, err := parseConfigValue(s, t)
	if err != nil {
		return nil, err
	}
	return v.Interface(), nil
}
func parseConfigValue(s string, t reflect.Type) (reflect.Value, error) {
	v := reflect.New(t).Elem()
	if s == "" {
		return v, nil
	}
	if t.Kind() == reflect.Ptr {
		inner, err := parseConfigValue(s, t.Elem())
		if err != nil {
			return v, err
		}
		v.Set(reflect.New(t.Elem()))
		v.Elem().Set(inner)
		return v, nil
	}
	if t == reflect.TypeOf(time.Duration(0)) {
		d, err := parseDuration(s)
		if err != nil {
			return v, err
		}
		v.SetInt(int64(d))
		return v, nil
	}
	switch t.Kind() {
	case reflect.String:
		v.SetString(strings.TrimSpace(s))
	case reflect.Bool:
		x, err := strconv.ParseBool(s)
		if err != nil {
			return v, err
		}
		v.SetBool(x)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		x, err := strconv.ParseInt(s, 10, t.Bits())
		if err != nil {
			return v, err
		}
		v.SetInt(x)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		x, err := strconv.ParseUint(s, 10, t.Bits())
		if err != nil {
			return v, err
		}
		v.SetUint(x)
	case reflect.Float32, reflect.Float64:
		x, err := strconv.ParseFloat(s, t.Bits())
		if err != nil {
			return v, err
		}
		v.SetFloat(x)
	case reflect.Slice:
		parts := strings.Split(s, ",")
		v = reflect.MakeSlice(t, len(parts), len(parts))
		for i, part := range parts {
			x, err := parseConfigValue(part, t.Elem())
			if err != nil {
				return v, err
			}
			v.Index(i).Set(x)
		}
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return v, fmt.Errorf("config: map key must be string")
		}
		v = reflect.MakeMap(t)
		for _, part := range strings.Split(s, ",") {
			key, val, ok := strings.Cut(part, ":")
			if !ok {
				return v, fmt.Errorf("config: map value must be key:value")
			}
			x, err := parseConfigValue(val, t.Elem())
			if err != nil {
				return v, err
			}
			k := reflect.New(t.Key()).Elem()
			k.SetString(key)
			v.SetMapIndex(k, x)
		}
	case reflect.Interface:
		x := reflect.ValueOf(inferScalar(s))
		if !x.Type().AssignableTo(t) {
			return v, fmt.Errorf("config: unsupported interface %s", t)
		}
		v.Set(x)
	default:
		return v, fmt.Errorf("config: unsupported type %s", t)
	}
	return v, nil
}

func inferScalar(s string) any {
	if b, err := strconv.ParseBool(s); err == nil && (s == "true" || s == "false") {
		return b
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

// ReplaceEnvVariables Find an environment variable in a string and replace it with its value
func ReplaceEnvVariables(input string) string {
	if input == "" {
		return input
	}
	// Define a regular expression to match environment variables of the form ${ENV_VAR}
	envVariableRegex := configEnvPattern

	// Replace the function and get its value based on the matched environment variable
	replacer := func(match string) string {
		envVariableName := strings.Trim(match, "${}")
		envVariableValue := os.Getenv(envVariableName)
		return envVariableValue
	}

	// Use the replacement function to replace all matching environment variables
	output := envVariableRegex.ReplaceAllStringFunc(input, replacer)

	return output
}

var configEnvPattern = regexp.MustCompile(`\$\{([^\}]+)\}`)
