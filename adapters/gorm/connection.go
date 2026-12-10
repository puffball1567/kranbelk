package kranbelkgorm

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Connection exposes queries, never Commit/Rollback. It resolves the execution's
// active transaction at each call, so SQL repositories can keep this executor.
type Connection struct{ execution *Execution }

func (e *Execution) Connection() *Connection { return &Connection{execution: e} }
func (c *Connection) pool(ctx context.Context) (*transactionPool, error) {
	if ctx == nil {
		return nil, errors.New("SQL query context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	transaction, err := c.execution.current()
	if err != nil {
		return nil, err
	}
	if transaction == nil {
		return &transactionPool{ConnPool: c.execution.pool}, nil
	}
	return &transactionPool{ConnPool: transaction.native, transaction: transaction}, nil
}
func (c *Connection) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	ctx, err := c.execution.operationContext(ctx)
	if err != nil {
		return nil, err
	}
	pool, err := c.pool(ctx)
	if err != nil {
		return nil, err
	}
	if pool.transaction == nil {
		return pool.ConnPool.ExecContext(ctx, query, args...)
	}
	return pool.ExecContext(ctx, query, args...)
}
func (c *Connection) QueryContext(ctx context.Context, query string, args ...any) (*Rows, error) {
	ctx, err := c.execution.operationContext(ctx)
	if err != nil {
		return nil, err
	}
	pool, err := c.pool(ctx)
	if err != nil {
		return nil, err
	}
	var rows *sql.Rows
	if pool.transaction == nil {
		rows, err = pool.ConnPool.QueryContext(ctx, query, args...)
	} else {
		rows, err = pool.QueryContext(ctx, query, args...)
	}
	if err != nil {
		return nil, err
	}
	return &Rows{Rows: rows, transaction: pool.transaction}, nil
}
func (c *Connection) QueryRowContext(ctx context.Context, query string, args ...any) *Row {
	rows, err := c.QueryContext(ctx, query, args...)
	return &Row{rows: rows, failure: err}
}

type Rows struct {
	*sql.Rows
	transaction *Transaction
}

func (r *Rows) Err() error {
	err := r.Rows.Err()
	if r.transaction != nil {
		r.transaction.record(err)
	}
	return err
}
func (r *Rows) Scan(dest ...any) error {
	err := r.Rows.Scan(dest...)
	if r.transaction != nil {
		r.transaction.record(err)
	}
	return err
}
func (r *Rows) Close() error {
	err := r.Rows.Close()
	if r.transaction != nil {
		r.transaction.record(err)
	}
	return err
}

type Row struct {
	rows    *Rows
	failure error
}

func (r *Row) Scan(dest ...any) error {
	if r.failure != nil {
		return r.failure
	}
	defer r.rows.Close()
	if !r.rows.Next() {
		if err := r.rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return r.rows.Scan(dest...)
}

var tableIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]{0,62}$`)

// TableQuery is an immutable projection of SQL rows, independent of Entity metadata.
type TableQuery struct {
	root    clause.Table
	joins   []clause.Join
	columns []clause.Column
	filters []clause.Expression
	orders  []clause.OrderByColumn
	err     error
}

func NewTableQuery(table, alias string) *TableQuery {
	query := &TableQuery{root: clause.Table{Name: table, Alias: alias}}
	if !tableIdentifier.MatchString(table) || !tableIdentifier.MatchString(alias) {
		query.err = errors.New("table and alias must be SQL identifiers")
	}
	return query
}

func (query *TableQuery) clone() *TableQuery {
	if query == nil {
		return &TableQuery{err: errors.New("table query must not be nil")}
	}
	next := *query
	return &next
}

func (query *TableQuery) column(field string) (clause.Column, error) {
	alias, name, qualified := strings.Cut(field, ".")
	if !qualified {
		alias, name = query.root.Alias, alias
	}
	if tableIdentifier.MatchString(name) {
		if alias == query.root.Alias {
			return clause.Column{Table: alias, Name: name}, nil
		}
		for _, join := range query.joins {
			if alias == join.Table.Alias {
				return clause.Column{Table: alias, Name: name}, nil
			}
		}
	}
	return clause.Column{}, errors.New("column must use a known table alias and a SQL identifier")
}

func (query *TableQuery) Join(table, alias, leftColumn, rightColumn string, outer bool) *TableQuery {
	next := query.clone()
	if next.err != nil {
		return next
	}
	if !tableIdentifier.MatchString(table) || !tableIdentifier.MatchString(alias) || len(next.joins) >= 8 || strings.EqualFold(alias, next.root.Alias) {
		next.err = errors.New("JOIN requires a valid table and a unique alias within the eight-JOIN limit")
		return next
	}
	for _, join := range next.joins {
		if strings.EqualFold(alias, join.Table.Alias) {
			next.err = errors.New("duplicate JOIN alias")
			return next
		}
	}
	kind := clause.InnerJoin
	if outer {
		kind = clause.LeftJoin
	}
	next.joins = append(append([]clause.Join(nil), next.joins...), clause.Join{Type: kind, Table: clause.Table{Name: table, Alias: alias}})
	next.addOn(leftColumn, rightColumn)
	return next
}

func (query *TableQuery) On(leftColumn, rightColumn string) *TableQuery {
	next := query.clone()
	if next.err == nil {
		next.joins = append([]clause.Join(nil), next.joins...)
		next.addOn(leftColumn, rightColumn)
	}
	return next
}

func (query *TableQuery) addOn(leftColumn, rightColumn string) {
	if len(query.joins) == 0 {
		query.err = errors.New("ON requires a JOIN")
		return
	}
	join := &query.joins[len(query.joins)-1]
	left, errLeft := query.column(leftColumn)
	right, errRight := query.column(rightColumn)
	if errLeft != nil || errRight != nil || (left.Table == join.Table.Alias) == (right.Table == join.Table.Alias) || len(join.ON.Exprs) >= 16 {
		query.err = errors.New("ON must match a column of the latest JOIN to a preceding table, with at most 16 terms")
		return
	}
	join.ON.Exprs = append(append([]clause.Expression(nil), join.ON.Exprs...), clause.Eq{Column: left, Value: right})
}

func (query *TableQuery) Column(field, alias string) *TableQuery {
	next := query.clone()
	if next.err != nil {
		return next
	}
	column, err := next.column(field)
	if err != nil || !tableIdentifier.MatchString(alias) || len(next.columns) >= 32 {
		next.err = errors.New("projection requires a column and a SQL alias within the 32-column limit")
		return next
	}
	for _, selected := range next.columns {
		if strings.EqualFold(alias, selected.Alias) {
			next.err = errors.New("duplicate projection alias")
			return next
		}
	}
	column.Alias = alias
	next.columns = append(append([]clause.Column(nil), next.columns...), column)
	return next
}

func (query *TableQuery) OrderBy(field, direction string) *TableQuery {
	next := query.clone()
	if next.err != nil {
		return next
	}
	column, err := next.column(field)
	direction = strings.ToLower(direction)
	if err != nil || (direction != "asc" && direction != "desc") || len(next.orders) >= readOrderLimit {
		next.err = errors.New("orderBy requires a column, asc or desc, and at most 16 orders")
		return next
	}
	for _, order := range next.orders {
		if order.Column == column {
			next.err = errors.New("duplicate order column")
			return next
		}
	}
	next.orders = append(append([]clause.OrderByColumn(nil), next.orders...), clause.OrderByColumn{Column: column, Desc: direction == "desc"})
	return next
}

// WhereSnapshot binds scalar source-language values without accepting SQL fragments.
func (query *TableQuery) WhereSnapshot(field, operator string, encoded []byte, failure error) *TableQuery {
	next := query.clone()
	if next.err != nil {
		return next
	}
	if failure != nil {
		next.err = failure
		return next
	}
	value, err := readTableValue(encoded)
	if err != nil {
		next.err = err
		return next
	}
	next.addFilter(field, operator, value)
	return next
}

func (query *TableQuery) WhereNull(field string, notNull bool) *TableQuery {
	next := query.clone()
	if next.err == nil {
		operator := "="
		if notNull {
			operator = "!="
		}
		next.addFilter(field, operator, nil)
	}
	return next
}

func (query *TableQuery) addFilter(field, operator string, value any) {
	column, err := query.column(field)
	if err != nil || len(query.filters) >= 64 {
		query.err = errors.New("WHERE requires a column within the 64-condition limit")
		return
	}
	var expression clause.Expression
	switch operator {
	case "=":
		expression = clause.Eq{Column: column, Value: value}
	case "!=", "<>":
		expression = clause.Neq{Column: column, Value: value}
	case "<":
		expression = clause.Lt{Column: column, Value: value}
	case "<=":
		expression = clause.Lte{Column: column, Value: value}
	case ">":
		expression = clause.Gt{Column: column, Value: value}
	case ">=":
		expression = clause.Gte{Column: column, Value: value}
	case "like":
		expression = clause.Like{Column: column, Value: value}
	default:
		query.err = errors.New("unsupported table query comparison")
		return
	}
	query.filters = append(append([]clause.Expression(nil), query.filters...), expression)
}

func readTableValue(encoded []byte) (any, error) {
	if len(encoded) > 16*1024 || !utf8.Valid(encoded) || !json.Valid(encoded) {
		return nil, errors.New("WHERE requires a valid scalar value of at most 16 KiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	switch value := value.(type) {
	case string, bool:
		return value, nil
	case json.Number:
		text := string(value)
		if strings.ContainsAny(text, ".eE") {
			return strconv.ParseFloat(text, 64)
		}
		if signed, err := value.Int64(); err == nil {
			return signed, nil
		}
		return strconv.ParseUint(text, 10, 64)
	}
	return nil, errors.New("WHERE requires a text, numeric or boolean value; use whereNull for NULL")
}

func (query *TableQuery) session(execution *Execution) (*gorm.DB, error) {
	if query == nil || execution == nil {
		return nil, gorm.ErrInvalidDB
	}
	if query.err != nil {
		return nil, query.err
	}
	db, err := execution.ORM(nil, execution.Context())
	if err != nil {
		return nil, err
	}
	from := clause.From{Tables: []clause.Table{query.root}, Joins: query.joins}
	db = db.Table(query.root.Name).Clauses(from)
	if len(query.filters) != 0 {
		db = db.Clauses(clause.Where{Exprs: append([]clause.Expression(nil), query.filters...)})
	}
	return db, nil
}

// TableRow holds the explicitly selected aliases, including SQL NULL values.
type TableRow struct{ values map[string]any }

func readTableCell[T any](row TableRow, name string) (*T, error) {
	value, present := row.values[name]
	if !present {
		return nil, errors.New("unknown table result alias")
	}
	var output sql.Null[T]
	if err := output.Scan(value); err != nil || !output.Valid {
		return nil, err
	}
	return &output.V, nil
}

func (row TableRow) Text(name string) (*string, error) {
	return readTableCell[string](row, name)
}
func (row TableRow) Integer(name string) (*int64, error) {
	return readTableCell[int64](row, name)
}
func (row TableRow) Unsigned(name string) (*uint64, error) {
	return readTableCell[uint64](row, name)
}
func (row TableRow) Decimal(name string) (*float64, error) {
	return readTableCell[float64](row, name)
}
func (row TableRow) Flag(name string) (*bool, error) {
	return readTableCell[bool](row, name)
}
func (row TableRow) Timestamp(name string) (*time.Time, error) {
	return readTableCell[time.Time](row, name)
}

func ReadTableRows(execution *Execution, query *TableQuery, limit, offset int) ([]TableRow, error) {
	db, err := query.session(execution)
	if err != nil {
		return nil, err
	}
	if len(query.columns) == 0 || limit < 1 || limit > 100 || offset < 0 || (offset > 0 && len(query.orders) == 0) {
		return nil, errors.New("table read requires a projection, limit 1-100, nonnegative offset and an order when using offset")
	}
	if len(query.orders) != 0 {
		db = db.Clauses(clause.OrderBy{Columns: append([]clause.OrderByColumn(nil), query.orders...)})
	}
	values := []map[string]any{}
	db = db.Clauses(clause.Select{Columns: query.columns}).Limit(limit).Offset(offset)
	if err := db.Find(&values).Error; err != nil {
		return nil, err
	}
	rows := make([]TableRow, len(values))
	for i, value := range values {
		rows[i] = TableRow{values: value}
	}
	return rows, nil
}

func CountTableRows(execution *Execution, query *TableQuery) (int64, error) {
	db, err := query.session(execution)
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Count(&count).Error
	return count, err
}
