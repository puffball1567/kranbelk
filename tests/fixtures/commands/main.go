package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	switch strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") {
	case "migrate":
		args := os.Args[1:]
		for i, arg := range args {
			if (arg == "-path" || arg == "-dir") && i+1 < len(args) {
				args[i+1] = filepath.ToSlash(args[i+1])
			}
		}
		write(os.Getenv("KRANBELK_MIGRATE_TRACE"), strings.Join(args, "\n")+"\n")
	case "vasest":
		write(os.Getenv("KRANBELK_VASEST_MARKER"), "vasest invoked\n")
		if status := os.Getenv("KRANBELK_VASEST_EXIT"); status != "" {
			code, err := strconv.Atoi(status)
			if err != nil || code < 0 || code > 255 {
				fmt.Fprintln(os.Stderr, "invalid Vasest fixture exit code")
				os.Exit(2)
			}
			os.Exit(code)
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown fixture command")
		os.Exit(2)
	}
}

func write(path, contents string) {
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
