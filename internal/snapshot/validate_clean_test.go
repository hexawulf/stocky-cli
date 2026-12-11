package snapshot

import (
	"errors"
	"strings"
	"testing"
)

func TestSnapshotCleanHelpersAndPruning(t *testing.T) {
	var nilSnap *Snapshot
	nilSnap.Clean() // must not panic

	s := &Snapshot{
		Schema:        SchemaV1,
		Collector:     " stocky-cli\t1.4.0 ",
		Hostname:      "198.51.100.1",
		UptimeSeconds: -45,
		OS:            &OSInfo{ID: "UBUNTU", Name: "198.51.100.1"},
		CPUSummary:    &CPUInfo{Model: "198.51.100.1"},
		GPUs: []GPUInfo{
			{Name: "198.51.100.1", Vendor: "AMD"},
			{Name: "  Radeon 780M ", Vendor: "198.51.100.1"},
		},
		MemorySummary: &MemoryInfo{},
		Disk:          &DiskInfo{Mount: "/home/alice", FSType: ""},
		Displays: []DisplayInfo{
			{Resolution: "198.51.100.1"},
			{Resolution: "2560x1440"},
		},
		Desktop: &DesktopInfo{Name: "198.51.100.1"},
		Packages: []PackageCount{
			{Manager: "dpkg", Count: 0},
			{Manager: "198.51.100.1", Count: 10},
			{Manager: "pacman", Count: 420},
		},
		Battery: &BatteryInfo{Percent: 150, Status: "Full"},
	}
	s.Clean()

	if s.Collector != "stocky-cli 1.4.0" || s.Hostname != "" || s.UptimeSeconds != 0 {
		t.Errorf("top-level clean mismatch: %+v", s)
	}
	if s.OS == nil || s.OS.ID != "ubuntu" || s.OS.Name != "" {
		t.Errorf("OS clean mismatch: %+v", s.OS)
	}
	if s.CPUSummary != nil {
		t.Errorf("empty CPUSummary was not pruned: %+v", s.CPUSummary)
	}
	if len(s.GPUs) != 1 || s.GPUs[0].Name != "Radeon 780M" || s.GPUs[0].Vendor != "" {
		t.Errorf("GPUs clean mismatch: %+v", s.GPUs)
	}
	if s.MemorySummary != nil {
		t.Errorf("zero MemorySummary was not pruned: %+v", s.MemorySummary)
	}
	if s.Disk != nil {
		t.Errorf("Disk with stripped home mount and no other fields was not pruned: %+v", s.Disk)
	}
	if len(s.Displays) != 1 || s.Displays[0].Resolution != "2560x1440" {
		t.Errorf("Displays clean mismatch: %+v", s.Displays)
	}
	if s.Desktop != nil {
		t.Errorf("zero Desktop was not pruned: %+v", s.Desktop)
	}
	if len(s.Packages) != 1 || s.Packages[0].Manager != "pacman" {
		t.Errorf("Packages clean mismatch: %+v", s.Packages)
	}
	if s.Battery != nil {
		t.Errorf("out-of-range Battery was not pruned: %+v", s.Battery)
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("cleaned snapshot failed Validate: %v", err)
	}
}

func TestValidateOrderAndFirstErrorPrecedence(t *testing.T) {
	const leak = "198.51.100.99"

	cases := []struct {
		name        string
		snap        *Snapshot
		wantPrivacy bool
		wantSubstr  string
	}{
		{
			name:        "nil_snapshot_is_input_error",
			snap:        nil,
			wantPrivacy: false,
			wantSubstr:  "nil snapshot",
		},
		{
			name:        "bad_schema_checked_before_collectedAt",
			snap:        &Snapshot{Schema: "bad/1", CollectedAt: "2026-12-11T00:00:00Z", Model: leak},
			wantPrivacy: false,
			wantSubstr:  "unsupported schema",
		},
		{
			name:        "collectedAt_timestamp_checked_before_top_fields",
			snap:        &Snapshot{Schema: SchemaV1, CollectedAt: "2026-12-11T00:00:00Z", Collector: leak},
			wantPrivacy: true,
			wantSubstr:  "collectedAt must be YYYY-MM-DD",
		},
		{
			name:        "collectedAt_bad_calendar_is_input_error",
			snap:        &Snapshot{Schema: SchemaV1, CollectedAt: "2026-02-30", Collector: leak},
			wantPrivacy: false,
			wantSubstr:  "invalid collectedAt date",
		},
		{
			name:        "top_fields_checked_before_os",
			snap:        &Snapshot{Schema: SchemaV1, Model: leak, OS: &OSInfo{Name: leak}},
			wantPrivacy: true,
			wantSubstr:  "in model:",
		},
		{
			name:        "os_checked_before_cpu",
			snap:        &Snapshot{Schema: SchemaV1, OS: &OSInfo{Kernel: leak}, CPUSummary: &CPUInfo{Model: leak}},
			wantPrivacy: true,
			wantSubstr:  "in os.kernel:",
		},
		{
			name: "gpus_checked_before_disk_mount",
			snap: &Snapshot{
				Schema: SchemaV1,
				GPUs:   []GPUInfo{{Name: "ok", Vendor: leak}},
				Disk:   &DiskInfo{Mount: "/home/alice"},
			},
			wantPrivacy: true,
			wantSubstr:  "in gpus[0].vendor:",
		},
		{
			name: "disk_mount_checked_before_disk_fstype_and_displays",
			snap: &Snapshot{
				Schema:   SchemaV1,
				Disk:     &DiskInfo{Mount: "/root", FSType: leak},
				Displays: []DisplayInfo{{Resolution: leak}},
			},
			wantPrivacy: true,
			wantSubstr:  "in disk.mount:",
		},
		{
			name: "displays_checked_before_desktop_packages_battery",
			snap: &Snapshot{
				Schema:   SchemaV1,
				Displays: []DisplayInfo{{Resolution: leak}},
				Desktop:  &DesktopInfo{Session: leak},
				Packages: []PackageCount{{Manager: leak, Count: 1}},
				Battery:  &BatteryInfo{Percent: 50, Status: leak},
			},
			wantPrivacy: true,
			wantSubstr:  "in displays[0].resolution:",
		},
		{
			name: "packages_checked_before_battery",
			snap: &Snapshot{
				Schema:   SchemaV1,
				Packages: []PackageCount{{Manager: leak, Count: 1}},
				Battery:  &BatteryInfo{Percent: 50, Status: leak},
			},
			wantPrivacy: true,
			wantSubstr:  "in packages[0].manager:",
		},
		{
			name: "battery_status_checked_last",
			snap: &Snapshot{
				Schema:  SchemaV1,
				Battery: &BatteryInfo{Percent: 50, Status: leak},
			},
			wantPrivacy: true,
			wantSubstr:  "in battery.status:",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.snap.Validate()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			var pe *PrivacyError
			var ie *InputError
			if tc.wantPrivacy && !errors.As(err, &pe) {
				t.Errorf("expected *PrivacyError, got %T (%v)", err, err)
			}
			if !tc.wantPrivacy && !errors.As(err, &ie) {
				t.Errorf("expected *InputError, got %T (%v)", err, err)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("err = %q, want substring %q", err.Error(), tc.wantSubstr)
			}
		})
	}
}
