package collect

import (
	"encoding/binary"
	"fmt"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// v1.2.0 DEVMODEW layout (missing 8-byte POINTL dmPosition in the display union).
const (
	devModeWSize        = 212
	dmSizeOffset        = 68
	dmPelsWidthOffset   = 164
	dmPelsHeightOffset  = 168
	dmDisplayFreqOffset = 176
)

func decodeDevModeW(buf []byte) (snapshot.DisplayInfo, bool) {
	if len(buf) < devModeWSize {
		return snapshot.DisplayInfo{}, false
	}
	w := binary.LittleEndian.Uint32(buf[dmPelsWidthOffset : dmPelsWidthOffset+4])
	h := binary.LittleEndian.Uint32(buf[dmPelsHeightOffset : dmPelsHeightOffset+4])
	if w == 0 || h == 0 {
		return snapshot.DisplayInfo{}, false
	}
	hz := binary.LittleEndian.Uint32(buf[dmDisplayFreqOffset : dmDisplayFreqOffset+4])
	return snapshot.DisplayInfo{
		Resolution: fmt.Sprintf("%dx%d", w, h),
		RefreshHz:  int(hz),
	}, true
}
