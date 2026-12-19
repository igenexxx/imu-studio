package imuml

import (
	"crypto/sha256"
	"encoding/binary"
	json "encoding/json/v2"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- Synthetic .czml v1 builder for deterministic unit, adversarial, and benchmark tests ---

type synthLayerSpec struct {
	op, act        uint8
	ic, oc         uint16
	k, s, d, pad   uint8
	scales, biases []float32
	weights        []int8
}

func makeLayerSpec(op, act uint8, ic, oc uint16, k, s, d, pad uint8, seed int) synthLayerSpec {
	var wCnt int
	switch op {
	case opConv1D:
		wCnt = int(oc) * int(ic) * int(k)
	case opDepthwiseConv1D:
		wCnt = int(oc) * int(k)
	default:
		wCnt = int(oc) * int(ic)
	}
	scales := make([]float32, oc)
	biases := make([]float32, oc)
	weights := make([]int8, wCnt)
	for i := range oc {
		scales[i] = 0.004 + float32((int(i)+seed)%7)*0.0005
		biases[i] = float32(((int(i)+seed)%5)-2) * 0.05
	}
	for i := range wCnt {
		weights[i] = int8(((i*31 + seed*17) % 19) - 9)
	}
	return synthLayerSpec{
		op: op, act: act, ic: ic, oc: oc, k: k, s: s, d: d, pad: pad,
		scales: scales, biases: biases, weights: weights,
	}
}

func buildSynthCZML(
	domain, mver, flags uint16,
	tempFine, tempCoarse float32,
	labels []string,
	layers []synthLayerSpec,
) []byte {
	var body []byte
	for _, lbl := range labels {
		body = append(body, byte(len(lbl)))
		body = append(body, lbl...)
	}
	var hdr [czmlLayerHdr]byte
	var f4 [4]byte
	for _, ly := range layers {
		hdr[0] = ly.op
		hdr[1] = ly.act
		binary.LittleEndian.PutUint16(hdr[2:4], ly.ic)
		binary.LittleEndian.PutUint16(hdr[4:6], ly.oc)
		hdr[6] = ly.k
		hdr[7] = ly.s
		hdr[8] = ly.d
		hdr[9] = ly.pad
		binary.LittleEndian.PutUint32(hdr[10:14], math.Float32bits(1.0))
		binary.LittleEndian.PutUint32(hdr[14:18], math.Float32bits(0.0))
		body = append(body, hdr[:]...)
		for _, sc := range ly.scales {
			binary.LittleEndian.PutUint32(f4[:], math.Float32bits(sc))
			body = append(body, f4[:]...)
		}
		for _, bi := range ly.biases {
			binary.LittleEndian.PutUint32(f4[:], math.Float32bits(bi))
			body = append(body, f4[:]...)
		}
		for _, w := range ly.weights {
			body = append(body, byte(w))
		}
	}
	sum := sha256.Sum256(body)
	var fileHdr [czmlHeaderSize]byte
	copy(fileHdr[0:4], czmlMagic)
	binary.LittleEndian.PutUint16(fileHdr[4:6], czmlVersion)
	binary.LittleEndian.PutUint16(fileHdr[6:8], domain)
	binary.LittleEndian.PutUint16(fileHdr[8:10], mver)
	binary.LittleEndian.PutUint16(fileHdr[10:12], flags)
	binary.LittleEndian.PutUint32(fileHdr[12:16], uint32(len(body)))
	copy(fileHdr[16:48], sum[:])
	binary.LittleEndian.PutUint32(fileHdr[48:52], math.Float32bits(tempFine))
	binary.LittleEndian.PutUint32(fileHdr[52:56], math.Float32bits(tempCoarse))
	binary.LittleEndian.PutUint32(fileHdr[56:60], 0)
	binary.LittleEndian.PutUint16(fileHdr[60:62], uint16(len(labels)))
	binary.LittleEndian.PutUint16(fileHdr[62:64], uint16(len(layers)))
	return append(fileHdr[:], body...)
}

func buildSynthIMUVibBytes() []byte {
	labels := []string{
		"Quiet_Desk", "Fan_Balanced", "Fan_Imbalance", "Motor_Bearing_Wear",
		"3DPrinter_Resonance", "Compressor_Pump", "Vehicle_Idle",
		"Vehicle_Rough_Road", "Human_Walking", "Impact_Knock",
	}
	layers := []synthLayerSpec{
		makeLayerSpec(opConv1D, actReLU6, VibChannels, 20, 5, 2, 1, 2, 1),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
		makeLayerSpec(opLinear, actNone, 64, VibEmbedDim, 1, 1, 1, 0, 6),
		makeLayerSpec(opLinear, actNone, 64, VibNumClasses, 1, 1, 1, 0, 7),
	}
	return buildSynthCZML(DomainIMUVibNet, 100, 4, 0.85, 1.0, labels, layers)
}

func buildSynthIMUTamperBytes() []byte {
	labels := []string{
		"Still_Guarded", "Footstep_Floor", "Door_Vibration",
		"Knock_Tap", "Pickup_Theft", "Drop_Shock",
	}
	layers := []synthLayerSpec{
		makeLayerSpec(opConv1D, actReLU6, TamperChannels, 24, 3, 1, 1, 1, 10),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 24, 24, 3, 1, 1, 1, 11),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 24, 32, 1, 1, 1, 0, 12),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 32, 32, 3, 1, 2, 2, 13),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 32, 32, 1, 1, 1, 0, 14),
		makeLayerSpec(opLinear, actReLU6, 64, 24, 1, 1, 1, 0, 15),
		makeLayerSpec(opLinear, actNone, 24, TamperNumClasses, 1, 1, 1, 0, 16),
	}
	return buildSynthCZML(DomainIMUTamperNet, 100, 0, 0.9, 1.0, labels, layers)
}

func buildSynthIMUMagAEBytes(mu, sigma float32) []byte {
	labels := []string{
		"Ferrous metal / stud / rebar",
		"Permanent magnet / speaker / tracker",
		"AC power wire / coil ripple",
		"Compass distortion / uncalibrated field",
	}
	layers := []synthLayerSpec{
		makeLayerSpec(opLinear, actReLU6, MagFeatDim, 36, 1, 1, 1, 0, 20),
		makeLayerSpec(opLinear, actReLU6, 36, 18, 1, 1, 1, 0, 21),
		makeLayerSpec(opLinear, actReLU6, 18, 8, 1, 1, 1, 0, 22),
		makeLayerSpec(opLinear, actReLU6, 8, 18, 1, 1, 1, 0, 23),
		makeLayerSpec(opLinear, actReLU6, 18, 36, 1, 1, 1, 0, 24),
		makeLayerSpec(opLinear, actNone, 36, MagFeatDim, 1, 1, 1, 0, 25),
	}
	return buildSynthCZML(DomainIMUMagAE, 100, 0, mu, sigma, labels, layers)
}

// --- Adversarial .czml Loader & Geometry Validation Tests ---

func TestLoadCZMLAdversarialErrors(t *testing.T) {
	valid := buildSynthIMUMagAEBytes(0.01, 0.005)

	badMagic := append([]byte(nil), valid...)
	badMagic[0] = 'X'

	badVer := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint16(badVer[4:6], 99)

	badReserved := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(badReserved[56:60], 1)

	badBodyLen := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(badBodyLen[12:16], 10)

	badSHA := append([]byte(nil), valid...)
	badSHA[len(badSHA)-1] ^= 0xFF

	// Trailing byte appended with recomputed length + SHA-256 must be rejected.
	trailingBody := append(append([]byte(nil), valid[czmlHeaderSize:]...), 0xAA)
	trailingSum := sha256.Sum256(trailingBody)
	withTrailing := append([]byte(nil), valid[:czmlHeaderSize]...)
	binary.LittleEndian.PutUint32(withTrailing[12:16], uint32(len(trailingBody)))
	copy(withTrailing[16:48], trailingSum[:])
	withTrailing = append(withTrailing, trailingBody...)

	// Truncated label with valid SHA-256.
	truncLblBody := []byte{10, 'A', 'B'}
	truncLblSum := sha256.Sum256(truncLblBody)
	var truncLblHdr [czmlHeaderSize]byte
	copy(truncLblHdr[0:4], czmlMagic)
	binary.LittleEndian.PutUint16(truncLblHdr[4:6], czmlVersion)
	binary.LittleEndian.PutUint16(truncLblHdr[6:8], 99)
	binary.LittleEndian.PutUint32(truncLblHdr[12:16], uint32(len(truncLblBody)))
	copy(truncLblHdr[16:48], truncLblSum[:])
	binary.LittleEndian.PutUint16(truncLblHdr[60:62], 1)
	truncLbl := append(truncLblHdr[:], truncLblBody...)

	// Truncated layer header with valid SHA-256.
	truncLyBody := []byte{1, 'A', 4, 0, 2}
	truncLySum := sha256.Sum256(truncLyBody)
	var truncLyHdr [czmlHeaderSize]byte
	copy(truncLyHdr[0:4], czmlMagic)
	binary.LittleEndian.PutUint16(truncLyHdr[4:6], czmlVersion)
	binary.LittleEndian.PutUint16(truncLyHdr[6:8], 99)
	binary.LittleEndian.PutUint32(truncLyHdr[12:16], uint32(len(truncLyBody)))
	copy(truncLyHdr[16:48], truncLySum[:])
	binary.LittleEndian.PutUint16(truncLyHdr[60:62], 1)
	binary.LittleEndian.PutUint16(truncLyHdr[62:64], 1)
	truncLy := append(truncLyHdr[:], truncLyBody...)

	// Truncated layer weights with valid SHA-256.
	truncWBody := make([]byte, czmlLayerHdr+4)
	truncWBody[0] = opLinear
	truncWBody[1] = actNone
	binary.LittleEndian.PutUint16(truncWBody[2:4], 4)
	binary.LittleEndian.PutUint16(truncWBody[4:6], 4)
	truncWSum := sha256.Sum256(truncWBody)
	var truncWHdr [czmlHeaderSize]byte
	copy(truncWHdr[0:4], czmlMagic)
	binary.LittleEndian.PutUint16(truncWHdr[4:6], czmlVersion)
	binary.LittleEndian.PutUint16(truncWHdr[6:8], 99)
	binary.LittleEndian.PutUint32(truncWHdr[12:16], uint32(len(truncWBody)))
	copy(truncWHdr[16:48], truncWSum[:])
	binary.LittleEndian.PutUint16(truncWHdr[62:64], 1)
	truncW := append(truncWHdr[:], truncWBody...)

	cases := []struct {
		name    string
		blob    []byte
		domain  uint16
		wantErr error
	}{
		{"empty input", nil, 0, ErrInvalidCZML},
		{"truncated header", make([]byte, 16), 0, ErrInvalidCZML},
		{"oversized >2MiB", make([]byte, czmlMaxBytes+1), 0, ErrModelTooHuge},
		{"bad magic", badMagic, 0, ErrInvalidCZML},
		{"unsupported version", badVer, 0, ErrInvalidCZML},
		{"non-zero reserved", badReserved, 0, ErrInvalidCZML},
		{"body length mismatch", badBodyLen, DomainIMUMagAE, ErrInvalidCZML},
		{"domain mismatch", valid, DomainIMUVibNet, ErrDomain},
		{"bad sha256", badSHA, DomainIMUMagAE, ErrChecksum},
		{"trailing bytes", withTrailing, DomainIMUMagAE, ErrInvalidCZML},
		{"truncated label", truncLbl, 0, ErrInvalidCZML},
		{"truncated layer header", truncLy, 0, ErrInvalidCZML},
		{"truncated layer weights", truncW, 0, ErrInvalidCZML},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadCZMLBytes(tc.blob, tc.domain)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v want %v", err, tc.wantErr)
			}
		})
	}
}

func TestValidateDomainTopologiesAndOps(t *testing.T) {
	if !errors.Is(ValidateIMUVibNet(nil), ErrInvalidCZML) ||
		!errors.Is(ValidateIMUTamperNet(nil), ErrInvalidCZML) ||
		!errors.Is(ValidateIMUMagAE(nil), ErrInvalidCZML) {
		t.Fatal("nil model validators must return ErrInvalidCZML")
	}

	badCases := []struct {
		name   string
		domain uint16
		labels []string
		layers []synthLayerSpec
	}{
		{
			name:   "VibNet wrong layer count",
			domain: DomainIMUVibNet,
			labels: make([]string, VibNumClasses),
			layers: []synthLayerSpec{makeLayerSpec(opLinear, actNone, 4, 4, 1, 1, 1, 0, 1)},
		},
		{
			name:   "VibNet wrong L0 kernel",
			domain: DomainIMUVibNet,
			labels: make([]string, VibNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, VibChannels, 20, 3, 2, 1, 2, 1), // k=3 != 5
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 64, VibEmbedDim, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 64, VibNumClasses, 1, 1, 1, 0, 7),
			},
		},
		{
			name:   "VibNet wrong L5 dims",
			domain: DomainIMUVibNet,
			labels: make([]string, VibNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, VibChannels, 20, 5, 2, 1, 2, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 64, 8, 1, 1, 1, 0, 6), // 8 != 16
				makeLayerSpec(opLinear, actNone, 64, VibNumClasses, 1, 1, 1, 0, 7),
			},
		},
		{
			name:   "TamperNet wrong dilation",
			domain: DomainIMUTamperNet,
			labels: make([]string, TamperNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, TamperChannels, 24, 3, 1, 1, 1, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 24, 24, 3, 1, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 24, 32, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 32, 32, 3, 1, 1, 1, 4), // d=1,p=1 != d=2,p=2
				makeLayerSpec(opPointwiseConv1D, actReLU6, 32, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actReLU6, 64, 24, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 24, TamperNumClasses, 1, 1, 1, 0, 7),
			},
		},
		{
			name:   "TamperNet wrong dims",
			domain: DomainIMUTamperNet,
			labels: make([]string, TamperNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, TamperChannels, 24, 3, 1, 1, 1, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 24, 24, 3, 1, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 24, 32, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 32, 32, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 32, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actReLU6, 64, 16, 1, 1, 1, 0, 6), // 16 != 24
				makeLayerSpec(opLinear, actNone, 16, TamperNumClasses, 1, 1, 1, 0, 7),
			},
		},
		{
			name:   "MagAE wrong label count",
			domain: DomainIMUMagAE,
			labels: []string{"OnlyOne"},
			layers: []synthLayerSpec{
				makeLayerSpec(opLinear, actReLU6, MagFeatDim, 36, 1, 1, 1, 0, 1),
				makeLayerSpec(opLinear, actReLU6, 36, 18, 1, 1, 1, 0, 2),
				makeLayerSpec(opLinear, actReLU6, 18, 8, 1, 1, 1, 0, 3),
				makeLayerSpec(opLinear, actReLU6, 8, 18, 1, 1, 1, 0, 4),
				makeLayerSpec(opLinear, actReLU6, 18, 36, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 36, MagFeatDim, 1, 1, 1, 0, 6),
			},
		},
		{
			name:   "MagAE wrong bottleneck dims",
			domain: DomainIMUMagAE,
			labels: []string{"A", "B", "C", "D"},
			layers: []synthLayerSpec{
				makeLayerSpec(opLinear, actReLU6, MagFeatDim, 36, 1, 1, 1, 0, 1),
				makeLayerSpec(opLinear, actReLU6, 36, 18, 1, 1, 1, 0, 2),
				makeLayerSpec(opLinear, actReLU6, 18, 12, 1, 1, 1, 0, 3), // 12 != 8
				makeLayerSpec(opLinear, actReLU6, 12, 18, 1, 1, 1, 0, 4),
				makeLayerSpec(opLinear, actReLU6, 18, 36, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 36, MagFeatDim, 1, 1, 1, 0, 6),
			},
		},
		{
			name:   "unsupported op",
			domain: 99,
			layers: []synthLayerSpec{{op: 99, ic: 2, oc: 2, k: 1, scales: []float32{1, 1}, biases: []float32{0, 0}, weights: make([]int8, 4)}},
		},
		{
			name:   "conv1d k=0",
			domain: 99,
			layers: []synthLayerSpec{{op: opConv1D, ic: 2, oc: 2, k: 0, scales: []float32{1, 1}, biases: []float32{0, 0}}},
		},
		{
			name:   "dwconv ic!=oc",
			domain: 99,
			layers: []synthLayerSpec{{op: opDepthwiseConv1D, ic: 2, oc: 3, k: 3, scales: []float32{1, 1, 1}, biases: []float32{0, 0, 0}, weights: make([]int8, 9)}},
		},
		{
			name:   "invalid activation",
			domain: 99,
			layers: []synthLayerSpec{{op: opLinear, act: 9, ic: 2, oc: 2, k: 1, scales: []float32{1, 1}, biases: []float32{0, 0}, weights: make([]int8, 4)}},
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			blob := buildSynthCZML(tc.domain, 100, 0, 1.0, 1.0, tc.labels, tc.layers)
			if _, err := LoadCZMLBytes(blob, tc.domain); !errors.Is(err, ErrInvalidCZML) {
				t.Fatalf("got err=%v want ErrInvalidCZML", err)
			}
		})
	}
}

func TestLoadSuiteOverrideFallbackAndTempSanitization(t *testing.T) {
	// 1. Default LoadSuite succeeds whether embedded models exist yet or not.
	s, err := LoadSuite("")
	if err != nil {
		t.Fatalf("LoadSuite embedded failed: %v", err)
	}
	_ = s.Infos()

	// 2. Override dir with all 3 synthetic models loads cleanly with override: source prefix.
	dir := t.TempDir()
	files := map[string][]byte{
		"imu_vib_v1.czml":    buildSynthIMUVibBytes(),
		"imu_tamper_v1.czml": buildSynthIMUTamperBytes(),
		"imu_mag_ae_v1.czml": buildSynthIMUMagAEBytes(0.0, 0.004),
	}
	for name, blob := range files {
		if err := os.WriteFile(filepath.Join(dir, name), blob, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s2, err := LoadSuite(dir)
	if err != nil {
		t.Fatalf("LoadSuite override failed: %v", err)
	}
	if s2.VibNet == nil || s2.TamperNet == nil || s2.MagAE == nil {
		t.Fatalf("expected all 3 models loaded, got %+v", s2)
	}
	// MagAE allows TempFine == 0 (mu >= 0).
	if s2.MagAE.TempFine != 0 {
		t.Fatalf("expected MagAE TempFine=0 preserved, got %v", s2.MagAE.TempFine)
	}
	infos := s2.Infos()
	wantNames := []string{"IMUVibNet-1D", "IMUTamperNet-1D", "IMUMagAnomalyAE"}
	if len(infos) < len(wantNames) {
		t.Fatalf("expected at least %d ModelInfos, got %d", len(wantNames), len(infos))
	}
	for i, wn := range wantNames {
		if infos[i].Name != wn || !strings.HasPrefix(infos[i].Source, "override:") {
			t.Fatalf("infos[%d]=%+v want name=%q override source", i, infos[i], wn)
		}
	}

	// 3. Corrupt override MUST return ErrChecksum (never fall back silently).
	corrupt := append([]byte(nil), files["imu_tamper_v1.czml"]...)
	corrupt[len(corrupt)-1] ^= 0xAA
	if err := os.WriteFile(filepath.Join(dir, "imu_tamper_v1.czml"), corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSuite(dir); !errors.Is(err, ErrChecksum) {
		t.Fatalf("expected ErrChecksum for corrupt override, got %v", err)
	}

	// 4. Sanitize temp: unknown classifier domain normalizes <=0 / NaN to 1.0, MagAE clamps <0 / Inf to 0.
	unk := buildSynthCZML(99, 1, 0, -2.0, float32(math.NaN()), []string{"A"}, []synthLayerSpec{
		makeLayerSpec(opLinear, actNone, 4, 2, 1, 1, 1, 0, 1),
	})
	mUnk, err := LoadCZMLBytes(unk, 0)
	if err != nil {
		t.Fatal(err)
	}
	if mUnk.Info().Name != "CZML-99" || mUnk.TempFine != 1.0 || mUnk.TempCoarse != 1.0 {
		t.Fatalf("unexpected unknown domain metadata: %+v", mUnk)
	}
	aeNeg := buildSynthIMUMagAEBytes(-0.5, float32(math.Inf(1)))
	mAE, err := LoadCZMLBytes(aeNeg, DomainIMUMagAE)
	if err != nil {
		t.Fatal(err)
	}
	if mAE.TempFine != 0 || mAE.TempCoarse != 0 {
		t.Fatalf("expected MagAE invalid temps clamped to 0, got fine=%v coarse=%v", mAE.TempFine, mAE.TempCoarse)
	}

	// 5. Nil receiver safety.
	var nilModel *CZMLModel
	var nilSuite *Suite
	if nilModel.Info().Name != "" || nilSuite.Infos() != nil {
		t.Fatal("expected zero info for nil model/suite")
	}
}

// --- Kernel Math Verification (including strided/dilated conv1DOutLen) ---

func TestConv1DKernelsAndOutLenFormula(t *testing.T) {
	lenCases := []struct {
		seq, k, s, d, p, want int
	}{
		{64, 5, 2, 1, 2, 32}, // IMUVibNet L0
		{32, 3, 2, 1, 1, 16}, // IMUVibNet L1
		{16, 3, 1, 2, 2, 16}, // IMUVibNet L3
		{32, 3, 1, 2, 2, 32}, // IMUTamperNet L3
		{15, 3, 2, 1, 1, 8},
		{2, 5, 1, 1, 0, 0},
	}
	for _, tc := range lenCases {
		if got := conv1DOutLen(tc.seq, tc.k, tc.s, tc.d, tc.p); got != tc.want {
			t.Fatalf("conv1DOutLen(%d,%d,%d,%d,%d)=%d want %d", tc.seq, tc.k, tc.s, tc.d, tc.p, got, tc.want)
		}
	}

	src := []float32{
		1, 2, 3, 4,
		-1, 0, 1, 2,
	}
	var qBuf [16]int8
	dwStride2 := Layer{
		OpType: opDepthwiseConv1D, Activation: actReLU6, InChannels: 2, OutChannels: 2,
		KernelSize: 3, Stride: 2, Dilation: 1, Pad: 1,
		WeightScales: []float32{1, 1}, Biases: []float32{0, 0},
		Weights: []int8{1, 1, 1, 1, 1, 1},
	}
	dwOut := make([]float32, 4)
	runDepthwiseConv1D(dwOut, src, qBuf[:], 4, &dwStride2)
	assertFloatSliceClose(t, "dw_stride2", 0, dwOut, []float32{3, 6, 0, 3}, 0.1)

	pwTanh := Layer{
		OpType: opPointwiseConv1D, Activation: actTanh, InChannels: 2, OutChannels: 1,
		KernelSize: 1, Stride: 1, Dilation: 1, Pad: 0,
		WeightScales: []float32{1}, Biases: []float32{0},
		Weights: []int8{1, -1},
	}
	pwOut := make([]float32, 4)
	runPointwiseConv1D(pwOut, src, qBuf[:], 4, &pwTanh)
	wantTanh := float32(math.Tanh(2.0))
	assertFloatSliceClose(t, "pw_tanh", 0, pwOut, []float32{wantTanh, wantTanh, wantTanh, wantTanh}, 0.02)

	// Zero-input quantization and empty-outLen early returns.
	zeros := make([]float32, 8)
	if sc := quantizeDynAct(zeros, qBuf[:], 8); sc != 0 {
		t.Fatalf("expected 0 scale for zero input, got %v", sc)
	}
	convTooWide := Layer{
		OpType: opConv1D, Activation: actNone, InChannels: 2, OutChannels: 1,
		KernelSize: 5, Stride: 1, Dilation: 1, Pad: 0,
		WeightScales: []float32{1}, Biases: []float32{0}, Weights: make([]int8, 10),
	}
	runConv1D(pwOut, src, qBuf[:], 2, &convTooWide)
	dwTooWide := Layer{
		OpType: opDepthwiseConv1D, Activation: actNone, InChannels: 2, OutChannels: 2,
		KernelSize: 5, Stride: 1, Dilation: 1, Pad: 0,
		WeightScales: []float32{1, 1}, Biases: []float32{0, 0}, Weights: make([]int8, 10),
	}
	runDepthwiseConv1D(dwOut, src, qBuf[:], 2, &dwTooWide)

	var poolOut [4]float32
	poolAvgMax1D(poolOut[:], src, 2, 4)
	assertFloatSliceClose(t, "pool", 0, poolOut[:], []float32{2.5, 0.5, 4.0, 2.0}, 1e-6)
	poolAvgMax1D(poolOut[:], src, 2, 0)
	assertFloatSliceClose(t, "pool_empty", 0, poolOut[:], []float32{0, 0, 0, 0}, 1e-6)
}

// --- Domain Unit Tests: Ring Buffer, Feature Extraction, Inference, Fault Groups ---

func TestTamperWindowRing(t *testing.T) {
	var ring TamperWindowRing
	if ring.Ready() || ring.Len() != 0 {
		t.Fatalf("new ring must not be ready: len=%d", ring.Len())
	}
	// Nil out safety.
	ring.ExtractTensor(nil)

	// Push 7 ticks -> not ready (< 8).
	for range 7 {
		ring.Push(TamperTick{DAxG: 0.15, DAyG: -0.3, DAzG: 0.75, GxRadS: 0.4, GyRadS: -0.8, GzRadS: 2.0})
	}
	if ring.Ready() || ring.Len() != 7 {
		t.Fatalf("ring with 7 ticks should not be Ready(), len=%d", ring.Len())
	}
	ring.Push(TamperTick{DAxG: 1.5, DAyG: -1.5, DAzG: 3.0, GxRadS: 4.0, GyRadS: -8.0, GzRadS: 1.0})
	if !ring.Ready() || ring.Len() != 8 {
		t.Fatalf("ring with 8 ticks must be Ready(), len=%d", ring.Len())
	}

	// Verify right-alignment when partially filled (indices 0..23 must be 0, 24..31 populated).
	var x [TamperChannels * TamperSeqLen]float32
	ring.ExtractTensor(&x)
	assertNear(t, "pad left zero ch0 t=23", x[0*TamperSeqLen+23], 0, 1e-6)
	assertNear(t, "first tick ch0 t=24", x[0*TamperSeqLen+24], 0.15/1.5, 1e-6)
	assertNear(t, "last tick ch0 t=31", x[0*TamperSeqLen+31], 1.0, 1e-6)
	assertNear(t, "last tick ch1 t=31", x[1*TamperSeqLen+31], -1.0, 1e-6)
	assertNear(t, "last tick ch2 t=31 clamped", x[2*TamperSeqLen+31], 1.0, 1e-6)
	assertNear(t, "last tick ch3 t=31", x[3*TamperSeqLen+31], 1.0, 1e-6)
	assertNear(t, "last tick ch4 t=31 clamped", x[4*TamperSeqLen+31], -1.0, 1e-6)
	assertNear(t, "last tick ch5 t=31", x[5*TamperSeqLen+31], 0.25, 1e-6)

	// Wrap past capacity (push 35 more ticks).
	for i := range 35 {
		ring.Push(TamperTick{DAxG: float32(i) * 0.01, GzRadS: -float32(i) * 0.05})
	}
	if ring.Len() != TamperSeqLen {
		t.Fatalf("wrapped len=%d want %d", ring.Len(), TamperSeqLen)
	}
	ring.ExtractTensor(&x)
	assertNear(t, "wrapped oldest t=0", x[0*TamperSeqLen+0], 0.03/1.5, 1e-6)
	assertNear(t, "wrapped newest t=31", x[0*TamperSeqLen+31], 0.34/1.5, 1e-6)

	ring.Reset()
	if ring.Ready() || ring.Len() != 0 {
		t.Fatalf("Reset did not clear ring: %+v", ring)
	}
	ring.ExtractTensor(&x)
	assertNear(t, "cleared tensor t=31", x[0*TamperSeqLen+31], 0, 1e-6)
}

func TestExtractMagFeatures(t *testing.T) {
	// Verify promoted field literals on MagFeatureInput work cleanly across embedded sub-structs
	// and match ml-lab/imu_ml/datasets_mag.py encode_mag_features bit-for-bit.
	in := MagFeatureInput{
		MagNormUT: 75.0, EarthBaseUT: 35.0, // delta = +40.0
		Bx: 50.0, By: -50.0, Bz: 0.0,
		DBx: 25.0, DBy: -25.0, DBz: 0.0,
		VecDeltaNormUT: 40.0, GradDBdt: 20.0, RollingStdUT: 10.0,
		DipDeg: -45.0, BaseDipDeg: -60.0, HeadingJitterDeg: 15.0,
		ACRippleUT: 3.0, PeakDeltaUT: 50.0, HorizNormUT: 50.0, VertUT: -40.0, SNRRatio: 5.0,
		GyroNormRadS: 2.0, AccelDynG: 0.5,
		IsCalibrated: true, TempC: 35.0,
	}
	var feat [MagFeatDim]float32
	ExtractMagFeatures(&in, &feat)

	want := [MagFeatDim]float32{
		0.5,         // [0] 75/150
		0.5,         // [1] |40|/80
		0.75,        // [2] (+40/80)*0.5 + 0.5
		0.75,        // [3] (50/100)*0.5 + 0.5
		0.25,        // [4] (-50/100)*0.5 + 0.5
		0.5,         // [5] 0
		0.75,        // [6] (25/50)*0.5 + 0.5
		0.25,        // [7] (-25/50)*0.5 + 0.5
		0.5,         // [8] 0
		0.5,         // [9] 40/80
		0.5,         // [10] 20/40
		0.5,         // [11] 10/20
		0.5,         // [12] |-45|/90
		15.0 / 45.0, // [13] |-45 - -60|/45
		0.5,         // [14] 15/30
		0.2,         // [15] 3/15
		0.5,         // [16] 50/100
		0.5,         // [17] 50/100
		0.4,         // [18] |-40|/100
		0.5,         // [19] 5/10
		0.5,         // [20] 2/4
		0.5,         // [21] 0.5/1
		1.0,         // [22] calibrated
		0.5,         // [23] 35/70
	}
	assertFloatSliceClose(t, "mag_feat", 0, feat[:], want[:], 1e-6)

	// Derived VecDeltaNormUT fallback from DBx/DBy/DBz when VecDeltaNormUT == 0,
	// plus extreme bounds, EarthBaseUT <= 0 fallback, and nil safety.
	edge := MagFeatureInput{
		MagNormUT: 500, EarthBaseUT: 0,
		DBx: 30, DBy: 40, DBz: 0, // norm = 50 -> 50/80 = 0.625
		DipDeg: -120, TempC: 200,
	}
	ExtractMagFeatures(&edge, &feat)
	assertNear(t, "edge clamp1 norm", feat[0], 1.0, 1e-6)
	assertNear(t, "edge derived vecDelta", feat[9], 50.0/80.0, 1e-6)
	assertNear(t, "edge clamp1 abs dip", feat[12], 1.0, 1e-6)
	assertNear(t, "edge clamp1 temp", feat[23], 1.0, 1e-6)
	ExtractMagFeatures(nil, &feat)
	assertNear(t, "nil input clears feat", feat[0], 0.0, 1e-6)
	ExtractMagFeatures(&edge, nil)
}

func TestSyntheticInferenceAll3ModelsAndCosine(t *testing.T) {
	vibM, err := LoadCZMLBytes(buildSynthIMUVibBytes(), DomainIMUVibNet)
	if err != nil {
		t.Fatal(err)
	}
	tamM, err := LoadCZMLBytes(buildSynthIMUTamperBytes(), DomainIMUTamperNet)
	if err != nil {
		t.Fatal(err)
	}
	magM, err := LoadCZMLBytes(buildSynthIMUMagAEBytes(0.001, 0.0005), DomainIMUMagAE)
	if err != nil {
		t.Fatal(err)
	}

	var spec [VibChannels * VibBins]float32
	for i := range spec {
		spec[i] = float32((i%11)+1) * 0.08
	}
	var vibWS VibWorkspace
	vibRes := InferVib(vibM, &vibWS, &spec)
	if !vibRes.Valid || vibRes.Label == "" || vibRes.Confidence <= 0 || vibRes.Confidence > 1.0001 {
		t.Fatalf("unexpected VibResult: %+v", vibRes)
	}
	assertNear(t, "self cosine == 1", CosineSimilarity16(vibRes.Embedding, vibRes.Embedding), 1.0, 1e-4)
	var negEmb [VibEmbedDim]float32
	for i := range VibEmbedDim {
		negEmb[i] = -vibRes.Embedding[i]
	}
	assertNear(t, "opposite cosine == -1", CosineSimilarity16(vibRes.Embedding, negEmb), -1.0, 1e-4)
	assertNear(t, "zero cosine == 0", CosineSimilarity16([VibEmbedDim]float32{}, vibRes.Embedding), 0.0, 1e-6)

	var tamX [TamperChannels * TamperSeqLen]float32
	tamX[0] = 0.6
	tamX[3*TamperSeqLen+31] = -0.4
	var tamWS TamperWorkspace
	tamRes := InferTamper(tamM, &tamWS, &tamX)
	if !tamRes.Valid || tamRes.Label == "" || tamRes.TamperRisk < 0 || tamRes.TamperRisk > 1.0001 {
		t.Fatalf("unexpected TamperResult: %+v", tamRes)
	}
	wantRisk := clamp01(tamWS.probs[2] + tamWS.probs[3] + tamWS.probs[4] + tamWS.probs[5])
	assertNear(t, "tamper_risk sum", tamRes.TamperRisk, wantRisk, 1e-6)

	var feat [MagFeatDim]float32
	for i := range feat {
		feat[i] = 0.35
	}
	var magWS MagWorkspace
	magRes := InferMagAnomaly(magM, &magWS, &feat)
	if !magRes.Valid || magRes.MSE <= 0 || !magRes.IsAnomaly || magRes.FaultReason == "" {
		t.Fatalf("unexpected MagAnomalyResult: %+v", magRes)
	}

	// Nil guards return Valid=false cleanly.
	if InferVib(nil, nil, nil).Valid || InferTamper(nil, nil, nil).Valid || InferMagAnomaly(nil, nil, nil).Valid {
		t.Fatal("nil inputs must return Valid=false")
	}

	// Verify all 4 IMUMagAnomalyAE fault attribution groups via zero-output autoencoder (recon == 0).
	zeroLayers := []synthLayerSpec{
		{op: opLinear, act: actReLU6, ic: MagFeatDim, oc: 36, k: 1, s: 1, d: 1, scales: make([]float32, 36), biases: make([]float32, 36), weights: make([]int8, 36*MagFeatDim)},
		{op: opLinear, act: actReLU6, ic: 36, oc: 18, k: 1, s: 1, d: 1, scales: make([]float32, 18), biases: make([]float32, 18), weights: make([]int8, 18*36)},
		{op: opLinear, act: actReLU6, ic: 18, oc: 8, k: 1, s: 1, d: 1, scales: make([]float32, 8), biases: make([]float32, 8), weights: make([]int8, 8*18)},
		{op: opLinear, act: actReLU6, ic: 8, oc: 18, k: 1, s: 1, d: 1, scales: make([]float32, 18), biases: make([]float32, 18), weights: make([]int8, 18*8)},
		{op: opLinear, act: actReLU6, ic: 18, oc: 36, k: 1, s: 1, d: 1, scales: make([]float32, 36), biases: make([]float32, 36), weights: make([]int8, 36*18)},
		{op: opLinear, act: actNone, ic: 36, oc: MagFeatDim, k: 1, s: 1, d: 1, scales: make([]float32, MagFeatDim), biases: make([]float32, MagFeatDim), weights: make([]int8, MagFeatDim*36)},
	}
	zeroAE, err := LoadCZMLBytes(buildSynthCZML(DomainIMUMagAE, 100, 0, 0.001, 0.0005, []string{"G0", "G1", "G2", "G3"}, zeroLayers), DomainIMUMagAE)
	if err != nil {
		t.Fatal(err)
	}
	groupSpikes := []struct {
		featIdx   int
		wantGroup int
		wantLabel string
	}{
		{0, 0, "G0"},
		{9, 0, "G0"},
		{16, 0, "G0"},
		{19, 0, "G0"},
		{3, 1, "G1"},
		{10, 1, "G1"},
		{11, 2, "G2"},
		{15, 2, "G2"},
		{20, 2, "G2"},
		{12, 3, "G3"},
		{17, 3, "G3"},
		{23, 3, "G3"},
	}
	for _, tc := range groupSpikes {
		var spike [MagFeatDim]float32
		spike[tc.featIdx] = 1.0
		r := InferMagAnomaly(zeroAE, &magWS, &spike)
		if !r.Valid || r.FaultIdx != tc.wantGroup || r.FaultReason != tc.wantLabel {
			t.Fatalf("spike[%d] got group=%d (%q) want %d (%q)", tc.featIdx, r.FaultIdx, r.FaultReason, tc.wantGroup, tc.wantLabel)
		}
	}
}

func TestEdgeCasesSoftmaxAndHelpers(t *testing.T) {
	if idx, conf := softmaxArgmaxTemp(nil, 1.0); idx != 0 || conf != 0 {
		t.Fatalf("empty softmaxArgmaxTemp got %d, %v", idx, conf)
	}
	if _, conf := softmaxArgmaxTemp([]float32{1, 3}, -1); conf <= 0.5 {
		t.Fatalf("negative temp fallback failed: %v", conf)
	}
	var p [6]float32
	if idx, conf := softmaxProbsTemp(nil, p[:], 1.0); idx != 0 || conf != 0 {
		t.Fatalf("empty softmaxProbsTemp got %d, %v", idx, conf)
	}
	// >32 logits exercises non-stack fallback loop in softmaxProbsTemp.
	bigLogits := make([]float32, 36)
	bigProbs := make([]float32, 36)
	bigLogits[35] = 5.0
	idx, conf := softmaxProbsTemp(bigLogits, bigProbs, 1.0)
	if idx != 35 || conf <= 0.5 {
		t.Fatalf("36-class softmaxProbsTemp got idx=%d conf=%v", idx, conf)
	}
	if boolF32(false) != 0 || boolF32(true) != 1 {
		t.Fatal("boolF32 mismatch")
	}
}

func FuzzLoadCZMLBytes(f *testing.F) {
	f.Add(buildSynthIMUVibBytes())
	f.Add(buildSynthIMUTamperBytes())
	f.Add(buildSynthIMUMagAEBytes(0.01, 0.005))
	f.Add([]byte("CZML"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = LoadCZMLBytes(data, 0)
	})
}

// --- Bit-Exact Colab Parity Tests (skip cleanly only while testdata/*_parity.json absent) ---

func readParityFixture(t *testing.T, names ...string) ([]byte, string) {
	t.Helper()
	for _, name := range names {
		p := filepath.Join("testdata", name)
		raw, err := os.ReadFile(p)
		if err == nil {
			return raw, p
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read %s: %v", p, err)
		}
	}
	t.Skipf("parity fixture %v not generated yet", names)
	return nil, ""
}

func TestParityIMUVibNet(t *testing.T) {
	rawJSON, _ := readParityFixture(t, "vib_parity.json", "imu_vib_v1_parity.json")
	suite, err := LoadSuite("")
	if err != nil || suite.VibNet == nil {
		t.Fatalf("embedded models/imu_vib_v1.czml missing or invalid: err=%v", err)
	}
	type vibSample struct {
		X          []float32 `json:"x"`
		Spec       []float32 `json:"spec"`
		Input      []float32 `json:"input"`
		Logits     []float32 `json:"logits"`
		Embedding  []float32 `json:"embedding"`
		ClassIdx   int       `json:"class_idx"`
		Confidence float32   `json:"confidence"`
	}
	var fx struct {
		SHA256  string      `json:"sha256"`
		Cases   []vibSample `json:"cases"`
		Samples []vibSample `json:"samples"`
	}
	if err := json.Unmarshal(rawJSON, &fx); err != nil {
		t.Fatal(err)
	}
	if fx.SHA256 != suite.VibNet.SHA256Hex {
		t.Fatalf("IMUVibNet sha256 mismatch: model=%s fixture=%s", suite.VibNet.SHA256Hex, fx.SHA256)
	}
	samples := fx.Cases
	if len(samples) == 0 {
		samples = fx.Samples
	}
	if len(samples) == 0 {
		t.Fatal("parity fixture contains zero samples")
	}
	var ws VibWorkspace
	for idx, s := range samples {
		var spec [VibChannels * VibBins]float32
		switch {
		case len(s.X) > 0:
			copy(spec[:], s.X)
		case len(s.Spec) > 0:
			copy(spec[:], s.Spec)
		default:
			copy(spec[:], s.Input)
		}
		got := InferVib(suite.VibNet, &ws, &spec)
		if !got.Valid {
			t.Fatalf("sample %d returned Valid=false", idx)
		}
		assertFloatSliceClose(t, "imu_vib logits", idx, got.Logits[:len(s.Logits)], s.Logits, 1e-4)
		assertFloatSliceClose(t, "imu_vib emb", idx, got.Embedding[:len(s.Embedding)], s.Embedding, 1e-4)
		if got.ClassIdx != s.ClassIdx {
			t.Fatalf("sample %d class_idx=%d want %d", idx, got.ClassIdx, s.ClassIdx)
		}
		assertNear(t, "imu_vib conf", got.Confidence, s.Confidence, 1e-4)
	}
}

func TestParityIMUTamperNet(t *testing.T) {
	rawJSON, _ := readParityFixture(t, "tamper_parity.json", "imu_tamper_v1_parity.json")
	suite, err := LoadSuite("")
	if err != nil || suite.TamperNet == nil {
		t.Fatalf("embedded models/imu_tamper_v1.czml missing or invalid: err=%v", err)
	}
	type tamperSample struct {
		X          []float32 `json:"x"`
		Input      []float32 `json:"input"`
		Logits     []float32 `json:"logits"`
		ClassIdx   int       `json:"class_idx"`
		Confidence float32   `json:"confidence"`
		TamperRisk *float32  `json:"tamper_risk"`
	}
	var fx struct {
		SHA256  string         `json:"sha256"`
		Cases   []tamperSample `json:"cases"`
		Samples []tamperSample `json:"samples"`
	}
	if err := json.Unmarshal(rawJSON, &fx); err != nil {
		t.Fatal(err)
	}
	if fx.SHA256 != suite.TamperNet.SHA256Hex {
		t.Fatalf("IMUTamperNet sha256 mismatch: model=%s fixture=%s", suite.TamperNet.SHA256Hex, fx.SHA256)
	}
	samples := fx.Cases
	if len(samples) == 0 {
		samples = fx.Samples
	}
	if len(samples) == 0 {
		t.Fatal("parity fixture contains zero samples")
	}
	var ws TamperWorkspace
	for idx, s := range samples {
		var x [TamperChannels * TamperSeqLen]float32
		if len(s.X) > 0 {
			copy(x[:], s.X)
		} else {
			copy(x[:], s.Input)
		}
		got := InferTamper(suite.TamperNet, &ws, &x)
		if !got.Valid {
			t.Fatalf("sample %d returned Valid=false", idx)
		}
		assertFloatSliceClose(t, "imu_tamper logits", idx, got.Logits[:len(s.Logits)], s.Logits, 1e-4)
		if got.ClassIdx != s.ClassIdx {
			t.Fatalf("sample %d class_idx=%d want %d", idx, got.ClassIdx, s.ClassIdx)
		}
		assertNear(t, "imu_tamper conf", got.Confidence, s.Confidence, 1e-4)
		if s.TamperRisk != nil {
			assertNear(t, "imu_tamper risk", got.TamperRisk, *s.TamperRisk, 1e-4)
		}
	}
}

func TestParityIMUMagAE(t *testing.T) {
	rawJSON, _ := readParityFixture(t, "mag_parity.json", "imu_mag_ae_v1_parity.json")
	suite, err := LoadSuite("")
	if err != nil || suite.MagAE == nil {
		t.Fatalf("embedded models/imu_mag_ae_v1.czml missing or invalid: err=%v", err)
	}
	type magSample struct {
		X         []float32 `json:"x"`
		Input     []float32 `json:"input"`
		Recon     []float32 `json:"recon"`
		MSE       float32   `json:"mse"`
		AnomalyZ  float32   `json:"anomaly_z"`
		IsAnomaly bool      `json:"is_anomaly"`
		FaultIdx  *int      `json:"fault_idx"`
	}
	var fx struct {
		SHA256  string      `json:"sha256"`
		Cases   []magSample `json:"cases"`
		Samples []magSample `json:"samples"`
	}
	if err := json.Unmarshal(rawJSON, &fx); err != nil {
		t.Fatal(err)
	}
	if fx.SHA256 != suite.MagAE.SHA256Hex {
		t.Fatalf("IMUMagAnomalyAE sha256 mismatch: model=%s fixture=%s", suite.MagAE.SHA256Hex, fx.SHA256)
	}
	samples := fx.Cases
	if len(samples) == 0 {
		samples = fx.Samples
	}
	if len(samples) == 0 {
		t.Fatal("parity fixture contains zero samples")
	}
	var ws MagWorkspace
	for idx, s := range samples {
		var feat [MagFeatDim]float32
		if len(s.X) > 0 {
			copy(feat[:], s.X)
		} else {
			copy(feat[:], s.Input)
		}
		got := InferMagAnomaly(suite.MagAE, &ws, &feat)
		if !got.Valid {
			t.Fatalf("sample %d returned Valid=false", idx)
		}
		assertFloatSliceClose(t, "imu_mag recon", idx, got.Recon[:len(s.Recon)], s.Recon, 1e-4)
		assertNear(t, "imu_mag mse", got.MSE, s.MSE, 1e-4)
		assertNear(t, "imu_mag anomaly_z", got.AnomalyZ, s.AnomalyZ, 1e-4)
		if got.IsAnomaly != s.IsAnomaly {
			t.Fatalf("sample %d is_anomaly=%v want %v", idx, got.IsAnomaly, s.IsAnomaly)
		}
		if s.FaultIdx != nil && got.FaultIdx != *s.FaultIdx {
			t.Fatalf("sample %d fault_idx=%d want %d", idx, got.FaultIdx, *s.FaultIdx)
		}
	}
}

// --- Zero-Allocation Assertions & Benchmarks ---

func TestAllHotPathsZeroAlloc(t *testing.T) {
	vibM, err := LoadCZMLBytes(buildSynthIMUVibBytes(), DomainIMUVibNet)
	if err != nil {
		t.Fatal(err)
	}
	tamM, err := LoadCZMLBytes(buildSynthIMUTamperBytes(), DomainIMUTamperNet)
	if err != nil {
		t.Fatal(err)
	}
	magM, err := LoadCZMLBytes(buildSynthIMUMagAEBytes(0.01, 0.005), DomainIMUMagAE)
	if err != nil {
		t.Fatal(err)
	}

	var (
		spec  [VibChannels * VibBins]float32
		vibWS VibWorkspace
		ring  TamperWindowRing
		tamX  [TamperChannels * TamperSeqLen]float32
		tamWS TamperWorkspace
		feat  [MagFeatDim]float32
		magWS MagWorkspace
	)
	for i := range spec {
		spec[i] = float32(i%9) * 0.1
	}
	for i := range 16 {
		ring.Push(TamperTick{DAxG: float32(i) * 0.02, GyRadS: -0.1})
	}
	tick := TamperTick{DAxG: 0.05, DAyG: -0.02, DAzG: 0.01, GxRadS: 0.1, GyRadS: -0.05, GzRadS: 0.02}
	magIn := MagFeatureInput{
		MagNormUT: 49.5, EarthBaseUT: 48.0,
		Bx: 20, By: -15, Bz: 42,
		DipDeg: 58, BaseDipDeg: 57,
		IsCalibrated: true, TempC: 32,
	}
	embA := InferVib(vibM, &vibWS, &spec).Embedding
	embB := embA

	checks := []struct {
		name string
		fn   func()
	}{
		{"InferVib", func() { _ = InferVib(vibM, &vibWS, &spec) }},
		{"CosineSimilarity16", func() { _ = CosineSimilarity16(embA, embB) }},
		{"TamperWindowRing.Push+ExtractTensor", func() { ring.Push(tick); ring.ExtractTensor(&tamX) }},
		{"InferTamper", func() { _ = InferTamper(tamM, &tamWS, &tamX) }},
		{"ExtractMagFeatures", func() { ExtractMagFeatures(&magIn, &feat) }},
		{"InferMagAnomaly", func() { _ = InferMagAnomaly(magM, &magWS, &feat) }},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if allocs := testing.AllocsPerRun(50, c.fn); allocs != 0 {
				t.Fatalf("%s allocated %.1f allocs/run, want 0", c.name, allocs)
			}
		})
	}
}

func BenchmarkAll3IMUModelsZeroAlloc(b *testing.B) {
	vibM, err := LoadCZMLBytes(buildSynthIMUVibBytes(), DomainIMUVibNet)
	if err != nil {
		b.Fatal(err)
	}
	tamM, err := LoadCZMLBytes(buildSynthIMUTamperBytes(), DomainIMUTamperNet)
	if err != nil {
		b.Fatal(err)
	}
	magM, err := LoadCZMLBytes(buildSynthIMUMagAEBytes(0.01, 0.005), DomainIMUMagAE)
	if err != nil {
		b.Fatal(err)
	}

	var (
		spec  [VibChannels * VibBins]float32
		vibWS VibWorkspace
		ring  TamperWindowRing
		tamX  [TamperChannels * TamperSeqLen]float32
		tamWS TamperWorkspace
		feat  [MagFeatDim]float32
		magWS MagWorkspace
	)
	for i := range spec {
		spec[i] = float32(i%9) * 0.1
	}
	for i := range TamperSeqLen {
		ring.Push(TamperTick{DAxG: float32(i%4) * 0.05, GzRadS: 0.1})
	}
	tick := TamperTick{DAxG: 0.05, DAyG: -0.02, DAzG: 0.01, GxRadS: 0.1, GyRadS: -0.05, GzRadS: 0.02}
	magIn := MagFeatureInput{
		MagNormUT: 49.5, EarthBaseUT: 48.0,
		Bx: 20, By: -15, Bz: 42,
		DipDeg: 58, BaseDipDeg: 57,
		IsCalibrated: true, TempC: 32,
	}
	embRef := InferVib(vibM, &vibWS, &spec).Embedding

	b.ReportAllocs()
	for b.Loop() {
		vr := InferVib(vibM, &vibWS, &spec)
		_ = CosineSimilarity16(vr.Embedding, embRef)
		ring.Push(tick)
		ring.ExtractTensor(&tamX)
		_ = InferTamper(tamM, &tamWS, &tamX)
		ExtractMagFeatures(&magIn, &feat)
		_ = InferMagAnomaly(magM, &magWS, &feat)
	}
}

func assertFloatSliceClose(t *testing.T, label string, sampleIdx int, got, want []float32, tol float64) {
	t.Helper()
	for i, w := range want {
		if diff := math.Abs(float64(got[i] - w)); diff > tol {
			t.Fatalf("%s sample %d idx %d diff=%.6f got=%.6f want=%.6f", label, sampleIdx, i, diff, got[i], w)
		}
	}
}

func assertNear(t *testing.T, label string, got, want float32, tol float64) {
	t.Helper()
	if diff := math.Abs(float64(got - want)); diff > tol {
		t.Fatalf("%s diff=%.6f got=%.6f want=%.6f", label, diff, got, want)
	}
}
