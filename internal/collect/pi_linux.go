//go:build linux

package collect

import "strings"

type piProfile struct {
	soc string
	gpu string
}

func detectPiProfile(model string) (piProfile, bool) {
	low := strings.ToLower(model)
	if !strings.Contains(low, "raspberry pi") {
		return piProfile{}, false
	}
	switch {
	case strings.Contains(low, "pi 5"), strings.Contains(low, "compute module 5"), strings.Contains(low, "pi 500"):
		return piProfile{soc: "BCM2712", gpu: "Broadcom VideoCore VII"}, true
	case strings.Contains(low, "pi 4"), strings.Contains(low, "compute module 4"), strings.Contains(low, "pi 400"):
		return piProfile{soc: "BCM2711", gpu: "Broadcom VideoCore VI"}, true
	case strings.Contains(low, "zero 2"):
		return piProfile{soc: "RP3A0", gpu: "Broadcom VideoCore IV"}, true
	case strings.Contains(low, "pi 3"), strings.Contains(low, "compute module 3"):
		return piProfile{soc: "BCM2837", gpu: "Broadcom VideoCore IV"}, true
	case strings.Contains(low, "pi 2"):
		return piProfile{soc: "BCM2836", gpu: "Broadcom VideoCore IV"}, true
	default:
		return piProfile{soc: "BCM2835", gpu: "Broadcom VideoCore IV"}, true
	}
}
