package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSource(t *testing.T, root, name, contents string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func digest(t *testing.T, root, entrypoint string) [32]byte {
	t.Helper()
	value, err := sourceDigest(root, entrypoint)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestSourceDigestTracksImportedSourceAndBindings(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "app/main.km", "import { run } from './task'; run();")
	for _, name := range []string{"app/task.km", "orm-models/task.go", "kinmokusei.toml", "kinmokusei.lock", "go.mod", "go.sum"} {
		writeSource(t, root, name, "before")
		before := digest(t, root, "app/main.km")
		writeSource(t, root, name, "after")
		if digest(t, root, "app/main.km") == before {
			t.Fatalf("changed build input was cached: %s", name)
		}
		writeSource(t, root, name, "before")
		if digest(t, root, "app/main.km") != before {
			t.Fatalf("identical build inputs did not retain their key: %s", name)
		}
	}
}

func TestSourceDigestIgnoresCompilerOutputsAndRuntimeConfiguration(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "app/main.km", "export const version = 1;")
	before := digest(t, root, "app/main.km")
	for _, name := range []string{".kinmokusei/go/main.go", "frontend/node_modules/package/source.go", ".env", "resources/views/page.html"} {
		writeSource(t, root, name, "runtime or generated output")
	}
	if digest(t, root, "app/main.km") != before {
		t.Fatal("compiler outputs or runtime-only fixture data changed the build key")
	}
	if digest(t, root, "app/other.km") == before {
		t.Fatal("different entrypoints shared a cached program")
	}
}

func TestSourceDigestRejectsSymlinkInputs(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "external.km")
	if err := os.WriteFile(outside, []byte("external source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.km")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := sourceDigest(root, "linked.km"); err == nil {
		t.Fatal("mutable source outside the fixture was cached")
	}
}

func TestSourceDigestDoesNotCacheEmbeddedData(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "assets.go", "package app\nimport _ \"embed\"\n//go:embed page.html\nvar page string\n")
	if _, err := sourceDigest(root, "main.km"); err == nil {
		t.Fatal("embedded data absent from the key was cached")
	}
}
