package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
)

// Pure-Go QR Code encoder (Byte mode, ECC Level L, Versions 1..15, up to 520 bytes).
// Zero external dependencies; designed for WireGuard .conf payloads (~200-300 bytes).

type qrVersionSpec struct {
	version       int
	size          int
	totalCodewords int
	dataCodewords int
	ecPerBlock    int
	blocksG1      int
	dataPerG1     int
	blocksG2      int
	dataPerG2     int
	alignCenters  []int
}

// ECC Level L capacity table for Versions 1..15 (ISO/IEC 18004).
var qrVersionsL = []qrVersionSpec{
	{1, 21, 26, 19, 7, 1, 19, 0, 0, nil},
	{2, 25, 44, 34, 10, 1, 34, 0, 0, []int{6, 18}},
	{3, 29, 70, 55, 15, 1, 55, 0, 0, []int{6, 22}},
	{4, 33, 100, 80, 20, 1, 80, 0, 0, []int{6, 26}},
	{5, 37, 134, 108, 26, 1, 108, 0, 0, []int{6, 30}},
	{6, 41, 172, 136, 18, 2, 68, 0, 0, []int{6, 34}},
	{7, 45, 196, 156, 20, 2, 78, 0, 0, []int{6, 22, 38}},
	{8, 49, 242, 194, 24, 2, 97, 0, 0, []int{6, 24, 42}},
	{9, 53, 292, 232, 30, 2, 116, 0, 0, []int{6, 26, 46}},
	{10, 57, 346, 274, 18, 2, 68, 2, 69, []int{6, 28, 50}},
	{11, 61, 404, 324, 20, 4, 81, 0, 0, []int{6, 30, 54}},
	{12, 65, 466, 370, 24, 2, 92, 2, 93, []int{6, 32, 58}},
	{13, 69, 532, 428, 26, 4, 107, 0, 0, []int{6, 34, 62}},
	{14, 73, 581, 461, 30, 3, 115, 1, 116, []int{6, 26, 46, 66}},
	{15, 77, 655, 523, 22, 5, 87, 1, 88, []int{6, 26, 48, 70}},
}

var gfExp [512]byte
var gfLog [256]byte

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

func rsGeneratorPoly(degree int) []byte {
	poly := []byte{1}
	for i := 0; i < degree; i++ {
		next := make([]byte, len(poly)+1)
		root := gfExp[i]
		for j, c := range poly {
			next[j] ^= c
			next[j+1] ^= gfMul(c, root)
		}
		poly = next
	}
	return poly
}

func rsComputeEC(data []byte, ecLen int) []byte {
	gen := rsGeneratorPoly(ecLen)
	buf := make([]byte, len(data)+ecLen)
	copy(buf, data)
	for i := 0; i < len(data); i++ {
		coef := buf[i]
		if coef != 0 {
			for j := 0; j < len(gen); j++ {
				buf[i+j] ^= gfMul(gen[j], coef)
			}
		}
	}
	return buf[len(data):]
}

func encodeQRCodePNG(text string, scale int) ([]byte, error) {
	if scale <= 0 {
		scale = 8
	}
	raw := []byte(text)
	if len(raw) == 0 {
		return nil, errors.New("empty QR payload")
	}

	var spec qrVersionSpec
	found := false
	for _, v := range qrVersionsL {
		ccBits := 8
		if v.version >= 10 {
			ccBits = 16
		}
		headerBits := 4 + ccBits
		maxDataBytes := (v.dataCodewords*8 - headerBits) / 8
		if len(raw) <= maxDataBytes {
			spec = v
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("QR payload too large (>520 bytes)")
	}

	// Build bit stream: Mode 0100 (Byte), char count, payload, terminator, pad bytes
	bits := make([]byte, 0, spec.dataCodewords*8)
	appendBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}
	appendBits(0b0100, 4)
	if spec.version >= 10 {
		appendBits(len(raw), 16)
	} else {
		appendBits(len(raw), 8)
	}
	for _, b := range raw {
		appendBits(int(b), 8)
	}
	maxBits := spec.dataCodewords * 8
	term := maxBits - len(bits)
	if term > 4 {
		term = 4
	}
	appendBits(0, term)
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	padBytes := []byte{0xEC, 0x11}
	for idx := 0; len(bits) < maxBits; idx++ {
		appendBits(int(padBytes[idx%2]), 8)
	}

	dataCW := make([]byte, spec.dataCodewords)
	for i := 0; i < spec.dataCodewords; i++ {
		var b byte
		for j := 0; j < 8; j++ {
			b = (b << 1) | bits[i*8+j]
		}
		dataCW[i] = b
	}

	// Split into RS blocks & interleave
	type block struct {
		data []byte
		ec   []byte
	}
	var blocks []block
	off := 0
	for i := 0; i < spec.blocksG1; i++ {
		d := dataCW[off : off+spec.dataPerG1]
		off += spec.dataPerG1
		blocks = append(blocks, block{data: d, ec: rsComputeEC(d, spec.ecPerBlock)})
	}
	for i := 0; i < spec.blocksG2; i++ {
		d := dataCW[off : off+spec.dataPerG2]
		off += spec.dataPerG2
		blocks = append(blocks, block{data: d, ec: rsComputeEC(d, spec.ecPerBlock)})
	}

	finalCW := make([]byte, 0, spec.totalCodewords)
	maxDataLen := spec.dataPerG1
	if spec.dataPerG2 > maxDataLen {
		maxDataLen = spec.dataPerG2
	}
	for i := 0; i < maxDataLen; i++ {
		for _, blk := range blocks {
			if i < len(blk.data) {
				finalCW = append(finalCW, blk.data[i])
			}
		}
	}
	for i := 0; i < spec.ecPerBlock; i++ {
		for _, blk := range blocks {
			finalCW = append(finalCW, blk.ec[i])
		}
	}

	// Matrix setup
	n := spec.size
	modules := make([][]int8, n) // -1 unset, 0 light, 1 dark
	reserved := make([][]bool, n)
	for i := 0; i < n; i++ {
		modules[i] = make([]int8, n)
		reserved[i] = make([]bool, n)
		for j := 0; j < n; j++ {
			modules[i][j] = -1
		}
	}

	setFunc := func(r, c int, dark bool) {
		if r < 0 || r >= n || c < 0 || c >= n {
			return
		}
		if dark {
			modules[r][c] = 1
		} else {
			modules[r][c] = 0
		}
		reserved[r][c] = true
	}

	drawFinder := func(r0, c0 int) {
		for dr := -1; dr <= 7; dr++ {
			for dc := -1; dc <= 7; dc++ {
				r, c := r0+dr, c0+dc
				if r < 0 || r >= n || c < 0 || c >= n {
					continue
				}
				dark := false
				if dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6 {
					if dr == 0 || dr == 6 || dc == 0 || dc == 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4) {
						dark = true
					}
				}
				setFunc(r, c, dark)
			}
		}
	}

	drawFinder(0, 0)
	drawFinder(0, n-7)
	drawFinder(n-7, 0)

	// Timing patterns
	for i := 8; i < n-8; i++ {
		dark := i%2 == 0
		if !reserved[6][i] {
			setFunc(6, i, dark)
		}
		if !reserved[i][6] {
			setFunc(i, 6, dark)
		}
	}

	// Alignment patterns (skip only the 3 corners overlapping finder patterns)
	for _, r0 := range spec.alignCenters {
		for _, c0 := range spec.alignCenters {
			if (r0 <= 7 && c0 <= 7) || (r0 <= 7 && c0 >= n-8) || (r0 >= n-8 && c0 <= 7) {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					dark := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
					setFunc(r0+dr, c0+dc, dark)
				}
			}
		}
	}

	// Dark module
	setFunc(4*spec.version+9, 8, true)

	// Reserve format info
	for i := 0; i < 9; i++ {
		if i != 6 {
			reserved[8][i] = true
			reserved[i][8] = true
		}
	}
	for i := 0; i < 8; i++ {
		reserved[8][n-1-i] = true
		reserved[n-1-i][8] = true
	}

	// Reserve version info for v >= 7
	if spec.version >= 7 {
		vBits := qrVersionBCH(spec.version)
		for i := 0; i < 18; i++ {
			dark := ((vBits >> i) & 1) == 1
			r := i / 3
			c := n - 11 + (i % 3)
			setFunc(r, c, dark)
			setFunc(c, r, dark)
		}
	}

	// Place data bits in zigzag
	bitIdx := 0
	totalBits := len(finalCW) * 8
	nextBit := func() int8 {
		if bitIdx >= totalBits {
			return 0
		}
		b := finalCW[bitIdx/8]
		v := (b >> (7 - (bitIdx % 8))) & 1
		bitIdx++
		return int8(v)
	}

	up := true
	for col := n - 1; col > 0; col -= 2 {
		if col == 6 {
			col--
		}
		for i := 0; i < n; i++ {
			r := i
			if up {
				r = n - 1 - i
			}
			for dc := 0; dc < 2; dc++ {
				c := col - dc
				if !reserved[r][c] {
					modules[r][c] = nextBit()
				}
			}
		}
		up = !up
	}

	// Choose best mask (0..7)
	bestMask := 0
	bestScore := 1 << 30
	var bestGrid [][]int8

	for mask := 0; mask < 8; mask++ {
		grid := make([][]int8, n)
		for r := 0; r < n; r++ {
			grid[r] = make([]int8, n)
			copy(grid[r], modules[r])
			for c := 0; c < n; c++ {
				if !reserved[r][c] && qrMaskCond(mask, r, c) {
					grid[r][c] ^= 1
				}
			}
		}
		applyQRFormat(grid, reserved, n, mask)
		score := qrPenalty(grid, n)
		if score < bestScore {
			bestScore = score
			bestMask = mask
			bestGrid = grid
		}
	}
	_ = bestMask

	// Render PNG with 4-module quiet zone
	quiet := 4
	imgSize := (n + quiet*2) * scale
	img := image.NewGray(image.Rect(0, 0, imgSize, imgSize))
	for y := 0; y < imgSize; y++ {
		for x := 0; x < imgSize; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if bestGrid[r][c] == 1 {
				x0 := (c + quiet) * scale
				y0 := (r + quiet) * scale
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						img.SetGray(x0+dx, y0+dy, color.Gray{Y: 0})
					}
				}
			}
		}
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func qrMaskCond(mask, r, c int) bool {
	switch mask {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return ((r/2)+(c/3))%2 == 0
	case 5:
		return (r*c)%2+(r*c)%3 == 0
	case 6:
		return ((r*c)%2+(r*c)%3)%2 == 0
	case 7:
		return ((r+c)%2+(r*c)%3)%2 == 0
	default:
		return false
	}
}

func applyQRFormat(grid [][]int8, reserved [][]bool, n, mask int) {
	// ECC Level L = 01
	data := (0b01 << 3) | mask
	rem := data << 10
	gen := 0b10100110111
	for i := 14; i >= 10; i-- {
		if (rem & (1 << i)) != 0 {
			rem ^= gen << (i - 10)
		}
	}
	fmtBits := ((data << 10) | rem) ^ 0b101010000010010

	for i := 0; i < 15; i++ {
		msbBit := int8((fmtBits >> (14 - i)) & 1)
		// Copy 1 (top-left): bit 14 (MSB) at (8,0) .. bit 0 (LSB) at (0,8)
		if i < 6 {
			grid[8][i] = msbBit
		} else if i == 6 {
			grid[8][7] = msbBit
		} else if i == 7 {
			grid[8][8] = msbBit
		} else if i == 8 {
			grid[7][8] = msbBit
		} else {
			grid[14-i][8] = msbBit
		}
		// Copy 2 (bottom-left & top-right): bit 14..8 at (n-1..n-7,8), bit 7..0 at (8,n-8..n-1)
		if i < 7 {
			grid[n-1-i][8] = msbBit
		} else {
			grid[8][n-15+i] = msbBit
		}
	}
	_ = reserved
}

func qrVersionBCH(ver int) int {
	rem := ver << 12
	gen := 0b1111100100101
	for i := 17; i >= 12; i-- {
		if (rem & (1 << i)) != 0 {
			rem ^= gen << (i - 12)
		}
	}
	return (ver << 12) | rem
}

func qrPenalty(g [][]int8, n int) int {
	score := 0
	// Rule 1: 5+ consecutive same-color modules
	for r := 0; r < n; r++ {
		run := 1
		for c := 1; c < n; c++ {
			if g[r][c] == g[r][c-1] {
				run++
				if run == 5 {
					score += 3
				} else if run > 5 {
					score++
				}
			} else {
				run = 1
			}
		}
	}
	for c := 0; c < n; c++ {
		run := 1
		for r := 1; r < n; r++ {
			if g[r][c] == g[r-1][c] {
				run++
				if run == 5 {
					score += 3
				} else if run > 5 {
					score++
				}
			} else {
				run = 1
			}
		}
	}
	// Rule 2: 2x2 blocks
	for r := 0; r < n-1; r++ {
		for c := 0; c < n-1; c++ {
			v := g[r][c]
			if v == g[r][c+1] && v == g[r+1][c] && v == g[r+1][c+1] {
				score += 3
			}
		}
	}
	return score
}
