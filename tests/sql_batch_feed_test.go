package kranbelk

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sqlBatchProgressProbeRows struct {
	cursor int64
	read   bool
}

func (*sqlBatchProgressProbeRows) Columns() []string {
	return []string{"last_id", "completed_items", "complete"}
}

func (*sqlBatchProgressProbeRows) Close() error { return nil }

func (r *sqlBatchProgressProbeRows) Next(values []driver.Value) error {
	if r.read {
		return io.EOF
	}
	r.read = true
	copy(values, []driver.Value{r.cursor, r.cursor, false})
	return nil
}

func TestSQLBatchProgressFeedPausesWhenIdle(t *testing.T) {
	name, probe := registerSQLProbe()
	var cursor, reads atomic.Int64
	cursor.Store(1)
	initialRead := make(chan struct{})
	readFailed := errors.New("checkpoint read failed")
	probe.query = func(string, []driver.NamedValue) (driver.Rows, error) {
		if reads.Add(1) == 1 {
			close(initialRead)
		}
		current := cursor.Load()
		if current < 0 {
			return nil, readFailed
		}
		return &sqlBatchProgressProbeRows{cursor: current}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	db, err := openSQLDatabase(ctx, name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	options := defaultSQLBatchProgressFeedOptions("report")
	options.PauseWhenIdle = true
	options.PollInterval = 100 * time.Millisecond
	options.MaxSubscribers = 2
	feed, err := createSQLBatchProgressFeed(db, "postgres", options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	relayContext, stopRelay := context.WithCancel(ctx)
	defer stopRelay()
	relay := make(chan error, 1)
	go func() { relay <- feed.Relay(relayContext) }()
	select {
	case <-initialRead:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	app := createApplication()
	streamOptions := defaultEventStreamOptions()
	streamOptions.HeartbeatInterval = 0
	app.GetResult("/events", func(c *Context) error { return feed.Stream(c, streamOptions) })
	invalid := httptest.NewRequest(http.MethodGet, "/events", nil)
	invalid.Header.Set("Last-Event-ID", "invalid id")
	bad := httptest.NewRecorder()
	app.Native().ServeHTTP(bad, invalid)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid stream request returned %d", bad.Code)
	}
	assertIdle := func(want int64) {
		t.Helper()
		time.Sleep(2 * options.PollInterval)
		if got := reads.Load(); got != want {
			t.Fatalf("idle feed ran %d reads, want %d total", got, want)
		}
	}
	assertIdle(1)
	open := func() (<-chan string, func()) {
		t.Helper()
		requestContext, stop := context.WithCancel(ctx)
		t.Cleanup(stop)
		writer := &feedRecorder{streamRecorder: newStreamRecorder(), frames: make(chan string, 8)}
		done := make(chan struct{})
		go func() {
			defer close(done)
			app.Native().ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/events", nil).WithContext(requestContext))
		}()
		expectFeedFrame(t, writer.frames, ": connected\n\n")
		return writer.frames, func() {
			stop()
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	frame := func(id int64) string {
		return fmt.Sprintf("event: progress\ndata: {\"found\":true,\"progress\":{\"lastID\":%d,\"completedItems\":%d,\"done\":false}}\n\n", id, id)
	}
	cursor.Store(2)
	first, closeFirst := open()
	expectFeedFrame(t, first, frame(2))
	second, closeSecond := open()
	expectFeedFrame(t, second, frame(2))
	closeFirst()
	cursor.Store(3)
	expectFeedFrame(t, second, frame(3))
	closeSecond()
	assertIdle(reads.Load())
	before := reads.Load()
	reopened, closeReopened := open()
	expectFeedFrame(t, reopened, frame(3))
	if reads.Load() <= before {
		t.Fatal("reopened stream replayed an intermediate snapshot without reading the database")
	}
	closeReopened()
	assertIdle(reads.Load())
	stopRelay()
	expectFeedStopped(t, relay, context.Canceled)
	go func() { relay <- feed.Relay(ctx) }()
	active, closeActive := open()
	expectFeedFrame(t, active, frame(3))
	cursor.Store(-1)
	expectFeedStopped(t, relay, readFailed)
	closeActive()
	feed.Close()
	before = reads.Load()
	if err := feed.Relay(ctx); err != nil || reads.Load() != before {
		t.Fatalf("closed feed tried another read: %v", err)
	}
}

func TestSQLBatchProgressFeedClosesDuringIdleStartup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	name, probe := registerSQLProbe()
	entered := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	probe.afterBegin = func() { close(entered); <-release }
	db, err := openSQLDatabase(ctx, name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	options := defaultSQLBatchProgressFeedOptions("report")
	options.PauseWhenIdle = true
	feed, err := createSQLBatchProgressFeed(db, "postgres", options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	relay := make(chan error, 1)
	go func() { relay <- feed.Relay(ctx) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	feed.Close()
	unblock()
	expectFeedStopped(t, relay, nil)
}

func TestLiveFeedDemandRejectsPreviousViewingPeriod(t *testing.T) {
	demand := NewLiveFeedDemand()
	demand.Join()
	first := demand.Snapshot()
	demand.Leave(func() {})
	demand.Join()
	defer demand.Leave(func() {})
	if accepted, err := demand.Publish(first.Changed, func() error {
		t.Error("published a frame after its viewing period ended")
		return nil
	}); err != nil || accepted {
		t.Fatalf("previous period publish = %v, %v", accepted, err)
	}
	stopped := errors.New("frame write failed")
	for _, activity := range []*LiveFeedDemand{demand, nil} {
		relay := NewSQLBatchFeedRelay(time.Second, activity)
		if accepted, err := relay.Publish(demand.Snapshot().Changed, func() error { return stopped }); !errors.Is(err, stopped) || accepted {
			t.Fatalf("failed frame publish = %v, %v", accepted, err)
		}
		relay.Close()
	}
}

func TestManagedSQLBatchStatusesFeed(t *testing.T) {
	writer, source := batchDatabase(t)
	execBatchSQL(t, writer, "PRAGMA journal_mode=WAL")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	execBatchSQL(t, writer, "INSERT INTO kranbelk_batch_checkpoints VALUES ('batch',1,1,0),('unrelated',1,1,0)")
	start := func(keys []string) *Application {
		t.Helper()
		app := createApplication()
		kernel := createKernel(app)
		databaseKey := ServiceKey[*SQLDatabase]{Name: "database"}
		feedKey := ServiceKey[*SQLBatchStatusesFeed]{Name: "reports.progress"}
		if err := installSQLDatabase(kernel, "database", databaseKey, "sqlite", source+"&mode=ro"); err != nil {
			t.Fatal(err)
		}
		options := defaultSQLBatchStatusesFeedOptions(slices.Clone(keys))
		options.PauseWhenIdle = true
		options.PollInterval = 100 * time.Millisecond
		options.MaxSubscribers = 2
		if err := installSQLBatchStatusesFeed(kernel, feedKey, databaseKey, "sqlite", options, nil); err != nil {
			t.Fatal(err)
		}
		options.RunKeys[0] = "mutated"
		streamOptions := defaultEventStreamOptions()
		streamOptions.HeartbeatInterval = 0
		if err := kernel.Add(ServiceProvider{Name: "reports.routes", Boot: func(app *Application, _ *ServiceResolver, _ context.Context) error {
			app.GetResult("/events", func(c *Context) error {
				services, err := c.Services()
				if err != nil {
					return err
				}
				feed, err := testResolveSQLBatchStatusesFeed(services, feedKey)
				if err != nil {
					return err
				}
				return feed.Stream(c, streamOptions)
			})
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := kernel.Start(ctx, time.Second); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			shutdown, stop := context.WithTimeout(context.Background(), time.Second)
			defer stop()
			if err := kernel.Shutdown(shutdown); err != nil {
				t.Error(err)
			}
		})
		return app
	}
	keys := []string{"Batch", "batch"}
	app := start(keys)
	server := httptest.NewServer(app.Native())
	defer server.Close()
	defer cancel()
	connect := func() *bufio.Scanner {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		if response.StatusCode != http.StatusOK {
			t.Fatalf("dashboard stream status = %d", response.StatusCode)
		}
		return bufio.NewScanner(response.Body)
	}
	read := func(stream *bufio.Scanner, items []SQLBatchStatus, done bool) string {
		t.Helper()
		var event, id string
		for stream.Scan() {
			if value, ok := strings.CutPrefix(stream.Text(), "event: "); ok {
				event = value
			}
			if value, ok := strings.CutPrefix(stream.Text(), "id: "); ok {
				id = value
			}
			if payload, ok := strings.CutPrefix(stream.Text(), "data: "); ok {
				var snapshot SQLBatchStatusesSnapshot
				if err := json.Unmarshal([]byte(payload), &snapshot); err != nil {
					t.Fatal(err)
				}
				if event != "progress" || snapshot.Done != done || !slices.Equal(snapshot.Items, items) || (id != "") != done {
					t.Fatalf("dashboard event %q / %q = %+v, want done=%v and %+v", event, id, snapshot, done, items)
				}
				return id
			}
		}
		t.Fatalf("dashboard SSE ended early: %v", stream.Err())
		return ""
	}
	first, second := connect(), connect()
	want := []SQLBatchStatus{{RunKey: "Batch"}, {RunKey: "batch", Found: true, Progress: SQLBatchProgress{LastID: 1, CompletedItems: 1}}}
	read(first, want, false)
	read(second, want, false)
	if err := writer.WithTransaction(ctx, nil, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE kranbelk_batch_checkpoints SET complete=1 WHERE run_key='batch'"); err != nil {
			return err
		}
		// Give the relay time to poll while the writer holds the uncommitted change.
		time.Sleep(250 * time.Millisecond)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want[1].Progress.Done = true
	read(first, want, false)
	read(second, want, false)
	execBatchSQL(t, writer, "INSERT INTO kranbelk_batch_checkpoints VALUES ('Batch',0,0,1)")
	want[0] = SQLBatchStatus{RunKey: "Batch", Found: true, Progress: SQLBatchProgress{Done: true}}
	finalID := read(first, want, true)
	if id := read(second, want, true); id != finalID || !strings.HasPrefix(id, "complete:") {
		t.Fatalf("viewers got different final IDs: %q and %q", finalID, id)
	}
	for _, stream := range []*bufio.Scanner{first, second} {
		for stream.Scan() {
			if stream.Text() != "" {
				t.Fatalf("data after final frame: %q", stream.Text())
			}
		}
		if stream.Err() != nil {
			t.Fatal(stream.Err())
		}
	}
	late := connect()
	if id := read(late, want, true); id != finalID {
		t.Fatalf("late replay had a different ID: %q", id)
	}
	request := httptest.NewRequest(http.MethodGet, "/events", nil).WithContext(ctx)
	request.Header.Set("Last-Event-ID", finalID)
	restarted := start(keys)
	acknowledged := httptest.NewRecorder()
	restarted.Native().ServeHTTP(acknowledged, request)
	if acknowledged.Code != http.StatusNoContent || acknowledged.Body.Len() != 0 {
		t.Fatalf("acknowledged feed after restart returned %d %q", acknowledged.Code, acknowledged.Body)
	}
	otherSelection := start([]string{"batch"})
	other := newStreamRecorder()
	otherSelection.Native().ServeHTTP(other, request)
	if other.Code != http.StatusOK {
		t.Fatalf("ID for a different selection returned %d %q", other.Code, other.Body)
	}
	if id := read(bufio.NewScanner(other.Body), want[1:], true); id == finalID {
		t.Fatalf("different selections shared an ID: %q", id)
	}
}

func TestSQLBatchStatusesFeedValidation(t *testing.T) {
	db, _ := batchDatabase(t)
	valid := defaultSQLBatchStatusesFeedOptions([]string{"valid"})
	if _, err := createSQLBatchStatusesFeed(nil, "sqlite", valid); err == nil {
		t.Fatal("accepted missing database")
	}
	if _, err := createSQLBatchStatusesFeed(db, "unsupported", valid); err == nil {
		t.Fatal("accepted unsupported backend")
	}
	for _, options := range []SQLBatchStatusesFeedOptions{
		{RunKeys: nil, PollInterval: time.Second, MaxSubscribers: 1},
		{RunKeys: []string{"valid", "valid"}, PollInterval: time.Second, MaxSubscribers: 1},
		{RunKeys: []string{"valid"}, PollInterval: time.Millisecond, MaxSubscribers: 1},
		{RunKeys: []string{"valid"}, PollInterval: time.Second, MaxSubscribers: 257},
	} {
		if _, err := createSQLBatchStatusesFeed(db, "sqlite", options); err == nil {
			t.Fatalf("accepted invalid feed options %+v", options)
		}
	}
	key := ServiceKey[*SQLBatchStatusesFeed]{Name: "reports.progress"}
	database := ServiceKey[*SQLDatabase]{Name: "database"}
	if err := installSQLBatchStatusesFeed(createKernel(createApplication()), key, database, "sqlite", defaultSQLBatchStatusesFeedOptions(nil), nil); err == nil {
		t.Fatal("registered an empty selection")
	}
}

func TestSQLBatchStatusesFeedMissingSchema(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	source := filepath.Join(t.TempDir(), "not-migrated.db")
	db := openBatchDatabase(t, source)
	options := defaultSQLBatchStatusesFeedOptions([]string{"first", "second"})
	options.PauseWhenIdle = true
	feed, err := createSQLBatchStatusesFeed(db, "sqlite", options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	if err := feed.Relay(ctx); err == nil || !strings.Contains(err.Error(), "no such table") {
		t.Fatalf("standalone relay read error = %v", err)
	}
	kernel := createKernel(createApplication())
	database := ServiceKey[*SQLDatabase]{Name: "database"}
	key := ServiceKey[*SQLBatchStatusesFeed]{Name: "reports.progress"}
	if err := installSQLDatabase(kernel, "database", database, "sqlite", source); err != nil {
		t.Fatal(err)
	}
	if err := installSQLBatchStatusesFeed(kernel, key, database, "sqlite", options, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Start(ctx, time.Second); err == nil || !strings.Contains(err.Error(), "no such table") {
		t.Fatalf("kernel startup error = %v", err)
	}
	for _, statement := range sqliteBatchSchema() {
		execBatchSQL(t, db, statement)
	}
	execBatchSQL(t, db, "INSERT INTO kranbelk_batch_checkpoints VALUES ('first',0,0,1),('second',0,0,1)")
	if err := feed.Relay(ctx); err != nil {
		t.Fatalf("standalone relay did not restart: %v", err)
	}
}

func TestSQLBatchProgressFeedAcrossProcesses(t *testing.T) {
	const childMode = "KRANBELK_SQL_BATCH_FEED_TEST_CHILD"
	const childSource = "KRANBELK_SQL_BATCH_FEED_TEST_SOURCE"
	const runKey = "feed-run"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if mode := os.Getenv(childMode); mode != "" {
		db := openBatchDatabase(t, os.Getenv(childSource))
		if mode == "hold" {
			rollback := errors.New("rollback unpublished checkpoint")
			err := db.WithTransaction(ctx, nil, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, "INSERT INTO kranbelk_batch_checkpoints VALUES (?,1,1,0)", runKey); err != nil {
					return err
				}
				if _, err := fmt.Fprintln(os.Stdout, "staged"); err != nil {
					return err
				}
				if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
					return err
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatal(err)
			}
			return
		}
		options := SQLBatchOptions{RunKey: runKey, ChunkSize: 2, MaxChunks: 1}
		if mode == "finish" {
			options.MaxChunks = 4
		}
		if _, err := runSQLBatch(ctx, db, "sqlite", options, applySQLiteBatchChunk); err != nil {
			t.Fatal(err)
		}
		return
	}

	database, source := batchDatabase(t)
	execBatchSQL(t, database, "PRAGMA journal_mode=WAL")
	observer := openBatchDatabase(t, source+"&mode=ro&_txlock=immediate")
	options := defaultSQLBatchProgressFeedOptions(runKey)
	options.PollInterval = 100 * time.Millisecond
	options.MaxSubscribers = 2
	feed, err := createSQLBatchProgressFeed(observer, "sqlite", options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	app := NewApplication()
	streamOptions := defaultEventStreamOptions()
	streamOptions.HeartbeatInterval = 0
	app.GetResult("/", func(c *Context) error { return feed.Stream(c, streamOptions) })
	server := httptest.NewServer(app.Native())
	defer server.Close()
	defer cancel()
	type frame struct {
		update SQLBatchRead
		id     string
		ended  bool
		err    error
	}
	connect := func(lastID string) <-chan frame {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if lastID != "" {
			request.Header.Set("Last-Event-ID", lastID)
		}
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		if response.StatusCode != http.StatusOK {
			t.Fatalf("stream status = %d", response.StatusCode)
		}
		updates := make(chan frame, 16)
		go func() {
			defer close(updates)
			publish := func(event frame) {
				select {
				case updates <- event:
				case <-ctx.Done():
				}
			}
			scanner := bufio.NewScanner(response.Body)
			var id string
			for scanner.Scan() {
				if nextID, ok := strings.CutPrefix(scanner.Text(), "id: "); ok {
					id = nextID
					continue
				}
				payload, ok := strings.CutPrefix(scanner.Text(), "data: ")
				if !ok {
					continue
				}
				var update SQLBatchRead
				if err := json.Unmarshal([]byte(payload), &update); err != nil {
					publish(frame{ended: true, err: err})
					return
				}
				publish(frame{update: update, id: id})
				id = ""
			}
			publish(frame{ended: true, err: scanner.Err()})
		}()
		return updates
	}
	read := func(client <-chan frame) SQLBatchRead {
		t.Helper()
		select {
		case event, open := <-client:
			if !open || event.ended {
				t.Fatalf("stream ended prematurely: %v", event.err)
			}
			wantID := ""
			if event.update.Progress.Done {
				wantID = "complete"
			}
			if event.id != wantID {
				t.Fatalf("stream event ID = %q, want %q for %+v", event.id, wantID, event.update)
			}
			return event.update
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return SQLBatchRead{}
	}
	first := connect("")
	relay := make(chan error, 1)
	go func() { relay <- feed.Relay(ctx) }()
	if initial := read(first); initial.Found {
		t.Fatalf("unstarted batch = %+v", initial)
	}
	if err := feed.Relay(ctx); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("overlapping relay: %v", err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := func(mode string) *exec.Cmd {
		command := exec.CommandContext(ctx, executable, "-test.run=^TestSQLBatchProgressFeedAcrossProcesses$")
		command.Env = append(os.Environ(), childMode+"="+mode, childSource+"="+source)
		return command
	}
	hold := child("hold")
	input, err := hold.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := hold.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := hold.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if hold.ProcessState == nil {
			_ = hold.Process.Kill()
			_ = hold.Wait()
		}
	}()
	if line, err := bufio.NewReader(output).ReadString('\n'); err != nil || line != "staged\n" {
		t.Fatalf("uncommitted writer: %q %v", line, err)
	}
	select {
	case got := <-first:
		t.Fatalf("unexpected event during an uncommitted write: %+v", got)
	case <-time.After(3 * options.PollInterval):
	}
	if _, err := io.WriteString(input, "rollback\n"); err != nil {
		t.Fatal(err)
	}
	if err := hold.Wait(); err != nil {
		t.Fatal(err)
	}
	if output, err := child("commit").CombinedOutput(); err != nil {
		t.Fatalf("committing worker: %v: %s", err, output)
	}
	partial := read(first)
	if !partial.Found || partial.Progress.LastID != 3 || partial.Progress.CompletedItems != 2 || partial.Progress.Done {
		t.Fatalf("committed update = %+v", partial)
	}
	second := connect("complete")
	if got := read(second); got != partial {
		t.Fatalf("new viewer did not receive latest checkpoint: %+v", got)
	}
	if output, err := child("finish").CombinedOutput(); err != nil {
		t.Fatalf("finishing worker: %v: %s", err, output)
	}
	for _, client := range []<-chan frame{first, second} {
		for {
			got := read(client)
			if got.Progress.Done {
				if !got.Found || got.Progress.LastID != 15 || got.Progress.CompletedItems != 6 {
					t.Fatalf("terminal checkpoint = %+v", got)
				}
				break
			}
		}
		if final, open := <-client; !open || !final.ended || final.err != nil {
			t.Fatalf("finishing SSE: %+v", final)
		}
	}
	expectFeedStopped(t, relay, nil)
	for _, lastID := range []string{"", "previous"} {
		late := connect(lastID)
		got := read(late)
		if !got.Found || !got.Progress.Done || got.Progress.LastID != 15 || got.Progress.CompletedItems != 6 {
			t.Fatalf("late viewer terminal checkpoint = %+v", got)
		}
		if final, open := <-late; !open || !final.ended || final.err != nil {
			t.Fatalf("finishing late SSE: %+v", final)
		}
	}
	acknowledged := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Last-Event-ID", "complete")
	app.Native().ServeHTTP(acknowledged, request)
	if acknowledged.Code != http.StatusNoContent || acknowledged.Body.Len() != 0 || acknowledged.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("acknowledged feed returned %d %q %v", acknowledged.Code, acknowledged.Body, acknowledged.Header())
	}
}

func TestSQLBatchProgressFeedValidationAndRestart(t *testing.T) {
	db := openBatchDatabase(t, filepath.Join(t.TempDir(), "progress.db"))
	options := defaultSQLBatchProgressFeedOptions("restart-run")
	if _, err := createSQLBatchProgressFeed(nil, "sqlite", options); err == nil {
		t.Fatal("accepted a missing database")
	}
	for _, invalid := range []SQLBatchProgressFeedOptions{
		{RunKey: "bad key", MaxSubscribers: 1, PollInterval: time.Second},
		{RunKey: "ok", MaxSubscribers: 1, PollInterval: time.Millisecond},
		{RunKey: "ok", MaxSubscribers: 0, PollInterval: time.Second},
	} {
		if _, err := createSQLBatchProgressFeed(db, "sqlite", invalid); err == nil {
			t.Fatalf("accepted invalid options %+v", invalid)
		}
	}
	if _, err := createSQLBatchProgressFeed(db, "unknown", options); err == nil {
		t.Fatal("accepted invalid backend")
	}
	feed, err := createSQLBatchProgressFeed(db, "sqlite", options)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	if err := feed.Relay(nil); err == nil {
		t.Fatal("accepted missing relay context")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := feed.Relay(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled relay = %v", err)
	}
	if err := feed.Relay(context.Background()); err == nil || !strings.Contains(err.Error(), "no such table") {
		t.Fatalf("missing schema relay: %v", err)
	}
	for _, statement := range sqliteBatchSchema() {
		execBatchSQL(t, db, statement)
	}
	execBatchSQL(t, db, "INSERT INTO kranbelk_batch_checkpoints VALUES (?,0,0,1)", options.RunKey)
	if err := feed.Relay(context.Background()); err != nil {
		t.Fatalf("relay did not restart: %v", err)
	}
	if err := feed.Relay(context.Background()); err != nil {
		t.Fatalf("closed relay: %v", err)
	}
}

func TestManagedSQLBatchProgressFeedDrainsWithKernel(t *testing.T) {
	_, source := batchDatabase(t)
	app := createApplication()
	kernel := createKernel(app)
	databaseKey := ServiceKey[*SQLDatabase]{Name: "database"}
	feedKey := ServiceKey[*SQLBatchProgressFeed]{Name: "reports.progress"}
	options := defaultSQLBatchProgressFeedOptions("managed-run")
	if err := installSQLDatabase(kernel, "database", databaseKey, "sqlite", source); err != nil {
		t.Fatal(err)
	}
	if err := installSQLBatchProgressFeed(kernel, feedKey, databaseKey, "sqlite", options, nil); err != nil {
		t.Fatal(err)
	}
	var owned *SQLDatabase
	if err := kernel.Add(ServiceProvider{
		Name: "reports.routes",
		Boot: func(app *Application, services *ServiceResolver, _ context.Context) error {
			var err error
			owned, err = testServiceResolverGet(services, databaseKey)
			if err != nil {
				return err
			}
			feed, err := testResolveSQLBatchProgressFeed(services, feedKey)
			if err != nil {
				return err
			}
			app.GetResult("/events", func(c *Context) error { return feed.Stream(c, defaultEventStreamOptions()) })
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serving, stop := context.WithCancel(context.Background())
	defer stop()
	runtime := defaultRuntimeOptions()
	runtime.ShutdownGrace = 2 * time.Second
	stopped := make(chan error, 1)
	go func() { stopped <- kernel.ServeUntil(listener, serving, runtime) }()

	client := &http.Client{Timeout: 8 * time.Second}
	response, err := client.Get("http://" + listener.Addr().String() + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", response.StatusCode)
	}
	reader := bufio.NewReader(response.Body)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(line, `data: {"found":false`) {
			break
		}
	}
	stop()
	if _, err := io.ReadAll(reader); err != nil {
		t.Fatalf("the SSE connection was forcibly closed: %v", err)
	}
	expectFeedStopped(t, stopped, nil)
	if _, err := owned.Native(); err == nil {
		t.Fatal("the database remained open after kernel shutdown")
	}
}

func TestManagedSQLBatchProgressFeedBootAndFailures(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	databaseKey := ServiceKey[*SQLDatabase]{Name: "database"}
	feedKey := ServiceKey[*SQLBatchProgressFeed]{Name: "reports.progress"}
	options := defaultSQLBatchProgressFeedOptions("managed-run")
	if err := installSQLBatchProgressFeed(nil, feedKey, databaseKey, "sqlite", options, nil); err == nil {
		t.Fatal("accepted a missing kernel")
	}
	t.Run("wrong database service type", func(t *testing.T) {
		kernel := createKernel(createApplication())
		if err := testContainerSingleton(kernel.Services(), ServiceKey[string]{Name: databaseKey.Name}, nil,
			func(*ServiceResolver) (string, error) { return "invalid database", nil }); err != nil {
			t.Fatal(err)
		}
		if err := installSQLBatchProgressFeed(kernel, feedKey, databaseKey, "sqlite", options, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := kernel.Start(ctx, time.Second); err == nil || !strings.Contains(err.Error(), "type") {
			t.Fatalf("feed accepted a service with the wrong type: %v", err)
		}
	})
	for _, state := range []string{"missing schema", "already complete", "later boot failure", "runtime failure", "expired cleanup"} {
		t.Run(state, func(t *testing.T) {
			var source string
			var db *SQLDatabase
			if state == "missing schema" {
				source = filepath.Join(t.TempDir(), "not-migrated.db")
			} else {
				db, source = batchDatabase(t)
				execBatchSQL(t, db, "PRAGMA journal_mode=WAL")
			}
			if state == "already complete" {
				execBatchSQL(t, db, "INSERT INTO kranbelk_batch_checkpoints VALUES (?,0,0,1)", options.RunKey)
			}
			app := createApplication()
			kernel := createKernel(app)
			if err := installSQLDatabase(kernel, "database", databaseKey, "sqlite", source); err != nil {
				t.Fatal(err)
			}
			reported := make(chan error, 1)
			released := make(chan struct{})
			var release sync.Once
			defer func() {
				release.Do(func() { close(released) })
				cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				_ = kernel.Shutdown(cleanup)
			}()
			if err := kernel.Add(ServiceProvider{Name: "observer", Shutdown: func(context.Context) error {
				if kernel.LifetimeContext().Err() == nil {
					t.Error("provider shutdown began before the lifetime was canceled")
				}
				return nil
			}}); err != nil {
				t.Fatal(err)
			}
			if err := installSQLBatchProgressFeed(kernel, feedKey, databaseKey, "sqlite", options, func(err error) {
				reported <- err
				<-released
			}); err != nil {
				t.Fatal(err)
			}
			lateFailure := errors.New("report route boot failed")
			var bootedFeed *SQLBatchProgressFeed
			if state == "later boot failure" {
				if err := kernel.Add(ServiceProvider{Name: "failed-route", Boot: func(_ *Application, services *ServiceResolver, _ context.Context) error {
					var err error
					bootedFeed, err = testResolveSQLBatchProgressFeed(services, feedKey)
					if err != nil {
						return err
					}
					return lateFailure
				}}); err != nil {
					t.Fatal(err)
				}
			}
			startup, stopStartup := context.WithCancel(ctx)
			_, err := kernel.Start(startup, time.Second)
			stopStartup()
			if state == "missing schema" {
				if err == nil || !strings.Contains(err.Error(), "no such table") || kernel.LifetimeContext().Err() == nil {
					t.Fatalf("invalid startup = %v", err)
				}
				return
			}
			if state == "later boot failure" {
				if !errors.Is(err, lateFailure) || bootedFeed == nil || kernel.LifetimeContext().Err() == nil {
					t.Fatalf("boot rollback: %v", err)
				}
				response := httptest.NewRecorder()
				report := createApplication()
				report.GetResult("/events", func(c *Context) error { return bootedFeed.Stream(c, defaultEventStreamOptions()) })
				report.Native().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/events", nil))
				if response.Code != http.StatusNoContent {
					t.Fatalf("boot rollback left the feed open: %d", response.Code)
				}
				return
			}
			if err != nil || kernel.LifetimeContext().Err() != nil {
				t.Fatalf("startup context stopped the kernel: %v", err)
			}
			resolver, err := kernel.Services().Resolver()
			if err != nil {
				t.Fatal(err)
			}
			feed, err := testResolveSQLBatchProgressFeed(resolver, feedKey)
			if err != nil {
				t.Fatal(err)
			}
			var failure error
			if state == "runtime failure" || state == "expired cleanup" {
				execBatchSQL(t, db, "DROP TABLE kranbelk_batch_checkpoints")
				select {
				case failure = <-reported:
					if !strings.Contains(failure.Error(), "no such table") {
						t.Fatalf("reported runtime failure: %v", failure)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			app.GetResult("/events", func(c *Context) error { return feed.Stream(c, defaultEventStreamOptions()) })
			request := httptest.NewRequest(http.MethodGet, "/events", nil).WithContext(ctx)
			if state == "already complete" {
				response := newStreamRecorder()
				app.Native().ServeHTTP(response, request)
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(),
					"id: complete\nevent: progress\ndata: {\"found\":true,\"progress\":{\"lastID\":0,\"completedItems\":0,\"done\":true}}\n\n") {
					t.Fatalf("completed run at startup returned %d %q", response.Code, response.Body)
				}
				request.Header.Set("Last-Event-ID", "complete")
			}
			response := httptest.NewRecorder()
			app.Native().ServeHTTP(response, request)
			if response.Code != http.StatusNoContent || response.Body.Len() != 0 {
				t.Fatalf("stopped feed returned %d %q", response.Code, response.Body)
			}
			if state == "expired cleanup" {
				cleanup, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
				defer cancel()
				if err := kernel.Shutdown(cleanup); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("shutdown exceeded its cleanup budget: %v", err)
				}
				return
			}
			stopped := make(chan error, 1)
			go func() { stopped <- kernel.Shutdown(ctx) }()
			if state == "runtime failure" {
				select {
				case <-kernel.LifetimeContext().Done():
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				select {
				case err := <-stopped:
					t.Fatalf("shutdown did not wait for the relay: %v", err)
				case <-time.After(20 * time.Millisecond):
				}
			}
			release.Do(func() { close(released) })
			expectFeedStopped(t, stopped, failure)
		})
	}
}
