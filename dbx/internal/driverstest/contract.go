// Package driverstest contains database-driver conformance tests for dbx.
// It deliberately depends only on the dbx core, so adapter modules can share it.
package driverstest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ml444/gkit/dbx"
	"github.com/ml444/gkit/dbx/crypto"
)

// Model is the common table used by the driver conformance suite.
type Model struct {
	ID   int64  `json:"id" gorm:"primaryKey"`
	Name string `json:"name"`
	Age  int64  `json:"age"`
}

func (Model) TableName() string { return "dbx_contract_model" }

// Kind is a second table used to verify multi-model transactions.
type Kind struct {
	ID   int64  `json:"id" gorm:"primaryKey"`
	Kind string `json:"kind"`
}

func (Kind) TableName() string { return "dbx_contract_kind" }

// MigrationModels returns every model an adapter fixture must initialise.
func MigrationModels() []any { return []any{&Model{}, &Kind{}} }

// Factory creates a new, empty database connection for one conformance subtest.
// It must initialise the tables returned by MigrationModels.
type Factory func(t *testing.T) dbx.Conn

// Run executes the driver-agnostic dbx integration contract.
func Run(t *testing.T, newConn Factory) {
	t.Helper()

	t.Run("repository CRUD, pagination, and scroll", func(t *testing.T) {
		conn := newConn(t)
		repo := dbx.NewT[Model](func() dbx.Conn { return conn })
		ctx := context.Background()
		for _, m := range []*Model{{ID: 1, Name: "alice", Age: 10}, {ID: 2, Name: "bob", Age: 20}, {ID: 3, Name: "cathy", Age: 30}} {
			if err := repo.Create(ctx, m); err != nil {
				t.Fatalf("create %q: %v", m.Name, err)
			}
		}
		batch := []*Model{{ID: 4, Name: "dave", Age: 40}, {ID: 5, Name: "erin", Age: 50}}
		if err := repo.BatchCreate(ctx, &batch); err != nil {
			t.Fatalf("batch create: %v", err)
		}
		count, err := repo.Count(ctx)
		if err != nil || count != 5 {
			t.Fatalf("count = %d, %v; want 5, nil", count, err)
		}
		var got Model
		if err := repo.GetOneByWhere(ctx, &got, "id = ?", int64(2)); err != nil || got.Name != "bob" {
			t.Fatalf("get one = %+v, %v", got, err)
		}
		if rows, err := repo.Update(ctx, map[string]any{"age": int64(21)}, "id = ?", int64(2)); err != nil || rows != 1 {
			t.Fatalf("update = %d, %v", rows, err)
		}

		var page []*Model
		p, err := dbx.NewScope(conn, &Model{}).Order("id ASC").PaginationQuery(&page, 2, 2)
		if err != nil || p.Total != 5 || len(page) != 2 || page[0].ID != 3 {
			t.Fatalf("pagination = %+v, rows=%+v, err=%v", p, page, err)
		}
		var scrollRows []*Model
		scroll, err := dbx.NewScope(conn, &Model{}).ScrollQuery(&scrollRows, "id", "2", 2, false)
		if err != nil || len(scrollRows) != 2 || scrollRows[0].ID != 3 || scroll.NextCursor != "4" {
			t.Fatalf("scroll = %+v, rows=%+v, err=%v", scroll, scrollRows, err)
		}
		if err := repo.DeleteByWhere(ctx, "id = ?", int64(5)); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if err := repo.GetOneByWhere(ctx, &Model{}, "id = ?", int64(5)); err == nil {
			t.Fatal("deleted row was found")
		}
	})

	t.Run("scope increment", func(t *testing.T) {
		conn := newConn(t)
		s := dbx.NewScope(conn, &Model{})
		if err := s.Create(&Model{ID: 1, Name: "alice", Age: 10}); err != nil {
			t.Fatal(err)
		}
		if err := s.Eq("id", int64(1)).UpdateColumnWithIncr("age", 2); err != nil {
			t.Fatal(err)
		}
		var got Model
		if err := s.Eq("id", int64(1)).First(&got); err != nil || got.Age != 12 {
			t.Fatalf("increment = %+v, %v", got, err)
		}
	})

	t.Run("transactions", func(t *testing.T) {
		conn := newConn(t)
		if err := dbx.TxGo(context.Background(), conn, func(d dbx.Driver) error {
			return dbx.NewScope(dbx.StaticConn(d), &Model{}).Create(&Model{ID: 1, Name: "tx", Age: 1})
		}); err != nil {
			t.Fatalf("TxGo: %v", err)
		}
		if err := dbx.TxGo(context.Background(), conn, func(dbx.Driver) error { panic("expected") }); err == nil {
			t.Fatal("panic transaction returned nil")
		}
		if err := dbx.TxCreateMultiModels(context.Background(), conn, &Model{ID: 2, Name: "multi", Age: 2}, &Kind{ID: 1, Kind: "kind"}); err != nil {
			t.Fatalf("TxCreateMultiModels: %v", err)
		}
		var kind Kind
		if err := dbx.NewScope(conn, &Kind{}).Eq("id", int64(1)).First(&kind); err != nil || kind.Kind != "kind" {
			t.Fatalf("transaction result = %+v, %v", kind, err)
		}
	})

	t.Run("omission aggregation joins and cancellation", func(t *testing.T) {
		conn := newConn(t)
		ctx := context.Background()
		scope := dbx.NewScope(conn, &Model{})
		for _, row := range []Model{{ID: 1, Name: "a", Age: 10}, {ID: 2, Name: "b", Age: 10}, {ID: 3, Name: "c", Age: 20}} {
			if err := scope.Create(&row); err != nil {
				t.Fatal(err)
			}
		}
		if err := scope.Eq("id", 1).Omit("age").Update(map[string]any{"age": 99, "name": "updated"}); err != nil {
			t.Fatal(err)
		}
		var row Model
		if err := scope.Eq("id", 1).First(&row); err != nil || row.Age != 10 || row.Name != "updated" {
			t.Fatalf("omitted write: %+v %v", row, err)
		}
		var rows []Model
		if err := scope.Omit("age").Find(&rows); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Age != 0 {
				t.Fatal("omitted read")
			}
		}
		count, err := scope.Group("age").Having("COUNT(*) >= ?", 2).Count()
		if err != nil || count != 1 {
			t.Fatalf("group count: %d %v", count, err)
		}
		if err := dbx.NewScope(conn, &Kind{}).Create(&Kind{ID: 2, Kind: "pick"}); err != nil {
			t.Fatal(err)
		}
		count, err = scope.Joins("JOIN dbx_contract_kind k ON k.id = dbx_contract_model.id AND k.kind = ?", "pick").Count()
		if err != nil || count != 1 {
			t.Fatalf("join count: %d %v", count, err)
		}
		var joined []Model
		if err = scope.Joins("JOIN dbx_contract_kind k ON k.id = dbx_contract_model.id").Omit("age").Find(&joined); err != nil || len(joined) != 1 || joined[0].ID != 2 || joined[0].Age != 0 {
			t.Fatalf("joined projection: %+v %v", joined, err)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		driver := conn.Driver(ctx)
		builder := &dbx.QueryBuilder{Table: "dbx_contract_model", Wheres: []dbx.WhereClause{{Query: "id = ?", Args: []any{1}}}}
		if _, err = driver.Update(cancelled, builder, map[string]any{"age": 88}); !errors.Is(err, context.Canceled) {
			t.Fatalf("update ignored ctx: %v", err)
		}
		if _, err = driver.Delete(cancelled, builder); !errors.Is(err, context.Canceled) {
			t.Fatalf("delete ignored ctx: %v", err)
		}
	})

	t.Run("repository encryption", func(t *testing.T) {
		conn := newConn(t)
		repo := dbx.NewT[Model](func() dbx.Conn { return conn }, dbx.WithTCrypto(crypto.Config{
			KeyRing: crypto.KeyRing{
				ActiveID: "1",
				Keys:     map[string][]byte{"1": []byte("0123456789abcdef0123456789abcdef")},
			},
			Fields: []crypto.FieldSpec{{Column: "name", Struct: "Name", Mode: crypto.ModeSearchable}},
			Mutate: crypto.MutateInPlace,
		}))
		ctx := context.Background()
		row := &Model{ID: 10, Name: "alice", Age: 1}
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("create: %v", err)
		}
		if !strings.HasPrefix(row.Name, "v1:k") {
			t.Fatalf("encrypted create = %#v", row)
		}
		var got Model
		if err := repo.GetOne(ctx, &got, int64(10)); err != nil || got.Name != "alice" {
			t.Fatalf("decrypt get = %+v, %v", got, err)
		}
	})
}
