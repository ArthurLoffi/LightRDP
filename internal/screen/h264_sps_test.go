package screen

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type bitWriter struct {
	data []byte
	bits int
}

func (w *bitWriter) bit(value uint64) {
	if w.bits%8 == 0 {
		w.data = append(w.data, 0)
	}
	if value&1 == 1 {
		w.data[len(w.data)-1] |= 1 << (7 - uint(w.bits%8))
	}
	w.bits++
}

func (w *bitWriter) write(value uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		w.bit(value >> uint(i))
	}
}

func (w *bitWriter) ue(value uint64) {
	value++
	n := 0
	for v := value; v > 1; v >>= 1 {
		n++
	}
	w.write(0, n)
	w.write(value, n+1)
}

type testSPS struct {
	profile          uint64
	widthMacroblocks uint64
	heightMapUnits   uint64
	frameOnly        bool
	crop             [4]uint64
}

func (s testSPS) bytes() []byte {
	w := &bitWriter{}
	w.write(s.profile, 8)
	w.write(0, 8)
	w.write(31, 8)
	w.ue(0)
	if hasChromaFields(s.profile) {
		w.ue(1)
		w.ue(0)
		w.ue(0)
		w.bit(0)
		w.bit(0)
	}
	w.ue(0)
	w.ue(0)
	w.ue(0)
	w.ue(1)
	w.bit(0)
	w.ue(s.widthMacroblocks - 1)
	w.ue(s.heightMapUnits - 1)
	if s.frameOnly {
		w.bit(1)
	} else {
		w.bit(0)
		w.bit(0)
	}
	w.bit(1)
	if s.crop != [4]uint64{} {
		w.bit(1)
		for _, value := range s.crop {
			w.ue(value)
		}
	} else {
		w.bit(0)
	}
	w.bit(1)
	return append([]byte{0x67}, w.data...)
}

func annexB(units ...[]byte) []byte {
	var out []byte
	for _, unit := range units {
		out = append(out, 0, 0, 0, 1)
		out = append(out, unit...)
	}
	return out
}

func TestParseSPSPictureSize(t *testing.T) {
	cases := []struct {
		name string
		sps  testSPS
		want spsPictureSize
	}{
		{"baseline 1080p", testSPS{profile: 66, widthMacroblocks: 120, heightMapUnits: 68, frameOnly: true, crop: [4]uint64{0, 0, 0, 4}}, spsPictureSize{1920, 1088, 1920, 1080}},
		{"high 720p", testSPS{profile: 100, widthMacroblocks: 80, heightMapUnits: 45, frameOnly: true}, spsPictureSize{1280, 720, 1280, 720}},
		{"interlaced", testSPS{profile: 77, widthMacroblocks: 45, heightMapUnits: 18}, spsPictureSize{720, 576, 720, 576}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseSPSPictureSize(c.sps.bytes())
			if err != nil || got != c.want {
				t.Fatalf("Expected %+v, got: %+v, %v", c.want, got, err)
			}
		})
	}
}

func TestCheckAccessUnitPictureSizeRejectsLargePictures(t *testing.T) {
	cases := map[string]testSPS{
		"8192x4352":            {profile: 66, widthMacroblocks: 512, heightMapUnits: 272, frameOnly: true},
		"coded size too large": {profile: 66, widthMacroblocks: 512, heightMapUnits: 68, frameOnly: true, crop: [4]uint64{0, 2000, 0, 0}},
		"huge":                 {profile: 100, widthMacroblocks: 1 << 20, heightMapUnits: 1 << 20, frameOnly: true},
	}
	for name, sps := range cases {
		t.Run(name, func(t *testing.T) {
			err := checkAccessUnitPictureSize(annexB(sps.bytes(), []byte{0x68, 0xce}))
			if err == nil || err.Error() != "screen viewer unavailable: unsupported picture size" {
				t.Fatalf("Expected 'screen viewer unavailable: unsupported picture size', got: %v", err)
			}
		})
	}
}

func TestCheckAccessUnitPictureSizeAcceptsNormalPictures(t *testing.T) {
	sps := testSPS{profile: 66, widthMacroblocks: 120, heightMapUnits: 68, frameOnly: true, crop: [4]uint64{0, 0, 0, 4}}
	if err := checkAccessUnitPictureSize(annexB(sps.bytes(), []byte{0x68, 0xce}, []byte{0x65, 0x88})); err != nil {
		t.Fatalf("Expected 1080p accepted, got: %v", err)
	}
	if err := checkAccessUnitPictureSize(annexB([]byte{0x41, 0x9a})); err != nil {
		t.Fatalf("Expected access unit without SPS accepted, got: %v", err)
	}
}

func TestCheckAccessUnitPictureSizeReportsMalformedSPS(t *testing.T) {
	valid := testSPS{profile: 66, widthMacroblocks: 120, heightMapUnits: 68, frameOnly: true}.bytes()
	cases := map[string][]byte{
		"too short":      {0x67, 0x42},
		"truncated":      valid[:6],
		"long zero run":  {0x67, 0x42, 0x00, 0x1f, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
		"bad order type": badOrderTypeSPS(),
	}
	for name, sps := range cases {
		t.Run(name, func(t *testing.T) {
			if err := checkAccessUnitPictureSize(annexB(sps)); !errors.Is(err, ErrPictureLost) {
				t.Fatalf("Expected ErrPictureLost, got: %v", err)
			}
		})
	}
}

func badOrderTypeSPS() []byte {
	w := &bitWriter{}
	w.write(66, 8)
	w.write(0, 8)
	w.write(31, 8)
	w.ue(0)
	w.ue(0)
	w.ue(5)
	w.write(0xff, 16)
	return append([]byte{0x67}, w.data...)
}

func TestRemoveEmulationPrevention(t *testing.T) {
	got := removeEmulationPrevention([]byte{1, 0, 0, 3, 1, 0, 0, 3, 0, 0, 3})
	want := []byte{1, 0, 0, 1, 0, 0, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("Expected %v, got: %v", want, got)
	}
}

func TestSplitAnnexB(t *testing.T) {
	accessUnit := []byte{0, 0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 0, 0, 0, 1, 0x65, 4, 5}
	units := splitAnnexB(accessUnit)
	if len(units) != 3 || nalType(units[0]) != nalTypeSPS || nalType(units[1]) != nalTypePPS || nalType(units[2]) != nalTypeIDR {
		t.Fatalf("Expected SPS, PPS and IDR, got: %v", units)
	}
	if !bytes.Equal(units[0], []byte{0x67, 1, 2}) || !bytes.Equal(units[2], []byte{0x65, 4, 5}) {
		t.Fatalf("Expected unit payloads, got: %v", units)
	}
}

func TestParameterSetsCompleteKeyframes(t *testing.T) {
	var sets parameterSets
	first := annexB([]byte{0x67, 1}, []byte{0x68, 2}, []byte{0x65, 3})
	if got := sets.complete(first); !bytes.Equal(got, first) {
		t.Fatalf("Expected first keyframe unchanged, got: %v", got)
	}
	delta := annexB([]byte{0x41, 4})
	if got := sets.complete(delta); !bytes.Equal(got, delta) {
		t.Fatalf("Expected delta frame unchanged, got: %v", got)
	}
	keyframe := annexB([]byte{0x65, 5})
	got := sets.complete(keyframe)
	want := annexB([]byte{0x67, 1}, []byte{0x68, 2}, []byte{0x65, 5})
	if !bytes.Equal(got, want) {
		t.Fatalf("Expected parameter sets before keyframe, got: %v", got)
	}
}

func TestParameterSetsWithoutCacheLeaveKeyframe(t *testing.T) {
	var sets parameterSets
	keyframe := annexB([]byte{0x65, 5})
	if got := sets.complete(keyframe); !bytes.Equal(got, keyframe) {
		t.Fatalf("Expected keyframe unchanged without cached parameter sets, got: %v", got)
	}
	if strings.Contains(string(keyframe), "\x67") {
		t.Fatal("Expected no SPS in keyframe")
	}
}
