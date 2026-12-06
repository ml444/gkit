package config

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type testConfig struct {
	Anonymous
	disable       bool
	Debug         bool                   `env:"name=GKIT_CONFIG_DEBUG;default=false" json:"debug,omitempty" flag:"name=debug;default=true;usage='provide additional information or enable certain debugging'"`
	String        string                 `env:"name=GKIT_CONFIG_String;default=this_is_default"`
	UintPtr       *uint                  `env:"name=GKIT_CONFIG_UintPtr;default=123"`
	Uint          uint                   `env:"name=GKIT_CONFIG_Uint;default=123"`
	Uint8         uint8                  `env:"name=GKIT_CONFIG_Uint8;default=8"`
	Uint16        uint16                 `env:"name=GKIT_CONFIG_Uint16;default=16"`
	Uint32        uint32                 `env:"name=GKIT_CONFIG_Uint32;default=32"`
	Uint64        uint64                 `env:"name=GKIT_CONFIG_Uint64;default=64"`
	Int           int                    `env:"name=GKIT_CONFIG_Int;default=456"`
	Int8          int8                   `env:"name=GKIT_CONFIG_Int8;default=8"`
	Int16         int16                  `env:"name=GKIT_CONFIG_Int16;default=16"`
	Int32         int32                  `env:"name=GKIT_CONFIG_Int32;default=32"`
	Int64         int64                  `env:"name=GKIT_CONFIG_Int64;default=64"`
	Float32       float32                `env:"name=GKIT_CONFIG_Float32;default=3.14"`
	Float64       float64                `env:"name=GKIT_CONFIG_Float64;default=3.14"`
	GroupIDList   []uint32               `env:"name=GKIT_CONFIG_GROUP_ID_LIST;default=1,2"`
	GroupNameList []string               `env:"name=GKIT_CONFIG_GROUP_NAME_LIST;default=group1,group2"`
	Map           map[string]interface{} `env:"name=GKIT_CONFIG_MAP;default=a:1,b:2"`
	DBCfg         dbCfg
	DBCfgPtr      *dbCfg
	RedisCfg      struct {
		DB   int
		User string
		PWD  string
	}
}
type Anonymous struct {
	Account    []*string
	Password   []string
	permission uint64
}
type dbCfg struct {
	URI             string `json:"uri"`
	ConnMaxLifeTime int    `json:"conn_max_life_time" env:"name=CONN_MAX_LIFE_TIME"`
	ConnMaxIdleTime int    `json:"conn_max_idle_time"`
	MaxOpenConns    int    `json:"max_open_conns"`
	MaxIdleConns    int    `json:"max_idle_conns"`
	Acc             *Anonymous
}

func TestNewConfig(t *testing.T) {
	//cfg0 := InitConfig(testConfig{})
	//t.Log(cfg0)
	os.Setenv("CONN_MAX_LIFE_TIME", "1234567890")
	s1 := "fo"
	s2 := "ba"
	cfg := &testConfig{
		GroupNameList: []string{"${HOME}", "group2"},
		DBCfgPtr: &dbCfg{
			URI:             "This is a ${HOME} directory and it belongs to ${USER}.",
			ConnMaxLifeTime: 1,
			ConnMaxIdleTime: 2,
			MaxOpenConns:    3,
			MaxIdleConns:    4,
			Acc: &Anonymous{
				Account:    []*string{&s1, &s2},
				Password:   []string{s1, s2},
				permission: 0,
			},
		}}
	err := InitConfig(cfg)
	if err != nil {
		t.Error(err)
	}
	if cfg.Debug != true {
		t.Error("the flag default is not set correctly")
	}
	if cfg.String != "this_is_default" {
		t.Error("the env default is not set correctly")
	}
	if cfg.Uint != 123 {
		t.Error("the env default is not set correctly")
	}
	if reflect.DeepEqual(cfg.Map, map[string]interface{}{"a": 1, "b": 2}) {
		t.Error("the env default is not set correctly")
	}
	if cfg.GroupNameList[0] == "${HOME}" {
		t.Error("the env default is not set correctly")
	} else {
		t.Log(cfg.GroupNameList)
	}

	t.Log(cfg.DBCfgPtr.URI)
	if cfg.DBCfgPtr.URI == "This is a ${HOME} directory and it belongs to ${USER}." {
		t.Error("ReplaceEnvVariables failed")
	}
}

type Config1 struct {
	Debug     bool   `yaml:"debug" env:"name=DEBUG" flag:"name=debug;default=true;usage=provide additional information or enable certain debugging"`
	DeployEnv string `yaml:"deploy_env"`

	PProfCfg        *PProfCfg         `yaml:"pprof_cfg"`
	HTTPCfg         *HTTPCfg          `yaml:"http_cfg"`
	GrpcCfg         *GrpcCfg          `yaml:"grpc_cfg"`
	DBCfg           *DBCfg            `yaml:"db_cfg"`
	JobCfgList      []*ScheduleJobCfg `yaml:"job_cfg_list"`
	AccessKeyID     string            `yaml:"access_key_id" env:"name=ALIBABA_CLOUD_ACCESS_KEY_ID"`
	AccessKeySecret string            `yaml:"access_key_secret" env:"name=ALIBABA_CLOUD_ACCESS_KEY_SECRET"`
	MsgCfg          *MsgCfg           `yaml:"msg_cfg"`
	JWTCfg          *JWTCfg           `yaml:"jwt_cfg"`
}
type PProfCfg struct {
	EnablePprof bool   `yaml:"enable_pprof" env:"name=ENABLE_PPROF" flag:"name=enable_pprof;default=false;usage='enable APIs for pprof'"`
	PprofAddr   string `yaml:"pprof_addr" env:"name=PPROF_ADDR" flag:"name=pprof_addr;default=false;usage='pprof listen address'"`
}

type HTTPCfg struct {
	EnableHTTP           bool   `yaml:"enable_http" env:"name=ENABLE_HTTP" flag:"name=enable_http;default=false;usage='enable APIs for http'"`
	HTTPAddr             string `yaml:"http_addr" env:"name=HTTP_ADDR" flag:"name=http_addr;default=false;usage='HTTP listen address'"`
	Timeout              int    `yaml:"timeout"`
	TLSCertFile          string `yaml:"tls_cert_file"`
	TLSKeyFile           string `yaml:"tls_key_file"`
	RouterPathPrefix     string `yaml:"router_path_prefix"`
	RouterStrictSlash    bool   `yaml:"router_strict_slash"`
	RouterSkipClean      bool   `yaml:"router_skip_clean"`
	RouterUseEncodedPath bool   `yaml:"router_use_encoded_path"`
}
type GrpcCfg struct {
	EnableGRPC   bool   `yaml:"enable_grpc" env:"name=ENABLE_GRPC" flag:"name=enable_grpc;default=false;usage=enable APIs for grpc"`
	EnableHealth bool   `yaml:"enable_health" env:"name=ENABLE_GRPC_HEALTH" flag:"name=enable_health;default=false;usage='enable APIs for grpc health'"`
	GRPCAddr     string `yaml:"grpc_addr" env:"name=GRPC_ADDR" flag:"name=grpc_addr;default=false;usage='gRPC listen address'"`
	TLSCertFile  string `yaml:"tls_cert_file"`
	TLSKeyFile   string `yaml:"tls_key_file"`
}
type DBCfg struct {
	DBURI           string `yaml:"db_uri" env:"name=SERVICE_DB_URI"`
	ConnMaxLifeTime int    `yaml:"connmaxlifetime"` // 连接池中每个连接的最大生存时间，单位秒。
	ConnMaxIdleTime int    `yaml:"connmaxidletime"` // 连接池中每个连接的最大空闲时间，单位秒。
	MaxOpenConns    int    `yaml:"maxopenconns"`    // 连接池中允许同时打开的最大连接数
	MaxIdleConns    int    `yaml:"maxidleconns"`    // 连接池中允许存在的最大空闲连接数
}

type ScheduleJobCfg struct {
	JobName  string `yaml:"job_name"`
	Interval int    `yaml:"interval"`
	AtTime   string `yaml:"at_time"`
	CronExp  string `yaml:"cron_exp"`
}

type MsgCfg struct {
	RequestURL     string   `yaml:"agent_url"`
	EnableTestSend bool     `yaml:"enable_test_send"`
	TestGroups     []string `yaml:"test_mango_groups"`
}
type JWTCfg struct {
	Secret string `yaml:"secret"`
}

func TestConfig1(t *testing.T) {
	cfg := Config1{}
	err := InitConfig(&cfg)
	if err != nil {
		t.Error(err)
	}
	t.Log(cfg.Debug)
}

func TestWalk(t *testing.T) {
	type args struct {
		c  any
		fn func(k string, v any) error
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "ok",
			args: args{
				c: &testConfig{Debug: true},
				fn: func(k string, v any) error {
					t.Logf("key: %s, value: %v \n", k, v)
					return nil
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := Walk(tt.args.c, tt.args.fn); (err != nil) != tt.wantErr {
				t.Errorf("Walk() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

type Inner struct {
	Name *string
	Age  *int
}

type TestStruct struct {
	Field1 string
	Field2 *string
	Slice  []string
	Inner  *Inner
}

func strptr(s string) *string { return &s }
func intptr(i int) *int       { return &i }

func TestBuildMap_BasicStruct(t *testing.T) {
	cfg := TestStruct{}

	p := reflect.ValueOf(&cfg).Elem()
	proc := &Processor{m: make(map[string]*Value)}

	if err := proc.buildMap("", p); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 验证 Field1 初始化为 ""（zero value）
	v1 := proc.m["Field1"].value.(string)
	if v1 != "" {
		t.Errorf("expected Field1 zero value, got %q", v1)
	}
}

func TestBuildMap_StringPointerInit(t *testing.T) {
	cfg := TestStruct{Field2: nil}

	p := reflect.ValueOf(&cfg).Elem()
	proc := &Processor{m: make(map[string]*Value)}

	if err := proc.buildMap("", p); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 指针字段应该初始化，并且在 map 中值为 ""
	v2 := proc.m["Field2"].value.(string)
	if v2 != "" {
		t.Errorf("expected Field2 zero string, got %q", v2)
	}
}

func TestBuildMap_SliceString(t *testing.T) {
	cfg := TestStruct{Slice: []string{"A", ""}}

	p := reflect.ValueOf(&cfg).Elem()
	proc := &Processor{m: make(map[string]*Value)}

	if err := proc.buildMap("", p); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	gotSlice, ok := proc.m["Slice"].value.([]string)
	if !ok {
		t.Fatal("expected []string in map")
	}

	if gotSlice[0] != "A" || gotSlice[1] != "" {
		t.Errorf("slice content mismatch: got %v", gotSlice)
	}
}

func TestBuildMap_NestedStruct(t *testing.T) {
	cfg := TestStruct{
		Inner: &Inner{Name: strptr("X")},
	}

	p := reflect.ValueOf(&cfg).Elem()
	proc := &Processor{m: make(map[string]*Value)}

	if err := proc.buildMap("", p); err != nil {
		t.Fatalf("unexpected error %v", err)
	}

	// Nested 字段 Field: Inner.Name
	val, ok := proc.m["Inner"+delimiter+"Name"].value.(string)
	if !ok {
		t.Errorf("expected string for nested field, got %T", proc.m["Inner"+delimiter+"Name"].value)
	}
	if val != "X" {
		t.Errorf("expected X, got %q", val)
	}
}

type priorityConfig struct {
	Debug bool `env:"name=GKIT_PRIORITY_DEBUG;default=true" flag:"name=debug;default=true;usage=debug flag"`
}

func TestInitConfig_CommandLineZeroOverridesEnv(t *testing.T) {
	t.Setenv("GKIT_PRIORITY_DEBUG", "true")
	cfg := &priorityConfig{}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	err := InitConfig(
		cfg,
		WithFlagSet(fs),
		WithArgs([]string{"--debug=false"}),
	)
	if err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Debug {
		t.Fatalf("expected command line value false to win over env, got true")
	}
}

type envPrefixConfig struct {
	Port int
}

func TestInitConfig_WithEnvKeyPrefix(t *testing.T) {
	t.Setenv("APP_PORT", "9090")
	cfg := &envPrefixConfig{}
	err := InitConfig(cfg, WithEnvKeyPrefix("APP_"))
	if err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Port != 9090 {
		t.Fatalf("expected Port=9090, got %d", cfg.Port)
	}
}

type envTagEqualConfig struct {
	Token string `env:"name=GKIT_ENV_TOKEN;default=a=b=c"`
}

func TestInitConfig_EnvDefaultSupportsEquals(t *testing.T) {
	cfg := &envTagEqualConfig{}
	err := InitConfig(cfg)
	if err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Token != "a=b=c" {
		t.Fatalf("expected token default to preserve '=', got %q", cfg.Token)
	}
}

func TestInitConfig_FileFlagIgnoreUnknownArgs(t *testing.T) {
	cfg := &envPrefixConfig{}
	err := InitConfig(
		cfg,
		WithFileFlag("config"),
		WithArgs([]string{"--unknown=1"}),
	)
	if err != nil {
		t.Fatalf("expected unknown args ignored by file flag parser, got %v", err)
	}
}

type sameFlagConfigA struct {
	Name string `flag:"name=name;default=alice;usage=name flag"`
}

type sameFlagConfigB struct {
	Name string `flag:"name=name;default=bob;usage=name flag"`
}

func TestInitConfig_DuplicateFlagNameAcrossProcessors(t *testing.T) {
	cfgA := &sameFlagConfigA{}
	cfgB := &sameFlagConfigB{}

	err := InitConfig(
		cfgA,
		WithFlagSet(flag.NewFlagSet("a", flag.ContinueOnError)),
		WithArgs([]string{"--name=tom"}),
	)
	if err != nil {
		t.Fatalf("InitConfig cfgA failed: %v", err)
	}

	err = InitConfig(
		cfgB,
		WithFlagSet(flag.NewFlagSet("b", flag.ContinueOnError)),
		WithArgs([]string{"--name=jerry"}),
	)
	if err != nil {
		t.Fatalf("InitConfig cfgB failed: %v", err)
	}

	if cfgA.Name != "tom" || cfgB.Name != "jerry" {
		t.Fatalf("expected independent flag parsing, got cfgA=%q cfgB=%q", cfgA.Name, cfgB.Name)
	}
}

type envShorthandConfig struct {
	Token string `env:"TOKEN; default=abc"`
}

type envExplicitNameConfig struct {
	Token string `env:"name=TOKEN; default=abc"`
}

func TestInitConfig_EnvShorthandName(t *testing.T) {
	t.Setenv("TOKEN", "from-env")
	cfg := &envShorthandConfig{}
	if err := InitConfig(cfg); err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Token != "from-env" {
		t.Fatalf("expected env value from-env, got %q", cfg.Token)
	}
}

func TestInitConfig_EnvShorthandNameDefault(t *testing.T) {
	t.Setenv("TOKEN", "")
	if err := os.Unsetenv("TOKEN"); err != nil {
		t.Fatal(err)
	}
	cfg := &envShorthandConfig{}
	if err := InitConfig(cfg); err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Token != "abc" {
		t.Fatalf("expected default abc, got %q", cfg.Token)
	}
}

func TestInitConfig_EnvExplicitName(t *testing.T) {
	t.Setenv("TOKEN", "explicit-env")
	cfg := &envExplicitNameConfig{}
	if err := InitConfig(cfg); err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Token != "explicit-env" {
		t.Fatalf("expected env value explicit-env, got %q", cfg.Token)
	}
}

type flagShorthandConfig struct {
	Token string `flag:"token; default=abc; usage=bot token"`
}

type flagExplicitNameConfig struct {
	Token string `flag:"name=token; default=abc; usage=bot token"`
}

func TestInitConfig_FlagShorthandName(t *testing.T) {
	cfg := &flagShorthandConfig{}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	if err := InitConfig(cfg, WithFlagSet(fs), WithArgs([]string{"--token=from-flag"})); err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Token != "from-flag" {
		t.Fatalf("expected flag value from-flag, got %q", cfg.Token)
	}
}

func TestInitConfig_FlagExplicitName(t *testing.T) {
	cfg := &flagExplicitNameConfig{}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	if err := InitConfig(cfg, WithFlagSet(fs), WithArgs([]string{"--token=from-flag"})); err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if cfg.Token != "from-flag" {
		t.Fatalf("expected flag value from-flag, got %q", cfg.Token)
	}
}

func TestParseStructTagOptions(t *testing.T) {
	tests := []struct {
		name    string
		values  []string
		want    tagOptions
		wantErr bool
	}{
		{
			name:   "env shorthand with default",
			values: []string{"TOKEN", "default=abc"},
			want:   tagOptions{name: "TOKEN", defaultStr: "abc"},
		},
		{
			name:   "explicit name with default",
			values: []string{"name=TOKEN", "default=abc"},
			want:   tagOptions{name: "TOKEN", defaultStr: "abc"},
		},
		{
			name:   "flag shorthand with usage",
			values: []string{"token", "default=abc", "usage=bot token"},
			want:   tagOptions{name: "token", defaultStr: "abc", usage: "bot token"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseStructTagOptions(tt.values)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseStructTagOptions() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("parseStructTagOptions() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
func TestTypedConfigAndNegativeFlags(t *testing.T) {
	type count int32
	type cfg struct {
		Timeout *time.Duration  `env:"GKIT_TEST_DURATION;default=2s" flag:"timeout"`
		Expires time.Duration   `flag:"expires"`
		Count   count           `env:"GKIT_TEST_COUNT;default=7" flag:"count"`
		Name    *string         `env:"GKIT_TEST_NAME;default=default"`
		Values  map[string]*int `env:"GKIT_TEST_VALUES;default=x:12"`
	}
	t.Setenv("GKIT_TEST_NAME", "environment")
	c := cfg{}
	if err := InitConfig(&c, WithArgs([]string{"--timeout", "-3s", "--expires", "-5s", "--count", "-4"}), WithFlagSet(flag.NewFlagSet("test", flag.ContinueOnError))); err != nil {
		t.Fatal(err)
	}
	if *c.Timeout != -3*time.Second || c.Expires != -5*time.Second || c.Count != -4 || *c.Name != "environment" || *c.Values["x"] != 12 {
		t.Fatalf("unexpected config: %+v", c)
	}
	if err := InitConfig(&cfg{}, WithArgs([]string{"--count", "99999999999"})); err == nil {
		t.Fatal("overflow must fail")
	}
}

type reviewJSONLoader struct{}

func (reviewJSONLoader) Unmarshal(b []byte, v interface{}) (map[string]bool, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return nil, err
	}
	present := make(map[string]bool, len(raw))
	collectTestPresence(reflect.TypeOf(v), raw, "", present)
	return present, nil
}

func collectTestPresence(t reflect.Type, raw map[string]json.RawMessage, prefix string, out map[string]bool) {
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
				collectTestPresence(ft, child, key, out)
			}
		}
	}
}

func TestRegressionFileZeroPriority(t *testing.T) {
	t.Setenv("GKIT_REVIEW_FILE_ZERO", "")
	os.Unsetenv("GKIT_REVIEW_FILE_ZERO")
	var c struct {
		Debug bool `json:"debug" env:"GKIT_REVIEW_FILE_ZERO;default=true"`
	}
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"debug":false}`), 0600)
	if err := InitConfig(&c, WithArgs(nil), WithFilePath(p), WithFileLoader(reviewJSONLoader{})); err != nil {
		t.Fatal(err)
	}
	if c.Debug {
		t.Fatal("file debug=false overwritten by tag default=true")
	}
}

func TestFileDefaultsEnvAndFlagsPriority(t *testing.T) {
	t.Setenv("GKIT_PRIORITY_VALUE", "")
	os.Unsetenv("GKIT_PRIORITY_VALUE")
	type config struct {
		Value  int    `json:"value" env:"GKIT_PRIORITY_VALUE;default=7" flag:"value;default=9"`
		Name   string `json:"name" env:"GKIT_PRIORITY_NAME;default=default"`
		Items  []int  `json:"items" env:"GKIT_PRIORITY_ITEMS;default=1,2"`
		Nested *struct {
			Value int `json:"value" flag:"nested;default=8"`
		} `json:"nested"`
	}
	for _, name := range []string{"GKIT_PRIORITY_NAME", "GKIT_PRIORITY_ITEMS"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(`{"value":0,"name":"","items":[],"nested":{"value":0}}`), 0600); err != nil {
		t.Fatal(err)
	}
	load := func(args ...string) config {
		t.Helper()
		var c config
		if err := InitConfig(&c, WithArgs(args), WithFilePath(p), WithFileLoader(reviewJSONLoader{})); err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := load()
	if c.Value != 0 || c.Name != "" || len(c.Items) != 0 || c.Nested == nil || c.Nested.Value != 0 {
		t.Fatalf("file zeros lost: %+v", c)
	}
	t.Setenv("GKIT_PRIORITY_VALUE", "3")
	if c = load(); c.Value != 3 {
		t.Fatal(c.Value)
	}
	if c = load("--value=0", "--nested=-2"); c.Value != 0 || c.Nested.Value != -2 {
		t.Fatalf("flags did not win: %+v", c)
	}
	var defaults config
	os.Unsetenv("GKIT_PRIORITY_VALUE")
	if err := InitConfig(&defaults, WithArgs(nil)); err != nil {
		t.Fatal(err)
	}
	if defaults.Value != 9 || defaults.Name != "default" || len(defaults.Items) != 2 {
		t.Fatalf("defaults lost: %+v", defaults)
	}
}

func defaultsFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFileMapExcludesTagDefaults(t *testing.T) {
	t.Setenv("GKIT_MAP_DEFAULTS", "")
	if err := os.Unsetenv("GKIT_MAP_DEFAULTS"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		file    string
		initial map[string]int
		want    map[string]int
	}{
		{"provided", `{"values":{"a":9}}`, nil, map[string]int{"a": 9}},
		{"empty", `{"values":{}}`, nil, map[string]int{}},
		{"missing", `{}`, nil, map[string]int{"a": 1, "b": 2}},
		{"native merge with initial values", `{"values":{"a":9}}`, map[string]int{"old": 7}, map[string]int{"old": 7, "a": 9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg struct {
				Values map[string]int `json:"values" env:"GKIT_MAP_DEFAULTS;default=a:1,b:2"`
			}
			cfg.Values = tc.initial
			if err := InitConfig(&cfg, WithArgs(nil), WithFilePath(defaultsFile(t, tc.file)), WithFileLoader(reviewJSONLoader{})); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cfg.Values, tc.want) {
				t.Fatalf("got %v, want %v", cfg.Values, tc.want)
			}
		})
	}
}

func TestUnusedDefaultsDoNotFail(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		args []string
		env  string
		set  bool
		want int
	}{
		{name: "file", file: `{"value":8}`, want: 8},
		{name: "environment", env: "8", set: true, want: 8},
		{name: "environment zero", env: "0", set: true},
		{name: "explicit flag", args: []string{"--value=8"}, want: 8},
		{name: "explicit flag zero", args: []string{"--value=0"}},
		{name: "flag over environment", args: []string{"--value=0"}, env: "8", set: true},
		{name: "flag over file", file: `{"value":8}`, args: []string{"--value=0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GKIT_UNUSED_DEFAULTS", tc.env)
			if !tc.set {
				if err := os.Unsetenv("GKIT_UNUSED_DEFAULTS"); err != nil {
					t.Fatal(err)
				}
			}
			var cfg struct {
				Value int `json:"value" flag:"value;default=bad" env:"GKIT_UNUSED_DEFAULTS;default=also-bad"`
			}
			opts := []OptionFunc{WithArgs(tc.args)}
			if tc.file != "" {
				opts = append(opts, WithFilePath(defaultsFile(t, tc.file)), WithFileLoader(reviewJSONLoader{}))
			}
			if err := InitConfig(&cfg, opts...); err != nil {
				t.Fatal(err)
			}
			if cfg.Value != tc.want {
				t.Fatalf("got %d, want %d", cfg.Value, tc.want)
			}
		})
	}
}

func TestDefaultSelection(t *testing.T) {
	t.Setenv("GKIT_NEEDED_DEFAULTS", "")
	if err := os.Unsetenv("GKIT_NEEDED_DEFAULTS"); err != nil {
		t.Fatal(err)
	}
	var flagFirst struct {
		Value int `flag:"value;default=9" env:"GKIT_NEEDED_DEFAULTS;default=bad"`
	}
	if err := InitConfig(&flagFirst, WithArgs(nil)); err != nil || flagFirst.Value != 9 {
		t.Fatalf("flag default: %+v, %v", flagFirst, err)
	}
	var zeroFlag struct {
		Value int `flag:"value;default=0" env:"GKIT_NEEDED_DEFAULTS;default=7"`
	}
	if err := InitConfig(&zeroFlag, WithArgs(nil)); err != nil || zeroFlag.Value != 7 {
		t.Fatalf("env default after zero flag default: %+v, %v", zeroFlag, err)
	}
	var needed struct {
		Value int `flag:"value;default=bad"`
	}
	if err := InitConfig(&needed, WithArgs(nil)); err == nil {
		t.Fatal("invalid default must fail when it is actually needed")
	}
	var ignored struct {
		Value int `flag:"value;default=bad" env:"GKIT_NEEDED_DEFAULTS;default=7"`
	}
	if err := InitConfig(&ignored, WithArgs(nil), WithIgnoreError(true)); err != nil || ignored.Value != 7 {
		t.Fatalf("ignored invalid flag default: %+v, %v", ignored, err)
	}
	var badFile struct {
		Value int `json:"value" flag:"value;default=bad"`
	}
	if err := InitConfig(&badFile, WithArgs([]string{"--value=8"}), WithFilePath(defaultsFile(t, `{"value":"invalid"}`)), WithFileLoader(reviewJSONLoader{})); err == nil {
		t.Fatal("file decoding errors must still fail")
	}
}

type overwritingDefaultsLoader struct {
	target any
	calls  int
}

func (l *overwritingDefaultsLoader) Unmarshal(data []byte, out any) (map[string]bool, error) {
	l.calls++
	if out != l.target {
		return nil, errors.New("loader did not receive the original target")
	}
	reflect.ValueOf(out).Elem().SetZero()
	if err := json.Unmarshal(data, out); err != nil {
		return nil, err
	}
	return map[string]bool{}, nil
}

func TestDefaultSelectionWithSharedFlagSet(t *testing.T) {
	type config struct {
		Value int `flag:"value;default=9"`
	}
	fs := flag.NewFlagSet("defaults", flag.ContinueOnError)
	first, second, third := config{}, config{}, config{}
	if err := InitConfig(&first, WithFlagSet(fs), WithArgs([]string{"--value=8"})); err != nil {
		t.Fatal(err)
	}
	if err := InitConfig(&second, WithFlagSet(fs), WithArgs(nil)); err != nil {
		t.Fatal(err)
	}
	if err := InitConfig(&third, WithFlagSet(fs), WithArgs([]string{"--value=0"})); err != nil {
		t.Fatal(err)
	}
	if first.Value != 8 || second.Value != 9 || third.Value != 0 {
		t.Fatalf("stale flag binding or explicit marker: %+v %+v %+v", first, second, third)
	}
	var duplicate struct {
		First  int `flag:"value;default=1"`
		Second int `flag:"value;default=2"`
	}
	if err := InitConfig(&duplicate, WithArgs([]string{"--value=0"})); err != nil {
		t.Fatal(err)
	}
	if duplicate.First != 0 || duplicate.Second != 2 {
		t.Fatalf("first flag binding must win: %+v", duplicate)
	}
}

func TestDefaultsAllowLoaderToOverwriteOriginalTarget(t *testing.T) {
	t.Setenv("GKIT_LOADER_DEFAULTS", "")
	if err := os.Unsetenv("GKIT_LOADER_DEFAULTS"); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Name   string
		Values map[string]int `json:"values" env:"GKIT_LOADER_DEFAULTS;default=a:1,b:2"`
		Nested *struct {
			Value int `json:"value" flag:"value;default=bad"`
		} `json:"nested"`
	}
	cfg.Name = "initial"
	loader := &overwritingDefaultsLoader{target: &cfg}
	err := InitConfig(&cfg, WithArgs([]string{"--value=7"}), WithFilePath(defaultsFile(t, `{"values":{"a":9},"nested":{"value":8}}`)), WithFileLoader(loader))
	if err != nil || loader.calls != 1 || cfg.Name != "" || !reflect.DeepEqual(cfg.Values, map[string]int{"a": 9}) || cfg.Nested == nil || cfg.Nested.Value != 7 {
		t.Fatalf("loader overwrite or flag binding changed: %+v, calls=%d, %v", cfg, loader.calls, err)
	}
}
