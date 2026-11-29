package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunExitCodes(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		env        map[string]string
		wantCode   int
		wantOutput string
	}{
		{
			name:       "invalid configuration",
			env:        map[string]string{"NEWS_SCRAPER_FEED_TIMEOUT": "soon"},
			wantCode:   1,
			wantOutput: "load config",
		},
		{
			name:       "removed config flag",
			args:       []string{"-config", "config.yaml"},
			wantCode:   2,
			wantOutput: "flag provided but not defined",
		},
		{
			name:       "stray argument",
			args:       []string{"crawl"},
			wantCode:   2,
			wantOutput: "unexpected arguments",
		},
		{
			name:       "help",
			args:       []string{"-h"},
			wantCode:   0,
			wantOutput: "NEWS_SCRAPER_",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for name, value := range tt.env {
				t.Setenv(name, value)
			}

			var buf bytes.Buffer

			if got := run(tt.args, &buf); got != tt.wantCode {
				t.Fatalf("run() = %d, want %d; output: %s", got, tt.wantCode, buf.String())
			}
			if !strings.Contains(buf.String(), tt.wantOutput) {
				t.Fatalf("output %q does not contain %q", buf.String(), tt.wantOutput)
			}
		})
	}
}
