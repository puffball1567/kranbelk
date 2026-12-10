// Package kranbelkgorm opens GORM on a Kranbelk-owned database/sql pool.
// The caller retains ownership of the pool and closes it through SQLDatabase.
package kranbelkgorm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

// Open attaches GORM to an existing, already pinged pool. It does not close
// the pool. Use db.WithContext(requestContext) for every operation and use
// GORM's own Transaction method for GORM-only units of work, or bind a
// caller-owned SQL transaction with WithSQLTransaction for mixed operations.
func Open(pool *sql.DB, backend string) (*gorm.DB, error) {
	return OpenContext(context.Background(), pool, backend)
}

// OpenContext bounds dialect initialization by ctx. The returned ORM retains
// the caller's pool, not the startup context; bind each query's own context.
func OpenContext(ctx context.Context, pool *sql.DB, backend string) (*gorm.DB, error) {
	if ctx == nil {
		return nil, errors.New("GORM requires a non-nil initialization context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if pool == nil {
		return nil, errors.New("GORM requires a non-nil SQL pool")
	}
	var dialect gorm.Dialector
	initial := &initializationPool{DB: pool, context: ctx}
	switch backend {
	case "postgres":
		dialect = postgres.New(postgres.Config{Conn: initial})
	case "mariadb", "mysql":
		dialect = mysql.New(mysql.Config{Conn: initial})
	case "sqlite":
		dialect = sqlite.New(sqlite.Config{Conn: initial})
	default:
		return nil, errors.New("GORM backend must be postgres, mariadb, mysql, or sqlite")
	}
	// GORM's default error traces interpolate application values into SQL logs.
	// Applications can opt into a suitable logger through their own sessions.
	orm, err := gorm.Open(dialect, &gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Dialects use background contexts for version discovery. Keep that adapter
	// confined to initialization, including their retained connection settings.
	switch d := dialect.(type) {
	case *postgres.Dialector:
		d.Conn = pool
	case *mysql.Dialector:
		d.Conn = pool
	case *sqlite.Dialector:
		d.Conn = pool
	}
	orm.Config.ConnPool = pool
	orm.Statement.ConnPool = pool
	if err := installTransactionCallbacks(orm); err != nil {
		return nil, err
	}
	return orm, nil
}

type initializationPool struct {
	*sql.DB
	context context.Context
}

func (p *initializationPool) QueryContext(_ context.Context, query string, args ...any) (*sql.Rows, error) {
	return p.DB.QueryContext(p.context, query, args...)
}
func (p *initializationPool) QueryRowContext(_ context.Context, query string, args ...any) *sql.Row {
	return p.DB.QueryRowContext(p.context, query, args...)
}
func (p *initializationPool) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	return p.DB.ExecContext(p.context, query, args...)
}
func (p *initializationPool) PrepareContext(_ context.Context, query string) (*sql.Stmt, error) {
	return p.DB.PrepareContext(p.context, query)
}

// WithSQLTransaction binds a separate GORM session to a caller-owned SQL
// transaction. The transaction must come from the pool and backend used by db.
// The session preserves db's context, configuration, and query clauses without
// modifying db. Writes do not start or finish another transaction: the caller
// must commit or roll back transaction, and must not commit through this handle.
// Queries after completion return database/sql's transaction-completed error.
func WithSQLTransaction(db *gorm.DB, transaction *sql.Tx) (*gorm.DB, error) {
	if db == nil || db.Config == nil || db.Statement == nil || db.Statement.Context == nil {
		return nil, fmt.Errorf("bind SQL transaction: %w", gorm.ErrInvalidDB)
	}
	if transaction == nil {
		return nil, fmt.Errorf("bind SQL transaction: %w", gorm.ErrInvalidTransaction)
	}
	if db.Error != nil {
		return nil, db.Error
	}
	if err := db.Statement.Context.Err(); err != nil {
		return nil, err
	}
	// Rebinding an already transactional handle would silently abandon its unit
	// of work. Accept the same SQL transaction, including a prepared-statement
	// wrapper, but reject any other existing transaction owner.
	if current, bound := boundSQLTransaction(db.Statement.ConnPool); bound && current != transaction {
		return nil, gorm.ErrInvalidTransaction
	}

	session := db.Session(&gorm.Session{
		Context:                db.Statement.Context,
		SkipDefaultTransaction: true,
	})
	session.Statement.ConnPool = transaction
	session.Config.ConnPool = transaction
	if db.PrepareStmt {
		session = session.Session(&gorm.Session{PrepareStmt: true})
	}
	return session, nil
}

// The typed helpers keep Kinmokusei models concrete at the Go interop boundary.
// Kinmokusei does not implicitly convert a source struct pointer to Go's any.
func CreateModel[T any](db *gorm.DB, model *T) error { return db.Create(model).Error }

func FirstModel[T any](db *gorm.DB, model *T, id uint64) error {
	return db.First(model, id).Error
}

func AutoMigrateModel[T any](db *gorm.DB, model *T) error {
	return db.AutoMigrate(model)
}

func DropModelTable[T any](db *gorm.DB, model *T) error {
	return db.Migrator().DropTable(model)
}

// CopyPresentBytes preserves an explicitly present, empty SQL byte value.
func CopyPresentBytes(value []byte) []byte { return append([]byte{}, value...) }

// ReadField maps an Entity property to a generated storage field. Only these
// fields and their schema-derived column names may be used in fluent queries.
type ReadField struct{ Name, Field string }
type readPredicate struct {
	group           *ReadQuery
	relation        string
	related         *ReadQuery
	negated         bool
	disjunction     bool
	field, operator string
	values          []any
}
type readOrder struct{ field, direction string }
type readHavingCount struct {
	operator    string
	value       int64
	disjunction bool
}
type readJoin struct {
	path string
	left bool
}
type readCursorPosition struct {
	id         uint64
	descending bool
	after      bool
	keys       []readCursorKey
	values     []any
	capture    bool
}
type readCursorKey struct {
	field      *schema.Field
	path       string
	column     clause.Column
	capture    int
	descending bool
}

// ReadQuery is immutable. Invalid builder input is retained until execution.
// It never retains an ORM session, request context or transaction.
type ReadQuery struct {
	predicates  []readPredicate
	orders      []readOrder
	having      []readHavingCount
	countOrder  string
	valueOrder  string
	joins       []readJoin
	err         error
	parameters  int
	nodes       int
	depth       int
	requiredIDs []uint64
	cursor      *readCursorPosition
}

func NewReadQuery() *ReadQuery { return &ReadQuery{} }
func cloneReadQuery(query *ReadQuery) *ReadQuery {
	if query == nil {
		return &ReadQuery{err: errors.New("query plan must not be nil")}
	}
	next := *query
	next.predicates = append([]readPredicate(nil), query.predicates...)
	next.orders = append([]readOrder(nil), query.orders...)
	next.having = append([]readHavingCount(nil), query.having...)
	next.joins = append([]readJoin(nil), query.joins...)
	next.requiredIDs = append([]uint64(nil), query.requiredIDs...)
	return &next
}
func appendReadPredicate(query *ReadQuery, field, operator string, values []any) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	if next.nodes >= 64 || next.parameters+len(values) > 512 || len(field) == 0 || len(field) > 128 {
		next.err = errors.New("query exceeds predicate/parameter/field bounds")
		return next
	}
	switch operator {
	case "=", "!=", "<>", ">", ">=", "<", "<=", "like", "in", "null", "not-null":
	default:
		next.err = errors.New("unsupported query comparison")
		return next
	}
	copied := append([]any(nil), values...)
	next.predicates = append(next.predicates, readPredicate{field: field, operator: operator, values: copied})
	next.parameters += len(copied)
	next.nodes++
	return next
}
func ReadWhereNull(query *ReadQuery, field string, notNull bool) *ReadQuery {
	operator := "null"
	if notNull {
		operator = "not-null"
	}
	return appendReadPredicate(query, field, operator, nil)
}

const readOrderLimit = 16

func ReadOrderBy(query *ReadQuery, field, direction string) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	direction = strings.ToLower(direction)
	if (direction != "asc" && direction != "desc") || len(field) == 0 || len(field) > 128 || len(next.orders) >= readOrderLimit {
		next.err = errors.New("orderBy requires a field, asc/desc and at most 16 orders")
		return next
	}
	next.orders = append(next.orders, readOrder{field, direction})
	return next
}

// Grouped-count options are not ordinary row conditions. Non-group terminals
// and condition callbacks reject them rather than silently dropping them.
func ReadHavingCount(query *ReadQuery, operator string, value int64) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	switch operator {
	case "=", "!=", "<>", ">", ">=", "<", "<=":
	default:
		next.err = errors.New("havingCount requires a supported comparison")
		return next
	}
	if value < 0 || next.nodes >= 64 || next.parameters >= 512 {
		next.err = errors.New("havingCount requires a nonnegative count within shared query bounds")
		return next
	}
	next.having = append(next.having, readHavingCount{operator: operator, value: value})
	next.nodes++
	next.parameters++
	return next
}
func ReadOrderByCount(query *ReadQuery, direction string) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	direction = strings.ToLower(direction)
	if direction != "asc" && direction != "desc" {
		next.err = errors.New("orderByCount requires asc or desc")
		return next
	}
	next.countOrder = direction
	return next
}

// ReadOrderByAggregate orders groups by the selected numeric aggregate.
func ReadOrderByAggregate(query *ReadQuery, direction string) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	direction = strings.ToLower(direction)
	if direction != "asc" && direction != "desc" {
		next.err = errors.New("orderByAggregate requires asc or desc")
		return next
	}
	next.valueOrder = direction
	return next
}

func ReadOrHavingCount(query *ReadQuery, operator string, value int64) *ReadQuery {
	next := ReadHavingCount(query, operator, value)
	if next.err == nil {
		next.having[len(next.having)-1].disjunction = true
	}
	return next
}

// HAVING uses SQL's AND-before-OR precedence independently of the row WHERE.
// Every expression and slice belongs to this execution, not the shared plan.
func readHavingConditions(conditions []readHavingCount) []clause.Expression {
	var alternatives, conjunction []clause.Expression
	for _, condition := range conditions {
		if condition.disjunction && len(conjunction) > 0 {
			alternatives = append(alternatives, clause.And(conjunction...))
			conjunction = nil
		}
		conjunction = append(conjunction, condition)
	}
	if len(conjunction) > 0 {
		alternatives = append(alternatives, clause.And(conjunction...))
	}
	if len(alternatives) == 0 {
		return nil
	}
	if len(alternatives) == 1 {
		return alternatives
	}
	return []clause.Expression{clause.Or(alternatives...)}
}
func hasReadGroupOptions(query *ReadQuery) bool {
	return len(query.having) > 0 || query.countOrder != "" || query.valueOrder != ""
}

// ReadJoin joins declared to-one associations without changing the root Entity
// shape or multiplying rows. Joined columns require an explicit path qualifier.
func ReadJoin(query *ReadQuery, path string, left bool) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	parts, err := readRelationPath(path)
	if err != nil {
		next.err = err
		return next
	}
	for _, join := range next.joins {
		if join.path == path {
			if join.left != left {
				next.err = errors.New("association join has conflicting kinds")
			}
			return next
		}
	}
	if len(next.joins) >= 8 || next.nodes+len(parts) > 64 {
		next.err = errors.New("joins exceed 8 paths or shared 64 node bounds")
		return next
	}
	next.joins = append(next.joins, readJoin{path: path, left: left})
	next.nodes += len(parts)
	return next
}

const readCursorHeaderSize = 2 + sha256.Size + 8
const readCursorKeyLimit = 16 * 1024

// ReadCursorWindow owns the cursor state for a single terminal execution.
type ReadCursorWindow struct {
	database   *gorm.DB
	identity   [sha256.Size]byte
	descending bool
	primary    *schema.Field
	keys       []readCursorKey
	version    byte
	limit      int
	boundaryID uint64
	boundary   []any
}

func (window *ReadCursorWindow) Database() *gorm.DB { return window.database }
func (window *ReadCursorWindow) NextCursor(id uint64) (string, error) {
	if window == nil || window.database == nil || id == 0 {
		return "", errors.New("cursor requires an execution window and positive ID")
	}
	if len(window.keys) != 0 {
		return "", errors.New("ordered cursor requires the boundary row")
	}
	return window.encodeCursor(1, id, nil), nil
}

// NextCursorFrom takes the last returned storage row, including its sort keys.
func (window *ReadCursorWindow) NextCursorFrom(row any) (string, error) {
	if window == nil || window.database == nil || window.primary == nil {
		return "", errors.New("cursor requires an execution window")
	}
	value := reflect.Indirect(reflect.ValueOf(row))
	if !value.IsValid() || value.Type() != window.primary.Schema.ModelType {
		return "", errors.New("cursor boundary must be a row of the current Entity")
	}
	id := window.rowID(value)
	if len(window.keys) == 0 {
		return window.NextCursor(id)
	}
	if id == 0 {
		return "", errors.New("cursor requires a positive ID")
	}
	keys := window.boundary
	if window.version == 4 {
		if window.boundaryID != id || len(keys) != len(window.keys) {
			return "", errors.New("joined cursor requires the boundary row from its executed page")
		}
	} else {
		keys = make([]any, len(window.keys))
		ctx := window.database.Statement.Context
		for i, column := range window.keys {
			keys[i], _ = column.field.ValueOf(ctx, value)
		}
	}
	for _, key := range keys {
		scalar := reflect.ValueOf(key)
		for scalar.Kind() == reflect.Pointer {
			scalar = scalar.Elem()
		}
		if scalar.Kind() == reflect.String && !utf8.ValidString(scalar.String()) {
			return "", errors.New("cursor key must be valid UTF-8")
		}
	}
	var payload any = keys
	if window.version == 2 {
		payload = keys[0]
	}
	encoded, err := json.Marshal(payload)
	if err != nil || len(encoded) > readCursorKeyLimit {
		return "", errors.New("cursor key cannot be encoded within the size limit")
	}
	return window.encodeCursor(window.version, id, encoded), nil
}

func (window *ReadCursorWindow) rowID(row reflect.Value) uint64 {
	identifier, _ := window.primary.ValueOf(window.database.Statement.Context, row)
	value := reflect.ValueOf(identifier)
	if value.Kind() != reflect.Uint64 {
		return 0
	}
	return value.Uint()
}

// Find keeps joined sort values separate from storage rows and their preloads.
func (window *ReadCursorWindow) Find(database *gorm.DB, rows any) error {
	if window == nil || window.database == nil || database == nil {
		return gorm.ErrInvalidDB
	}
	if window.version != 4 {
		return database.Find(rows).Error
	}
	window.boundaryID, window.boundary = 0, nil
	destination := reflect.ValueOf(rows)
	if destination.Kind() != reflect.Pointer || destination.IsNil() || destination.Elem().Type() != reflect.SliceOf(window.primary.Schema.ModelType) {
		return errors.New("joined cursor requires a slice of the current Entity storage model")
	}
	destination = destination.Elem()
	wrapper := reflect.New(reflect.SliceOf(readCursorRowType(window.primary.Schema)))
	result := database.Find(wrapper.Interface())
	if result.Error != nil {
		return result.Error
	}
	found := wrapper.Elem()
	rootRows := reflect.MakeSlice(destination.Type(), found.Len(), found.Len())
	for i := 0; i < found.Len(); i++ {
		rootRows.Index(i).Set(found.Index(i).Field(0))
	}
	if i := min(found.Len(), window.limit) - 1; i >= 0 {
		boundary := found.Index(i)
		window.boundaryID = window.rowID(boundary.Field(0))
		window.boundary = make([]any, len(window.keys))
		for j, key := range window.keys {
			if value := boundary.Field(1 + key.capture); !value.IsNil() {
				window.boundary[j] = value.Elem().Interface()
			}
		}
	}
	destination.Set(rootRows)
	if window.primary.Schema.AfterFind {
		// The scan wrapper does not implement the root model's hooks. GORM has
		// already preloaded the rows, so run the usual after-query hook on T.
		result.Statement.Dest = rows
		result.Statement.ReflectValue = destination
		callbacks.AfterQuery(result)
	}
	return result.Error
}

var readCursorStorageTypes = [...]reflect.Type{
	reflect.TypeFor[string](), reflect.TypeFor[int64](), reflect.TypeFor[uint64](), reflect.TypeFor[time.Time](),
}

func readCursorRowType(model *schema.Schema) reflect.Type {
	// Keep one wrapper shape per model regardless of requested sort columns.
	fields := make([]reflect.StructField, 0, 1+len(readCursorStorageTypes)*readOrderLimit)
	fields = append(fields, reflect.StructField{Name: "Row", Type: model.ModelType, Tag: `gorm:"embedded"`})
	prefix := readCursorAliasPrefix(model)
	for kind, value := range readCursorStorageTypes {
		for slot := 0; slot < readOrderLimit; slot++ {
			index := kind*readOrderLimit + slot
			fields = append(fields, reflect.StructField{
				Name: "Sort" + strconv.Itoa(index), Type: reflect.PointerTo(value),
				Tag: reflect.StructTag(`gorm:"column:` + prefix + strconv.Itoa(index) + `"`),
			})
		}
	}
	return reflect.StructOf(fields)
}

func readCursorAliasPrefix(model *schema.Schema) string {
	for serial := 0; ; serial++ {
		prefix := "kranbelk_cursor_" + strconv.Itoa(serial) + "_"
		if !slices.ContainsFunc(model.DBNames, func(name string) bool { return strings.HasPrefix(strings.ToLower(name), prefix) }) {
			return prefix
		}
	}
}

func readCursorStorageKind(field *schema.Field) int {
	switch readScalarType(field.FieldType).Kind() {
	case reflect.String:
		return 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return 1
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return 2
	default:
		return 3 // time.Time is the only other supported cursor type.
	}
}

func (window *ReadCursorWindow) encodeCursor(version byte, id uint64, key []byte) string {
	payload := make([]byte, readCursorHeaderSize, readCursorHeaderSize+len(key))
	payload[0] = version
	if window.descending {
		payload[1] = 1
	}
	copy(payload[2:], window.identity[:])
	binary.BigEndian.PutUint64(payload[2+sha256.Size:], id)
	return base64.RawURLEncoding.EncodeToString(append(payload, key...))
}

// ApplyReadCursor serves callers that produce a cursor from the primary key alone.
func ApplyReadCursor[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, limit int, token string) (*ReadCursorWindow, error) {
	return applyReadCursor(db, query, fields, model, limit, token, readCursorPrimary)
}

// ApplyReadOrderedCursor supports sortable root fields followed by the primary key.
func ApplyReadOrderedCursor[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, limit int, token string) (*ReadCursorWindow, error) {
	return applyReadCursor(db, query, fields, model, limit, token, readCursorRootOrder)
}

// ApplyReadJoinedCursor supports root and declared to-one join sort columns.
// Read joined pages through the window's Find method before calling NextCursorFrom.
func ApplyReadJoinedCursor[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, limit int, token string) (*ReadCursorWindow, error) {
	return applyReadCursor(db, query, fields, model, limit, token, readCursorJoinedOrder)
}

type readCursorMode uint8

const (
	readCursorPrimary readCursorMode = iota
	readCursorRootOrder
	readCursorJoinedOrder
)

func applyReadCursor[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, limit int, token string, mode readCursorMode) (*ReadCursorWindow, error) {
	if db == nil || db.Statement == nil || db.Config == nil || model == nil {
		return nil, gorm.ErrInvalidDB
	}
	if query == nil {
		return nil, errors.New("query plan must not be nil")
	}
	if query.err != nil {
		return nil, query.err
	}
	if limit < 1 || limit > 100 || len(token) > base64.RawURLEncoding.EncodedLen(readCursorHeaderSize+readCursorKeyLimit) {
		return nil, errors.New("cursorPage requires limit 1-100 and an empty or valid cursor")
	}
	if query.cursor != nil || query.nodes >= 64 || (mode == readCursorPrimary && len(query.orders) > 1) {
		return nil, errors.New("cursorPage requires a valid ordering and capacity for its seek guard")
	}
	if len(db.Statement.Joins) > 0 || len(db.Statement.Selects) > 0 || len(db.Statement.Omits) > 0 || db.Statement.Distinct || db.Statement.SQL.Len() > 0 {
		return nil, errors.New("cursorPage requires a complete root without native query-shape overrides")
	}
	for _, name := range []string{"FROM", "SELECT", "GROUP BY", "ORDER BY", "LIMIT"} {
		if _, exists := db.Statement.Clauses[name]; exists {
			return nil, errors.New("cursorPage cannot replace native FROM/SELECT/GROUP BY/ORDER BY/LIMIT clauses")
		}
	}
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(model); err != nil {
		return nil, err
	}
	primary := statement.Schema.PrioritizedPrimaryField
	if len(statement.Schema.PrimaryFields) != 1 || primary == nil || primary.FieldType.Kind() != reflect.Uint64 || primary.DBName == "" {
		return nil, errors.New("cursorPage requires a sole uint64 primary key")
	}
	descending := false
	joined := false
	keys := make([]readCursorKey, 0, len(query.orders))
	seen := make(map[string]bool, len(query.orders))
	for i, order := range query.orders {
		field, path, err := readCursorOrderField(statement.Schema, fields, order.field, mode)
		if err != nil {
			return nil, err
		}
		rootPrimary := path == "" && field == primary
		if !rootPrimary && (mode == readCursorPrimary || !readCursorSortable(field)) {
			return nil, errors.New("cursorPage requires a supported sort column")
		}
		identity := path + "\x00" + field.DBName
		if seen[identity] || (rootPrimary && i != len(query.orders)-1) {
			return nil, errors.New("cursorPage requires distinct sort columns with the primary key last")
		}
		seen[identity] = true
		descending = order.direction == "desc"
		if !rootPrimary {
			keys = append(keys, readCursorKey{field: field, path: path, descending: descending})
			joined = joined || path != ""
		}
	}
	identity := statement.Schema.ModelType.PkgPath() + "\x00" + statement.Schema.ModelType.Name() + "\x00" + statement.Schema.Table + "\x00" + primary.DBName
	version := byte(1)
	if len(keys) != 0 {
		if len(db.Statement.ColumnMapping) != 0 || hasDeferredGORMScope(db.Statement) {
			return nil, errors.New("ordered cursor requires a root without column mapping or deferred scopes")
		}
		if joined {
			version = 4
			var slots [len(readCursorStorageTypes)]int
			for i := range keys {
				key := &keys[i]
				kind := readCursorStorageKind(key.field)
				key.capture = kind*readOrderLimit + slots[kind]
				slots[kind]++
				identity += "\x00" + key.path + "\x00" + key.field.DBName + "\x00" + key.field.FieldType.String() + "\x00" + strconv.FormatBool(key.descending)
			}
		} else if len(keys) == 1 && keys[0].descending == descending {
			version = 2
			field := keys[0].field
			identity += "\x00" + field.DBName + "\x00" + field.FieldType.String()
		} else {
			version = 3
			for _, key := range keys {
				identity += "\x00" + key.field.DBName + "\x00" + key.field.FieldType.String() + "\x00" + strconv.FormatBool(key.descending)
			}
		}
	}
	parameters := 2*len(keys) + 1
	if query.parameters > 512-parameters {
		return nil, errors.New("cursorPage exceeds the parameter budget for its seek guard")
	}
	position := &readCursorPosition{descending: descending, keys: keys, capture: joined}
	window := &ReadCursorWindow{identity: sha256.Sum256([]byte(identity)), descending: descending, primary: primary, keys: keys, version: version, limit: limit}
	if token != "" {
		if err := window.decodeCursor(token, position); err != nil {
			return nil, err
		}
	}
	next := cloneReadQuery(query)
	next.cursor = position
	next.nodes++
	next.parameters += parameters
	database, err := ApplyReadQuery(db, next, fields, model)
	if err != nil {
		return nil, err
	}
	window.database = database.Limit(limit + 1)
	return window, nil
}

func (window *ReadCursorWindow) decodeCursor(token string, position *readCursorPosition) error {
	payload, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(payload) < readCursorHeaderSize || strings.ContainsAny(token, "\r\n") || payload[0] != window.version || payload[1] > 1 || (payload[1] == 1) != window.descending || !bytes.Equal(payload[2:2+sha256.Size], window.identity[:]) {
		return errors.New("invalid cursor version, Entity or sort order")
	}
	position.id = binary.BigEndian.Uint64(payload[2+sha256.Size : readCursorHeaderSize])
	if position.id == 0 {
		return errors.New("cursor requires a positive ID")
	}
	position.after = true
	key := payload[readCursorHeaderSize:]
	if window.version == 1 {
		if len(key) != 0 {
			return errors.New("invalid primary-key cursor length")
		}
		return nil
	}
	if len(key) > readCursorKeyLimit || !utf8.Valid(key) || !json.Valid(key) {
		return errors.New("invalid ordered cursor key")
	}
	decoder := json.NewDecoder(bytes.NewReader(key))
	decoder.UseNumber()
	var encoded any
	if err := decoder.Decode(&encoded); err != nil {
		return errors.New("invalid ordered cursor key")
	}
	values := []any{encoded}
	if window.version >= 3 {
		values, _ = encoded.([]any)
	}
	if len(values) != len(window.keys) {
		return errors.New("cursor key count does not match the sort order")
	}
	for i, key := range window.keys {
		fieldType := key.field.FieldType
		if values[i] == nil && (key.path != "" || fieldType.Kind() == reflect.Pointer) {
			continue
		}
		values[i], err = readSnapshotFieldValue(values[i], readScalarType(fieldType))
		if err != nil {
			return errors.New("cursor key does not match the sort column")
		}
	}
	position.values = values
	return nil
}

func readCursorOrderField(model *schema.Schema, fields []ReadField, name string, mode readCursorMode) (*schema.Field, string, error) {
	path := ""
	if separator := strings.LastIndexByte(name, '.'); separator >= 0 {
		if mode != readCursorJoinedOrder {
			return nil, "", errors.New("cursorPage requires a root sort column")
		}
		parts, err := readRelationPath(name[:separator])
		if err != nil {
			return nil, "", err
		}
		for i, part := range parts {
			association, err := resolveReadRelation(model, part)
			if err != nil {
				return nil, "", err
			}
			parts[i], model = association.Name, association.FieldSchema
		}
		path, name = strings.Join(parts, "."), name[separator+1:]
		fields = relatedReadFields(model)
	}
	field := readAllowedField(model, fields, name)
	if field == nil {
		return nil, "", errors.New("cursorPage requires a supported sort column")
	}
	return field, path, nil
}

func readAllowedField(model *schema.Schema, fields []ReadField, name string) *schema.Field {
	for _, allowed := range fields {
		field := model.FieldsByName[allowed.Field]
		if field != nil && field.DBName != "" && (name == allowed.Name || name == field.DBName) {
			return field
		}
	}
	return nil
}

func readCursorSortable(field *schema.Field) bool {
	if !field.Readable || field.Serializer != nil {
		return false
	}
	scalar := readScalarType(field.FieldType)
	if scalar == reflect.TypeFor[time.Time]() {
		return true
	}
	switch scalar.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

func readCursorCompare(column clause.Column, value any, descending bool) clause.Expression {
	if descending {
		return clause.Lt{Column: column, Value: value}
	}
	return clause.Gt{Column: column, Value: value}
}

func (position *readCursorPosition) seek(table, primary string) clause.Expression {
	id := clause.Column{Table: table, Name: primary}
	after := readCursorCompare(id, position.id, position.after && position.descending)
	if len(position.keys) == 0 || !position.after {
		return after
	}
	// Factor the equal prefix into a nested predicate so each sort value
	// needs at most one range binding and one equality binding.
	for i := len(position.keys) - 1; i >= 0; i-- {
		order := position.keys[i]
		key := order.column
		nullKey := clause.Eq{Column: key, Value: nil}
		value := position.values[i]
		if value == nil {
			after = clause.And(nullKey, after)
			continue
		}
		after = clause.Or(
			readCursorCompare(key, value, order.descending),
			clause.And(clause.Eq{Column: key, Value: value}, after),
			nullKey,
		)
	}
	return clause.And(clause.Expr{SQL: "? > 0", Vars: []any{id}}, after)
}

type readCursorOrder struct {
	keys       []readCursorKey
	id         clause.Column
	descending bool
}

func (order readCursorOrder) Build(builder clause.Builder) {
	for _, field := range order.keys {
		key := field.column
		builder.WriteString("CASE WHEN ")
		builder.WriteQuoted(key)
		builder.WriteString(" IS NULL THEN 1 ELSE 0 END ASC, ")
		builder.WriteQuoted(key)
		if field.descending {
			builder.WriteString(" DESC")
		}
		builder.WriteString(", ")
	}
	builder.WriteQuoted(order.id)
	if order.descending {
		builder.WriteString(" DESC")
	}
}

// ApplyReadQuery validates all names/types before returning a separate GORM
// session. Columns and orders are quoted clauses; values cannot supply SQL.
func ApplyReadQuery[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T) (*gorm.DB, error) {
	return applyReadQuery(db, query, fields, model, nil)
}

// ApplyRootProjection selects only the declared scalar columns. The generated
// repository maps the storage rows to a DTO and never restores an Entity.
func ApplyRootProjection[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, names []string, limit, offset int) (*gorm.DB, error) {
	if db == nil || db.Statement == nil || db.Config == nil || model == nil {
		return nil, gorm.ErrInvalidDB
	}
	if err := validateProjectionShape(db.Statement, len(names), limit, offset); err != nil {
		return nil, err
	}
	database, err := ApplyReadQuery(db, query, fields, model)
	if err != nil {
		return nil, err
	}
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(model); err != nil {
		return nil, err
	}
	byName := make(map[string]*schema.Field, len(fields))
	for _, field := range fields {
		byName[field.Name] = statement.Schema.FieldsByName[field.Field]
	}
	columns := make([]clause.Column, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		field := byName[name]
		if field == nil || field.DBName == "" || !field.Readable || seen[field.DBName] {
			return nil, errors.New("projection requires distinct declared root fields")
		}
		seen[field.DBName] = true
		columns = append(columns, clause.Column{Table: clause.CurrentTable, Name: field.DBName})
	}
	return database.Session(&gorm.Session{SkipHooks: true}).Clauses(clause.Select{Columns: columns}).Limit(limit).Offset(offset), nil
}

// ReadProjectionColumn names a root or explicitly joined column and its
// expected storage type. Result aliases are fixed by position, not by input.
type ReadProjectionColumn struct{ Path, StorageType string }

// ApplyJoinedProjection selects scalar columns into an independent tagged DTO
// with kranbelk_p1, kranbelk_p2, ... column tags. Joined destinations are nullable.
func ApplyJoinedProjection[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, projection []ReadProjectionColumn, limit, offset int) (*gorm.DB, error) {
	if db == nil || db.Statement == nil || db.Config == nil || model == nil {
		return nil, gorm.ErrInvalidDB
	}
	if err := validateProjectionShape(db.Statement, len(projection), limit, offset); err != nil {
		return nil, err
	}
	database, err := applyReadQueryWithProjection(db, query, fields, model, nil, projection)
	if err != nil {
		return nil, err
	}
	return database.Session(&gorm.Session{SkipHooks: true}).Limit(limit).Offset(offset), nil
}

func validateProjectionShape(s *gorm.Statement, size, limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || size == 0 || size > 32 {
		return errors.New("projection requires 1–32 fields, a limit of 1–100 and a nonnegative offset")
	}
	if len(s.Joins) != 0 || len(s.Selects) != 0 || len(s.Omits) != 0 || len(s.Preloads) != 0 || len(s.ColumnMapping) != 0 || s.Distinct || s.SQL.Len() != 0 || hasDeferredGORMScope(s) {
		return errors.New("projection requires an unprojected root without native joins, preloads or deferred scopes")
	}
	for _, name := range []string{"FROM", "SELECT", "GROUP BY", "LIMIT"} {
		if _, exists := s.Clauses[name]; exists {
			return errors.New("projection cannot replace native FROM/SELECT/GROUP BY/LIMIT clauses")
		}
	}
	return nil
}

func projectionStorageType(field reflect.Type) string {
	base := readScalarType(field)
	switch base {
	case reflect.TypeFor[[]byte]():
		return "[]byte"
	case reflect.TypeFor[string](), reflect.TypeFor[bool](), reflect.TypeFor[int](), reflect.TypeFor[int64](), reflect.TypeFor[uint64](), reflect.TypeFor[float64](), reflect.TypeFor[time.Time]():
		return base.String()
	default:
		return ""
	}
}

type readGroupKey uint8

const (
	noGroupKey readGroupKey = iota
	textGroupKey
	signedGroupKey
	unsignedGroupKey
)

func (key readGroupKey) validate(field reflect.Type) error {
	switch key {
	case textGroupKey:
		if readScalarType(field).Kind() == reflect.String {
			return nil
		}
		return errors.New("text grouping requires a text key column")
	case signedGroupKey:
		if signedAggregateColumn(field) {
			return nil
		}
		return errors.New("signed grouping requires a signed integer key column")
	case unsignedGroupKey:
		switch readScalarType(field).Kind() {
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return nil
		}
		return errors.New("unsigned grouping requires an unsigned integer key column")
	}
	return errors.New("invalid group key type")
}

type readCountSpec struct {
	field           string
	groupValueField string
	valueOperation  string
	distinct        bool
	groupKey        readGroupKey
	limit, offset   int
}

// ReadIntegerAggregate scans into an exact signed integer. SQL NULL remains
// absent; the generated sum terminal maps an empty aggregate to zero.
func ReadIntegerAggregate[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, field, operation string) (*int64, error) {
	if !signedAggregateOperation(operation) {
		return nil, errors.New("unsupported signed integer aggregate")
	}
	database, err := applyReadQuery(db, query, fields, model, &readCountSpec{field: field, valueOperation: operation})
	if err != nil {
		return nil, err
	}
	var result struct {
		Value *int64 `gorm:"column:kranbelk_integer"`
	}
	if err := database.Find(&result).Error; err != nil {
		return nil, err
	}
	return result.Value, nil
}

func signedAggregateOperation(operation string) bool {
	return operation == "sum" || operation == "min" || operation == "max"
}

// ReadAverage scans the SQL average as a finite float64. Empty and all-NULL
// inputs preserve SQL NULL.
func ReadAverage[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, field string) (*float64, error) {
	database, err := applyReadQuery(db, query, fields, model, &readCountSpec{field: field, valueOperation: "avg"})
	if err != nil {
		return nil, err
	}
	var result struct {
		Value *float64 `gorm:"column:kranbelk_average"`
	}
	if err := database.Find(&result).Error; err != nil {
		return nil, err
	}
	if err := validateAverage(result.Value); err != nil {
		return nil, err
	}
	return result.Value, nil
}

func validateAverage(value *float64) error {
	if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
		return errors.New("average is outside the finite float64 range")
	}
	return nil
}

func signedAggregateColumn(field reflect.Type) bool {
	switch readScalarType(field).Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return true
	default:
		return false
	}
}

type readValueAggregate struct {
	column      clause.Column
	operation   string
	castDecimal bool
}

func newReadValueAggregate(dialect string, column clause.Column, field reflect.Type, operation string) (readValueAggregate, error) {
	aggregate := readValueAggregate{column: column, operation: operation}
	if operation != "avg" {
		if !signedAggregateColumn(field) {
			return aggregate, errors.New("sum/min/max and their grouped variants require signed integer value columns")
		}
		return aggregate, nil
	}
	switch readScalarType(field).Kind() {
	case reflect.Float32, reflect.Float64:
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		// MySQL and MariaDB round AVG of an integer to the session's division
		// increment (normally four places). Supply a fractional scale without
		// converting the input to binary floating point first.
		aggregate.castDecimal = dialect == "mysql"
	default:
		return aggregate, errors.New("avg and avgBy require a numeric value column")
	}
	return aggregate, nil
}

func (aggregate readValueAggregate) Build(builder clause.Builder) {
	aggregate.writeValue(builder)
	builder.WriteString(" AS ")
	alias := "kranbelk_integer"
	if aggregate.operation == "avg" {
		alias = "kranbelk_average"
	}
	builder.WriteQuoted(clause.Column{Name: alias})
}

func (aggregate readValueAggregate) writeValue(builder clause.Builder) {
	builder.WriteString(strings.ToUpper(aggregate.operation))
	builder.WriteByte('(')
	if aggregate.castDecimal {
		builder.WriteString("CAST(")
	}
	builder.WriteQuoted(aggregate.column)
	if aggregate.castDecimal {
		builder.WriteString(" AS DECIMAL(40, 20))")
	}
	builder.WriteByte(')')
}

// ReadCountValues executes a scalar aggregate, never a partial Entity read.
// COUNT(field) and COUNT(DISTINCT field) both ignore SQL NULL values.
func ReadCountValues[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, field string, distinct bool) (int64, error) {
	database, err := applyReadQuery(db, query, fields, model, &readCountSpec{field: field, distinct: distinct})
	if err != nil {
		return 0, err
	}
	var result struct {
		Total int64 `gorm:"column:total"`
	}
	if err := database.Find(&result).Error; err != nil {
		return 0, err
	}
	return result.Total, nil
}

// ReadCountGroup is a projection, not a storage model or Entity.
type ReadCountGroup struct {
	Value *string `gorm:"column:kranbelk_group"`
	Count int64   `gorm:"column:kranbelk_count"`
}

func ReadTextCountGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, field string, limit, offset int) ([]ReadCountGroup, error) {
	result, err := readCountGroups[ReadCountGroup](db, query, fields, model, field, textGroupKey, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, row := range result {
		if err := validateTextGroupKey(row.Value); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ReadIntCountGroup keeps SQL NULL separate from zero and preserves int64 precision.
type ReadIntCountGroup struct {
	Value *int64 `gorm:"column:kranbelk_group"`
	Count int64  `gorm:"column:kranbelk_count"`
}

func ReadIntCountGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, field string, limit, offset int) ([]ReadIntCountGroup, error) {
	return readCountGroups[ReadIntCountGroup](db, query, fields, model, field, signedGroupKey, limit, offset)
}

// ReadUintCountGroup keeps identifiers in their unsigned integer range.
type ReadUintCountGroup struct {
	Value *uint64 `gorm:"column:kranbelk_group"`
	Count int64   `gorm:"column:kranbelk_count"`
}

func ReadUintCountGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, field string, limit, offset int) ([]ReadUintCountGroup, error) {
	return readCountGroups[ReadUintCountGroup](db, query, fields, model, field, unsignedGroupKey, limit, offset)
}

func readCountGroups[R, T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, field string, key readGroupKey, limit, offset int) ([]R, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, errors.New("group count requires limit 1-100 and a nonnegative offset")
	}
	database, err := applyReadQuery(db, query, fields, model, &readCountSpec{field: field, groupKey: key, limit: limit, offset: offset})
	if err != nil {
		return nil, err
	}
	result := []R{}
	if err := database.Find(&result).Error; err != nil {
		return nil, err
	}
	return result, nil
}

// ReadIntegerGroup carries a text key and exact integer aggregate. SQL NULL
// remains distinct from a present zero in either column.
type ReadIntegerGroup struct {
	Key   *string `gorm:"column:kranbelk_group"`
	Value *int64  `gorm:"column:kranbelk_integer"`
}

func ReadTextIntegerGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field, operation string, limit, offset int) ([]ReadIntegerGroup, error) {
	result, err := readIntegerGroups[ReadIntegerGroup](db, query, fields, model, key, field, operation, textGroupKey, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, row := range result {
		if err := validateTextGroupKey(row.Key); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ReadIntIntegerGroup contains an exact signed key and integer aggregate.
type ReadIntIntegerGroup struct {
	Key   *int64 `gorm:"column:kranbelk_group"`
	Value *int64 `gorm:"column:kranbelk_integer"`
}

func ReadIntIntegerGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field, operation string, limit, offset int) ([]ReadIntIntegerGroup, error) {
	return readIntegerGroups[ReadIntIntegerGroup](db, query, fields, model, key, field, operation, signedGroupKey, limit, offset)
}

// ReadUintIntegerGroup contains an exact unsigned key and integer aggregate.
type ReadUintIntegerGroup struct {
	Key   *uint64 `gorm:"column:kranbelk_group"`
	Value *int64  `gorm:"column:kranbelk_integer"`
}

func ReadUintIntegerGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field, operation string, limit, offset int) ([]ReadUintIntegerGroup, error) {
	return readIntegerGroups[ReadUintIntegerGroup](db, query, fields, model, key, field, operation, unsignedGroupKey, limit, offset)
}

func readIntegerGroups[R, T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field, operation string, keyKind readGroupKey, limit, offset int) ([]R, error) {
	if !signedAggregateOperation(operation) {
		return nil, errors.New("unsupported grouped integer aggregate")
	}
	return readGroupedValues[R](db, query, fields, model, key, field, operation, keyKind, limit, offset)
}

// ReadAverageGroup carries a text key and its nullable average.
type ReadAverageGroup struct {
	Key   *string  `gorm:"column:kranbelk_group"`
	Value *float64 `gorm:"column:kranbelk_average"`
}

func ReadTextAverageGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field string, limit, offset int) ([]ReadAverageGroup, error) {
	result, err := readGroupedValues[ReadAverageGroup](db, query, fields, model, key, field, "avg", textGroupKey, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, row := range result {
		if err := validateTextGroupKey(row.Key); err != nil {
			return nil, err
		}
		if err := validateAverage(row.Value); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ReadIntAverageGroup contains an exact signed key and a nullable average.
type ReadIntAverageGroup struct {
	Key   *int64   `gorm:"column:kranbelk_group"`
	Value *float64 `gorm:"column:kranbelk_average"`
}

func ReadIntAverageGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field string, limit, offset int) ([]ReadIntAverageGroup, error) {
	result, err := readGroupedValues[ReadIntAverageGroup](db, query, fields, model, key, field, "avg", signedGroupKey, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, row := range result {
		if err := validateAverage(row.Value); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ReadUintAverageGroup contains an exact unsigned key and a nullable average.
type ReadUintAverageGroup struct {
	Key   *uint64  `gorm:"column:kranbelk_group"`
	Value *float64 `gorm:"column:kranbelk_average"`
}

func ReadUintAverageGroups[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field string, limit, offset int) ([]ReadUintAverageGroup, error) {
	result, err := readGroupedValues[ReadUintAverageGroup](db, query, fields, model, key, field, "avg", unsignedGroupKey, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, row := range result {
		if err := validateAverage(row.Value); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func readGroupedValues[R, T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, key, field, operation string, keyKind readGroupKey, limit, offset int) ([]R, error) {
	if len(field) == 0 || len(field) > 128 || limit < 1 || limit > 100 || offset < 0 {
		return nil, errors.New("grouped numeric aggregates require a bounded value field, limit 1-100 and a nonnegative offset")
	}
	spec := &readCountSpec{field: key, groupValueField: field, valueOperation: operation, groupKey: keyKind, limit: limit, offset: offset}
	database, err := applyReadQuery(db, query, fields, model, spec)
	if err != nil {
		return nil, err
	}
	result := []R{}
	if err := database.Find(&result).Error; err != nil {
		return nil, err
	}
	return result, nil
}

func validateTextGroupKey(key *string) error {
	if key != nil && (!utf8.ValidString(*key) || len(*key) > 16384) {
		return errors.New("group key must be UTF-8 and at most 16 KiB")
	}
	return nil
}

type readGroupExpression struct {
	column clause.Column
	value  *readValueAggregate
}

func (group readGroupExpression) Build(builder clause.Builder) {
	builder.WriteQuoted(group.column)
	builder.WriteString(" AS ")
	builder.WriteQuoted(clause.Column{Name: "kranbelk_group"})
	builder.WriteString(", ")
	if group.value != nil {
		group.value.Build(builder)
		return
	}
	builder.WriteString("COUNT(*) AS ")
	builder.WriteQuoted(clause.Column{Name: "kranbelk_count"})
}

type readGroupOrder struct {
	column         clause.Column
	countDirection string
	valueDirection string
	value          *readValueAggregate
}

func (group readGroupOrder) Build(builder clause.Builder) {
	if group.countDirection != "" {
		builder.WriteString("COUNT(*) ")
		builder.WriteString(strings.ToUpper(group.countDirection))
		builder.WriteString(", ")
	}
	if group.valueDirection != "" {
		if group.value.operation == "sum" {
			builder.WriteString("COALESCE(")
			group.value.writeValue(builder)
			builder.WriteString(", 0)")
		} else {
			builder.WriteString("CASE WHEN ")
			group.value.writeValue(builder)
			builder.WriteString(" IS NULL THEN 1 ELSE 0 END ASC, ")
			group.value.writeValue(builder)
		}
		builder.WriteByte(' ')
		builder.WriteString(strings.ToUpper(group.valueDirection))
		builder.WriteString(", ")
	}
	builder.WriteString("CASE WHEN ")
	builder.WriteQuoted(group.column)
	builder.WriteString(" IS NULL THEN 0 ELSE 1 END ASC, ")
	builder.WriteQuoted(group.column)
	builder.WriteString(" ASC")
}

func (having readHavingCount) Build(builder clause.Builder) {
	builder.WriteString("COUNT(*) ")
	builder.WriteString(having.operator)
	builder.WriteByte(' ')
	builder.AddVar(builder, having.value)
}

type readCountExpression struct {
	column   clause.Column
	distinct bool
}

func (count readCountExpression) Build(builder clause.Builder) {
	builder.WriteString("COUNT(")
	if count.distinct {
		builder.WriteString("DISTINCT ")
	}
	builder.WriteQuoted(count.column)
	builder.WriteString(") AS ")
	builder.WriteQuoted(clause.Column{Name: "total"})
}

func applyReadQuery[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, count *readCountSpec) (*gorm.DB, error) {
	return applyReadQueryWithProjection(db, query, fields, model, count, nil)
}

func applyReadQueryWithProjection[T any](db *gorm.DB, query *ReadQuery, fields []ReadField, model *T, count *readCountSpec, projection []ReadProjectionColumn) (*gorm.DB, error) {
	if db == nil || db.Statement == nil || db.Config == nil || model == nil {
		return nil, gorm.ErrInvalidDB
	}
	if query == nil {
		return nil, errors.New("query plan must not be nil")
	}
	if query.err != nil {
		return nil, query.err
	}
	if query.valueOrder != "" {
		if count == nil || count.groupKey == noGroupKey || count.groupValueField == "" {
			return nil, errors.New("orderByAggregate requires a grouped sum, minimum, maximum or average")
		}
		if query.countOrder != "" {
			return nil, errors.New("orderByAggregate and orderByCount cannot be combined")
		}
	}
	if hasReadGroupOptions(query) && (count == nil || count.groupKey == noGroupKey) {
		return nil, errors.New("havingCount and orderByCount require a grouped aggregate")
	}
	if db.Error != nil {
		return nil, db.Error
	}
	if db.Statement.Context == nil {
		return nil, errors.New("query requires a context")
	}
	if err := db.Statement.Context.Err(); err != nil {
		return nil, err
	}
	if count != nil {
		if count.valueOperation != "" && count.valueOperation != "avg" && !signedAggregateOperation(count.valueOperation) {
			return nil, errors.New("unsupported numeric aggregate")
		}
		numericKey := count.groupKey == signedGroupKey || count.groupKey == unsignedGroupKey
		if (numericKey || count.groupValueField != "" || count.valueOperation == "avg") && (len(db.Statement.ColumnMapping) != 0 || hasDeferredGORMScope(db.Statement)) {
			return nil, errors.New("numeric grouping and averages require a root without column mapping or deferred scopes")
		}
		if len(count.field) == 0 || len(count.field) > 128 || len(db.Statement.Joins) > 0 || len(db.Statement.Selects) > 0 || len(db.Statement.Omits) > 0 || db.Statement.Distinct || len(db.Statement.Preloads) > 0 || db.Statement.SQL.Len() > 0 {
			return nil, errors.New("column counts require a bounded field and an unprojected root without native joins/preloads")
		}
		for _, name := range []string{"FROM", "SELECT", "GROUP BY", "LIMIT"} {
			if _, exists := db.Statement.Clauses[name]; exists {
				return nil, errors.New("column counts cannot replace native FROM/SELECT/GROUP BY/LIMIT clauses")
			}
		}
	}
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(model); err != nil {
		return nil, err
	}
	resolve := func(scope readScope, name string) (clause.Column, reflect.Type, error) {
		if index := strings.LastIndexByte(name, '.'); index >= 0 {
			var err error
			scope, err = joinedReadScope(scope, name[:index])
			if err != nil {
				return clause.Column{}, nil, err
			}
			name = name[index+1:]
		}
		if field := readAllowedField(scope.schema, scope.fields, name); field != nil {
			return clause.Column{Table: scope.table, Name: field.DBName}, field.FieldType, nil
		}
		return clause.Column{}, nil, errors.New("unknown Entity query field")
	}
	primary := statement.Schema.PrioritizedPrimaryField
	if primary == nil {
		return nil, errors.New("Entity query requires a primary key")
	}
	usedAliases := map[string]bool{db.Statement.Table: true, statement.Table: true, statement.Schema.Table: true}
	for _, name := range []string{db.Statement.Table, statement.Schema.Table} {
		parts := strings.Split(name, ".")
		usedAliases[parts[len(parts)-1]] = true
	}
	serial := 0
	alias := func() string {
		for {
			serial++
			name := "kranbelk_related_" + strconv.Itoa(serial)
			if !usedAliases[name] {
				usedAliases[name] = true
				return name
			}
		}
	}
	root := readScope{schema: statement.Schema, fields: fields, table: clause.CurrentTable}
	var joins []clause.Join
	if len(query.joins) > 0 {
		if len(db.Statement.Joins) > 0 || len(db.Statement.Selects) > 0 || len(db.Statement.Omits) > 0 || db.Statement.Distinct {
			return nil, errors.New("Entity joins require an unprojected root without native joins")
		}
		for _, name := range []string{"FROM", "SELECT", "GROUP BY"} {
			if _, exists := db.Statement.Clauses[name]; exists {
				return nil, errors.New("Entity joins cannot replace native FROM/SELECT/GROUP BY clauses")
			}
		}
		root.joined = make(map[string]readScope)
		kinds := make(map[string]bool)
		for _, join := range query.joins {
			parent, canonical := root, ""
			parts := strings.Split(join.path, ".")
			for index, part := range parts {
				target, err := resolveReadRelation(parent.schema, part)
				if err != nil {
					return nil, err
				}
				canonical += "." + target.Name
				if child, found := root.joined[canonical]; found {
					if index == len(parts)-1 && kinds[canonical] != join.left {
						return nil, errors.New("association join has conflicting kinds")
					}
					parent = child
					continue
				}
				if target.Type != schema.BelongsTo || len(target.References) != 1 || len(target.FieldSchema.PrimaryFields) != 1 {
					return nil, errors.New("Entity joins require single-primary-key belongs-to associations; use whereHas for collections")
				}
				ref := target.References[0]
				if ref.OwnPrimaryKey || ref.PrimaryValue != "" || ref.PrimaryKey != target.FieldSchema.PrimaryFields[0] || ref.ForeignKey == nil || ref.PrimaryKey.DBName == "" || ref.ForeignKey.DBName == "" {
					return nil, errors.New("Entity join requires a foreign key referencing the target primary key")
				}
				child := readScope{schema: target.FieldSchema, fields: relatedReadFields(target.FieldSchema), table: alias()}
				kind := clause.InnerJoin
				if join.left {
					kind = clause.LeftJoin
				}
				joins = append(joins, clause.Join{Type: kind, Table: clause.Table{Name: child.schema.Table, Alias: child.table}, ON: clause.Where{Exprs: []clause.Expression{clause.Eq{Column: clause.Column{Table: child.table, Name: ref.PrimaryKey.DBName}, Value: clause.Column{Table: parent.table, Name: ref.ForeignKey.DBName}}}}})
				root.joined[canonical], kinds[canonical] = child, join.left
				parent = child
			}
		}
	}
	if query.cursor != nil && len(query.cursor.keys) != 0 {
		// Resolve qualified paths with aliases from this execution's joins.
		planned := *query
		cursor := *query.cursor
		cursor.keys = append([]readCursorKey(nil), cursor.keys...)
		for i := range cursor.keys {
			key := &cursor.keys[i]
			name := key.field.DBName
			if key.path != "" {
				name = key.path + "." + name
			}
			column, _, err := resolve(root, name)
			if err != nil {
				return nil, err
			}
			key.column = column
		}
		planned.cursor = &cursor
		query = &planned
	}
	var compile func(*ReadQuery, readScope) (clause.Expression, error)
	var relation func(readScope, []string, *ReadQuery, bool) (clause.Expression, error)
	relation = func(parent readScope, parts []string, childPlan *ReadQuery, negated bool) (clause.Expression, error) {
		target, err := resolveReadRelation(parent.schema, parts[0])
		if err != nil {
			return nil, err
		}
		child := readScope{schema: target.FieldSchema, fields: relatedReadFields(target.FieldSchema), table: alias()}
		var selected clause.Expression
		if len(parts) > 1 {
			selected, err = relation(child, parts[1:], childPlan, false)
		} else {
			selected, err = compile(childPlan, child)
		}
		if err != nil {
			return nil, err
		}
		if target.Type == schema.Many2Many {
			return manyToManyReadExists(parent, child, target, alias(), selected, negated)
		}
		if len(target.References) != 1 {
			return nil, errors.New("related query requires one declared key reference")
		}
		reference := target.References[0]
		if reference.PrimaryKey == nil || reference.ForeignKey == nil || reference.PrimaryValue != "" {
			return nil, errors.New("unsupported relation key reference")
		}
		var outerName, innerName string
		if reference.OwnPrimaryKey {
			outerName = reference.PrimaryKey.DBName
			innerName = reference.ForeignKey.DBName
		} else {
			outerName = reference.ForeignKey.DBName
			innerName = reference.PrimaryKey.DBName
		}
		if outerName == "" || innerName == "" {
			return nil, errors.New("relation keys require storage columns")
		}
		correlations := []clause.Expression{clause.Eq{Column: clause.Column{Table: child.table, Name: innerName}, Value: clause.Column{Table: parent.table, Name: outerName}}}
		if selected != nil {
			correlations = append(correlations, selected)
		}
		return readExists{table: clause.Table{Name: child.schema.Table, Alias: child.table}, condition: clause.And(correlations...), negated: negated}, nil
	}
	compile = func(plan *ReadQuery, scope readScope) (clause.Expression, error) {
		if plan == nil {
			return nil, errors.New("query group must not be nil")
		}
		if plan.err != nil {
			return nil, plan.err
		}
		var alternatives, conjunction []clause.Expression
		for _, predicate := range plan.predicates {
			var expression clause.Expression
			if predicate.group != nil {
				var err error
				expression, err = compile(predicate.group, scope)
				if err != nil {
					return nil, err
				}
			} else if predicate.relation != "" {
				var err error
				expression, err = relation(scope, strings.Split(predicate.relation, "."), predicate.related, predicate.negated)
				if err != nil {
					return nil, err
				}
			} else {
				column, fieldType, err := resolve(scope, predicate.field)
				if err != nil {
					return nil, err
				}
				values := make([]any, len(predicate.values))
				for index, value := range predicate.values {
					converted, err := readSnapshotFieldValue(value.(readJSONValue).value, readScalarType(fieldType))
					if err != nil {
						return nil, err
					}
					values[index] = converted
				}
				switch predicate.operator {
				case "null":
					expression = clause.Eq{Column: column, Value: nil}
				case "not-null":
					expression = clause.Neq{Column: column, Value: nil}
				case "in":
					expression = clause.IN{Column: column, Values: values}
				case "=":
					expression = clause.Eq{Column: column, Value: values[0]}
				case "!=", "<>":
					expression = clause.Neq{Column: column, Value: values[0]}
				case ">":
					expression = clause.Gt{Column: column, Value: values[0]}
				case ">=":
					expression = clause.Gte{Column: column, Value: values[0]}
				case "<":
					expression = clause.Lt{Column: column, Value: values[0]}
				case "<=":
					expression = clause.Lte{Column: column, Value: values[0]}
				case "like":
					if fieldType.Kind() == reflect.Pointer {
						fieldType = fieldType.Elem()
					}
					if fieldType.Kind() != reflect.String {
						return nil, errors.New("like requires a text field")
					}
					expression = clause.Like{Column: column, Value: values[0]}
				default:
					return nil, errors.New("invalid query plan")
				}
			}
			if predicate.disjunction && len(conjunction) > 0 {
				alternatives = append(alternatives, clause.And(conjunction...))
				conjunction = nil
			}
			conjunction = append(conjunction, expression)
		}
		if len(conjunction) > 0 {
			alternatives = append(alternatives, clause.And(conjunction...))
		}
		var expression clause.Expression
		if len(alternatives) == 1 {
			expression = alternatives[0]
		} else if len(alternatives) > 1 {
			expression = clause.Or(alternatives...)
		}
		guards := []clause.Expression{}
		if expression != nil {
			guards = append(guards, expression)
		}
		for _, id := range plan.requiredIDs {
			key := scope.schema.PrioritizedPrimaryField
			if key == nil {
				return nil, errors.New("related ID guard requires a primary key")
			}
			guards = append(guards, clause.Eq{Column: clause.Column{Table: scope.table, Name: key.DBName}, Value: id})
		}
		if plan.cursor != nil {
			guards = append(guards, plan.cursor.seek(scope.table, scope.schema.PrioritizedPrimaryField.DBName))
		}
		return clause.And(guards...), nil
	}
	expression, err := compile(query, root)
	if err != nil {
		return nil, err
	}
	result := db.Session(&gorm.Session{}).Model(model)
	if len(joins) > 0 {
		columns := make([]clause.Column, 0, len(statement.Schema.DBNames))
		for _, field := range statement.Schema.Fields {
			if field.DBName != "" && field.Readable {
				columns = append(columns, clause.Column{Table: clause.CurrentTable, Name: field.DBName})
			}
		}
		if cursor := query.cursor; cursor != nil && cursor.capture {
			prefix := readCursorAliasPrefix(statement.Schema)
			for _, key := range cursor.keys {
				column := key.column
				column.Alias = prefix + strconv.Itoa(key.capture)
				columns = append(columns, column)
			}
		}
		result = result.Clauses(clause.From{Joins: joins}, clause.Select{Columns: columns})
	}
	if existing, present := result.Statement.Clauses["WHERE"]; present && existing.Expression != nil {
		prior := cloneReadExpression(existing.Expression)
		if expression != nil {
			// Existing OR terms form one restriction around the new expression.
			prior = clause.Where{Exprs: []clause.Expression{readParenthesized{prior}, expression}}
		}
		// Copy even for an unfiltered read: GORM may reorder WHERE nodes.
		existing.Expression = prior
		result.Statement.Clauses["WHERE"] = existing
	} else if expression != nil {
		result = result.Where(expression)
	}
	orderedPrimary := false
	for _, order := range query.orders {
		column, _, err := resolve(root, order.field)
		if err != nil {
			return nil, err
		}
		if column.Table == clause.CurrentTable && column.Name == primary.DBName {
			orderedPrimary = true
		}
		result = result.Order(clause.OrderByColumn{Column: column, Desc: order.direction == "desc"})
	}
	if !orderedPrimary {
		result = result.Order(clause.OrderByColumn{Column: clause.Column{Table: clause.CurrentTable, Name: primary.DBName}})
	}
	if cursor := query.cursor; cursor != nil && len(cursor.keys) != 0 {
		result = result.Clauses(clause.OrderBy{Expression: readCursorOrder{
			keys: cursor.keys,
			id:   clause.Column{Table: clause.CurrentTable, Name: primary.DBName}, descending: cursor.descending,
		}})
	}
	if len(projection) != 0 {
		columns := make([]clause.Column, 0, len(projection))
		seen := make(map[clause.Column]bool, len(projection))
		for i, item := range projection {
			column, fieldType, err := resolve(root, item.Path)
			if err != nil {
				return nil, err
			}
			if item.StorageType == "" || projectionStorageType(fieldType) != item.StorageType || seen[column] {
				return nil, errors.New("projection requires distinct columns matching the declared storage types")
			}
			if column.Table == clause.CurrentTable {
				field := statement.Schema.FieldsByDBName[column.Name]
				if field == nil || !field.Readable {
					return nil, errors.New("projection requires readable root fields")
				}
			}
			seen[column] = true
			column.Alias = "kranbelk_p" + strconv.Itoa(i+1)
			columns = append(columns, column)
		}
		result = result.Clauses(clause.Select{Columns: columns})
	}
	if count != nil {
		column, fieldType, err := resolve(root, count.field)
		if err != nil {
			return nil, err
		}
		delete(result.Statement.Clauses, "ORDER BY")
		if count.groupKey != noGroupKey {
			if err := count.groupKey.validate(fieldType); err != nil {
				return nil, err
			}
			selection := readGroupExpression{column: column}
			if count.groupValueField != "" {
				valueColumn, valueType, err := resolve(root, count.groupValueField)
				if err != nil {
					return nil, err
				}
				value, err := newReadValueAggregate(db.Dialector.Name(), valueColumn, valueType, count.valueOperation)
				if err != nil {
					return nil, err
				}
				selection.value = &value
			}
			having := readHavingConditions(query.having)
			order := readGroupOrder{column: column, countDirection: query.countOrder, valueDirection: query.valueOrder, value: selection.value}
			result = result.Clauses(clause.Select{Expression: selection}, clause.GroupBy{Columns: []clause.Column{column}, Having: having}, clause.OrderBy{Expression: order}).Limit(count.limit).Offset(count.offset)
		} else if count.valueOperation != "" {
			value, err := newReadValueAggregate(db.Dialector.Name(), column, fieldType, count.valueOperation)
			if err != nil {
				return nil, err
			}
			result = result.Clauses(clause.Select{Expression: value})
		} else {
			result = result.Clauses(clause.Select{Expression: readCountExpression{column: column, distinct: count.distinct}})
		}
	}
	return result, nil
}

type readParenthesized struct{ expression clause.Expression }

func (group readParenthesized) Build(builder clause.Builder) {
	builder.WriteByte('(')
	group.expression.Build(builder)
	builder.WriteByte(')')
}

// GORM's WHERE builder may reorder its expression slice. Clone boolean nodes
// so building a session cannot mutate a shared ORM scope or sibling query.
func cloneReadExpression(expression clause.Expression) clause.Expression {
	clone := func(items []clause.Expression) []clause.Expression {
		copied := make([]clause.Expression, len(items))
		for index, item := range items {
			copied[index] = cloneReadExpression(item)
		}
		return copied
	}
	switch value := expression.(type) {
	case clause.Where:
		value.Exprs = clone(value.Exprs)
		return value
	case clause.AndConditions:
		value.Exprs = clone(value.Exprs)
		return value
	case clause.OrConditions:
		value.Exprs = clone(value.Exprs)
		return value
	case clause.NotConditions:
		value.Exprs = clone(value.Exprs)
		return value
	default:
		return expression
	}
}

type readJSONValue struct{ value any }

func readScalarType(target reflect.Type) reflect.Type {
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	return target
}

// Snapshot bridges retain source text/nullability contracts at the Go boundary.
func snapshotPredicate(query *ReadQuery, field, operator string, encoded []byte, failure error, list bool) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	if failure != nil {
		next.err = failure
		return next
	}
	if len(encoded) > 2*1024*1024 || !utf8.Valid(encoded) {
		next.err = errors.New("query snapshot must be UTF-8 and at most 2 MiB")
		return next
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		next.err = errors.New("invalid query snapshot")
		return next
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		next.err = errors.New("query snapshot must contain one value")
		return next
	}
	values := []any{value}
	if list {
		var ok bool
		values, ok = value.([]any)
		if !ok || len(values) > 100 {
			next.err = errors.New("whereIn requires at most 100 values")
			return next
		}
	}
	copied := make([]any, len(values))
	for index, item := range values {
		switch item.(type) {
		case string, bool, json.Number:
			if text, ok := item.(string); ok && len(text) > 131072 {
				next.err = errors.New("query encoded text exceeds 128 KiB")
				return next
			}
			if number, ok := item.(json.Number); ok && len(number) > 128 {
				next.err = errors.New("query number exceeds 128 bytes")
				return next
			}
			copied[index] = readJSONValue{item}
		default:
			next.err = errors.New("query snapshot requires non-null scalar values")
			return next
		}
	}
	return appendReadPredicate(next, field, operator, copied)
}
func ReadWhereSnapshot(query *ReadQuery, field, operator string, encoded []byte, failure error) *ReadQuery {
	switch operator {
	case "=", "!=", "<>", ">", ">=", "<", "<=", "like":
	default:
		next := cloneReadQuery(query)
		if next.err == nil {
			next.err = errors.New("unsupported query comparison")
		}
		return next
	}
	return snapshotPredicate(query, field, operator, encoded, failure, false)
}
func ReadWhereInSnapshot(query *ReadQuery, field string, encoded []byte, failure error) *ReadQuery {
	return snapshotPredicate(query, field, "in", encoded, failure, true)
}
func readSnapshotFieldValue(value any, target reflect.Type) (any, error) {
	mismatch := errors.New("query snapshot does not match the Entity field type")
	if target == reflect.TypeOf(time.Time{}) {
		text, ok := value.(string)
		if !ok || len(text) > 128 {
			return nil, mismatch
		}
		stamp, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return nil, mismatch
		}
		return stamp, nil
	}
	if target == reflect.TypeOf([]byte(nil)) {
		text, ok := value.(string)
		if !ok || len(text) > 87384 {
			return nil, mismatch
		}
		decoded, err := base64.StdEncoding.Strict().DecodeString(text)
		if err != nil || len(decoded) > 65536 {
			return nil, mismatch
		}
		return append([]byte{}, decoded...), nil
	}
	switch target.Kind() {
	case reflect.String:
		text, ok := value.(string)
		if ok && len(text) <= 16384 {
			return text, nil
		}
	case reflect.Bool:
		flag, ok := value.(bool)
		if ok {
			return flag, nil
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number, ok := value.(json.Number)
		if ok {
			parsed, err := strconv.ParseInt(string(number), 10, target.Bits())
			if err == nil {
				return parsed, nil
			}
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		number, ok := value.(json.Number)
		if ok {
			parsed, err := strconv.ParseUint(string(number), 10, target.Bits())
			if err == nil {
				return parsed, nil
			}
		}
	case reflect.Float32, reflect.Float64:
		number, ok := value.(json.Number)
		if ok {
			parsed, err := strconv.ParseFloat(string(number), target.Bits())
			if err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
				return parsed, nil
			}
		}
	}
	return nil, mismatch
}

func readAsOr(query *ReadQuery) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err == nil && len(next.predicates) > 0 {
		next.predicates[len(next.predicates)-1].disjunction = true
	}
	return next
}
func ReadOrWhereSnapshot(query *ReadQuery, field, operator string, encoded []byte, failure error) *ReadQuery {
	return readAsOr(ReadWhereSnapshot(query, field, operator, encoded, failure))
}
func ReadOrWhereInSnapshot(query *ReadQuery, field string, encoded []byte, failure error) *ReadQuery {
	return readAsOr(ReadWhereInSnapshot(query, field, encoded, failure))
}
func ReadOrWhereNull(query *ReadQuery, field string, notNull bool) *ReadQuery {
	return readAsOr(ReadWhereNull(query, field, notNull))
}

// ReadGroup retains an immutable subtree. Empty/invalid groups cannot silently
// remove a restriction; all nested nodes/parameters count against root limits.
func ReadGroup(query, group *ReadQuery, disjunction bool) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	if group == nil {
		next.err = errors.New("query group callback and result must not be nil")
		return next
	}
	if group.err != nil {
		next.err = group.err
		return next
	}
	if group.nodes == 0 || len(group.orders) > 0 || len(group.joins) > 0 || hasReadGroupOptions(group) {
		next.err = errors.New("query group requires conditions without ordering, joins or grouped-count options")
		return next
	}
	if next.nodes+1+group.nodes > 64 || next.parameters+group.parameters > 512 || group.depth+1 > 8 {
		next.err = errors.New("query groups exceed 64 nodes, 512 parameters or 8 levels")
		return next
	}
	next.predicates = append(next.predicates, readPredicate{group: group, disjunction: disjunction})
	next.nodes += 1 + group.nodes
	next.parameters += group.parameters
	if group.depth+1 > next.depth {
		next.depth = group.depth + 1
	}
	return next
}

// ID lookup is always an AND guard around the full user expression. Appending
// a normal where after a root OR would change its meaning under SQL precedence.
func ReadRequireID(query *ReadQuery, id uint64) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	if id == 0 || next.nodes >= 64 || next.parameters >= 512 {
		next.err = errors.New("ID query exceeds its bounds or has a zero ID")
		return next
	}
	next.requiredIDs = append(next.requiredIDs, id)
	next.nodes++
	next.parameters++
	return next
}

type readScope struct {
	schema *schema.Schema
	fields []ReadField
	table  string
	joined map[string]readScope
}

func joinedReadScope(root readScope, path string) (readScope, error) {
	parts, err := readRelationPath(path)
	if err != nil {
		return readScope{}, err
	}
	current, canonical := root, ""
	for _, part := range parts {
		target, err := resolveReadRelation(current.schema, part)
		if err != nil {
			return readScope{}, err
		}
		canonical += "." + target.Name
		var found bool
		current, found = root.joined[canonical]
		if !found {
			return readScope{}, errors.New("qualified query fields require an explicit association join")
		}
	}
	return current, nil
}

func readRelationPath(path string) ([]string, error) {
	parts := strings.Split(path, ".")
	if len(path) == 0 || len(path) > 1024 || len(parts) > 8 {
		return nil, errors.New("related query requires a bounded association path")
	}
	for _, part := range parts {
		if len(part) == 0 || len(part) > 128 {
			return nil, errors.New("invalid association path")
		}
		for _, r := range part {
			if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
				return nil, errors.New("invalid association path")
			}
		}
	}
	return parts, nil
}

type readExists struct {
	table     clause.Table
	condition clause.Expression
	negated   bool
}

func (exists readExists) Build(builder clause.Builder) {
	if exists.negated {
		builder.WriteString("NOT ")
	}
	builder.WriteString("EXISTS (SELECT 1 FROM ")
	builder.WriteQuoted(exists.table)
	builder.WriteString(" WHERE ")
	exists.condition.Build(builder)
	builder.WriteByte(')')
}

func manyToManyKeys(parent *schema.Schema, relation *schema.Relationship) (owner, target *schema.Reference, err error) {
	link := relation.JoinTable
	child := relation.FieldSchema
	if link == nil || link.Table == "" || len(link.QueryClauses) != 0 || len(relation.References) != 2 || len(parent.PrimaryFields) != 1 || len(child.PrimaryFields) != 1 {
		return nil, nil, errors.New("many-to-many requires a join table without implicit query clauses and single primary keys")
	}
	for _, ref := range relation.References {
		if ref == nil || ref.PrimaryKey == nil || ref.ForeignKey == nil || ref.PrimaryValue != "" || ref.ForeignKey.DBName == "" || ref.PrimaryKey.DBName == "" || link.FieldsByDBName[ref.ForeignKey.DBName] != ref.ForeignKey {
			return nil, nil, errors.New("unsupported many-to-many key reference")
		}
		if ref.OwnPrimaryKey {
			owner = ref
		} else {
			target = ref
		}
	}
	if owner == nil || target == nil || owner.PrimaryKey != parent.PrimaryFields[0] || target.PrimaryKey != child.PrimaryFields[0] || owner.ForeignKey.DBName == target.ForeignKey.DBName {
		return nil, nil, errors.New("many-to-many join columns must reference distinct owner and target primary keys")
	}
	return owner, target, nil
}

func manyToManyReadExists(parent, child readScope, relation *schema.Relationship, alias string, selected clause.Expression, negated bool) (clause.Expression, error) {
	owner, target, err := manyToManyKeys(parent.schema, relation)
	if err != nil {
		return nil, err
	}
	match := func(scope readScope, ref *schema.Reference) clause.Eq {
		return clause.Eq{Column: clause.Column{Table: scope.table, Name: ref.PrimaryKey.DBName}, Value: clause.Column{Table: alias, Name: ref.ForeignKey.DBName}}
	}
	conditions := []clause.Expression{match(child, target)}
	if selected != nil {
		conditions = append(conditions, selected)
	}
	childExists := readExists{table: clause.Table{Name: child.schema.Table, Alias: child.table}, condition: clause.And(conditions...)}
	return readExists{table: clause.Table{Name: relation.JoinTable.Table, Alias: alias}, condition: clause.And(match(parent, owner), childExists), negated: negated}, nil
}

// WriteManyToMany edits links between existing generated entities. It never
// saves either entity or writes payload columns on links that already exist.
func WriteManyToMany[T any](db *gorm.DB, model *T, name, operation string, id uint64, relatedIDs []uint64) error {
	if db == nil || db.Config == nil || db.Statement == nil || db.Statement.Context == nil || model == nil {
		return gorm.ErrInvalidDB
	}
	if db.Error != nil {
		return db.Error
	}
	if err := db.Statement.Context.Err(); err != nil {
		return err
	}
	if operation != "attach" && operation != "detach" && operation != "sync" {
		return errors.New("unsupported many-to-many write")
	}
	if id == 0 || len(relatedIDs) > 256 || slices.Contains(relatedIDs, 0) {
		return errors.New("many-to-many writes require nonzero IDs and at most 256 related IDs")
	}
	if err := checkManyToManyWriteScope(db); err != nil {
		return err
	}
	sqlite := db.Dialector.Name() == "sqlite"
	if !sqlite && db.Dialector.Name() != "mysql" && db.Dialector.Name() != "postgres" {
		return errors.New("unsupported many-to-many write dialect")
	}
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(model); err != nil {
		return err
	}
	relation, err := resolveReadRelation(statement.Schema, name)
	if err != nil {
		return err
	}
	if relation.Type != schema.Many2Many || len(statement.Schema.QueryClauses) != 0 {
		return errors.New("many-to-many writes require a declared association on an owner without implicit query clauses")
	}
	owner, target, err := manyToManyKeys(statement.Schema, relation)
	if err != nil {
		return err
	}
	if owner.PrimaryKey.FieldType.Kind() != reflect.Uint64 || target.PrimaryKey.FieldType.Kind() != reflect.Uint64 {
		return errors.New("many-to-many writes require uint64 primary keys")
	}
	ids := slices.Clone(relatedIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	work := func(tx *gorm.DB) error {
		clean := tx.Session(&gorm.Session{NewDB: true})
		quote := statement.Quote
		link := quote(clause.Table{Name: relation.JoinTable.Table})
		ownerColumn := quote(clause.Column{Name: owner.ForeignKey.DBName})
		targetColumn := quote(clause.Column{Name: target.ForeignKey.DBName})
		deleteLinks := "DELETE FROM " + link + " WHERE " + ownerColumn + " = ?"
		lock := " FOR UPDATE"
		if sqlite {
			// Acquire SQLite's writer reservation before a read fixes the snapshot.
			// The predicate matches no rows and fires no row triggers.
			if err := clean.Exec(deleteLinks+" AND 1 = 0", id).Error; err != nil {
				return err
			}
			lock = ""
		}
		if err := lockManyToManyOwner(tx, model, owner.PrimaryKey, id, !sqlite); err != nil {
			return err
		}
		if operation == "detach" {
			if len(ids) == 0 {
				return nil
			}
			return clean.Exec(deleteLinks+" AND "+targetColumn+" IN ?", id, ids).Error
		}
		present := make(map[uint64]bool, len(ids))
		if len(ids) > 0 {
			targetPK := quote(clause.Column{Name: target.PrimaryKey.DBName})
			targetTable := quote(clause.Table{Name: relation.FieldSchema.Table})
			var targets []uint64
			if err := clean.Raw("SELECT "+targetPK+" FROM "+targetTable+" WHERE "+targetPK+" IN ? ORDER BY "+targetPK+lock, ids).Scan(&targets).Error; err != nil {
				return err
			}
			if len(targets) != len(ids) {
				return fmt.Errorf("one or more many-to-many targets are missing: %w", gorm.ErrRecordNotFound)
			}
			var existing []uint64
			if err := clean.Raw("SELECT "+targetColumn+" FROM "+link+" WHERE "+ownerColumn+" = ? AND "+targetColumn+" IN ?"+lock, id, ids).Scan(&existing).Error; err != nil {
				return err
			}
			for _, value := range existing {
				present[value] = true
			}
		}
		if operation == "sync" {
			removal := clean
			if len(ids) == 0 {
				removal = removal.Exec(deleteLinks, id)
			} else {
				removal = removal.Exec(deleteLinks+" AND "+targetColumn+" NOT IN ?", id, ids)
			}
			if removal.Error != nil {
				return removal.Error
			}
		}
		values := make([]any, 0, 2*len(ids))
		for _, value := range ids {
			if !present[value] {
				values = append(values, id, value)
			}
		}
		if len(values) == 0 {
			return nil
		}
		rows := strings.Repeat("(?, ?),", len(values)/2-1) + "(?, ?)"
		return clean.Exec("INSERT INTO "+link+" ("+ownerColumn+", "+targetColumn+") VALUES "+rows, values...).Error
	}
	if _, active := boundSQLTransaction(db.Statement.ConnPool); active {
		managed, ok := db.Statement.Context.Value(executionTransactionContextKey{}).(*Transaction)
		if !ok {
			return errors.New("many-to-many writes inside a transaction require a Kranbelk Database scope")
		}
		managed.relationWrites.Lock()
		defer managed.relationWrites.Unlock()
		err := work(db)
		managed.record(err)
		return err
	}
	return db.Transaction(work)
}

func checkManyToManyWriteScope(db *gorm.DB) error {
	s := db.Statement
	if db.DryRun || s.Table != "" || s.TableExpr != nil || s.Model != nil || s.Unscoped || s.Distinct || len(s.Selects) != 0 || len(s.Omits) != 0 || len(s.Joins) != 0 || len(s.Preloads) != 0 || s.SQL.Len() != 0 {
		return errors.New("many-to-many writes require an unprojected owner scope")
	}
	if hasDeferredGORMScope(s) {
		return errors.New("many-to-many owner scopes require explicit WHERE predicates instead of deferred GORM scopes")
	}
	for name := range s.Clauses {
		if name != "WHERE" {
			return errors.New("many-to-many owner scopes only support WHERE predicates")
		}
	}
	return nil
}

func hasDeferredGORMScope(statement *gorm.Statement) bool {
	// GORM executes deferred scopes after building the plan. The pinned version
	// exposes no way to inspect the queue. Reject if its shape becomes unknown.
	scopes := reflect.ValueOf(statement).Elem().FieldByName("scopes")
	return scopes.Kind() != reflect.Slice || scopes.Len() != 0
}

func lockManyToManyOwner[T any](db *gorm.DB, model *T, key *schema.Field, id uint64, rowLock bool) error {
	guarded, err := ApplyReadQuery(db, ReadRequireID(NewReadQuery(), id), []ReadField{{Name: "id", Field: key.Name}}, model)
	if err != nil {
		return err
	}
	guarded = guarded.Clauses(clause.Select{Columns: []clause.Column{{Table: clause.CurrentTable, Name: key.DBName}}})
	if rowLock {
		guarded = guarded.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var matched []uint64
	if err := guarded.Find(&matched).Error; err != nil {
		return err
	}
	if len(matched) != 1 || matched[0] != id {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func relatedReadFields(model *schema.Schema) []ReadField {
	fields := make([]ReadField, 0, len(model.Fields))
	for _, field := range model.Fields {
		if field.DBName != "" && field.Readable && field.Name != "" {
			name := field.Name
			first, width := utf8.DecodeRuneInString(name)
			name = strings.ToLower(string(first)) + name[width:]
			if field.Name == "ID" {
				name = "id"
			}
			fields = append(fields, ReadField{Name: name, Field: field.Name})
		}
	}
	return fields
}
func resolveReadRelation(model *schema.Schema, name string) (*schema.Relationship, error) {
	var selected *schema.Relationship
	for canonical, candidate := range model.Relationships.Relations {
		alias := canonical
		if len(alias) > 0 {
			first, width := utf8.DecodeRuneInString(alias)
			alias = strings.ToLower(string(first)) + alias[width:]
		}
		selfParent := candidate.Type == schema.BelongsTo && candidate.FieldSchema == model && name == "parent"
		if name == canonical || name == alias || selfParent {
			if selected != nil && selected != candidate {
				return nil, errors.New("ambiguous Entity association")
			}
			selected = candidate
		}
	}
	if selected == nil {
		return nil, errors.New("unknown Entity association")
	}
	if selected.FieldSchema == nil || (selected.Type != schema.BelongsTo && selected.Type != schema.HasMany && selected.Type != schema.Many2Many) || (selected.JoinTable != nil) != (selected.Type == schema.Many2Many) {
		return nil, errors.New("related queries support declared belongs-to, has-many and many-to-many associations")
	}
	if len(selected.FieldSchema.QueryClauses) != 0 {
		return nil, errors.New("related queries do not support implicit target query clauses")
	}
	return selected, nil
}
func appendReadRelation(query *ReadQuery, path string, child *ReadQuery, required, negated, disjunction bool) *ReadQuery {
	next := cloneReadQuery(query)
	if next.err != nil {
		return next
	}
	parts, err := readRelationPath(path)
	if err != nil {
		next.err = err
		return next
	}
	if required && (child == nil || child.nodes == 0) {
		next.err = errors.New("whereHas requires a callback and nonempty conditions")
		return next
	}
	if child == nil {
		child = NewReadQuery()
	}
	if child.err != nil {
		next.err = child.err
		return next
	}
	if len(child.orders) > 0 || len(child.joins) > 0 || hasReadGroupOptions(child) {
		next.err = errors.New("related conditions must not contain ordering, joins or grouped-count options")
		return next
	}
	if next.nodes+len(parts)+child.nodes > 64 || next.parameters+child.parameters > 512 || len(parts)+child.depth > 8 {
		next.err = errors.New("related query exceeds shared node/parameter/depth bounds")
		return next
	}
	next.predicates = append(next.predicates, readPredicate{relation: path, related: child, negated: negated, disjunction: disjunction})
	next.nodes += len(parts) + child.nodes
	next.parameters += child.parameters
	if len(parts)+child.depth > next.depth {
		next.depth = len(parts) + child.depth
	}
	return next
}
func ReadHas(query *ReadQuery, path string, negated, disjunction bool) *ReadQuery {
	return appendReadRelation(query, path, nil, false, negated, disjunction)
}
func ReadWhereHas(query *ReadQuery, path string, conditions *ReadQuery, negated, disjunction bool) *ReadQuery {
	return appendReadRelation(query, path, conditions, true, negated, disjunction)
}
