package kranbelk

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Reference integration adapter, not a framework account schema. Account CAS,
// credential-version rotation and ticket removal share one SQLite transaction.
func resetSQLAdapter(db *sql.DB, clock func() time.Time, fault *atomic.Bool, entering chan<- struct{}) PasswordResetStore {
	return PasswordResetStore{
		Load: func(subject string) (*PasswordCredential, error) {
			var hash, version string
			err := db.QueryRow("SELECT password_hash,version FROM accounts WHERE subject=?", subject).Scan(&hash, &version)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			return NewPasswordCredential(subject, hash, version), nil
		},
		Save: func(expected *PasswordCredential, digest string, expires time.Time) (bool, error) {
			result, err := db.Exec("UPDATE accounts SET reset_digest=?,reset_version=?,reset_expires=? WHERE subject=? AND version=? AND password_hash=?", digest, expected.Version(), expires.UnixMilli(), expected.Subject(), expected.Version(), expected.PasswordHash())
			if err != nil {
				return false, err
			}
			count, err := result.RowsAffected()
			return count == 1, err
		},
		Find: func(subject string) (*PasswordResetChallenge, error) {
			var digest, version string
			var expires int64
			err := db.QueryRow("SELECT reset_digest,reset_version,reset_expires FROM accounts WHERE subject=? AND reset_digest IS NOT NULL", subject).Scan(&digest, &version, &expires)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			return NewPasswordResetChallenge(subject, version, digest, time.UnixMilli(expires)), nil
		},
		Replace: func(expected *PasswordResetChallenge, replacement string) (bool, error) {
			if entering != nil {
				entering <- struct{}{}
			}
			connection, err := db.Conn(context.Background())
			if err != nil {
				return false, err
			}
			defer connection.Close()
			if _, err = connection.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
				return false, err
			}
			defer connection.ExecContext(context.Background(), "ROLLBACK")
			// Sample time after writer-lock acquisition, not before a lock wait.
			result, err := connection.ExecContext(context.Background(), "UPDATE accounts SET password_hash=?,version=?,reset_digest=NULL,reset_version=NULL,reset_expires=NULL WHERE subject=? AND version=? AND reset_version=? AND reset_digest=? AND reset_expires=? AND reset_expires>?", replacement, passwordHashVersion(replacement), expected.Subject(), expected.Version(), expected.Version(), expected.Digest(), expected.Expires().UnixMilli(), clock().UnixMilli())
			if err != nil {
				return false, err
			}
			count, err := result.RowsAffected()
			if err != nil || count != 1 {
				return false, err
			}
			if fault != nil && fault.Swap(false) {
				return false, errors.New("injected reset write failure")
			}
			_, err = connection.ExecContext(context.Background(), "COMMIT")
			return err == nil, err
		},
	}
}
func resetSQLPool(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPasswordResetSQLiteRestartRollbackAndConcurrentConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.db")
	first := resetSQLPool(t, path)
	second := resetSQLPool(t, path)
	_, err := first.Exec("CREATE TABLE accounts(subject TEXT PRIMARY KEY,password_hash TEXT NOT NULL,version TEXT NOT NULL,reset_digest TEXT,reset_version TEXT,reset_expires INTEGER); INSERT INTO accounts VALUES('Alice','hash:old','v1',NULL,NULL,NULL)")
	if err != nil {
		t.Fatal(err)
	}
	var now atomic.Int64
	now.Store(time.Now().UnixMilli())
	clock := func() time.Time { return time.UnixMilli(now.Load()) }
	var fault atomic.Bool
	create := func(db *sql.DB) *PasswordResetBroker {
		broker, err := createPasswordResetBrokerWithClock(credentialTestHasher(), resetSQLAdapter(db, clock, &fault, nil), func(string) error { return nil }, defaultPasswordResetOptions(), clock)
		if err != nil {
			t.Fatal(err)
		}
		return broker
	}
	broker := create(first)
	ticket, err := broker.Issue("Alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	first = resetSQLPool(t, path)
	broker = create(first)
	fault.Store(true)
	if err := broker.Reset("Alice", ticket.Token(), "new"); err == nil {
		t.Fatal("injected update committed")
	}
	var hash, version, digest string
	if err := second.QueryRow("SELECT password_hash,version,reset_digest FROM accounts WHERE subject='Alice'").Scan(&hash, &version, &digest); err != nil || hash != "hash:old" || version != "v1" || digest == "" {
		t.Fatal("rollback changed credentials or consumed ticket", err)
	}
	peers := []*PasswordResetBroker{broker, create(second)}
	var workers sync.WaitGroup
	var success atomic.Int64
	for index := 0; index < 12; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			err := peers[index%2].Reset("Alice", ticket.Token(), "new")
			if err == nil {
				success.Add(1)
			} else if !errors.Is(err, passwordResetRejected()) {
				t.Error(err)
			}
		}(index)
	}
	workers.Wait()
	var retained int
	if err := second.QueryRow("SELECT password_hash,version,COUNT(reset_digest) FROM accounts WHERE subject='Alice'").Scan(&hash, &version, &retained); err != nil || hash != "hash:new" || version == "v1" || retained != 0 || success.Load() != 1 {
		t.Fatal(hash, version, retained, success.Load(), err)
	}
	if err := broker.Reset("Alice", ticket.Token(), "another"); !errors.Is(err, passwordResetRejected()) {
		t.Fatal(err)
	}
}

func TestPasswordResetSQLiteExpiryAfterWriterLockWait(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.db")
	first := resetSQLPool(t, path)
	second := resetSQLPool(t, path)
	_, err := first.Exec("CREATE TABLE accounts(subject TEXT PRIMARY KEY,password_hash TEXT NOT NULL,version TEXT NOT NULL,reset_digest TEXT,reset_version TEXT,reset_expires INTEGER); INSERT INTO accounts VALUES('Alice','hash:old','v1',NULL,NULL,NULL)")
	if err != nil {
		t.Fatal(err)
	}
	var now atomic.Int64
	now.Store(time.Now().UnixMilli())
	clock := func() time.Time { return time.UnixMilli(now.Load()) }
	entered := make(chan struct{}, 1)
	broker, err := createPasswordResetBrokerWithClock(credentialTestHasher(), resetSQLAdapter(second, clock, nil, entered), func(string) error { return nil }, defaultPasswordResetOptions(), clock)
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := broker.Issue("Alice")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := first.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := lock.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer lock.ExecContext(context.Background(), "ROLLBACK")
	finished := make(chan error, 1)
	go func() { finished <- broker.Reset("Alice", ticket.Token(), "new") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("reset never reached atomic replacement")
	}
	now.Store(ticket.Expires().UnixMilli())
	if _, err := lock.ExecContext(context.Background(), "COMMIT"); err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if !errors.Is(err, passwordResetRejected()) {
			t.Fatal("expired lock waiter reset password", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("reset waiter did not finish")
	}
	var hash string
	var retained int
	if err := first.QueryRow("SELECT password_hash,COUNT(reset_digest) FROM accounts").Scan(&hash, &retained); err != nil || hash != "hash:old" || retained != 1 {
		t.Fatal(hash, retained, err)
	}
}
