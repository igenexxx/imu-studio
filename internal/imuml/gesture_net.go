package imuml

const (
	// GestureNumClasses is the canonical IMUGestureNet-1D motion-gesture taxonomy size (Domain 22).
	GestureNumClasses = 10
	// GestureEmbedDim is the L2-normalized gesture prototype embedding dimension.
	GestureEmbedDim = 16
	// GestureChannels is the 6-DoF accel + gyro input channel count per tick.
	GestureChannels = 6
	// GestureSeqLen is the rolling temporal window length per channel.
	GestureSeqLen = 32
)

// GestureWorkspace holds pre-allocated scratch buffers for 0-alloc IMUGestureNet-1D inference.
type GestureWorkspace struct {
	qBuf   [32 * GestureSeqLen]int8
	bufA   [32 * GestureSeqLen]float32
	bufB   [32 * GestureSeqLen]float32
	pooled [64]float32
	neck   [32]float32
	emb    [GestureEmbedDim]float32
	logits [GestureNumClasses]float32
}

// GestureResult holds one zero-allocation IMUGestureNet-1D gesture prediction and 16D embedding.
type GestureResult struct {
	ClassIdx   int                        `json:"class_idx"`
	Label      string                     `json:"label"`
	Confidence float32                    `json:"confidence"`
	Embedding  [GestureEmbedDim]float32   `json:"-"`
	Logits     [GestureNumClasses]float32 `json:"-"`
	Valid      bool                       `json:"valid"`
}

var gestureLayerSpecs = [...]layerSpec{
	{opConv1D, GestureChannels, 24, 3, 1, 1, 1, true},
	{opDepthwiseConv1D, 24, 24, 3, 1, 1, 1, true},
	{opPointwiseConv1D, 24, 32, 1, 1, 1, 0, false},
	{opDepthwiseConv1D, 32, 32, 3, 1, 2, 2, true},
	{opPointwiseConv1D, 32, 32, 1, 1, 1, 0, false},
	{opLinear, 64, 32, 1, 1, 1, 0, false},
	{opLinear, 32, GestureEmbedDim, 1, 1, 1, 0, false},
	{opLinear, 32, GestureNumClasses, 1, 1, 1, 0, false},
}

// ValidateIMUGestureNet verifies the canonical 8-layer Domain 22 IMUGestureNet-1D topology.
func ValidateIMUGestureNet(m *CZMLModel) error {
	return validateLayerSpecs(m, "IMUGestureNet", GestureNumClasses, gestureLayerSpecs[:])
}

// InferGesture executes zero-allocation INT8 IMUGestureNet-1D inference on [6][32] 6-DoF gestures (Domain 22).
func InferGesture(m *CZMLModel, ws *GestureWorkspace, x *[GestureChannels * GestureSeqLen]float32) GestureResult {
	var res GestureResult
	if m == nil || ws == nil || x == nil || len(m.Layers) != len(gestureLayerSpecs) || len(m.Labels) != GestureNumClasses {
		return res
	}
	ls := m.Layers
	runConv1D(ws.bufA[:24*GestureSeqLen], x[:], ws.qBuf[:], GestureSeqLen, &ls[0])
	runDepthwiseConv1D(ws.bufB[:24*GestureSeqLen], ws.bufA[:24*GestureSeqLen], ws.qBuf[:], GestureSeqLen, &ls[1])
	runPointwiseConv1D(ws.bufA[:32*GestureSeqLen], ws.bufB[:24*GestureSeqLen], ws.qBuf[:], GestureSeqLen, &ls[2])
	runDepthwiseConv1D(ws.bufB[:32*GestureSeqLen], ws.bufA[:32*GestureSeqLen], ws.qBuf[:], GestureSeqLen, &ls[3])
	runPointwiseConv1D(ws.bufA[:32*GestureSeqLen], ws.bufB[:32*GestureSeqLen], ws.qBuf[:], GestureSeqLen, &ls[4])
	poolAvgMax1D(ws.pooled[:], ws.bufA[:32*GestureSeqLen], 32, GestureSeqLen)
	runLinear(ws.neck[:], ws.pooled[:], ws.qBuf[:], &ls[5])
	runLinear(ws.emb[:], ws.neck[:], ws.qBuf[:], &ls[6])
	normalizeEmbed16(&ws.emb)
	runLinear(ws.logits[:], ws.neck[:], ws.qBuf[:], &ls[7])

	clsIdx, conf := softmaxArgmaxTemp(ws.logits[:], m.TempFine)
	res.ClassIdx = clsIdx
	res.Label = m.Labels[clsIdx]
	res.Confidence = conf
	res.Embedding = ws.emb
	res.Logits = ws.logits
	res.Valid = true
	return res
}
