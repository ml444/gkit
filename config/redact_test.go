package config

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

type redactCredentials struct {
	User     string `json:"user" yaml:"user"`
	Password string `json:"password" yaml:"password" sensitive:"true"`
}

func TestRedactSensitiveFields(t *testing.T) {
	type secret string
	type config struct {
		Password string            `sensitive:"true"`
		Empty    string            `sensitive:"true"`
		Named    secret            `sensitive:"true"`
		Pointer  *secret           `sensitive:"true"`
		Nil      *string           `sensitive:"true"`
		Text     any               `sensitive:"true"`
		Indirect any               `sensitive:"true"`
		Number   int               `sensitive:"true"`
		Bool     bool              `sensitive:"true"`
		NumPtr   *int              `sensitive:"true"`
		Slice    []string          `sensitive:"true"`
		Array    [1]string         `sensitive:"true"`
		Map      map[string]string `sensitive:"true"`
		Nested   redactCredentials `sensitive:"true"`
		Any      any               `sensitive:"true"`
		Cycle    any               `sensitive:"true"`
		Callback func()            `json:"-" sensitive:"true"`
	}
	password, number := secret("private-pointer"), 42
	var cycle any
	cycle = &cycle
	cfg := config{
		Password: "private-password",
		Named:    "private-named",
		Pointer:  &password,
		Text:     secret("private-text"),
		Indirect: &password,
		Number:   123,
		Bool:     true,
		NumPtr:   &number,
		Slice:    []string{"private-slice"},
		Array:    [1]string{"private-array"},
		Map:      map[string]string{"key": "private-map"},
		Nested:   redactCredentials{User: "private-user"},
		Any:      42,
		Cycle:    cycle,
		Callback: func() { panic("must not be called") },
	}
	masked := secret("***")
	want := config{Password: "***", Empty: "", Named: "***", Pointer: &masked, Text: secret("***"), Indirect: &masked}
	got := Redact(cfg)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\nRedact() = %#v, \nwant %#v", got, want)
	}
	assertRedactOutput(t, got, "private-")
	if cfg.Password != "private-password" || *cfg.Pointer != "private-pointer" || cfg.NumPtr != &number || cfg.Number != 123 {
		t.Fatal("redaction changed the original fields")
	}
}

func TestRedactPreservesStructureAndTags(t *testing.T) {
	type Embedded struct {
		Token string `sensitive:"true"`
	}
	type credentialsMap map[int]redactCredentials
	type config struct {
		Embedded
		DB       *redactCredentials
		Items    []redactCredentials
		Array    [1]*redactCredentials
		Map      credentialsMap
		Any      any
		Password string
		False    string `sensitive:"false"`
		Empty    string `sensitive:""`
		Other    string `sensitive:"TRUE"`
		Named    string `json:"renamed" yaml:"renamed" env:"name=RENAMED" flag:"name=renamed"`
		Ignored  string `json:"-" yaml:"-"`
		private  string
	}
	credentials := redactCredentials{User: "alice", Password: "private-password"}
	cfg := config{
		Embedded: Embedded{Token: "private-token"}, DB: &credentials,
		Items: []redactCredentials{credentials}, Array: [1]*redactCredentials{&credentials},
		Map: credentialsMap{1: credentials}, Any: &credentials,
		Password: "unmarked", False: "visible", Empty: "visible", Other: "visible",
		Named: "original-name", Ignored: "omitted", private: "unchanged-private",
	}
	masked := redactCredentials{User: "alice", Password: "***"}
	want := config{
		Embedded: Embedded{Token: "***"}, DB: &masked,
		Items: []redactCredentials{masked}, Array: [1]*redactCredentials{&masked},
		Map: credentialsMap{1: masked}, Any: &masked,
		Password: "unmarked", False: "visible", Empty: "visible", Other: "visible",
		Named: "original-name", Ignored: "omitted", private: "unchanged-private",
	}
	for _, input := range []any{cfg, &cfg} {
		got := Redact(input)
		var expected any = want
		if reflect.TypeOf(input).Kind() == reflect.Ptr {
			expected = &want
		}
		if reflect.TypeOf(got) != reflect.TypeOf(input) || !reflect.DeepEqual(got, expected) {
			t.Fatalf("structure changed: got %#v, want %#v", got, expected)
		}
		assertRedactOutput(t, got, "private-password", "private-token")
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(encoded), `"renamed":"original-name"`) || strings.Contains(string(encoded), "omitted") {
			t.Fatalf("original JSON tags were not preserved: %s", encoded)
		}
	}
}

func TestRedactSnapshotIsolation(t *testing.T) {
	type config struct {
		Left    *redactCredentials
		Right   *redactCredentials
		Entries map[string][]*redactCredentials
		Numbers []int
		Array   [1]string
		Public  *string
		Secret  *string `sensitive:"true"`
	}
	credentials := &redactCredentials{User: "alice", Password: "private-password"}
	password := "shared-password"
	cfg := config{
		Left: credentials, Right: credentials,
		Entries: map[string][]*redactCredentials{"db": {credentials}},
		Numbers: []int{1}, Array: [1]string{"original"}, Public: &password, Secret: &password,
	}
	snapshot := Redact(&cfg).(*config)
	if snapshot.Left == credentials || snapshot.Left != snapshot.Right || snapshot.Entries["db"][0] != snapshot.Left {
		t.Fatal("shared references were not copied consistently")
	}
	if *snapshot.Secret != "***" || *snapshot.Public != password || snapshot.Secret == snapshot.Public {
		t.Fatal("masking a shared pointer affected an unmarked field")
	}
	snapshot.Left.User = "changed"
	snapshot.Entries["extra"] = nil
	snapshot.Numbers[0] = 99
	snapshot.Array[0] = "changed-array"
	*snapshot.Secret = "changed-secret"
	*snapshot.Public = "changed-public"
	if credentials.User != "alice" || credentials.Password != "private-password" ||
		len(cfg.Entries) != 1 || cfg.Numbers[0] != 1 || cfg.Array[0] != "original" || password != "shared-password" {
		t.Fatal("mutating the snapshot changed the original configuration")
	}
	credentials.User = "updated-original"
	cfg.Numbers[0] = 2
	if snapshot.Right.User != "changed" || snapshot.Numbers[0] != 99 {
		t.Fatal("mutating the original configuration changed the snapshot")
	}
}

func TestRedactPreservesCycles(t *testing.T) {
	t.Run("pointer", func(t *testing.T) {
		type node struct {
			Password string `sensitive:"true"`
			Next     *node
		}
		original := &node{Password: "private-password"}
		original.Next = original
		copy := Redact(original).(*node)
		if copy == original || copy.Next != copy || copy.Password != "***" || original.Password != "private-password" {
			t.Fatal("pointer cycle or redaction was not preserved")
		}
	})
	t.Run("map", func(t *testing.T) {
		original := map[string]any{}
		original["self"] = original
		copy := Redact(original).(map[string]any)
		copy["new"] = true
		if copy["self"].(map[string]any)["new"] != true || original["new"] != nil {
			t.Fatal("map cycle was not copied")
		}
	})
	t.Run("slice", func(t *testing.T) {
		original := make([]any, 1)
		original[0] = original
		copy := Redact(original).([]any)
		if &copy[0] == &original[0] || &copy[0] != &copy[0].([]any)[0] {
			t.Fatal("slice cycle was not copied")
		}
	})
	t.Run("interface", func(t *testing.T) {
		var original any
		original = &original
		copy := Redact(original).(*any)
		if copy == &original || *copy != copy {
			t.Fatal("interface cycle was not copied")
		}
	})
	t.Run("slice views", func(t *testing.T) {
		original := make([]any, 2)
		original[0], original[1] = original[:1], "tail"
		copy := Redact(original).([]any)
		view := copy[0].([]any)
		if len(copy) != 2 || len(view) != 1 || copy[1] != "tail" || &view[0] != &view[0].([]any)[0] {
			t.Fatal("slice views were confused with each other")
		}
	})
}

func TestRedactPreservesUnmarkedValues(t *testing.T) {
	type namedInt int
	type namedPointer *string
	value := "visible"
	inputs := []any{
		nil, (*string)(nil), map[string]any(nil), []string(nil), new(any),
		(func())(nil), (chan int)(nil), map[string]string{}, []string{},
		true, "visible", int(-1), int8(-2), int16(-3), int32(-4), int64(-5),
		uint(1), uint8(2), uint16(3), uint32(4), uint64(5), uintptr(6),
		float32(1.5), float64(2.5), namedInt(7), time.Second,
		time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC),
		[]byte{1, 2}, map[int]string{1: "visible"}, complex(1, 2),
		make(chan int), namedPointer(&value), math.Inf(1), math.Inf(-1),
	}
	for _, input := range inputs {
		got := Redact(input)
		if reflect.TypeOf(got) != reflect.TypeOf(input) || !reflect.DeepEqual(got, input) {
			t.Fatalf("unmarked value changed: got %#v (%T), want %#v (%T)", got, got, input, input)
		}
	}
	if got := Redact(math.NaN()); !math.IsNaN(got.(float64)) {
		t.Fatal("unmarked NaN changed")
	}
	fn := func() {}
	if reflect.ValueOf(Redact(fn)).Pointer() != reflect.ValueOf(fn).Pointer() {
		t.Fatal("unmarked function changed")
	}
}

type redactHookString string

func (s redactHookString) String() string               { return "printed:" + string(s) }
func (s redactHookString) MarshalJSON() ([]byte, error) { return json.Marshal("encoded:" + string(s)) }
func (s redactHookString) MarshalYAML() (any, error)    { return string(s), nil }

type redactHookStruct struct {
	Password redactHookString `sensitive:"true"`
}

func (c *redactHookStruct) String() string {
	if c.Password != "***" {
		panic("original String called during redaction")
	}
	return "custom:" + string(c.Password)
}

func (c *redactHookStruct) MarshalJSON() ([]byte, error) {
	if c.Password != "***" {
		panic("original MarshalJSON called during redaction")
	}
	return json.Marshal(struct {
		Password redactHookString `json:"custom_password"`
	}{Password: c.Password})
}

func TestRedactPreservesCustomMethods(t *testing.T) {
	original := &redactHookStruct{Password: "private-password"}
	copy := Redact(original).(*redactHookStruct)
	if copy == original || copy.Password != "***" || original.Password != "private-password" {
		t.Fatal("named string field or original value changed unexpectedly")
	}
	if got := fmt.Sprint(copy); got != "custom:***" {
		t.Fatalf("custom String method was not preserved: %s", got)
	}
	encoded, err := json.Marshal(copy)
	if err != nil || string(encoded) != `{"custom_password":"encoded:***"}` {
		t.Fatalf("custom JSON methods were not preserved: %s, %v", encoded, err)
	}
}

func TestRedactAfterInitConfig(t *testing.T) {
	type config struct {
		Password string `env:"name=GKIT_REDACT_TEST_PASSWORD" flag:"name=password;default=default-password" sensitive:"true"`
	}
	tests := []struct {
		name string
		env  string
		args []string
		want string
	}{
		{"default", "", nil, "default-password"},
		{"environment", "environment-password", nil, "environment-password"},
		{"command line", "environment-password", []string{"--password=flag-password"}, "flag-password"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GKIT_REDACT_TEST_PASSWORD", tt.env)
			if tt.env == "" {
				if err := os.Unsetenv("GKIT_REDACT_TEST_PASSWORD"); err != nil {
					t.Fatal(err)
				}
			}
			cfg := config{}
			if err := InitConfig(&cfg, WithArgs(tt.args), WithFlagSet(flag.NewFlagSet("redact", flag.ContinueOnError))); err != nil {
				t.Fatal(err)
			}
			copy := Redact(&cfg).(*config)
			if copy.Password != "***" || cfg.Password != tt.want {
				t.Fatal("loaded password was not masked in the copy and preserved in the original")
			}
			assertRedactOutput(t, copy, tt.want)
		})
	}
}

func assertRedactOutput(t *testing.T, copy any, secrets ...string) {
	t.Helper()
	encoded, err := json.Marshal(copy)
	if err != nil {
		t.Fatalf("copy cannot be JSON encoded: %v", err)
	}
	outputs := []string{string(encoded)}
	for _, format := range []string{"%v", "%+v", "%#v"} {
		outputs = append(outputs, fmt.Sprintf(format, copy))
	}
	for _, output := range outputs {
		for _, secret := range secrets {
			if strings.Contains(output, secret) {
				t.Fatalf("copy output contains a secret: %s", output)
			}
		}
	}
}

func ExampleRedact() {
	type Config struct {
		Password string `json:"password" yaml:"password" env:"name=PASSWORD" flag:"name=password;default=xxxx" sensitive:"true"`
	}
	cfg := &Config{Password: "real-password"}
	copy := Redact(cfg).(*Config)
	fmt.Printf("%+v\n", copy)
	encoded, _ := json.Marshal(copy)
	fmt.Println(string(encoded))
	fmt.Println(cfg.Password)
	// Output:
	// &{Password:***}
	// {"password":"***"}
	// real-password
}
