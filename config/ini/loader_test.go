package ini

import "testing"

func TestLoaderReportsNestedZeroValue(t *testing.T) {
	type config struct {
		Nested *struct {
			Value int `ini:"value"`
		} `ini:"Nested"`
	}
	var got config
	present, err := NewLoader().Unmarshal([]byte("[Nested]\nvalue = 0\n"), &got)
	if err != nil {
		t.Fatal(err)
	}
	if !present["Nested"] || !present["Nested__Value"] || got.Nested == nil || got.Nested.Value != 0 {
		t.Fatalf("nested zero missing: %+v %#v", got, present)
	}
}
