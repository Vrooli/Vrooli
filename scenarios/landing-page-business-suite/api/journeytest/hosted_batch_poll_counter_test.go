//go:build lpbs_qualification

package journeytest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync/atomic"

	"github.com/lib/pq"
)

type hostedBatchPollObservation struct {
	single  atomic.Int64
	grouped atomic.Int64
}

func openCountedHostedBatchPool(dsn string, observation *hostedBatchPollObservation) (*sql.DB, error) {
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(hostedBatchPollConnector{Connector: connector, observation: observation}), nil
}

type hostedBatchPollConnector struct {
	driver.Connector
	observation *hostedBatchPollObservation
}

func (c hostedBatchPollConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return hostedBatchPollConn{Conn: conn, observation: c.observation}, nil
}

type hostedBatchPollConn struct {
	driver.Conn
	observation *hostedBatchPollObservation
}

func (c hostedBatchPollConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, "d.phase='running'") {
		switch {
		case strings.HasPrefix(query, "SELECT EXISTS(SELECT 1 FROM ai_batch_deliveries d"):
			c.observation.single.Add(1)
		case strings.Contains(query, "d.operation_id=ANY($1::text[])"):
			c.observation.grouped.Add(1)
		}
	}
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c hostedBatchPollConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c hostedBatchPollConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c hostedBatchPollConn) Ping(ctx context.Context) error {
	return c.Conn.(driver.Pinger).Ping(ctx)
}
