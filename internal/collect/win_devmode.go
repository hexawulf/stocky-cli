package collect

import (
	"encoding/binary"
	"fmt"

	"github.com/hexawulf/stocky-cli/internal/snapshot"
)

// Win32 DEVMODEW layout constants (wingdi.h, sizeof(DEVMODEW) == 220):
//
//	  0..63  dmDeviceName       [32]uint16
//	 64..67  dmSpecVersion      uint16, dmDriverVersion uint16
//	 68..71  dmSize             uint16, dmDriverExtra uint16
//	 72..75  dmFields           uint32
//	 76..91  display union      POINTL dmPosition (8B) + dmDisplayOrientation (4B) + dmDisplayFixedOutput (4B)
//	 92..101 dmColor..dmCollate 5x int16
//	102..165 dmFormName         [32]uint16
//	166..167 dmLogPixels        uint16
//	168..171 dmBitsPerPel       uint32
//	172..175 dmPelsWidth        uint32
//	176..179 dmPelsHeight       uint32
//	180..183 dmDisplayFlags     uint32
//	184..187 dmDisplayFrequency uint32
//	188..219 ICM/Media/Dither/Reserved/Panning (8x uint32)
const (
	devModeWSize        = 220
	dmSizeOffset        = 68
	dmFieldsOffset      = 72
	dmPelsWidthOffset   = 172
	dmPelsHeightOffset  = 176
	dmDisplayFreqOffset = 184

	dmFieldsPelsWidth   uint32 = 0x00080000
	dmFieldsPelsHeight  uint32 = 0x00100000
	dmFieldsDisplayFreq uint32 = 0x00400000

	minDisplayDim       = 1
	maxDisplayDim       = 16384
	minDisplayRefreshHz = 2
	maxDisplayRefreshHz = 1000
)

// decodeDevModeW decodes resolution and refresh rate from a 220-byte Win32
// DEVMODEW buffer returned by EnumDisplaySettingsW.
func decodeDevModeW(buf []byte) (snapshot.DisplayInfo, bool) {
	if len(buf) < devModeWSize {
		return snapshot.DisplayInfo{}, false
	}
	fields := binary.LittleEndian.Uint32(buf[dmFieldsOffset : dmFieldsOffset+4])
	if fields&dmFieldsPelsWidth == 0 || fields&dmFieldsPelsHeight == 0 {
		return snapshot.DisplayInfo{}, false
	}
	w := binary.LittleEndian.Uint32(buf[dmPelsWidthOffset : dmPelsWidthOffset+4])
	h := binary.LittleEndian.Uint32(buf[dmPelsHeightOffset : dmPelsHeightOffset+4])
	if w < minDisplayDim || w > maxDisplayDim || h < minDisplayDim || h > maxDisplayDim {
		return snapshot.DisplayInfo{}, false
	}
	hz := 0
	if fields&dmFieldsDisplayFreq != 0 {
		f := binary.LittleEndian.Uint32(buf[dmDisplayFreqOffset : dmDisplayFreqOffset+4])
		if f >= minDisplayRefreshHz && f <= maxDisplayRefreshHz {
			hz = int(f)
		}
	}
	return snapshot.DisplayInfo{
		Resolution: fmt.Sprintf("%dx%d", w, h),
		RefreshHz:  hz,
	}, true
}
