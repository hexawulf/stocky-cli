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
			name:     "fail with string",
			call:     func(b *bytes.Buffer) int { return fail(b, exitUsage, "--timeout must be positive") },
			wantCode: exitUsage,
			wantErr:  "--timeout must be positive\n",
		},
		{
			name:     "fail with error",
			call:     func(b *bytes.Buffer) int { return fail(b, exitRuntime, errors.New("boom")) },
			wantCode: exitRuntime,
			wantErr:  "boom\n",
		},
		{
			name:     "failf formats without adding a newline",
			call:     func(b *bytes.Buffer) int { return failf(b, exitShare, "share upload failed: %v\n", "timeout") },
			wantCode: exitShare,
			wantErr:  "share upload failed: timeout\n",
		},
		{
			name:     "failf keeps the exact format",
			call:     func(b *bytes.Buffer) int { return failf(b, exitOverwrite, "refusing %q", "x.png") },
			wantCode: exitOverwrite,
			wantErr:  `refusing "x.png"`,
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
