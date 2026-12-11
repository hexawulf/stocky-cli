package collect

import "testing"

func TestClearPlaceholder(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"", ""},
		{"Default string", ""},
		{"  To Be Filled By O.E.M.  ", ""},
		{"System Product Name", ""},
		{"None", ""},
		{"Standard PC (Q35 + ICH9, 2009)", ""},
		{"ThinkPad X1 Carbon", "ThinkPad X1 Carbon"},
		{" Raspberry Pi 5 ", " Raspberry Pi 5 "},
	}
	for _, tt := range tests {
		if got := clearPlaceholder(tt.in); got != tt.want {
			t.Errorf("clearPlaceholder(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
