package snapshot

import "testing"

func TestFromDiscoveryRoundsUptime(t *testing.T) {
	tests := []struct {
		in, want int64
	}{
		{-5, 0},
		{0, 0},
		{59, 0},
		{61, 60},
		{86459, 86400},
	}
	for _, tt := range tests {
		snap, err := FromDiscovery(&Discovery{Host: DiscoveryHost{UptimeSeconds: tt.in}}, false)
		if err != nil {
			t.Fatalf("FromDiscovery(uptime %d): %v", tt.in, err)
		}
		if snap.UptimeSeconds != tt.want {
			t.Errorf("uptime %d -> %d, want %d", tt.in, snap.UptimeSeconds, tt.want)
		}
	}
}
