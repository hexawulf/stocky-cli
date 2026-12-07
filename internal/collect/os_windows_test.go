//go:build windows

package collect

import (
	"context"
	"testing"
)

func TestDetectWindowsShell(t *testing.T) {
	ps := detectWindowsShell(Options{LookupEnv: func(k string) string {
		if k == "PSModulePath" {
			return `C:\Program Files\PowerShell\Modules`
		}
		return ""
	}})
	if ps != "PowerShell" {
		t.Errorf("got %q, want PowerShell", ps)
	}
	cmd := detectWindowsShell(Options{LookupEnv: func(string) string { return "" }})
	if cmd != "cmd" {
		t.Errorf("got %q, want cmd", cmd)
	}
}

func TestCollectWindowsSmoke(t *testing.T) {
	snap, _, err := Collect(context.Background(), Options{Version: "0.1.0", NoProbes: true})
	if err != nil {
		t.Fatalf("Collect windows: %v", err)
	}
	if snap.OS == nil || snap.OS.ID != "windows" {
		t.Errorf("os = %+v", snap.OS)
	}
}
