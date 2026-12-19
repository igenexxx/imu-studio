package imuml

import (
	json "encoding/json/v2"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- Synthetic .czml v1 builders for v0.3.0 Domains 20, 21, 22 ---

func buildSynthIMUTapBytes() []byte {
	labels := []string{
		"Solid_Wood", "Hollow_Drywall", "Metal_Hollow", "Metal_Solid",
		"Glass_Ceramic", "Concrete_Brick", "Plastic_Acrylic", "Composite_Foam",
	}
	layers := []synthLayerSpec{
		makeLayerSpec(opConv1D, actReLU6, TapChannels, 20, 5, 2, 1, 2, 30),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 31),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 32),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 33),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 34),
		makeLayerSpec(opLinear, actNone, 64, TapEmbedDim, 1, 1, 1, 0, 35),
		makeLayerSpec(opLinear, actNone, 64, TapNumClasses, 1, 1, 1, 0, 36),
		makeLayerSpec(opLinear, actNone, 64, 1, 1, 1, 1, 0, 37),
	}
	return buildSynthCZML(DomainIMUTapNet, 100, 0, 0.9, 1.0, labels, layers)
}

func buildSynthIMUBioBytes() []byte {
	labels := []string{
		"Resting_Pulse", "Deep_Breath", "Shallow_Breath",
		"Heart_Elevated", "Motion_Artifact", "No_Contact",
	}
	layers := []synthLayerSpec{
		makeLayerSpec(opConv1D, actReLU6, BioChannels, 20, 5, 2, 1, 2, 40),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 41),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 42),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 43),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 44),
		makeLayerSpec(opLinear, actReLU6, 64, 24, 1, 1, 1, 0, 45),
		makeLayerSpec(opLinear, actNone, 24, BioNumClasses, 1, 1, 1, 0, 46),
		makeLayerSpec(opLinear, actNone, 24, 1, 1, 1, 1, 0, 47),
	}
	return buildSynthCZML(DomainIMUBioNet, 100, 0, 0.95, 1.0, labels, layers)
}

func buildSynthIMUGestureBytes() []byte {
	labels := []string{
		"Idle_Still", "Flick_Left", "Flick_Right", "Flick_Up", "Flick_Down",
		"Twist_CW", "Twist_CCW", "Circle_CW", "Shake_Double", "Tap_Flip",
	}
	layers := []synthLayerSpec{
		makeLayerSpec(opConv1D, actReLU6, GestureChannels, 24, 3, 1, 1, 1, 50),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 24, 24, 3, 1, 1, 1, 51),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 24, 32, 1, 1, 1, 0, 52),
		makeLayerSpec(opDepthwiseConv1D, actReLU6, 32, 32, 3, 1, 2, 2, 53),
		makeLayerSpec(opPointwiseConv1D, actReLU6, 32, 32, 1, 1, 1, 0, 54),
		makeLayerSpec(opLinear, actReLU6, 64, 32, 1, 1, 1, 0, 55),
		makeLayerSpec(opLinear, actNone, 32, GestureEmbedDim, 1, 1, 1, 0, 56),
		makeLayerSpec(opLinear, actNone, 32, GestureNumClasses, 1, 1, 1, 0, 57),
	}
	return buildSynthCZML(DomainIMUGestureNet, 100, 0, 0.88, 1.0, labels, layers)
}

// --- Adversarial Validation & Error Tests for Domains 20, 21, 22 ---

func TestValidateV03DomainTopologiesAndErrors(t *testing.T) {
	if !errors.Is(ValidateIMUTapNet(nil), ErrInvalidCZML) ||
		!errors.Is(ValidateIMUBioNet(nil), ErrInvalidCZML) ||
		!errors.Is(ValidateIMUGestureNet(nil), ErrInvalidCZML) {
		t.Fatal("nil v0.3.0 validators must return ErrInvalidCZML")
	}

	// Cross-domain mismatch must return ErrDomain.
	if _, err := LoadCZMLBytes(buildSynthIMUTapBytes(), DomainIMUBioNet); !errors.Is(err, ErrDomain) {
		t.Fatalf("expected ErrDomain for Tap loaded as Bio, got %v", err)
	}
	if _, err := LoadCZMLBytes(buildSynthIMUBioBytes(), DomainIMUGestureNet); !errors.Is(err, ErrDomain) {
		t.Fatalf("expected ErrDomain for Bio loaded as Gesture, got %v", err)
	}
	if _, err := LoadCZMLBytes(buildSynthIMUGestureBytes(), DomainIMUTapNet); !errors.Is(err, ErrDomain) {
		t.Fatalf("expected ErrDomain for Gesture loaded as Tap, got %v", err)
	}

	badCases := []struct {
		name   string
		domain uint16
		labels []string
		layers []synthLayerSpec
	}{
		{
			name:   "TapNet missing hollowness layer",
			domain: DomainIMUTapNet,
			labels: make([]string, TapNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, TapChannels, 20, 5, 2, 1, 2, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 64, TapEmbedDim, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 64, TapNumClasses, 1, 1, 1, 0, 7),
			},
		},
		{
			name:   "TapNet wrong label count",
			domain: DomainIMUTapNet,
			labels: make([]string, 7),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, TapChannels, 20, 5, 2, 1, 2, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 64, TapEmbedDim, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 64, TapNumClasses, 1, 1, 1, 0, 7),
				makeLayerSpec(opLinear, actNone, 64, 1, 1, 1, 1, 0, 8),
			},
		},
		{
			name:   "TapNet wrong L0 kernel",
			domain: DomainIMUTapNet,
			labels: make([]string, TapNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, TapChannels, 20, 3, 2, 1, 2, 1), // k=3 != 5
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 64, TapEmbedDim, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 64, TapNumClasses, 1, 1, 1, 0, 7),
				makeLayerSpec(opLinear, actNone, 64, 1, 1, 1, 1, 0, 8),
			},
		},
		{
			name:   "TapNet wrong hollow head out dim",
			domain: DomainIMUTapNet,
			labels: make([]string, TapNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, TapChannels, 20, 5, 2, 1, 2, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actNone, 64, TapEmbedDim, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 64, TapNumClasses, 1, 1, 1, 0, 7),
				makeLayerSpec(opLinear, actNone, 64, 2, 1, 1, 1, 0, 8), // 2 != 1
			},
		},
		{
			name:   "BioNet wrong L3 dilation",
			domain: DomainIMUBioNet,
			labels: make([]string, BioNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, BioChannels, 20, 5, 2, 1, 2, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 1, 1, 4), // d=1,p=1 != d=2,p=2
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actReLU6, 64, 24, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 24, BioNumClasses, 1, 1, 1, 0, 7),
				makeLayerSpec(opLinear, actNone, 24, 1, 1, 1, 1, 0, 8),
			},
		},
		{
			name:   "BioNet wrong neck dim",
			domain: DomainIMUBioNet,
			labels: make([]string, BioNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, BioChannels, 20, 5, 2, 1, 2, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 20, 20, 3, 2, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 20, 28, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 28, 28, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 28, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actReLU6, 64, 32, 1, 1, 1, 0, 6), // 32 != 24
				makeLayerSpec(opLinear, actNone, 32, BioNumClasses, 1, 1, 1, 0, 7),
				makeLayerSpec(opLinear, actNone, 32, 1, 1, 1, 1, 0, 8),
			},
		},
		{
			name:   "GestureNet wrong embed dim",
			domain: DomainIMUGestureNet,
			labels: make([]string, GestureNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, GestureChannels, 24, 3, 1, 1, 1, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 24, 24, 3, 1, 1, 1, 2),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 24, 32, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 32, 32, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 32, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actReLU6, 64, 32, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 32, 8, 1, 1, 1, 0, 7), // 8 != 16
				makeLayerSpec(opLinear, actNone, 32, GestureNumClasses, 1, 1, 1, 0, 8),
			},
		},
		{
			name:   "GestureNet wrong L1 stride",
			domain: DomainIMUGestureNet,
			labels: make([]string, GestureNumClasses),
			layers: []synthLayerSpec{
				makeLayerSpec(opConv1D, actReLU6, GestureChannels, 24, 3, 1, 1, 1, 1),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 24, 24, 3, 2, 1, 1, 2), // s=2 != 1
				makeLayerSpec(opPointwiseConv1D, actReLU6, 24, 32, 1, 1, 1, 0, 3),
				makeLayerSpec(opDepthwiseConv1D, actReLU6, 32, 32, 3, 1, 2, 2, 4),
				makeLayerSpec(opPointwiseConv1D, actReLU6, 32, 32, 1, 1, 1, 0, 5),
				makeLayerSpec(opLinear, actReLU6, 64, 32, 1, 1, 1, 0, 6),
				makeLayerSpec(opLinear, actNone, 32, GestureEmbedDim, 1, 1, 1, 0, 7),
				makeLayerSpec(opLinear, actNone, 32, GestureNumClasses, 1, 1, 1, 0, 8),
			},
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

func TestLoadSuiteAll6ModelsOverrideAndCorruptRejection(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{
		"imu_vib_v1.czml":     buildSynthIMUVibBytes(),
		"imu_tamper_v1.czml":  buildSynthIMUTamperBytes(),
		"imu_mag_ae_v1.czml":  buildSynthIMUMagAEBytes(0.01, 0.004),
		"imu_tap_v1.czml":     buildSynthIMUTapBytes(),
		"imu_bio_v1.czml":     buildSynthIMUBioBytes(),
		"imu_gesture_v1.czml": buildSynthIMUGestureBytes(),
	}
	for name, blob := range files {
		if err := os.WriteFile(filepath.Join(dir, name), blob, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := LoadSuite(dir)
	if err != nil {
		t.Fatalf("LoadSuite all 6 override failed: %v", err)
	}
	if s.VibNet == nil || s.TamperNet == nil || s.MagAE == nil ||
		s.TapNet == nil || s.BioNet == nil || s.GestureNet == nil {
		t.Fatalf("expected all 6 models loaded, got %+v", s)
	}
	infos := s.Infos()
	want := []struct {
		name   string
		domain uint16
	}{
		{"IMUVibNet-1D", DomainIMUVibNet},
		{"IMUTamperNet-1D", DomainIMUTamperNet},
		{"IMUMagAnomalyAE", DomainIMUMagAE},
		{"IMUTapNet-1D", DomainIMUTapNet},
		{"IMUBioNet-1D", DomainIMUBioNet},
		{"IMUGestureNet-1D", DomainIMUGestureNet},
	}
	if len(infos) != len(want) {
		t.Fatalf("expected %d ModelInfos, got %d", len(want), len(infos))
	}
	for i, w := range want {
		if infos[i].Name != w.name || infos[i].Domain != w.domain || !strings.HasPrefix(infos[i].Source, "override:") {
			t.Fatalf("infos[%d]=%+v want name=%q domain=%d override source", i, infos[i], w.name, w.domain)
		}
	}

	// Corrupt each of the 3 new v0.3.0 override files -> MUST return ErrChecksum, never silently fall back.
	for _, corruptName := range []string{"imu_tap_v1.czml", "imu_bio_v1.czml", "imu_gesture_v1.czml"} {
		t.Run("corrupt_"+corruptName, func(t *testing.T) {
			orig := files[corruptName]
			bad := append([]byte(nil), orig...)
			bad[len(bad)-1] ^= 0x55
			p := filepath.Join(dir, corruptName)
			if err := os.WriteFile(p, bad, 0o600); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.WriteFile(p, orig, 0o600) }()
			if _, err := LoadSuite(dir); !errors.Is(err, ErrChecksum) {
				t.Fatalf("expected ErrChecksum for corrupt %s, got %v", corruptName, err)
			}
		})
	}
}

func TestSyntheticInferenceV03ModelsAndSigmoid(t *testing.T) {
	tapM, err := LoadCZMLBytes(buildSynthIMUTapBytes(), DomainIMUTapNet)
	if err != nil {
		t.Fatal(err)
	}
	bioM, err := LoadCZMLBytes(buildSynthIMUBioBytes(), DomainIMUBioNet)
	if err != nil {
		t.Fatal(err)
	}
	gestM, err := LoadCZMLBytes(buildSynthIMUGestureBytes(), DomainIMUGestureNet)
	if err != nil {
		t.Fatal(err)
	}

	var tapX [TapChannels * TapSeqLen]float32
	for i := range tapX {
		tapX[i] = float32((i%13)+1) * 0.06
	}
	var tapWS TapWorkspace
	tapRes := InferTap(tapM, &tapWS, &tapX)
	if !tapRes.Valid || tapRes.Label == "" || tapRes.Confidence <= 0 || tapRes.Confidence > 1.0001 ||
		tapRes.Hollowness < 0 || tapRes.Hollowness > 1.0 {
		t.Fatalf("unexpected TapResult: %+v", tapRes)
	}
	assertNear(t, "tap self cosine == 1", CosineSimilarity16(tapRes.Embedding, tapRes.Embedding), 1.0, 1e-4)

	var bioX [BioChannels * BioSeqLen]float32
	for i := range bioX {
		bioX[i] = float32((i%11)-5) * 0.09
	}
	var bioWS BioWorkspace
	bioRes := InferBio(bioM, &bioWS, &bioX)
	if !bioRes.Valid || bioRes.Label == "" || bioRes.Confidence <= 0 || bioRes.Confidence > 1.0001 ||
		bioRes.Quality < 0 || bioRes.Quality > 1.0 {
		t.Fatalf("unexpected BioResult: %+v", bioRes)
	}

	var gestX [GestureChannels * GestureSeqLen]float32
	for i := range gestX {
		gestX[i] = float32((i%9)-4) * 0.12
	}
	var gestWS GestureWorkspace
	gestRes := InferGesture(gestM, &gestWS, &gestX)
	if !gestRes.Valid || gestRes.Label == "" || gestRes.Confidence <= 0 || gestRes.Confidence > 1.0001 {
		t.Fatalf("unexpected GestureResult: %+v", gestRes)
	}
	assertNear(t, "gesture self cosine == 1", CosineSimilarity16(gestRes.Embedding, gestRes.Embedding), 1.0, 1e-4)

	// Nil and malformed model guards must return Valid=false cleanly.
	if InferTap(nil, nil, nil).Valid || InferBio(nil, nil, nil).Valid || InferGesture(nil, nil, nil).Valid {
		t.Fatal("nil inputs must return Valid=false")
	}
	emptyM := &CZMLModel{}
	if InferTap(emptyM, &tapWS, &tapX).Valid ||
		InferBio(emptyM, &bioWS, &bioX).Valid ||
		InferGesture(emptyM, &gestWS, &gestX).Valid {
		t.Fatal("malformed empty models must return Valid=false")
	}

	// Numerical stability of sigmoid32 across extreme magnitudes.
	assertNear(t, "sigmoid(0)", sigmoid32(0), 0.5, 1e-6)
	assertNear(t, "sigmoid(1000)", sigmoid32(1000), 1.0, 1e-6)
	assertNear(t, "sigmoid(-1000)", sigmoid32(-1000), 0.0, 1e-6)
	assertNear(t, "sigmoid(2)+sigmoid(-2)==1", sigmoid32(2)+sigmoid32(-2), 1.0, 1e-6)
	if math.IsNaN(float64(sigmoid32(-500))) || math.IsNaN(float64(sigmoid32(500))) {
		t.Fatal("sigmoid32 produced NaN on large inputs")
	}
}

// --- Bit-Exact Colab Parity Tests for Domains 20, 21, 22 (skip cleanly while fixtures absent) ---

func TestParityIMUTapNet(t *testing.T) {
	rawJSON, _ := readParityFixture(t, "tap_parity.json", "imu_tap_v1_parity.json")
	suite, err := LoadSuite("")
	if err != nil || suite.TapNet == nil {
		t.Fatalf("embedded models/imu_tap_v1.czml missing or invalid: err=%v", err)
	}
	type tapSample struct {
		X          []float32 `json:"x"`
		Spec       []float32 `json:"spec"`
		Input      []float32 `json:"input"`
		Logits     []float32 `json:"logits"`
		Embedding  []float32 `json:"embedding"`
		Hollowness *float32  `json:"hollowness"`
		ClassIdx   int       `json:"class_idx"`
		Confidence float32   `json:"confidence"`
	}
	var fx struct {
		SHA256  string      `json:"sha256"`
		Cases   []tapSample `json:"cases"`
		Samples []tapSample `json:"samples"`
	}
	if err := json.Unmarshal(rawJSON, &fx); err != nil {
		t.Fatal(err)
	}
	if fx.SHA256 != suite.TapNet.SHA256Hex {
		t.Fatalf("IMUTapNet sha256 mismatch: model=%s fixture=%s", suite.TapNet.SHA256Hex, fx.SHA256)
	}
	samples := fx.Cases
	if len(samples) == 0 {
		samples = fx.Samples
	}
	if len(samples) == 0 {
		t.Fatal("parity fixture contains zero samples")
	}
	var ws TapWorkspace
	for idx, s := range samples {
		var x [TapChannels * TapSeqLen]float32
		switch {
		case len(s.X) > 0:
			copy(x[:], s.X)
		case len(s.Spec) > 0:
			copy(x[:], s.Spec)
		default:
			copy(x[:], s.Input)
		}
		got := InferTap(suite.TapNet, &ws, &x)
		if !got.Valid {
			t.Fatalf("sample %d returned Valid=false", idx)
		}
		assertFloatSliceClose(t, "imu_tap logits", idx, got.Logits[:len(s.Logits)], s.Logits, 1e-4)
		assertFloatSliceClose(t, "imu_tap emb", idx, got.Embedding[:len(s.Embedding)], s.Embedding, 1e-4)
		if got.ClassIdx != s.ClassIdx {
			t.Fatalf("sample %d class_idx=%d want %d", idx, got.ClassIdx, s.ClassIdx)
		}
		assertNear(t, "imu_tap conf", got.Confidence, s.Confidence, 1e-4)
		if s.Hollowness != nil {
			assertNear(t, "imu_tap hollowness", got.Hollowness, *s.Hollowness, 1e-4)
		}
	}
}

func TestParityIMUBioNet(t *testing.T) {
	rawJSON, _ := readParityFixture(t, "bio_parity.json", "imu_bio_v1_parity.json")
	suite, err := LoadSuite("")
	if err != nil || suite.BioNet == nil {
		t.Fatalf("embedded models/imu_bio_v1.czml missing or invalid: err=%v", err)
	}
	type bioSample struct {
		X          []float32 `json:"x"`
		Input      []float32 `json:"input"`
		Logits     []float32 `json:"logits"`
		Quality    *float32  `json:"quality"`
		ClassIdx   int       `json:"class_idx"`
		Confidence float32   `json:"confidence"`
	}
	var fx struct {
		SHA256  string      `json:"sha256"`
		Cases   []bioSample `json:"cases"`
		Samples []bioSample `json:"samples"`
	}
	if err := json.Unmarshal(rawJSON, &fx); err != nil {
		t.Fatal(err)
	}
	if fx.SHA256 != suite.BioNet.SHA256Hex {
		t.Fatalf("IMUBioNet sha256 mismatch: model=%s fixture=%s", suite.BioNet.SHA256Hex, fx.SHA256)
	}
	samples := fx.Cases
	if len(samples) == 0 {
		samples = fx.Samples
	}
	if len(samples) == 0 {
		t.Fatal("parity fixture contains zero samples")
	}
	var ws BioWorkspace
	for idx, s := range samples {
		var x [BioChannels * BioSeqLen]float32
		if len(s.X) > 0 {
			copy(x[:], s.X)
		} else {
			copy(x[:], s.Input)
		}
		got := InferBio(suite.BioNet, &ws, &x)
		if !got.Valid {
			t.Fatalf("sample %d returned Valid=false", idx)
		}
		assertFloatSliceClose(t, "imu_bio logits", idx, got.Logits[:len(s.Logits)], s.Logits, 1e-4)
		if got.ClassIdx != s.ClassIdx {
			t.Fatalf("sample %d class_idx=%d want %d", idx, got.ClassIdx, s.ClassIdx)
		}
		assertNear(t, "imu_bio conf", got.Confidence, s.Confidence, 1e-4)
		if s.Quality != nil {
			assertNear(t, "imu_bio quality", got.Quality, *s.Quality, 1e-4)
		}
	}
}

func TestParityIMUGestureNet(t *testing.T) {
	rawJSON, _ := readParityFixture(t, "gesture_parity.json", "imu_gesture_v1_parity.json")
	suite, err := LoadSuite("")
	if err != nil || suite.GestureNet == nil {
		t.Fatalf("embedded models/imu_gesture_v1.czml missing or invalid: err=%v", err)
	}
	type gestureSample struct {
		X          []float32 `json:"x"`
		Input      []float32 `json:"input"`
		Logits     []float32 `json:"logits"`
		Embedding  []float32 `json:"embedding"`
		ClassIdx   int       `json:"class_idx"`
		Confidence float32   `json:"confidence"`
	}
	var fx struct {
		SHA256  string          `json:"sha256"`
		Cases   []gestureSample `json:"cases"`
		Samples []gestureSample `json:"samples"`
	}
	if err := json.Unmarshal(rawJSON, &fx); err != nil {
		t.Fatal(err)
	}
	if fx.SHA256 != suite.GestureNet.SHA256Hex {
		t.Fatalf("IMUGestureNet sha256 mismatch: model=%s fixture=%s", suite.GestureNet.SHA256Hex, fx.SHA256)
	}
	samples := fx.Cases
	if len(samples) == 0 {
		samples = fx.Samples
	}
	if len(samples) == 0 {
		t.Fatal("parity fixture contains zero samples")
	}
	var ws GestureWorkspace
	for idx, s := range samples {
		var x [GestureChannels * GestureSeqLen]float32
		if len(s.X) > 0 {
			copy(x[:], s.X)
		} else {
			copy(x[:], s.Input)
		}
		got := InferGesture(suite.GestureNet, &ws, &x)
		if !got.Valid {
			t.Fatalf("sample %d returned Valid=false", idx)
		}
		assertFloatSliceClose(t, "imu_gesture logits", idx, got.Logits[:len(s.Logits)], s.Logits, 1e-4)
		assertFloatSliceClose(t, "imu_gesture emb", idx, got.Embedding[:len(s.Embedding)], s.Embedding, 1e-4)
		if got.ClassIdx != s.ClassIdx {
			t.Fatalf("sample %d class_idx=%d want %d", idx, got.ClassIdx, s.ClassIdx)
		}
		assertNear(t, "imu_gesture conf", got.Confidence, s.Confidence, 1e-4)
	}
}

// --- Zero-Allocation Assertions & 6-Model Benchmark ---

func TestV03HotPathsZeroAlloc(t *testing.T) {
	tapM, err := LoadCZMLBytes(buildSynthIMUTapBytes(), DomainIMUTapNet)
	if err != nil {
		t.Fatal(err)
	}
	bioM, err := LoadCZMLBytes(buildSynthIMUBioBytes(), DomainIMUBioNet)
	if err != nil {
		t.Fatal(err)
	}
	gestM, err := LoadCZMLBytes(buildSynthIMUGestureBytes(), DomainIMUGestureNet)
	if err != nil {
		t.Fatal(err)
	}

	var (
		tapX   [TapChannels * TapSeqLen]float32
		tapWS  TapWorkspace
		bioX   [BioChannels * BioSeqLen]float32
		bioWS  BioWorkspace
		gestX  [GestureChannels * GestureSeqLen]float32
		gestWS GestureWorkspace
	)
	for i := range tapX {
		tapX[i] = float32(i%9) * 0.1
	}
	for i := range bioX {
		bioX[i] = float32(i%7) * 0.12
	}
	for i := range gestX {
		gestX[i] = float32((i%11)-5) * 0.15
	}

	checks := []struct {
		name string
		fn   func()
	}{
		{"InferTap", func() { _ = InferTap(tapM, &tapWS, &tapX) }},
		{"InferBio", func() { _ = InferBio(bioM, &bioWS, &bioX) }},
		{"InferGesture", func() { _ = InferGesture(gestM, &gestWS, &gestX) }},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if allocs := testing.AllocsPerRun(50, c.fn); allocs != 0 {
				t.Fatalf("%s allocated %.1f allocs/run, want 0", c.name, allocs)
			}
		})
	}
}

func BenchmarkAll6IMUModelsZeroAlloc(b *testing.B) {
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
	tapM, err := LoadCZMLBytes(buildSynthIMUTapBytes(), DomainIMUTapNet)
	if err != nil {
		b.Fatal(err)
	}
	bioM, err := LoadCZMLBytes(buildSynthIMUBioBytes(), DomainIMUBioNet)
	if err != nil {
		b.Fatal(err)
	}
	gestM, err := LoadCZMLBytes(buildSynthIMUGestureBytes(), DomainIMUGestureNet)
	if err != nil {
		b.Fatal(err)
	}

	var (
		spec   [VibChannels * VibBins]float32
		vibWS  VibWorkspace
		ring   TamperWindowRing
		tamX   [TamperChannels * TamperSeqLen]float32
		tamWS  TamperWorkspace
		feat   [MagFeatDim]float32
		magWS  MagWorkspace
		tapX   [TapChannels * TapSeqLen]float32
		tapWS  TapWorkspace
		bioX   [BioChannels * BioSeqLen]float32
		bioWS  BioWorkspace
		gestX  [GestureChannels * GestureSeqLen]float32
		gestWS GestureWorkspace
	)
	for i := range spec {
		spec[i] = float32(i%9) * 0.1
	}
	for i := range TamperSeqLen {
		ring.Push(TamperTick{DAxG: float32(i%4) * 0.05, GzRadS: 0.1})
	}
	for i := range tapX {
		tapX[i] = float32(i%11) * 0.09
	}
	for i := range bioX {
		bioX[i] = float32((i%7)-3) * 0.11
	}
	for i := range gestX {
		gestX[i] = float32((i%9)-4) * 0.12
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
		_ = InferTap(tapM, &tapWS, &tapX)
		_ = InferBio(bioM, &bioWS, &bioX)
		_ = InferGesture(gestM, &gestWS, &gestX)
	}
}
