package kranbelk

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type cancelAfterChecks struct {
	checks int
	cancelAt int
}

func (c *cancelAfterChecks) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *cancelAfterChecks) Done() <-chan struct{} { return nil }
func (c *cancelAfterChecks) Value(any) any { return nil }
func (c *cancelAfterChecks) Err() error {
	c.checks++
	if c.checks >= c.cancelAt { return context.Canceled }
	return nil
}

func localStorage(t *testing.T, prefix string) (*LocalStorageStore, string) {
	t.Helper()
	directory := t.TempDir()
	store, err := createLocalStorageStore(directory, prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return store, directory
}

func TestLocalStorageRoundTripReplacementRemovalAndURL(t *testing.T) {
	store, directory := localStorage(t, "/uploads")
	storage := store.Adapter()
	ctx := context.Background()
	missing, err := storage.Get(ctx, "notes/first.txt")
	if err != nil || missing.Found() {
		t.Fatalf("missing file = %#v, %v", missing, err)
	}
	first := []byte{0, 1, 2, 255}
	if err := storage.Put(ctx, "notes/first.txt", first); err != nil {
		t.Fatal(err)
	}
	first[0] = 9
	read, err := storage.Get(ctx, "notes/first.txt")
	if err != nil || !read.Found() || !bytes.Equal(read.Bytes(), []byte{0, 1, 2, 255}) {
		t.Fatalf("stored bytes = %#v, %v", read, err)
	}
	if err := storage.Put(ctx, "notes/first.txt", []byte("updated")); err != nil {
		t.Fatal(err)
	}
	read, err = store.Get(ctx, "notes/first.txt")
	if err != nil || !bytes.Equal(read.Bytes(), []byte("updated")) {
		t.Fatalf("replacement = %#v, %v", read, err)
	}
	if entries, err := os.ReadDir(filepath.Join(directory, "notes")); err != nil || len(entries) != 1 {
		t.Fatalf("temporary file leaked: %v, %v", entries, err)
	}
	if target, err := storage.Url("notes/first.txt"); err != nil || target != "/uploads/notes/first.txt" {
		t.Fatalf("public URL = %q, %v", target, err)
	}
	if err := storage.Remove(ctx, "notes/first.txt"); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(ctx, "notes/first.txt"); err != nil {
		t.Fatal("remove must be idempotent:", err)
	}
	read, err = store.Get(ctx, "notes/first.txt")
	if err != nil || read.Found() {
		t.Fatalf("removed file remained: %#v, %v", read, err)
	}
}

func TestLocalStorageRejectsUnsafePathsAndEscapingSymlink(t *testing.T) {
	store, directory := localStorage(t, "/uploads")
	ctx := context.Background()
	for _, key := range []string{"", "/absolute", "../outside", "x/../outside", "x/./y", "x//y", "x/", "x\\y", "x?y", "x/#", ".hidden", strings.Repeat("a", 513)} {
		if err := store.Put(ctx, key, []byte("bad")); err == nil {
			t.Fatalf("put accepted invalid key %q", key)
		}
		if _, err := store.Get(ctx, key); err == nil {
			t.Fatalf("get accepted invalid key %q", key)
		}
		if err := store.Remove(ctx, key); err == nil {
			t.Fatalf("remove accepted invalid key %q", key)
		}
		if _, err := store.Url(key); err == nil {
			t.Fatalf("url accepted invalid key %q", key)
		}
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(directory, "escape")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := store.Get(ctx, "escape/secret"); err == nil {
		t.Fatal("read escaped storage root")
	}
	if err := store.Put(ctx, "escape/created", []byte("bad")); err == nil {
		t.Fatal("write escaped storage root")
	}
	if err := store.Remove(ctx, "escape/secret"); err == nil {
		t.Fatal("remove escaped storage root")
	}
	content, err := os.ReadFile(filepath.Join(outside, "secret"))
	if err != nil || string(content) != "private" {
		t.Fatalf("outside file changed: %q, %v", content, err)
	}
}

func TestLocalStorageLimitsCancellationAndClose(t *testing.T) {
	store, directory := localStorage(t, "")
	ctx := context.Background()
	if _, err := store.Url("file"); err == nil {
		t.Fatal("private storage returned a public URL")
	}
	if err := store.Put(ctx, "large", make([]byte, maximumStoredFileBytes+1)); err == nil {
		t.Fatal("oversized write accepted")
	}
	if err := os.WriteFile(filepath.Join(directory, "large"), make([]byte, maximumStoredFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "large"); err == nil {
		t.Fatal("oversized read accepted")
	}
	if err := store.Put(ctx, "empty", nil); err != nil {
		t.Fatal(err)
	}
	read, err := store.Get(ctx, "empty")
	if err != nil || !read.Found() || len(read.Bytes()) != 0 {
		t.Fatalf("empty file = %#v, %v", read, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.Get(canceled, "empty"); !errors.Is(err, context.Canceled) {
		t.Fatal("get lost cancellation:", err)
	}
	if err := store.Put(canceled, "empty", nil); !errors.Is(err, context.Canceled) {
		t.Fatal("put lost cancellation:", err)
	}
	if err := store.Remove(canceled, "empty"); !errors.Is(err, context.Canceled) {
		t.Fatal("remove lost cancellation:", err)
	}
	if err := store.Put(nil, "empty", nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal("second close failed:", err)
	}
	if _, err := store.Get(ctx, "empty"); err == nil {
		t.Fatal("closed store allowed get")
	}
	if err := store.Put(ctx, "empty", nil); err == nil {
		t.Fatal("closed store allowed put")
	}
	if err := store.Remove(ctx, "empty"); err == nil {
		t.Fatal("closed store allowed remove")
	}
	if _, err := store.Url("empty"); err == nil {
		t.Fatal("closed store allowed URL")
	}
}

func TestLocalStorageCreationAndIOErrors(t *testing.T) {
	for _, prefix := range []string{"uploads", "//host", "/a/", "/../bad", "/a?b"} {
		if _, err := createLocalStorageStore(t.TempDir(), prefix); err == nil {
			t.Fatalf("invalid prefix accepted: %q", prefix)
		}
	}
	if _, err := createLocalStorageStore("", ""); err == nil {
		t.Fatal("empty directory accepted")
	}
	if _, err := createLocalStorageStore(filepath.Join(t.TempDir(), "missing"), ""); err == nil {
		t.Fatal("missing directory accepted")
	}
	store, directory := localStorage(t, "/")
	if target, err := store.Url("file"); err != nil || target != "/file" {
		t.Fatalf("root public URL = %q, %v", target, err)
	}
	if err := os.WriteFile(filepath.Join(directory, "parent"), []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(context.Background(), "parent/child", []byte("bad")); err == nil {
		t.Fatal("file parent accepted as directory")
	}
	if _, err := store.Get(context.Background(), "parent/child"); err == nil {
		t.Fatal("get ignored invalid parent")
	}
	if err := store.Remove(context.Background(), "parent/missing/child"); err == nil {
		t.Fatal("remove ignored invalid ancestor")
	}
	// Exercise the missing-path check on platforms where Open reports ENOTDIR.
	if err := store.checkMissingParents("parent/child"); err == nil {
		t.Fatal("missing path check ignored invalid parent")
	}
	if err := store.checkMissingParents("parent/missing/child"); err == nil {
		t.Fatal("missing path check ignored invalid ancestor")
	}
	if err := store.Remove(context.Background(), "parent"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directory, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if read, err := store.Get(context.Background(), "folder/missing/child"); err != nil || read.Found() {
		t.Fatalf("missing nested file = %v, %v", read, err)
	}
	if err := store.Remove(context.Background(), "folder/missing/child"); err != nil {
		t.Fatal("remove of a missing nested file must be idempotent:", err)
	}
	if _, err := store.Get(context.Background(), "folder"); err == nil {
		t.Fatal("reading a directory as a file succeeded")
	}
	if err := os.WriteFile(filepath.Join(directory, "folder", "child"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(context.Background(), "folder", []byte("bad")); err == nil {
		t.Fatal("file replaced a nonempty directory")
	}
	if entries, err := os.ReadDir(directory); err != nil || len(entries) != 1 {
		t.Fatalf("failed rename leaked temporary file: %v, %v", entries, err)
	}
	if err := store.root.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(context.Background(), "anything"); err == nil {
		t.Fatal("closed OS root allowed read")
	}
	if err := store.Put(context.Background(), "anything", nil); err == nil {
		t.Fatal("closed OS root allowed write")
	}
	if err := store.Remove(context.Background(), "anything"); err == nil {
		t.Fatal("closed OS root allowed remove")
	}
	if err := store.Close(); err != nil {
		t.Fatal("close after OS root close failed:", err)
	}
}

func TestLocalStorageCancellationBeforeCommit(t *testing.T) {
	store, directory := localStorage(t, "/uploads")
	ctx := context.Background()
	if err := store.Put(ctx, "existing", []byte("old")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(&cancelAfterChecks{cancelAt: 2}, "existing"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation after lock was lost:", err)
	}
	if _, err := store.Get(&cancelAfterChecks{cancelAt: 3}, "existing"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation after read was lost:", err)
	}
	if err := store.Put(&cancelAfterChecks{cancelAt: 2}, "existing", []byte("new")); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation after lock was lost:", err)
	}
	if err := store.Put(&cancelAfterChecks{cancelAt: 3}, "existing", []byte("new")); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation before rename was lost:", err)
	}
	content, err := os.ReadFile(filepath.Join(directory, "existing"))
	if err != nil || string(content) != "old" {
		t.Fatalf("cancelled write changed committed file: %q, %v", content, err)
	}
	if entries, err := os.ReadDir(directory); err != nil || len(entries) != 1 {
		t.Fatalf("cancelled write leaked temporary file: %v, %v", entries, err)
	}
	if err := store.Remove(&cancelAfterChecks{cancelAt: 2}, "existing"); !errors.Is(err, context.Canceled) {
		t.Fatal("remove ignored cancellation after lock:", err)
	}
}
