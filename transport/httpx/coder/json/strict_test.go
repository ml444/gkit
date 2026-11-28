package json

import (
	"google.golang.org/protobuf/types/known/emptypb"
	"testing"
)

func TestStrictUnknownFieldsAndTrailingValues(t *testing.T) {
	opts := DefaultOptions()
	opts.DisallowUnknownFields = true
	opts.Unmarshal.DiscardUnknown = true
	c := NewCoder(opts)
	var target struct{ Known int }
	if err := c.Unmarshal([]byte(`{"known":1,"unknown":2}`), &target); err == nil {
		t.Fatal("unknown struct field accepted")
	}
	if err := c.Unmarshal([]byte(`{"unknown":2}`), &emptypb.Empty{}); err == nil {
		t.Fatal("strict proto option did not override DiscardUnknown")
	}
	if err := c.Unmarshal([]byte(`{} {}`), &target); err == nil {
		t.Fatal("multiple JSON values accepted")
	}
	var values map[string]any
	if err := c.Unmarshal([]byte(`{"arbitrary":1}`), &values); err != nil {
		t.Fatal(err)
	}
}
