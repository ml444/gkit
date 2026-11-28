package orm

import (
	"go/parser"
	"testing"
)

func TestIgnoreEmptyCondition(t *testing.T) {
	tests := []struct {
		oldTyp, newTyp, name, want string
	}{
		{"string", "string", "Name", `x.Name != ""`},
		{"bool", "bool", "Ok", "x.Ok"},
		{"*uint32", "*uint32", "Age", "x.Age != nil"},
		{"[]uint64", "UserInfo_GroupIds", "GroupIds", "len(x.GroupIds) > 0"},
		{"[]string", "User_Tags", "Tags", "len(x.Tags) > 0"},
		{"map[string]uint64", "User_GroupTags", "GroupTags", "len(x.GroupTags) > 0"},
		{"uint64", "uint64", "ID", "x.ID != 0"},
	}
	for _, tt := range tests {
		if got := IgnoreEmptyCondition(tt.oldTyp, tt.newTyp, tt.name); got != tt.want {
			t.Errorf("IgnoreEmptyCondition(%q, %q, %q) = %q, want %q", tt.oldTyp, tt.newTyp, tt.name, got, tt.want)
		}
	}
}

func TestIndexClauseProducesGoExpression(t *testing.T) {
	clause := &IndexClause{Indexs: []string{"idx_name", `idx_"quoted`}, Op: IndexOpKind_FORCE, For: IndexForKind_JOIN}
	text := clause.ToString()
	if _, err := parser.ParseExpr(text); err != nil {
		t.Fatalf("invalid expression %s: %v", text, err)
	}
	if got := (&IndexClause{Indexs: []string{"idx_name"}}).ToString(); got != `hints.UseIndex("idx_name")` {
		t.Fatal(got)
	}
}
