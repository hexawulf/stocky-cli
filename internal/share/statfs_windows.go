//go:build windows

package share

import "errors"

func defaultFreeBytes(_ string) (uint64, error) {
	return 0, errors.New("statfs not supported on windows; inject FreeBytesFn or run stocky-share on Unix")
}
