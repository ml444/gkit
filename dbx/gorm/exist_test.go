package gorm_test

import (
	"context"
	"testing"

	"github.com/ml444/gkit/dbx"
	gormdriver "github.com/ml444/gkit/dbx/gorm"
)

func TestRepositoryExistByWhereWithTableName(t *testing.T) {
	db := openGorm(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	conn := gormdriver.NewConn(db)
	repo := dbx.NewT[gormRow](func() dbx.Conn { return conn })
	ctx := context.Background()

	assertExists := func(name string, want bool) {
		t.Helper()
		got, err := repo.ExistByWhere(ctx, map[string]any{"name": name})
		if err != nil || got != want {
			t.Fatalf("ExistByWhere(%q) = %v, %v; want %v, nil", name, got, err, want)
		}
	}
	assertExists("alice", false)
	if err := repo.Create(ctx, &gormRow{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	assertExists("alice", true)
	assertExists("bob", false)
}
