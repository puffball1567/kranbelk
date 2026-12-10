// Private integration-test compiler cache. Local project source may vary;
// external dependency snapshots and the real compiler stay immutable per run.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

func sourceDigest(directory, entrypoint string) ([32]byte, error) {
	hash := sha256.New()
	fmt.Fprintf(hash, "%d:%s", len(entrypoint), entrypoint)
	err := filepath.WalkDir(directory, func(path string, item fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		if item.IsDir() {
			if item.Name() == ".kinmokusei" || item.Name() == ".git" || item.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		extension := filepath.Ext(path)
		if extension != ".km" && extension != ".go" && extension != ".mod" && extension != ".sum" && extension != ".toml" && extension != ".lock" {
			return nil
		}
		// A symlink may point outside the immutable fixture. Leave such builds
		// uncached rather than guessing which additional inputs they use.
		if !item.Type().IsRegular() {
			return fmt.Errorf("source is not a regular file: %s", path)
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if extension == ".go" && bytes.Contains(contents, []byte("//go:embed")) {
			return fmt.Errorf("embedded build inputs are not cached: %s", path)
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(hash, "%d:%s%d:", len(relative), relative, len(contents))
		hash.Write(contents)
		return nil
	})
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	return digest, err
}

func copyProgram(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0700)
}

func main() {
	args := os.Args[1:]
	var cache string
	var digest [32]byte
	if len(args) == 4 && args[0] == "build" && args[1] == "-o" && os.Getenv("KRANBELK_TEST_KEIKA_CACHE") != "" {
		if current, err := sourceDigest(".", filepath.Clean(args[3])); err == nil {
			digest = current
			cache = filepath.Join(os.Getenv("KRANBELK_TEST_KEIKA_CACHE"), fmt.Sprintf("%s.%x", filepath.Base(args[3]), digest))
			if _, err = os.Stat(cache); err == nil {
				if err = copyProgram(cache, args[2]); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				return
			}
		}
	}
	command := exec.Command(os.Getenv("KRANBELK_TEST_REAL_KEIKA"), args...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if cache != "" {
		current, err := sourceDigest(".", filepath.Clean(args[3]))
		if err != nil || current != digest {
			return
		}
		temporary := fmt.Sprintf("%s.tmp-%d", cache, os.Getpid())
		if copyProgram(args[2], temporary) == nil {
			_ = os.Rename(temporary, cache)
		}
		_ = os.Remove(temporary)
	}
}
