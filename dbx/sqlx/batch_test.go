package sqlx

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	jmo "github.com/jmoiron/sqlx"
	"github.com/mattn/go-sqlite3"
	"github.com/ml444/gkit/dbx"
	"strings"
	"sync/atomic"
	"testing"
)

var insertCalls atomic.Int64

type countedDriver struct{}

func (countedDriver) Open(name string) (driver.Conn, error) {
	c, err := (&sqlite3.SQLiteDriver{}).Open(name)
	if err != nil {
		return nil, err
	}
	return countedConn{c}, nil
}

type countedConn struct{ driver.Conn }

func (c countedConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if strings.HasPrefix(q, "INSERT ") {
		insertCalls.Add(1)
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, args)
}
func init() { sql.Register("gkit-counted-sqlite", countedDriver{}) }
func batchDB(tb testing.TB) *jmo.DB {
	tb.Helper()
	raw, err := sql.Open("gkit-counted-sqlite", ":memory:")
	if err != nil {
		tb.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	db := jmo.NewDb(raw, "sqlite3")
	tb.Cleanup(func() { _ = db.Close() })
	if _, err = db.Exec("CREATE TABLE batch_rows (id INTEGER PRIMARY KEY, name TEXT)"); err != nil {
		tb.Fatal(err)
	}
	return db
}

type batchRow struct {
	ID   int64  `db:"id"`
	Name string `db:"name"`
}

func TestBatchSplittingPartialFailureAndTransaction(t *testing.T) {
	raw := batchDB(t)
	conn := NewConn(raw).(*Conn)
	d := conn.Driver(context.Background())
	b := &dbx.QueryBuilder{Table: "batch_rows"}
	rows := make([]batchRow, 500)
	for i := range rows {
		rows[i] = batchRow{int64(i + 1), "name"}
	}
	insertCalls.Store(0)
	n, err := d.CreateInBatches(context.Background(), b, rows, 1000)
	if err != nil || n != 500 || insertCalls.Load() != 2 {
		t.Fatalf("rows=%d SQL=%d err=%v", n, insertCalls.Load(), err)
	}
	n, err = d.CreateInBatches(context.Background(), b, []batchRow{{501, "a"}, {502, "b"}, {501, "duplicate"}}, 2)
	if err == nil || n != 2 {
		t.Fatalf("partial rows=%d err=%v", n, err)
	}
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n, err = tx.CreateInBatches(context.Background(), b, []batchRow{{503, "a"}, {504, "b"}, {503, "duplicate"}}, 2)
	if err == nil || n != 2 {
		t.Fatal("transaction batch did not fail")
	}
	if err = conn.Rollback(tx); err != nil {
		t.Fatal(err)
	}
	var total int
	if err = raw.Get(&total, "SELECT COUNT(*) FROM batch_rows"); err != nil || total != 502 {
		t.Fatalf("rollback total %d %v", total, err)
	}
	if _, err = d.CreateInBatches(context.Background(), b, rows, 0); err == nil {
		t.Fatal("invalid size accepted")
	}
	if err = d.Find(context.Background(), &dbx.QueryBuilder{Table: "batch_rows", ForUpdate: true}, &rows); !errors.Is(err, dbx.ErrUnsupportedFeature) {
		t.Fatal(err)
	}
}
func BenchmarkSQLxBatch(b *testing.B) {
	for _, size := range []int{1, 64, 256} {
		b.Run(itoaBatch(size), func(b *testing.B) {
			raw := batchDB(b)
			d := NewConn(raw).Driver(context.Background())
			qb := &dbx.QueryBuilder{Table: "batch_rows"}
			rows := make([]batchRow, 256)
			for i := range rows {
				rows[i] = batchRow{int64(i + 1), "name"}
			}
			insertCalls.Store(0)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				b.StopTimer()
				if _, err := raw.Exec("DELETE FROM batch_rows"); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				if size == 1 {
					for _, row := range rows {
						if _, err := d.Create(context.Background(), qb, row); err != nil {
							b.Fatal(err)
						}
					}
				} else {
					if _, err := d.CreateInBatches(context.Background(), qb, rows, size); err != nil {
						b.Fatal(err)
					}
				}
			}
			b.ReportMetric(float64(insertCalls.Load())/float64(b.N), "sql/op")
		})
	}
}
func itoaBatch(size int) string {
	switch size {
	case 1:
		return "legacy-per-row"
	case 64:
		return "batch-64"
	default:
		return "batch-256"
	}
}
