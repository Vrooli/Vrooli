package domain

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
)

func TestAScannedDocumentOutlivesTheDriversBuffer(t *testing.T) {
	buffer := []byte(`["scenario-to-cloud"]`)
	var n NullRawMessage
	if err := n.Scan(buffer); err != nil {
		t.Fatal(err)
	}
	copy(buffer, `{"another":"query's"}`)
	if !n.Valid || string(n.Data) != `["scenario-to-cloud"]` {
		t.Errorf("read as %s", n.Data)
	}
}

// Readers share the connections of one pool. A connection has one buffer, as
// with lib/pq, and serves the next reader as soon as a row is read.
func TestReadersDontOverwriteEachOthersDocuments(t *testing.T) {
	db := sql.OpenDB(oneBuffer{})
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(2)
	var all sync.WaitGroup
	for reader := range 8 {
		all.Add(1)
		go func() {
			defer all.Done()
			want := fmt.Sprintf(`["reader-%d"]`, reader)
			for range 200 {
				var n NullRawMessage
				if err := db.QueryRowContext(context.Background(), want).Scan(&n); err != nil {
					t.Error(err)
					return
				}
				if string(n.Data) != want {
					t.Errorf("reader %d got %s", reader, n.Data)
					return
				}
			}
		}()
	}
	all.Wait()
}

func TestADecodedDocumentOutlivesTheDecodersBuffer(t *testing.T) {
	// The second document has to be read from the source, into the same buffer.
	first := `{"d":["first"]}`
	d := json.NewDecoder(io.MultiReader(strings.NewReader(first), strings.NewReader(`{"d":["other"]}`)))
	var one, two struct {
		D NullRawMessage `json:"d"`
	}
	if err := d.Decode(&one); err != nil {
		t.Fatal(err)
	}
	if err := d.Decode(&two); err != nil {
		t.Fatal(err)
	}
	if string(one.D.Data) != `["first"]` || string(two.D.Data) != `["other"]` {
		t.Errorf("read as %s and %s", one.D.Data, two.D.Data)
	}
}

// oneBuffer is a driver whose connections answer every query with the query's
// own text, each time in the same buffer.
type oneBuffer struct{}

func (oneBuffer) Connect(context.Context) (driver.Conn, error) {
	return &bufferConn{buffer: make([]byte, 64)}, nil
}
func (oneBuffer) Driver() driver.Driver { return nil }

type bufferConn struct{ buffer []byte }

func (*bufferConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (*bufferConn) Close() error                        { return nil }
func (*bufferConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }

func (c *bufferConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	return &bufferRows{conn: c, text: query}, nil
}

type bufferRows struct {
	conn *bufferConn
	text string
	done bool
}

func (*bufferRows) Columns() []string { return []string{"document"} }
func (*bufferRows) Close() error      { return nil }
func (r *bufferRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.conn.buffer[:copy(r.conn.buffer, r.text)]
	return nil
}
