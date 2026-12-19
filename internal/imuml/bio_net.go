package imuml

const (
	// BioNumClasses is the canonical IMUBioNet-1D biodynamic/BCG state taxonomy size (Domain 21).
	BioNumClasses = 6
	// BioChannels is the 4-channel micro-ballistocardiogram/respiration input count.
	BioChannels = 4
	// BioSeqLen is the sequence length per input channel.
	BioSeqLen = 64

	bioL0OutLen = BioSeqLen / 2 // 32 after stride-2 Conv1D(k=5, s=2, d=1, p=2)
	bioL1OutLen = BioSeqLen / 4 // 16 after stride-2 DWConv1D(k=3, s=2, d=1, p=1)
)

// BioWorkspace holds pre-allocated scratch buffers for 0-alloc IMUBioNet-1D inference.
type BioWorkspace struct {
	qBuf   [20 * bioL0OutLen]int8
	h0     [20 * bioL0OutLen]float32
	h1     [20 * bioL1OutLen]float32
	h2     [28 * bioL1OutLen]float32
	h3     [28 * bioL1OutLen]float32
	h4     [32 * bioL1OutLen]float32
	pooled [64]float32
	neck   [24]float32
	logits [BioNumClasses]float32
	qual   [1]float32
}

// BioResult holds one zero-allocation IMUBioNet-1D classification and signal quality score.
type BioResult struct {
	ClassIdx   int                    `json:"class_idx"`
	Label      string                 `json:"label"`
	Confidence float32                `json:"confidence"`
	Quality    float32                `json:"quality"`
	Logits     [BioNumClasses]float32 `json:"-"`
	Valid      bool                   `json:"valid"`
}

var bioLayerSpecs = [...]layerSpec{
	{opConv1D, BioChannels, 20, 5, 2, 1, 2, true},
	{opDepthwiseConv1D, 20, 20, 3, 2, 1, 1, true},
	{opPointwiseConv1D, 20, 28, 1, 1, 1, 0, false},
	{opDepthwiseConv1D, 28, 28, 3, 1, 2, 2, true},
	{opPointwiseConv1D, 28, 32, 1, 1, 1, 0, false},
	{opLinear, 64, 24, 1, 1, 1, 0, false},
	{opLinear, 24, BioNumClasses, 1, 1, 1, 0, false},
	{opLinear, 24, 1, 1, 1, 1, 0, false},
}

// ValidateIMUBioNet verifies the canonical 8-layer Domain 21 IMUBioNet-1D topology.
func ValidateIMUBioNet(m *CZMLModel) error {
	return validateLayerSpecs(m, "IMUBioNet", BioNumClasses, bioLayerSpecs[:])
}

// InferBio executes zero-allocation INT8 IMUBioNet-1D inference on [4][64] BCG/respiration features (Domain 21).
func InferBio(m *CZMLModel, ws *BioWorkspace, x *[BioChannels * BioSeqLen]float32) BioResult {
	var res BioResult
	if m == nil || ws == nil || x == nil || len(m.Layers) != len(bioLayerSpecs) || len(m.Labels) != BioNumClasses {
		return res
	}
	ls := m.Layers
	runConv1D(ws.h0[:], x[:], ws.qBuf[:], BioSeqLen, &ls[0])
	runDepthwiseConv1D(ws.h1[:], ws.h0[:], ws.qBuf[:], bioL0OutLen, &ls[1])
	runPointwiseConv1D(ws.h2[:], ws.h1[:], ws.qBuf[:], bioL1OutLen, &ls[2])
	runDepthwiseConv1D(ws.h3[:], ws.h2[:], ws.qBuf[:], bioL1OutLen, &ls[3])
	runPointwiseConv1D(ws.h4[:], ws.h3[:], ws.qBuf[:], bioL1OutLen, &ls[4])
	poolAvgMax1D(ws.pooled[:], ws.h4[:], 32, bioL1OutLen)
	runLinear(ws.neck[:], ws.pooled[:], ws.qBuf[:], &ls[5])
	runLinear(ws.logits[:], ws.neck[:], ws.qBuf[:], &ls[6])
	runLinear(ws.qual[:], ws.neck[:], ws.qBuf[:], &ls[7])

	clsIdx, conf := softmaxArgmaxTemp(ws.logits[:], m.TempFine)
	res.ClassIdx = clsIdx
	res.Label = m.Labels[clsIdx]
	res.Confidence = conf
	res.Quality = sigmoid32(ws.qual[0])
	res.Logits = ws.logits
	res.Valid = true
	return res
}
