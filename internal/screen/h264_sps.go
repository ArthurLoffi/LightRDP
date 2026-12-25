package screen

import "errors"

const (
	nalTypeIDR = 5
	nalTypeSPS = 7
	nalTypePPS = 8

	maxPictureOrderCycle = 255
)

var errMalformedSPS = errors.New("malformed sequence parameter set")

func splitAnnexB(accessUnit []byte) [][]byte {
	var units [][]byte
	start := -1
	for i := 0; i+2 < len(accessUnit); i++ {
		if accessUnit[i] != 0 || accessUnit[i+1] != 0 || accessUnit[i+2] != 1 {
			continue
		}
		if start >= 0 {
			units = append(units, trimTrailingZeros(accessUnit[start:i]))
		}
		start = i + 3
		i += 2
	}
	if start >= 0 && start < len(accessUnit) {
		units = append(units, accessUnit[start:])
	}
	return units
}

func trimTrailingZeros(unit []byte) []byte {
	for len(unit) > 0 && unit[len(unit)-1] == 0 {
		unit = unit[:len(unit)-1]
	}
	return unit
}

func nalType(unit []byte) byte {
	if len(unit) == 0 {
		return 0
	}
	return unit[0] & 0x1f
}

func checkAccessUnitPictureSize(accessUnit []byte) error {
	for _, unit := range splitAnnexB(accessUnit) {
		if nalType(unit) != nalTypeSPS {
			continue
		}
		size, err := parseSPSPictureSize(unit)
		if err != nil {
			return ErrPictureLost
		}
		if checkFrameSize(size.codedWidth, size.codedHeight) != nil || checkFrameSize(size.width, size.height) != nil {
			return viewerUnavailable("unsupported picture size")
		}
	}
	return nil
}

type spsPictureSize struct {
	codedWidth  int
	codedHeight int
	width       int
	height      int
}

type bitReader struct {
	data []byte
	pos  int
}

func (r *bitReader) bit() (uint64, error) {
	if r.pos >= len(r.data)*8 {
		return 0, errMalformedSPS
	}
	value := uint64(r.data[r.pos/8]>>(7-uint(r.pos%8))) & 1
	r.pos++
	return value, nil
}

func (r *bitReader) bits(n int) (uint64, error) {
	var value uint64
	for range n {
		b, err := r.bit()
		if err != nil {
			return 0, err
		}
		value = value<<1 | b
	}
	return value, nil
}

func (r *bitReader) ue() (uint64, error) {
	zeros := 0
	for {
		b, err := r.bit()
		if err != nil {
			return 0, err
		}
		if b == 1 {
			break
		}
		zeros++
		if zeros > 31 {
			return 0, errMalformedSPS
		}
	}
	suffix, err := r.bits(zeros)
	if err != nil {
		return 0, err
	}
	return (1<<uint(zeros) - 1) + suffix, nil
}

func (r *bitReader) se() (int64, error) {
	value, err := r.ue()
	if err != nil {
		return 0, err
	}
	if value%2 == 1 {
		return int64(value+1) / 2, nil
	}
	return -int64(value / 2), nil
}

func removeEmulationPrevention(unit []byte) []byte {
	out := make([]byte, 0, len(unit))
	zeros := 0
	for _, b := range unit {
		if zeros >= 2 && b == 3 {
			zeros = 0
			continue
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

func hasChromaFields(profile uint64) bool {
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		return true
	}
	return false
}

func skipScalingList(r *bitReader, size int) error {
	last, next := int64(8), int64(8)
	for range size {
		if next != 0 {
			delta, err := r.se()
			if err != nil {
				return err
			}
			if delta < -128 || delta > 127 {
				return errMalformedSPS
			}
			next = (last + delta + 256) % 256
		}
		if next != 0 {
			last = next
		}
	}
	return nil
}

func parseSPSPictureSize(unit []byte) (spsPictureSize, error) {
	if len(unit) < 4 {
		return spsPictureSize{}, errMalformedSPS
	}
	r := &bitReader{data: removeEmulationPrevention(unit[1:])}
	profile, err := r.bits(8)
	if err != nil {
		return spsPictureSize{}, err
	}
	if _, err := r.bits(16); err != nil {
		return spsPictureSize{}, err
	}
	if _, err := r.ue(); err != nil {
		return spsPictureSize{}, err
	}

	chromaFormat := uint64(1)
	if hasChromaFields(profile) {
		if chromaFormat, err = r.ue(); err != nil {
			return spsPictureSize{}, err
		}
		if chromaFormat > 3 {
			return spsPictureSize{}, errMalformedSPS
		}
		if chromaFormat == 3 {
			if _, err := r.bit(); err != nil {
				return spsPictureSize{}, err
			}
		}
		if _, err := r.ue(); err != nil {
			return spsPictureSize{}, err
		}
		if _, err := r.ue(); err != nil {
			return spsPictureSize{}, err
		}
		if _, err := r.bit(); err != nil {
			return spsPictureSize{}, err
		}
		scalingPresent, err := r.bit()
		if err != nil {
			return spsPictureSize{}, err
		}
		if scalingPresent == 1 {
			lists := 8
			if chromaFormat == 3 {
				lists = 12
			}
			for i := range lists {
				present, err := r.bit()
				if err != nil {
					return spsPictureSize{}, err
				}
				if present == 0 {
					continue
				}
				size := 16
				if i >= 6 {
					size = 64
				}
				if err := skipScalingList(r, size); err != nil {
					return spsPictureSize{}, err
				}
			}
		}
	}

	if _, err := r.ue(); err != nil {
		return spsPictureSize{}, err
	}
	orderType, err := r.ue()
	if err != nil {
		return spsPictureSize{}, err
	}
	switch orderType {
	case 0:
		if _, err := r.ue(); err != nil {
			return spsPictureSize{}, err
		}
	case 1:
		if _, err := r.bit(); err != nil {
			return spsPictureSize{}, err
		}
		if _, err := r.se(); err != nil {
			return spsPictureSize{}, err
		}
		if _, err := r.se(); err != nil {
			return spsPictureSize{}, err
		}
		cycle, err := r.ue()
		if err != nil {
			return spsPictureSize{}, err
		}
		if cycle > maxPictureOrderCycle {
			return spsPictureSize{}, errMalformedSPS
		}
		for range cycle {
			if _, err := r.se(); err != nil {
				return spsPictureSize{}, err
			}
		}
	case 2:
	default:
		return spsPictureSize{}, errMalformedSPS
	}

	if _, err := r.ue(); err != nil {
		return spsPictureSize{}, err
	}
	if _, err := r.bit(); err != nil {
		return spsPictureSize{}, err
	}
	widthInMacroblocks, err := r.ue()
	if err != nil {
		return spsPictureSize{}, err
	}
	heightInMapUnits, err := r.ue()
	if err != nil {
		return spsPictureSize{}, err
	}
	frameMacroblocksOnly, err := r.bit()
	if err != nil {
		return spsPictureSize{}, err
	}
	if frameMacroblocksOnly == 0 {
		if _, err := r.bit(); err != nil {
			return spsPictureSize{}, err
		}
	}
	if _, err := r.bit(); err != nil {
		return spsPictureSize{}, err
	}

	fieldFactor := int64(2 - frameMacroblocksOnly)
	codedWidth := (int64(widthInMacroblocks) + 1) * 16
	codedHeight := fieldFactor * (int64(heightInMapUnits) + 1) * 16

	var cropLeft, cropRight, cropTop, cropBottom uint64
	cropping, err := r.bit()
	if err != nil {
		return spsPictureSize{}, err
	}
	if cropping == 1 {
		for _, value := range []*uint64{&cropLeft, &cropRight, &cropTop, &cropBottom} {
			if *value, err = r.ue(); err != nil {
				return spsPictureSize{}, err
			}
		}
	}

	cropUnitX, cropUnitY := int64(1), fieldFactor
	switch chromaFormat {
	case 1:
		cropUnitX, cropUnitY = 2, 2*fieldFactor
	case 2:
		cropUnitX = 2
	}
	width := codedWidth - cropUnitX*int64(cropLeft+cropRight)
	height := codedHeight - cropUnitY*int64(cropTop+cropBottom)

	return spsPictureSize{
		codedWidth:  clampSize(codedWidth),
		codedHeight: clampSize(codedHeight),
		width:       clampSize(width),
		height:      clampSize(height),
	}, nil
}

func clampSize(value int64) int {
	const limit = 1 << 30
	if value < 0 {
		return -1
	}
	if value > limit {
		return limit
	}
	return int(value)
}

type parameterSets struct {
	sps []byte
	pps []byte
}

func (p *parameterSets) complete(accessUnit []byte) []byte {
	hasSPS, hasIDR := false, false
	for _, unit := range splitAnnexB(accessUnit) {
		switch nalType(unit) {
		case nalTypeSPS:
			p.sps = append([]byte(nil), unit...)
			hasSPS = true
		case nalTypePPS:
			p.pps = append([]byte(nil), unit...)
		case nalTypeIDR:
			hasIDR = true
		}
	}
	if !hasIDR || hasSPS || p.sps == nil || p.pps == nil {
		return accessUnit
	}
	startCode := []byte{0, 0, 0, 1}
	completed := make([]byte, 0, len(accessUnit)+len(p.sps)+len(p.pps)+8)
	completed = append(completed, startCode...)
	completed = append(completed, p.sps...)
	completed = append(completed, startCode...)
	completed = append(completed, p.pps...)
	return append(completed, accessUnit...)
}
