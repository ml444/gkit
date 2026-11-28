# config
The config module is used to read configuration information from the command 
line, environment variables, and configuration files. Configuration files 
support multiple configuration formats, such as json, yaml, ini, toml, etc.
And when setting up and reading the command line and environment variables, 
you can configure their default values (set their default values through the 
Tag of the structure). When there is no configuration in the configuration 
file, the default value will be used.

Its priority for reading configuration files is: 
`Command line (explicit input, including zero values) > Environment variables > Configuration file > Command line default value (Tag non-zero default value) > Environment variable default value (Tag non-zero default value) > Field zero value`.
If the command line explicitly sets a zero value, that value still takes precedence.
Although the zero value has the lowest priority, it provides the lowest 
guarantee (preventing nil), that is, if there is no configuration in the 
configuration file, and there is no configuration in the command line and 
environment variables, the zero value of the field is used.
By default, the structure set by config must be exportable, non-exported 
fields will be ignored, and all fields that do not have default values 
set (including nested structures).
Will be initialized to zero value to prevent the occurrence of nil.

## Field presence and file loaders

The file loader runs first, followed by environment loading and flag binding/parsing. Tag defaults are selected afterward for zero fields that still need a fallback; they are never seeded before decoding.

For a map default of `a:1,b:2`, a file containing `{"values":{"a":9}}` does not acquire the default entry `b:2`. A non-nil empty map also blocks defaults; a missing map that remains nil receives its default. Merging with a caller's existing map follows the loader's native behavior.

Defaults are converted only when needed. A file value of `8`, an explicit flag, or an environment value prevents an unused invalid tag default such as `bad` from failing loading. Explicit flag/environment zero values also block defaults. Invalid defaults that are actually needed still return errors under the existing `WithIgnoreError` policy.

`FileLoader.Unmarshal` is unchanged and called once with the original target. It may merge, overwrite or rebuild that object; cleared initial values are not restored. No presence interface or custom-loader migration is required. The current interface cannot distinguish explicit file zero values from missing fields, so file `false`, `0`, empty strings and null retain the existing zero-value fallback behavior.

## QUICK TO USE
Customize a config structure, then call the `config.Init Config` method 
and pass in the pointer of the configuration structure, which will return 
a structure pointer with values set from the command line, environment 
variables and configuration files.
```go
package main

import (
	"time"
	"github.com/ml444/gkit/config"
)

type CustomCfg struct {
	Str      string        `env:"name=GKIT_CONFIG_STR;default=hello"`
	Int      int           `env:"name=GKIT_CONFIG_INT;default=1"`
	Duration time.Duration `env:"name=GKIT_CONFIG_DURATION;default=1s"`
	DBCfg    DBConfig      `env:"name=GKIT_CONFIG_DB"`
}
type DBConfig struct {
	Host     string `env:"name=GKIT_CONFIG_DB_HOST;default=localhost"`
	Username string `env:"name=GKIT_CONFIG_DB_USERNAME;default=root"`
	Port     int    `env:"name=GKIT_CONFIG_DB_PORT;default=3306"`
	Password string `env:"name=GKIT_CONFIG_DB_PASSWORD;default=root"`
}

func main() {
	cfg := &CustomCfg{}
	var _, _ = config.InitConfig(cfg)
	if cfg.DBCfg.Port == 3306 {
        panic("error")
    }

	// OR load config from file
	var _, _ = config.InitConfig(cfg, config.WithFilePath("/your/path/config.json"))
	if cfg.DBCfg.Port == 3306 {
		panic("error")
	}
}
```

## Redacting output

Mark sensitive fields with `sensitive:"true"` and explicitly call `config.Redact` when printing:

```go
type Config struct {
	Password string `json:"password" yaml:"password" env:"name=PASSWORD" flag:"name=password;default=xxxx" sensitive:"true"`
}

cfg := &Config{Password: "real-password"}
fmt.Printf("%+v\n", config.Redact(cfg)) // &{Password:***}
redacted := config.Redact(cfg).(*Config) // The result is still a *Config.
// cfg.Password is still "real-password" for application use.
```

`config.Redact` returns a copy with the same type and structure as its input and does not require `InitConfig`.
Pass the result to a logger or encoder; encoders continue to follow the original struct tags:

```go
log.Info(config.Redact(cfg))
data, err := json.Marshal(config.Redact(cfg)) // {"password":"***"}
// yaml.Marshal(config.Redact(cfg)) also works.
```

- Marked exported strings, including named string types and strings held through non-nil pointers or interfaces, become `"***"`. Other marked fields become their type's zero value: for example, `int` becomes `0`, `bool` becomes `false`, and maps, slices, or struct pointers become nil. Nil pointers and interfaces remain nil.
- Structs, embedded fields, pointers, interfaces, slices, arrays, and maps retain their original types and nesting. Unmarked values are preserved, including `time.Duration`, `time.Time`, and NaN/Inf.
- Pointers, slices, arrays, and map values within exported fields are copied recursively so modifying these copies does not affect the original. Repeated references reuse copies, and cycles are retained; encoders can still reject cyclic data under their normal rules.
- Unexported fields, map keys, functions, channels, and unsafe pointers retain their original values. References within these values may still be shared with the original.
- Only `sensitive:"true"` triggers masking; field names and other tags do not determine sensitivity. Copying does not call custom formatting or marshaling methods. The result retains the original type's methods, which are invoked normally when printing or encoding it.

Redaction requires an explicit `config.Redact` call. Printing or encoding the original configuration still exposes its actual values. `InitConfig` and `Walk` retain their existing behavior.

## Notice

When setting a default value for a field of type `map[string]interface{}`, 
the type of `interface{}` cannot be determined, so its value is of string type.

```go
package main

import (
	"os"
	"github.com/ml444/gkit/config"
)

type Cfg struct {
	Map map[string]interface{} `env:"name=GKIT_CONFIG_MAP;default=a:1,b:2"`
}

var _, _ = config.InitConfig(&Cfg{})

// return &Cfg{Map: map[string]interface{}{"a": "11", "b": "22"}}

// OR
func main() {
	_ = os.Setenv("GKIT_CONFIG_MAP", "a:11,b:22")
}

// return &Cfg{Map: map[string]interface{}{"a": "11", "b": "22"}}

```
