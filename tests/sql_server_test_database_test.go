package kranbelk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const serverTestCommandExit = "KRANBELK_TEST_MIGRATION_EXIT"

func TestMain(m *testing.M) {
	if status, fixture := os.LookupEnv(serverTestCommandExit); fixture {
		code, err := strconv.Atoi(status)
		if err != nil || len(os.Args) != 2 {
			os.Exit(2)
		}
		trace := os.Args[1] + "\n" + os.Getenv("KRANBELK_MIGRATION_DATABASE_URL") + "\n"
		if err := os.WriteFile(os.Getenv("KRANBELK_TEST_TRACE"), []byte(trace), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func serverTestOptions(t *testing.T, admin *SQLDatabase, driverName, backend, command string) SQLServerTestOptions {
	t.Helper()
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "database", "migrations"), 0700); err != nil {
		t.Fatal(err)
	}
	scheme := "mysql://"
	if backend == "postgres" {
		scheme = "postgres://"
	}
	return SQLServerTestOptions{
		Backend: backend, Administrator: admin, DriverName: driverName,
		SourceFor:        func(name string) (string, error) { return "test-source-" + name, nil },
		MigrationURLFor:  func(name string) (string, error) { return scheme + "test:secret@localhost/" + name, nil },
		ProjectDirectory: project, Command: command,
	}
}

func serverTestCommand(t *testing.T, exitCode int) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(serverTestCommandExit, strconv.Itoa(exitCode))
	return path
}

func TestSQLServerTestDatabaseCreatesMigratesAndDrops(t *testing.T) {
	for _, backend := range []string{"postgres", "mariadb", "mysql"} {
		t.Run(backend, func(t *testing.T) {
			adminName, adminState := registerSQLProbe()
			targetName, targetState := registerSQLProbe()
			admin, err := openSQLDatabase(context.Background(), adminName, "admin")
			if err != nil {
				t.Fatal(err)
			}
			defer admin.Close()
			trace := filepath.Join(t.TempDir(), "trace")
			t.Setenv("KRANBELK_TEST_TRACE", trace)
			options := serverTestOptions(t, admin, targetName, backend, serverTestCommand(t, 0))
			fixture, err := createSQLServerTestDatabase(context.Background(), options)
			if err != nil {
				t.Fatal(err)
			}
			name := fixture.Name()
			if !regexp.MustCompile(`^kranbelk_test_[a-z2-7]+$`).MatchString(name) {
				t.Fatal("unsafe generated database name", name)
			}
			quote := `"`
			if backend != "postgres" {
				quote = "`"
			}
			if len(adminState.queries) != 1 || adminState.queries[0] != "CREATE DATABASE "+quote+name+quote {
				t.Fatal("database not created by administrator", adminState.queries)
			}
			if targetState.source != "test-source-"+name || targetState.ping != 1 {
				t.Fatal("target connection not opened", targetState)
			}
			contents, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			if string(contents) != "migrate\n"+optionsMigrationURL(backend, name)+"\n" {
				t.Fatal("migration command not invoked with target URL", string(contents))
			}
			if _, err := fixture.Database(); err != nil {
				t.Fatal(err)
			}
			if err := fixture.Close(); err != nil {
				t.Fatal(err)
			}
			if err := fixture.Close(); err != nil {
				t.Fatal("close not idempotent", err)
			}
			if _, err := fixture.Database(); err == nil {
				t.Fatal("closed target accessible")
			}
			if targetState.close != 1 || adminState.close != 0 || len(adminState.queries) != 2 || adminState.queries[1] != "DROP DATABASE "+quote+name+quote {
				t.Fatal("database cleanup did not drop only generated name", adminState, targetState)
			}
		})
	}
}

func optionsMigrationURL(backend, name string) string {
	scheme := "mysql://"
	if backend == "postgres" {
		scheme = "postgres://"
	}
	return scheme + "test:secret@localhost/" + name
}

func TestSQLServerTestDatabaseValidatesBeforeCreate(t *testing.T) {
	adminName, state := registerSQLProbe()
	targetName, _ := registerSQLProbe()
	admin, err := openSQLDatabase(context.Background(), adminName, "admin")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	good := serverTestOptions(t, admin, targetName, "postgres", "migration-command")
	notDirectory := t.TempDir()
	if err := os.Mkdir(filepath.Join(notDirectory, "database"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notDirectory, "database", "migrations"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	invalidSource := errors.New("source builder failed")
	invalidURL := errors.New("URL builder failed")
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	cases := []struct {
		ctx    context.Context
		mutate func(*SQLServerTestOptions)
	}{
		{nil, func(*SQLServerTestOptions) {}},
		{canceled, func(*SQLServerTestOptions) {}},
		{ctx, func(o *SQLServerTestOptions) { o.Backend = "sqlite" }},
		{ctx, func(o *SQLServerTestOptions) { o.Administrator = nil }},
		{ctx, func(o *SQLServerTestOptions) { o.SourceFor = nil }},
		{ctx, func(o *SQLServerTestOptions) { o.MigrationURLFor = nil }},
		{ctx, func(o *SQLServerTestOptions) { o.Command = "" }},
		{ctx, func(o *SQLServerTestOptions) { o.ProjectDirectory = t.TempDir() }},
		{ctx, func(o *SQLServerTestOptions) { o.ProjectDirectory = notDirectory }},
		{ctx, func(o *SQLServerTestOptions) {
			o.SourceFor = func(string) (string, error) { return "", invalidSource }
		}},
		{ctx, func(o *SQLServerTestOptions) {
			o.MigrationURLFor = func(string) (string, error) { return "", invalidURL }
		}},
		{ctx, func(o *SQLServerTestOptions) { o.SourceFor = func(string) (string, error) { return "wrong", nil } }},
		{ctx, func(o *SQLServerTestOptions) {
			o.MigrationURLFor = func(string) (string, error) { return "postgres://test/existing", nil }
		}},
		{ctx, func(o *SQLServerTestOptions) {
			o.MigrationURLFor = func(name string) (string, error) { return "mysql://test/" + name, nil }
		}},
	}
	for _, test := range cases {
		options := good
		test.mutate(&options)
		if fixture, err := createSQLServerTestDatabase(test.ctx, options); err == nil {
			fixture.Close()
			t.Fatal("invalid server test options accepted")
		}
	}
	if state.exec != 0 {
		t.Fatal("invalid setup created database", state.queries)
	}
}

func TestSQLServerTestDatabaseFailuresCleanUpAndRetryDrop(t *testing.T) {
	adminName, adminState := registerSQLProbe()
	targetName, targetState := registerSQLProbe()
	admin, err := openSQLDatabase(context.Background(), adminName, "admin")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("KRANBELK_TEST_TRACE", trace)
	options := serverTestOptions(t, admin, targetName, "postgres", serverTestCommand(t, 1))
	_, err = createSQLServerTestDatabase(context.Background(), options)
	if err == nil || strings.Contains(err.Error(), "secret") || targetState.close != 1 || len(adminState.queries) != 2 || !strings.HasPrefix(adminState.queries[1], "DROP DATABASE ") {
		t.Fatal("failed migration not cleaned or URL leaked", err, adminState.queries, targetState.close)
	}
	targetState.pingError = errors.New("target ping failed")
	options.Command = serverTestCommand(t, 0)
	_, err = createSQLServerTestDatabase(context.Background(), options)
	if !errors.Is(err, targetState.pingError) || len(adminState.queries) != 4 || targetState.close != 2 {
		t.Fatal("failed target connection not cleaned", err, adminState.queries, targetState.close)
	}
	targetState.pingError = nil
	options.SourceFor = func(name string) (string, error) { return "test-source-" + name + "-wrong", nil }
	_, err = createSQLServerTestDatabase(context.Background(), options)
	if err == nil || !strings.Contains(err.Error(), "did not select the generated database") || len(adminState.queries) != 6 {
		t.Fatal("wrong target database not rejected and dropped", err, adminState.queries)
	}
	options.SourceFor = func(name string) (string, error) { return "test-source-" + name, nil }
	fixture, err := createSQLServerTestDatabase(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	adminState.execError = errors.New("drop failed")
	adminState.failQueryPrefix = "DROP DATABASE "
	if err := fixture.Close(); !errors.Is(err, adminState.execError) {
		t.Fatal("drop failure lost", err)
	}
	if _, err := fixture.Database(); err == nil {
		t.Fatal("target accessible after failed drop")
	}
	adminState.execError = nil
	if err := fixture.Close(); err != nil || targetState.close != 4 || len(adminState.queries) != 9 {
		t.Fatal("failed drop not retried", err, targetState.close, adminState.queries)
	}
}

func TestSQLServerTestDatabaseAdministratorAndIdentityFailures(t *testing.T) {
	adminName, adminState := registerSQLProbe()
	targetName, targetState := registerSQLProbe()
	admin, err := openSQLDatabase(context.Background(), adminName, "admin")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KRANBELK_TEST_TRACE", filepath.Join(t.TempDir(), "trace"))
	options := serverTestOptions(t, admin, targetName, "postgres", serverTestCommand(t, 0))
	adminState.execError = errors.New("create denied")
	adminState.failQueryPrefix = "CREATE DATABASE "
	_, err = createSQLServerTestDatabase(context.Background(), options)
	if !errors.Is(err, adminState.execError) || len(adminState.queries) != 1 || targetState.ping != 0 {
		t.Fatal("create failure opened target or dropped another database", err, adminState.queries)
	}
	adminState.execError = nil
	targetState.queryError = errors.New("identity query failed")
	_, err = createSQLServerTestDatabase(context.Background(), options)
	if !errors.Is(err, targetState.queryError) || len(adminState.queries) != 3 || targetState.close != 1 {
		t.Fatal("identity failure did not close and drop target", err, adminState.queries, targetState.close)
	}
	if err := admin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dropSQLServerTestDatabase(admin, `"kranbelk_test_example"`); err == nil {
		t.Fatal("closed administrator accepted drop")
	}
	_, err = createSQLServerTestDatabase(context.Background(), options)
	if err == nil || len(adminState.queries) != 3 {
		t.Fatal("closed administrator created database", err, adminState.queries)
	}
}

func TestSQLServerMissingConfigurationRejectsBeforePathsBuildersOrDDL(t *testing.T) {
	name, state := registerSQLProbe()
	admin, err := openSQLDatabase(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	for _, missing := range []string{"administrator", "source", "migration URL"} {
		calls := 0
		options := SQLServerTestOptions{Backend: "postgres", Administrator: admin, DriverName: name,
			SourceFor:        func(name string) (string, error) { calls++; return "test-source-" + name, nil },
			MigrationURLFor:  func(name string) (string, error) { calls++; return "postgres://unused/" + name, nil },
			ProjectDirectory: filepath.Join(t.TempDir(), "does-not-exist"), Command: "must-not-run",
		}
		switch missing {
		case "administrator":
			options.Administrator = nil
		case "source":
			options.SourceFor = nil
		case "migration URL":
			options.MigrationURLFor = nil
		}
		fixture, err := createSQLServerTestDatabase(context.Background(), options)
		if fixture != nil || err == nil || err.Error() != "SQL server test administrator and source callbacks are required" || calls != 0 {
			t.Fatal("invalid fixture reached path access or builders", missing, err, calls)
		}
	}
	if len(state.queries) != 0 || state.exec != 0 || state.begin != 0 || state.close != 0 {
		t.Fatal("invalid fixture mutated or closed borrowed administrator", state)
	}
}
