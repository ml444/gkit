# config

config模块用于从命令行、环境变量、配置文件中读取配置信息，配置文件支持多种配置格式，如json、yaml、ini、toml等。
并且在设置读取命令行和环境变量时可以配置其默认值（通过结构体的Tag来设置其默认值），当配置文件中没有配置时，会使用默认值。

其读取配置文件的优先级为：`命令行（显式输入，包含零值） > 环境变量 > 配置文件 > 命令行默认值(Tag非零默认值) > 环境变量默认值(Tag非零默认值) > 字段零值`
。
如果命令行显式设置了零值，该零值仍然优先于环境变量。
零值的优先级虽然最低但提供了最低的保障（防止nil），即如果配置文件中没有配置，且命令行和环境变量中也没有配置，则使用字段的零值。
默认情况下，config设置的结构体必须时可导出的，非导出的字段将会被忽略，且所有未被设置默认值的字段(包括嵌套结构体)。
都会初始化为零值，防止nil的出现。

## 字段来源与文件 loader

先调用文件 loader，再读取环境变量并绑定、解析 flag，最后对需要回退的零值字段选择 tag 默认值。默认值不会在读文件前写入目标对象。

例如 map 默认值为 `a:1,b:2`，文件提供 `{"values":{"a":9}}` 时，不会混入默认条目 `b:2`。文件提供非 nil 的空 map 时也不填默认值；字段缺失且仍为 nil 时才使用 map 默认值。与调用方已有 map 的合并方式遵循 loader 原生行为。

默认值只在实际需要时转换：文件已提供数值 `8`，或者显式 flag、环境变量已提供值时，非法 tag 默认值 `bad` 不会阻断加载。显式 flag 和环境变量的零值同样阻止默认值回退；真正需要的非法默认值仍返回错误，`WithIgnoreError(true)` 沿用原错误忽略策略。

`FileLoader.Unmarshal` 接口不变，只调用一次，直接接收原配置对象，允许合并、覆盖或整体重建；不会恢复被 loader 清掉的初始值。没有新增存在性接口或自定义 loader 迁移要求。当前接口不能区分文件中的显式零值与缺失字段，文件的 `false`、`0`、空字符串和 null 继续沿用原有零值回退规则。

## 快速使用
自定义一个config结构体，然后调用`config.InitConfig`方法，传入配置结构体的指针，即可返回一个已经从命令行、环境变量以及配置文件中设置值的结构体指针。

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
	Password string `env:"name=GKIT_CONFIG_DB_PASSWORD;default=root" sensitive:"true"`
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

## 输出脱敏

在敏感字段上添加 `sensitive:"true"`，打印时显式调用 `config.Redact`：

```go
type Config struct {
	Password string `json:"password" yaml:"password" env:"name=PASSWORD" flag:"name=password;default=xxxx" sensitive:"true"`
}

cfg := &Config{Password: "real-password"}
fmt.Printf("%+v\n", config.Redact(cfg)) // &{Password:***}
redacted := config.Redact(cfg).(*Config) // 返回值仍然是 *Config。
// cfg.Password 仍然是 "real-password"，业务代码可正常使用。
```

`config.Redact` 无需先调用 `InitConfig`，返回与输入类型及结构相同的脱敏副本。可将结果传给日志或编码器，编码器继续遵循原结构体的 tag：

```go
log.Info(config.Redact(cfg))
data, err := json.Marshal(config.Redact(cfg)) // {"password":"***"}
// 也可使用 yaml.Marshal(config.Redact(cfg))。
```

- 被标记的导出字符串字段（包括自定义字符串类型）替换为 `"***"`，非 nil 指针或接口内的字符串同样处理。其他被标记字段设为其类型的零值，例如 `int` 变为 `0`、`bool` 变为 `false`、map/切片/结构体指针变为 nil。nil 指针和 nil 接口保持 nil。
- 结构体、匿名字段、指针、接口、切片、数组和 map 保留原类型与层级；未标记字段的值保持不变，包括 `time.Duration`、`time.Time`、NaN/Inf 等。
- 导出字段中的指针、切片、数组及 map 的值递归复制，修改这些副本不会影响原配置。重复引用复用副本，循环引用保留，因此编码器仍可能按原有规则拒绝循环数据。
- 非导出字段、map 的键、函数、通道和 unsafe 指针按原值保留，其中的引用可能仍与原对象共享。
- 只有 `sensitive:"true"` 触发脱敏，字段名称及其他 tag 不参与敏感性判断。复制过程不调用自定义格式化或序列化方法；返回值保留原类型的方法，后续打印或编码会正常调用这些方法。

脱敏通过 `config.Redact` 显式触发。直接打印或序列化原配置仍会输出真实值，`InitConfig` 和 `Walk` 的行为保持不变。

## 注意

`map[string]interface{}`类型的字段设置默认值时，无法判断`interface{}`的类型，所以其值为字符串类型。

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
