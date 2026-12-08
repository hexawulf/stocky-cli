package collect

import (
	"encoding/binary"
	"encoding/hex"
	"testing"
	"unsafe"
)

// Real 220-byte DEVMODEW buffer captured from a Windows 11 machine via
// EnumDisplaySettingsW(NULL, ENUM_CURRENT_SETTINGS, buf) with a 3840x2160 @ 160 Hz display.
const realWindows11DevModeHex = "" +
	"4300440044000000000000000000000000000000000000000000000000000000" +
	"0000000000000000000000000000000000000000000000000000000000000000" +
	"01040104bc000000a0007c200000000000000000000000000000000000000000" +
	"0000000000000000000000000000000000000000000000000000000000000000" +
	"0000000000000000000000000000000000000000000000000000000000000000" +
	"000000000000900020000000000f00007008000000000000a000000000000000" +
	"00000000000000000000000000000000000000000000000000000000"

func mustDecodeRealDevMode(t *testing.T) []byte {
	t.Helper()
	raw, err := hex.DecodeString(realWindows11DevModeHex)
	if err != nil {
		t.Fatalf("decode hex: %v", err)
	}
	if len(raw) != 220 {
		t.Fatalf("real sample len = %d, want 220", len(raw))
	}
	return raw
}

func TestDevModeWSize(t *testing.T) {
	if devModeWSize != 220 {
		t.Errorf("devModeWSize = %d, want 220", devModeWSize)
	}
	var buf [devModeWSize]byte
	if got := unsafe.Sizeof(buf); got != 220 {
		t.Errorf("buffer sizeof = %d, want 220", got)
	}
	if dmSizeOffset != 68 {
		t.Errorf("dmSizeOffset = %d, want 68", dmSizeOffset)
	}
}

func TestDecodeDevModeWRealSample(t *testing.T) {
	raw := mustDecodeRealDevMode(t)

	// Regression proof: the v1.2.0 struct was 8 bytes short in the display union,
	// so it read PelsWidth@164, PelsHeight@168, DisplayFreq@176 -> 9437184x32 @ 2160 Hz.
	oldW := binary.LittleEndian.Uint32(raw[164:168])
	oldH := binary.LittleEndian.Uint32(raw[168:172])
	oldHz := binary.LittleEndian.Uint32(raw[176:180])
	if oldW != 9437184 || oldH != 32 || oldHz != 2160 {
		t.Fatalf("v1.2.0 offset regression check: got %dx%d @ %d Hz, want 9437184x32 @ 2160 Hz", oldW, oldH, oldHz)
	}

	got, ok := decodeDevModeW(raw)
	if !ok {
		t.Fatal("decodeDevModeW(real sample) returned ok=false, want true")
	}
	if got.Resolution != "3840x2160" || got.RefreshHz != 160 {
		t.Errorf("decodeDevModeW(real sample) = %s @ %d Hz, want 3840x2160 @ 160 Hz", got.Resolution, got.RefreshHz)
	}
}

func makeSyntheticDevMode(fields, w, h, hz uint32) []byte {
	buf := make([]byte, 220)
	binary.LittleEndian.PutUint16(buf[68:70], 220)
	binary.LittleEndian.PutUint32(buf[72:76], fields)
	binary.LittleEndian.PutUint32(buf[172:176], w)
	binary.LittleEndian.PutUint32(buf[176:180], h)
	binary.LittleEndian.PutUint32(buf[184:188], hz)
	return buf
}

func TestDecodeDevModeWFieldsAndBounds(t *testing.T) {
	const (
		fWidth  uint32 = 0x00080000
		fHeight uint32 = 0x00100000
		fFreq   uint32 = 0x00400000
		fAll           = fWidth | fHeight | fFreq
	)

	cases := []struct {
		name    string
		buf     []byte
		wantOK  bool
		wantRes string
		wantHz  int
	}{
		{
			name:   "short buffer rejected",
			buf:    make([]byte, 219),
			wantOK: false,
		},
		{
			name:   "missing DM_PELSWIDTH",
			buf:    makeSyntheticDevMode(fHeight|fFreq, 1920, 1080, 60),
			wantOK: false,
		},
		{
			name:   "missing DM_PELSHEIGHT",
			buf:    makeSyntheticDevMode(fWidth|fFreq, 1920, 1080, 60),
			wantOK: false,
		},
		{
			name:    "missing DM_DISPLAYFREQUENCY omits refresh",
			buf:     makeSyntheticDevMode(fWidth|fHeight, 2560, 1440, 144),
			wantOK:  true,
			wantRes: "2560x1440",
			wantHz:  0,
		},
		{
			name:    "refresh 0 hardware default omits refresh",
			buf:     makeSyntheticDevMode(fAll, 1920, 1080, 0),
			wantOK:  true,
			wantRes: "1920x1080",
			wantHz:  0,
		},
		{
			name:    "refresh 1 hardware default omits refresh",
			buf:     makeSyntheticDevMode(fAll, 1920, 1080, 1),
			wantOK:  true,
			wantRes: "1920x1080",
			wantHz:  0,
		},
		{
			name:    "refresh lower bound 2 accepted",
			buf:     makeSyntheticDevMode(fAll, 1920, 1080, 2),
			wantOK:  true,
			wantRes: "1920x1080",
			wantHz:  2,
		},
		{
			name:    "refresh upper bound 1000 accepted",
			buf:     makeSyntheticDevMode(fAll, 1920, 1080, 1000),
			wantOK:  true,
			wantRes: "1920x1080",
			wantHz:  1000,
		},
		{
			name:    "refresh 1001 out of bounds omits refresh",
			buf:     makeSyntheticDevMode(fAll, 1920, 1080, 1001),
			wantOK:  true,
			wantRes: "1920x1080",
			wantHz:  0,
		},
		{
			name:   "width 0 rejected",
			buf:    makeSyntheticDevMode(fAll, 0, 1080, 60),
			wantOK: false,
		},
		{
			name:   "width 16385 rejected",
			buf:    makeSyntheticDevMode(fAll, 16385, 1080, 60),
			wantOK: false,
		},
		{
			name:   "height 16385 rejected",
			buf:    makeSyntheticDevMode(fAll, 1920, 16385, 60),
			wantOK: false,
		},
		{
			name:    "max dimension 16384x16384 accepted",
			buf:     makeSyntheticDevMode(fAll, 16384, 16384, 60),
			wantOK:  true,
			wantRes: "16384x16384",
			wantHz:  60,
		},
		{
			name:    "min dimension 1x1 accepted",
			buf:     makeSyntheticDevMode(fAll, 1, 1, 60),
			wantOK:  true,
			wantRes: "1x1",
			wantHz:  60,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeDevModeW(tc.buf)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.wantOK, got)
			}
			if !tc.wantOK {
				return
			}
			if got.Resolution != tc.wantRes || got.RefreshHz != tc.wantHz {
				t.Errorf("got %s @ %d Hz, want %s @ %d Hz", got.Resolution, got.RefreshHz, tc.wantRes, tc.wantHz)
			}
		})
	}
}
