//go:build linux

package collect

import (
	"io/fs"
	"strings"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

type synoInfo struct {
	model   string
	version string
	build   string
}

func detectSynology(fsys fs.FS) (synoInfo, bool) {
	verRaw := readFSTrimmed(fsys, "etc.defaults/VERSION")
	confRaw := readFSTrimmed(fsys, "etc.defaults/synoinfo.conf")
	if confRaw == "" {
		confRaw = readFSTrimmed(fsys, "etc/synoinfo.conf")
	}
	if verRaw == "" && confRaw == "" {
		return synoInfo{}, false
	}

	var info synoInfo
	for _, line := range strings.Split(verRaw, "\n") {
		k, v, ok := parseKV(line)
		if !ok {
			continue
		}
		switch k {
		case "productversion":
			info.version = v
		case "buildnumber":
			info.build = v
		}
	}
	for _, line := range strings.Split(confRaw, "\n") {
		k, v, ok := parseKV(line)
		if !ok {
			continue
		}
		switch k {
		case "upnpmodelname":
			if v != "" {
				info.model = v
			}
		case "unique":
			if info.model == "" && strings.HasPrefix(v, "synology_") {
				parts := strings.Split(v, "_")
				if len(parts) >= 3 {
					info.model = "Synology DS" + parts[len(parts)-1]
				}
			}
		}
	}
	if info.model != "" && !strings.HasPrefix(strings.ToLower(info.model), "synology") {
		info.model = "Synology " + info.model
	}
	return info, true
}

func (s synoInfo) toOS(kernel string) *snapshot.OSInfo {
	ver := s.version
	if s.build != "" {
		if ver != "" {
			ver = ver + "-" + s.build
		} else {
			ver = s.build
		}
	}
	pretty := "Synology DSM"
	if ver != "" {
		pretty = "DSM " + ver
	}
	return &snapshot.OSInfo{
		Name:    "Synology DSM",
		Version: ver,
		ID:      "dsm",
		Pretty:  pretty,
		Kernel:  kernel,
	}
}
