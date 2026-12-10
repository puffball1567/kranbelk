package kranbelk

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRuntimeOptionsDefaultsAndSnapshot(t *testing.T) {
	defaults := defaultRuntimeOptions()
	if defaults.Server.Address != "127.0.0.1:8080" || defaults.ShutdownGrace != 10*time.Second || defaults.Server.MaxHeaderBytes != http.DefaultMaxHeaderBytes {
		t.Fatalf("defaults = %+v", defaults)
	}
	for _, values := range []map[string]string{nil, {}, {"APPLICATION_SECRET": "ignored"}} {
		options, err := runtimeOptionsFrom(values)
		if err != nil || !reflect.DeepEqual(options, defaults) {
			t.Fatalf("default configuration = %+v, %v", options, err)
		}
	}
	values := map[string]string{
		"KRANBELK_ADDRESS": "127.0.0.1:9000", "KRANBELK_READ_TIMEOUT": "1m",
		"KRANBELK_READ_HEADER_TIMEOUT": "250ms", "KRANBELK_WRITE_TIMEOUT": "2s",
		"KRANBELK_IDLE_TIMEOUT": "0s", "KRANBELK_MAX_HEADER_BYTES": "4096",
		"KRANBELK_SHUTDOWN_GRACE": "500ms",
	}
	original := make(map[string]string)
	for key, value := range values {
		original[key] = value
	}
	options, err := runtimeOptionsFrom(values)
	if err != nil {
		t.Fatal(err)
	}
	if options.Server.Address != "127.0.0.1:9000" || options.Server.ReadTimeout != time.Minute || options.Server.ReadHeaderTimeout != 250*time.Millisecond || options.Server.WriteTimeout != 2*time.Second || options.Server.IdleTimeout != 0 || options.Server.MaxHeaderBytes != 4096 || options.ShutdownGrace != 500*time.Millisecond {
		t.Fatalf("configured options = %+v", options)
	}
	if !reflect.DeepEqual(values, original) {
		t.Fatal("configuration mutated its input")
	}
	values["KRANBELK_ADDRESS"] = "changed"
	if options.Server.Address != "127.0.0.1:9000" {
		t.Fatal("options retained mutable input")
	}
	if _, err := NewApplication().Server(options.Server); err != nil {
		t.Fatalf("parsed options rejected by server: %v", err)
	}
}

func TestRuntimeOptionsDurationMatrix(t *testing.T) {
	for _, name := range []string{"KRANBELK_READ_TIMEOUT", "KRANBELK_READ_HEADER_TIMEOUT", "KRANBELK_WRITE_TIMEOUT", "KRANBELK_IDLE_TIMEOUT", "KRANBELK_SHUTDOWN_GRACE"} {
		for _, value := range []string{"", " ", "invalid-secret-value", "10", "-1s", "999999999999999999999h", "0s", "1ns", "1m30s"} {
			t.Run(name+"/"+value, func(t *testing.T) {
				_, err := runtimeOptionsFrom(map[string]string{name: value})
				valid := value == "1ns" || value == "1m30s" || (value == "0s" && name != "KRANBELK_SHUTDOWN_GRACE")
				if (err == nil) != valid {
					t.Fatalf("value %q: %v", value, err)
				}
				if err != nil && (!strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "invalid-secret-value")) {
					t.Fatalf("configuration error should identify key without leaking value: %v", err)
				}
			})
		}
	}
}

func TestRuntimeOptionsAddressAndHeaderLimitMatrix(t *testing.T) {
	for _, value := range []string{"", " \t", ":0", "127.0.0.1:8080"} {
		_, err := runtimeOptionsFrom(map[string]string{"KRANBELK_ADDRESS": value})
		if (err != nil) != (strings.TrimSpace(value) == "") {
			t.Fatalf("address %q: %v", value, err)
		}
	}
	for _, value := range []string{"", " ", "not-a-number", "1.5", "-1", "9999999999999999999999999", "0", "4096"} {
		_, err := runtimeOptionsFrom(map[string]string{"KRANBELK_MAX_HEADER_BYTES": value})
		if (err == nil) != (value == "0" || value == "4096") {
			t.Fatalf("header limit %q: %v", value, err)
		}
	}
}
