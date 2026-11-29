package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunExitCodes(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantOutput string
	}{
		{
			name:       "missing config file",
			args:       []string{"-config", filepath.Join(t.TempDir(), "missing.yaml")},
			wantCode:   1,
			wantOutput: "read config file",
		},
		{
			name:       "unknown flag",
			args:       []string{"-unknown"},
			wantCode:   2,
			wantOutput: "flag provided but not defined",
		},
		{
			name:       "help",
			args:       []string{"-h"},
			wantCode:   0,
			wantOutput: "Usage of news-scraper",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			if got := run(tt.args, &buf); got != tt.wantCode {
				t.Fatalf("run() = %d, want %d", got, tt.wantCode)
			}
			if !strings.Contains(buf.String(), tt.wantOutput) {
				t.Fatalf("output %q does not contain %q", buf.String(), tt.wantOutput)
			}
		})
	}
}
