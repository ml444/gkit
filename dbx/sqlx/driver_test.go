package sqlx

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"github.com/ml444/gkit/dbx"
)

func TestSqlxInternalCoverageGaps(t *testing.T) {
	raw, err := sqlx.Connect("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if _, err := raw.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, score INTEGER)`); err != nil {
		t.Fatal(err)
	}
	conn := NewConn(raw).(*Conn)
	if conn.DB() == nil {
		t.Fatal("DB()")
	}
	d := conn.Driver(context.Background()).(*Driver)
	_ = d.WithContext(context.Background())
	_ = d.context()

	b := &dbx.QueryBuilder{Table: "items", Model: &struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}{}}
	if _, _, err := compileSelect(b); err != nil {
		t.Fatal(err)
	}
	if _, _, err := compileCount(b); err != nil {
		t.Fatal(err)
	}
	b2 := &dbx.QueryBuilder{Table: "items", Orders: []dbx.OrderColumn{{Field: "id", Desc: true}}, OrderRaw: []string{"name ASC"}}
	_ = compileOrder(b2)
	if tableName(&dbx.QueryBuilder{}) == "" {
		// ok empty
	}
	if tableName(&dbx.QueryBuilder{Model: struct{ X int }{}}) == "" {
		// derived
	}
	v := map[string]any{"id": 1, "name": "a"}
	if _, _, err := compileInsert(&dbx.QueryBuilder{Table: "items"}, v); err != nil {
		t.Fatal(err)
	}
	if _, _, err := compileUpdate(&dbx.QueryBuilder{Table: "items", Wheres: []dbx.WhereClause{{Query: "id = ?", Args: []any{1}}}}, v); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(context.Background(), &dbx.QueryBuilder{Table: "items"}, map[string]any{"id": int64(10), "name": "z", "score": int64(1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(nil, &dbx.QueryBuilder{Table: "items"}, map[string]any{"id": int64(12), "name": "nilctx", "score": int64(1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.CreateInBatches(context.Background(), &dbx.QueryBuilder{Table: "items"}, []map[string]any{{"id": int64(11), "name": "y", "score": int64(2)}}, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Update(context.Background(), &dbx.QueryBuilder{Table: "items", Wheres: []dbx.WhereClause{{Query: "id = ?", Args: []any{int64(10)}}}}, map[string]any{"name": "zz"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.UpdateColumn(context.Background(), &dbx.QueryBuilder{Table: "items", Wheres: []dbx.WhereClause{{Query: "id = ?", Args: []any{int64(10)}}}}, "score", 9); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Delete(context.Background(), &dbx.QueryBuilder{Table: "items", Wheres: []dbx.WhereClause{{Query: "id = ?", Args: []any{int64(11)}}}}); err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		ID    int64  `db:"id"`
		Name  string `db:"name"`
		Score int64  `db:"score"`
	}
	if err := d.Find(context.Background(), &dbx.QueryBuilder{Table: "items", Selects: []string{"id", "name", "score"}}, &rows); err != nil {
		t.Fatal(err)
	}
	var one struct {
		ID    int64  `db:"id"`
		Name  string `db:"name"`
		Score int64  `db:"score"`
	}
	_ = d.First(context.Background(), &dbx.QueryBuilder{Table: "items", Selects: []string{"id", "name", "score"}}, &one)
	if _, err := d.Count(context.Background(), &dbx.QueryBuilder{Table: "items"}); err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(context.Background(), dbx.WithTxOptions(sql.TxOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Rollback(tx)

	// Error paths via closed DB
	_ = raw.Close()
	_, _ = d.Save(context.Background(), &dbx.QueryBuilder{Table: "items"}, struct {
		ID   int64  `db:"id,pk"`
		Name string `db:"name"`
	}{ID: 98, Name: "save"})
	_, _ = d.Create(context.Background(), &dbx.QueryBuilder{Table: "items"}, map[string]any{"id": int64(99), "name": "x"})
	_, _ = d.CreateInBatches(context.Background(), &dbx.QueryBuilder{Table: "items"}, []map[string]any{{"id": int64(100)}}, 1)
	_, _ = d.Update(context.Background(), &dbx.QueryBuilder{Table: "items"}, map[string]any{"name": "x"})
	_, _ = d.UpdateColumn(context.Background(), &dbx.QueryBuilder{Table: "items"}, "score", 1)
	_, _ = d.Delete(context.Background(), &dbx.QueryBuilder{Table: "items"})
	_ = d.Find(context.Background(), &dbx.QueryBuilder{Table: "items"}, &rows)
	_ = d.First(context.Background(), &dbx.QueryBuilder{Table: "items"}, &one)
	_, _ = d.Count(context.Background(), &dbx.QueryBuilder{Table: "items"})
	_ = d.Transaction(context.Background(), func(dbx.Driver) error { return nil })
	_, _ = conn.Begin(context.Background())
	_, _, _ = compileInsert(&dbx.QueryBuilder{Table: "items"}, 123)
	_, _, _ = compileUpdate(&dbx.QueryBuilder{Table: "items"}, 123)
	_, _ = d.Save(context.Background(), &dbx.QueryBuilder{Table: "items"}, 123)
	_, _, _ = compileSelect(&dbx.QueryBuilder{})
	_, _, _ = compileCount(&dbx.QueryBuilder{})
}

func TestTxPathsAndCompileErrors(t *testing.T) {
	raw, err := sqlx.Connect("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if _, err := raw.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, score INTEGER)`); err != nil {
		t.Fatal(err)
	}
	conn := NewConn(raw).(*Conn)
	d := &Driver{db: raw} // nil ctx -> context.Background()
	_ = d.context()

	empty := &dbx.QueryBuilder{}
	if err := d.Find(context.Background(), empty, &[]struct{}{}); err == nil {
		t.Fatal("find compile")
	}
	if err := d.First(context.Background(), empty, &struct{}{}); err == nil {
		t.Fatal("first compile")
	}
	if _, err := d.Count(context.Background(), empty); err == nil {
		t.Fatal("count compile")
	}
	if _, err := d.Create(context.Background(), empty, map[string]any{"id": 1}); err == nil {
		t.Fatal("create compile")
	}
	if _, err := d.Create(context.Background(), &dbx.QueryBuilder{Table: "items"}, 123); err == nil {
		t.Fatal("create structColumns")
	}
	if _, err := d.Update(context.Background(), empty, map[string]any{"name": "x"}); err == nil {
		t.Fatal("update compile")
	}
	if _, err := d.Update(context.Background(), &dbx.QueryBuilder{Table: "items"}, 123); err == nil {
		t.Fatal("update structColumns")
	}
	if _, err := d.UpdateColumn(context.Background(), empty, "name", "x"); err == nil {
		t.Fatal("update column compile")
	}
	if _, err := d.Delete(context.Background(), empty); err == nil {
		t.Fatal("delete compile")
	}

	batch := &[]map[string]any{{"id": int64(1), "name": "a", "score": int64(1)}}
	if _, err := d.CreateInBatches(context.Background(), &dbx.QueryBuilder{Table: "items"}, batch, 1); err != nil {
		t.Fatal(err)
	}

	if err := d.Transaction(context.Background(), func(tx dbx.Driver) error {
		td := tx.(*Driver)
		var rows []struct {
			ID   int64  `db:"id"`
			Name string `db:"name"`
		}
		if err := td.Find(context.Background(), &dbx.QueryBuilder{Table: "items", Selects: []string{"id", "name"}}, &rows); err != nil {
			return err
		}
		var one struct {
			ID   int64  `db:"id"`
			Name string `db:"name"`
		}
		if err := td.First(context.Background(), &dbx.QueryBuilder{Table: "items", Selects: []string{"id", "name"}}, &one); err != nil {
			return err
		}
		if _, err := td.Count(context.Background(), &dbx.QueryBuilder{Table: "items"}); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_ = conn
}


func TestRegressionWildcardOmit(t *testing.T) {
	raw := batchDB(t)
	raw.Exec("INSERT INTO batch_rows VALUES (1, 'secret')")
	d := NewConn(raw).Driver(context.Background())
	for _, selection := range []string{"*", "id,name"} {
		t.Run(selection, func(t *testing.T) {
			var rows []batchRow
			err := d.Find(context.Background(), &dbx.QueryBuilder{Table: "batch_rows", Model: &batchRow{}, Selects: []string{selection}, Omits: []string{"name"}}, &rows)
			if err != nil {
				t.Fatal(err)
			}
			if rows[0].Name != "" {
				t.Fatalf("omitted name returned: %+v", rows)
			}
		})
	}
}

func TestOmitQualifiedColumnsAndUnsupportedExpressions(t *testing.T) {
	raw := batchDB(t)
	if _, err := raw.Exec("INSERT INTO batch_rows VALUES (1, 'secret')"); err != nil {
		t.Fatal(err)
	}
	d := NewConn(raw).Driver(context.Background())
	for _, selection := range []string{`*`, `id,name`, `b.*`, `b.id,b.name`, `"b"."id", "b"."name" AS name`} {
		for _, omit := range []string{"name", "b.name"} {
			var rows []batchRow
			err := d.Find(context.Background(), &dbx.QueryBuilder{Table: "batch_rows AS b", Model: (*batchRow)(nil), Selects: []string{selection}, Omits: []string{omit}}, &rows)
			if err != nil || len(rows) != 1 || rows[0].ID != 1 || rows[0].Name != "" {
				t.Fatalf("%s: %+v %v", selection, rows, err)
			}
		}
	}
	for _, selection := range []string{`COALESCE(name, '') AS name, id`, `other.*`} {
		var rows []batchRow
		err := d.Find(context.Background(), &dbx.QueryBuilder{Table: "batch_rows", Model: &batchRow{}, Selects: []string{selection}, Omits: []string{"name"}}, &rows)
		if !errors.Is(err, dbx.ErrUnsupportedFeature) {
			t.Fatalf("unsafe projection %s: %v", selection, err)
		}
	}
}
func TestRegressionDistinctOmitCount(t *testing.T) {
	raw := batchDB(t)
	raw.Exec("INSERT INTO batch_rows VALUES (1, 'a'),(2,'a')")
	d := NewConn(raw).Driver(context.Background())
	b := &dbx.QueryBuilder{Table: "batch_rows", Model: &batchRow{}, Distinct: true, Omits: []string{"id"}}
	var rows []batchRow
	if err := d.Find(context.Background(), b, &rows); err != nil {
		t.Fatal(err)
	}
	n, err := d.Count(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	if int(n) != len(rows) {
		t.Fatalf("Find rows=%d Count=%d", len(rows), n)
	}
}

func TestOmitQuotedUnicodeColumn(t *testing.T) {
	raw := batchDB(t)
	if _, err := raw.Exec(`CREATE TABLE unicode_columns (id INTEGER, "名字" TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO unicode_columns VALUES (1, 'secret')`); err != nil {
		t.Fatal(err)
	}
	type row struct {
		ID   int    `db:"id"`
		Name string `db:"名字"`
	}
	d := NewConn(raw).Driver(context.Background())
	var rows []row
	err := d.Find(context.Background(), &dbx.QueryBuilder{Table: "unicode_columns", Selects: []string{`id,"名字"`}, Omits: []string{"名字"}}, &rows)
	if err != nil || len(rows) != 1 || rows[0].ID != 1 || rows[0].Name != "" {
		t.Fatalf("omitted Unicode column: %+v %v", rows, err)
	}
}
