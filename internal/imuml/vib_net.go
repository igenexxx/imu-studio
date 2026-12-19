package imuml

import (
	"fmt"
	"math"
)

const (
	// VibNumClasses is the canonical IMUVibNet-1D output taxonomy size (Domain 17).
	VibNumClasses = 10
	// VibEmbedDim is the L2-normalized machine vibration fingerprint embedding dimension.
	VibEmbedDim = 16
	// VibChannels is the 4-channel 100 Hz log-FFT spectrum count (Accel X, Y, Z + Gyro Mag).
	VibChannels = 4
	// VibBins is the frequency bin count per channel (0..50 Hz from 128-pt Radix-2 FFT).
	VibBins = 64

	vibL0OutLen = VibBins / 2 // 32 after stride-2 Conv1D(k=5, s=2, p=2)
	vibL1OutLen = VibBins / 4 // 16 after stride-2 DWConv1D(k=3, s=2, p=1)
)

// VibWorkspace holds pre-allocated scratch buffers for 0-alloc IMUVibNet-1D inference.
type VibWorkspace struct {
	qBuf   [20 * vibL0OutLen]int8
	h0     [20 * vibL0OutLen]float32
	h1     [20 * vibL1OutLen]float32
	h2     [28 * vibL1OutLen]float32
	h3     [28 * vibL1OutLen]float32
	h4     [32 * vibL1OutLen]float32
	pooled [64]float32
	emb    [VibEmbedDim]float32
	logits [VibNumClasses]float32
}

// VibResult holds one zero-allocation IMUVibNet-1D classification and 16D SupCon embedding.
type VibResult struct {
	ClassIdx   int                    `json:"class_idx"`
	Label      string                 `json:"label"`
	Confidence float32                `json:"confidence"`
	Embedding  [VibEmbedDim]float32   `json:"-"`
	Logits     [VibNumClasses]float32 `json:"-"`
	Valid      bool                   `json:"valid"`
}

// ValidateIMUVibNet verifies the canonical 7-layer Domain 17 IMUVibNet-1D topology.
func ValidateIMUVibNet(m *CZMLModel) error {
	if m == nil || len(m.Layers) != 7 || len(m.Labels) != VibNumClasses {
		return fmt.Errorf("%w: expected 7 IMUVibNet layers and %d labels", ErrInvalidCZML, VibNumClasses)
	}
	want := [7]struct {
		op         uint8
		ic, oc     uint16
		k, s, d, p uint8
		checkConv  bool
	}{
		{opConv1D, VibChannels, 20, 5, 2, 1, 2, true},
		{opDepthwiseConv1D, 20, 20, 3, 2, 1, 1, true},
		{opPointwiseConv1D, 20, 28, 1, 1, 1, 0, false},
		{opDepthwiseConv1D, 28, 28, 3, 1, 2, 2, true},
		{opPointwiseConv1D, 28, 32, 1, 1, 1, 0, false},
		{opLinear, 64, VibEmbedDim, 1, 1, 1, 0, false},
		{opLinear, 64, VibNumClasses, 1, 1, 1, 0, false},
	}
	for i, w := range want {
		ly := m.Layers[i]
		if ly.OpType != w.op || ly.InChannels != w.ic || ly.OutChannels != w.oc {
			return fmt.Errorf("%w: unexpected IMUVibNet layer %d dims", ErrInvalidCZML, i)
		}
		if w.checkConv && (ly.KernelSize != w.k || ly.Stride != w.s || ly.Dilation != w.d || ly.Pad != w.p) {
			return fmt.Errorf("%w: unexpected IMUVibNet layer %d conv params", ErrInvalidCZML, i)
		}
	}
	return nil
}

// InferVib runs zero-allocation INT8 IMUVibNet-1D inference on [4][64] log-FFT spectra (Domain 17).
func InferVib(m *CZMLModel, ws *VibWorkspace, spec *[VibChannels * VibBins]float32) VibResult {
	var res VibResult
	if m == nil || ws == nil || spec == nil || len(m.Layers) != 7 || len(m.Labels) != VibNumClasses {
		return res
	}
	ls := m.Layers
	runConv1D(ws.h0[:], spec[:], ws.qBuf[:], VibBins, &ls[0])
	runDepthwiseConv1D(ws.h1[:], ws.h0[:], ws.qBuf[:], vibL0OutLen, &ls[1])
	runPointwiseConv1D(ws.h2[:], ws.h1[:], ws.qBuf[:], vibL1OutLen, &ls[2])
	runDepthwiseConv1D(ws.h3[:], ws.h2[:], ws.qBuf[:], vibL1OutLen, &ls[3])
	runPointwiseConv1D(ws.h4[:], ws.h3[:], ws.qBuf[:], vibL1OutLen, &ls[4])
	poolAvgMax1D(ws.pooled[:], ws.h4[:], 32, vibL1OutLen)
	runLinear(ws.emb[:], ws.pooled[:], ws.qBuf[:], &ls[5])
	normalizeEmbed16(&ws.emb)
	runLinear(ws.logits[:], ws.pooled[:], ws.qBuf[:], &ls[6])

	clsIdx, conf := softmaxArgmaxTemp(ws.logits[:], m.TempFine)
	res.ClassIdx = clsIdx
	res.Label = m.Labels[clsIdx]
	res.Confidence = conf
	res.Embedding = ws.emb
	res.Logits = ws.logits
	res.Valid = true
	return res
}

// CosineSimilarity16 computes cosine similarity in [-1, 1] between two 16D embeddings (0 allocs).
func CosineSimilarity16(a, b [VibEmbedDim]float32) float32 {
	var dot, normA, normB float64
	for i := range VibEmbedDim {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		normA += fa * fa
		normB += fb * fb
	}
	denom := math.Sqrt(normA * normB)
	if denom <= 1e-12 {
		return 0
	}
	return clampRange(float32(dot/denom), -1.0, 1.0)
}

func normalizeEmbed16(v *[VibEmbedDim]float32) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if n := math.Sqrt(sum); n > 1e-8 {
		inv := float32(1.0 / n)
		for i := range VibEmbedDim {
			v[i] *= inv
		}
	}
}
