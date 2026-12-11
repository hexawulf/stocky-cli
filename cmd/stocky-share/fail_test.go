package main

import (
	"bytes"
	"errors"
	"testing"
)

func TestFailHelpers(t *testing.T) {
	tests := []struct {
		name     string
		call     func(*bytes.Buffer) int
		wantCode int
		wantErr  string
	}{
		{
			name:     "fail with error",
			call:     func(b *bytes.Buffer) int { return fail(b, exitUsage, errors.New("bad flag")) },
			wantCode: exitUsage,
			wantErr:  "bad flag\n",
		},
		{
			name:     "fail with string",
			call:     func(b *bytes.Buffer) int { return fail(b, exitUsage, "usage: stocky-share admin rm [--data-dir DIR] <id>") },
			wantCode: exitUsage,
			wantErr:  "usage: stocky-share admin rm [--data-dir DIR] <id>\n",
		},
		{
			name:     "failf",
			call:     func(b *bytes.Buffer) int { return failf(b, exitRuntime, "card %s not found\n", "abc") },
			wantCode: exitRuntime,
			wantErr:  "card abc not found\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			if got := tt.call(&b); got != tt.wantCode {
				t.Errorf("code = %d, want %d", got, tt.wantCode)
			}
			if b.String() != tt.wantErr {
				t.Errorf("stderr = %q, want %q", b.String(), tt.wantErr)
			}
		})
	}
}
