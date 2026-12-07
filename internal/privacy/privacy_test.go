package privacy

import "testing"

func TestValidateAndClean(t *testing.T) {
	safe := []string{
		"Ubuntu 26.04 LTS",
		"Intel(R) Core(TM) i5-10500T CPU @ 2.30GHz",
		"Raspberry Pi 5 Model B Rev 1.0",
		"6.12.20-raspi",
		"Windows 11 Pro 24H2 (26200)",
		"10.0.26200",
		"NVIDIA GeForce RTX 4070",
		"Broadcom VideoCore VII",
		"2560x1440 @ 60 Hz",
		"DSM 7.2.2-72806",
	}
	for _, s := range safe {
		if err := ValidateString("safe", s); err != nil {
			t.Errorf("ValidateString(%q) unexpected error: %v", s, err)
		}
		if got := Clean(s); got != s {
			t.Errorf("Clean(%q) = %q, want %q", s, got, s)
		}
	}

	forbidden := []struct {
		name string
		in   string
	}{
		{"ipv4_private", "Host 10.20.30.42 Linux"},
		{"ipv4_public", "203.0.113.10"},
		{"ipv6_linklocal", "fe80::1"},
		{"ipv6_global", "2001:db8::42"},
		{"ipv6_full", "2001:0db8:85a3:0000:0000:8a2e:0370:7334"},
		{"mac_colon", "2c:cf:67:00:00:01"},
		{"mac_dash", "AA-BB-CC-DD-EE-FF"},
		{"uuid", "3f2504e0-4f89-11d3-9a0c-0305e82c3301"},
		{"machine_id_32", "4ba68aa8767bde72e8c798ee82d12752"},
		{"sha256_hash", "sha256:3eb1bd439947eb762998e566ccc2e099c791118b2f40579cc4f7da2b5061b7f9"},
		{"linux_home", "/home/alice/work"},
		{"macos_home", "/Users/bob/Desktop"},
		{"windows_home", `C:\Users\carol\Documents`},
		{"root_home", "/root/.bashrc"},
		{"user_at_host", "alice@workstation"},
		{"email", "alice@example.org"},
		{"serial_kv", "Board Serial: S5GXNF0R123456X"},
		{"ssid_kv", "SSID: HomeWiFi5G"},
		{"ansi", "Ubuntu \x1b[31m26.04\x1b[0m"},
		{"ctrl", "CPU\x01Name"},
	}
	for _, tc := range forbidden {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateString(tc.name, tc.in); err == nil {
				t.Errorf("ValidateString(%q) = nil, want error", tc.in)
			}
			cleaned := Clean(tc.in)
			if err := ValidateString(tc.name, cleaned); err != nil {
				t.Errorf("Clean(%q) = %q failed ValidateString: %v", tc.in, cleaned, err)
			}
		})
	}
}

func TestValidateMount(t *testing.T) {
	for _, ok := range []string{"/", "/volume1", `C:\`, ""} {
		if err := ValidateMount(ok); err != nil {
			t.Errorf("ValidateMount(%q) unexpected error: %v", ok, err)
		}
	}
	for _, bad := range []string{"/home", "/home/alice", "/Users/bob", `C:\Users\carol`, "/root"} {
		if err := ValidateMount(bad); err == nil {
			t.Errorf("ValidateMount(%q) = nil, want error", bad)
		}
	}
}

func FuzzClean(f *testing.F) {
	seeds := []string{
		"Ubuntu 26.04 LTS",
		"198.51.100.1",
		"fe80::1",
		"2001:db8:85a3::8a2e:370:7334",
		"aa:bb:cc:dd:ee:ff",
		"3f2504e0-4f89-11d3-9a0c-0305e82c3301",
		"sha256:3eb1bd439947eb762998e566ccc2e099c791118b2f40579cc4f7da2b5061b7f9",
		"/home/alice/bin",
		"/Users/bob",
		`C:\Users\carol\app`,
		"alice@mybox",
		"Serial: 12345678",
		"SSID: CorpNet",
		"\x1b[31mEvil\x00\x01\x7f\ttext",
		"Intel(R) Core(TM) i7-13700K @ 3.40GHz",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := Clean(in)
		if err := ValidateString("fuzz", out); err != nil {
			t.Fatalf("Clean(%q) produced unsafe %q: %v", in, out, err)
		}
	})
}
