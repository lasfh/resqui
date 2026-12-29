package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestLevel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		verbose bool
		want    slog.Level
	}{
		{name: "default info", verbose: false, want: slog.LevelInfo},
		{name: "verbose debug", verbose: true, want: slog.LevelDebug},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Level(tc.verbose); got != tc.want {
				t.Errorf("Level(%v) = %v, want %v", tc.verbose, got, tc.want)
			}
		})
	}
}

func TestNewJSONEmitsStructuredJSON(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	log := NewJSON(&buf, slog.LevelInfo)
	log.Debug("filtered")
	log.Info("server started", "addr", "127.0.0.1:7378")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("expected valid JSON log line, got %q: %v", buf.String(), err)
	}
	if entry["msg"] != "server started" {
		t.Errorf("msg = %v, want %q", entry["msg"], "server started")
	}
	if entry["addr"] != "127.0.0.1:7378" {
		t.Errorf("addr = %v, want %q", entry["addr"], "127.0.0.1:7378")
	}
	if entry["level"] != "INFO" {
		t.Errorf("level = %v, want INFO", entry["level"])
	}
}

func TestNewCLIEmitsPlainText(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	log := NewCLI(&buf, slog.LevelWarn)
	log.Info("ignored")
	log.Warn("warning message", "item", "x")

	out := buf.String()
	if strings.Contains(out, "ignored") {
		t.Errorf("info record should be filtered: %q", out)
	}
	if !strings.Contains(out, "warning message") || !strings.Contains(out, "item=x") {
		t.Errorf("unexpected CLI log output: %q", out)
	}
}

func TestDiscardDropsRecords(t *testing.T) {
	t.Parallel()

	log := Discard()
	log.Error("should not panic")
}
