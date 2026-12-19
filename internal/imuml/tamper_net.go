package imuml

import "fmt"

const (
	// TamperNumClasses is the canonical IMUTamperNet-1D class count (Domain 18).
	TamperNumClasses = 6
	// TamperChannels is the 6-DoF gravity-free accel + gyro channel count per tick.
	TamperChannels = 6
	// TamperSeqLen is the rolling 20 Hz temporal window length (1.6 s).
	TamperSeqLen = 32

	tamperMinReadyTicks = 8
	tamperAccelScaleG   = float32(1.5)
	tamperGyroScaleRadS = float32(4.0)
)

// TamperTick holds one 20 Hz gravity-removed 6-DoF sample for IMUTamperNet-1D.
type TamperTick struct {
	DAxG, DAyG, DAzG       float32
	GxRadS, GyRadS, GzRadS float32
}

// TamperWindowRing is a zero-allocation fixed circular buffer of 32 6-DoF tamper ticks.
type TamperWindowRing struct {
	buf   [TamperSeqLen]TamperTick
	count int
	head  int
}

// Reset clears the ring buffer without allocating.
func (r *TamperWindowRing) Reset() {
	clear(r.buf[:])
	r.count = 0
	r.head = 0
}

// Len returns the number of stored ticks (0..TamperSeqLen).
func (r *TamperWindowRing) Len() int { return r.count }

// Ready reports whether at least 8 ticks have been accumulated for inference.
func (r *TamperWindowRing) Ready() bool { return r.count >= tamperMinReadyTicks }

// Push appends one 6-DoF tick, overwriting the oldest entry when full (0 allocs).
func (r *TamperWindowRing) Push(t TamperTick) {
	r.buf[r.head] = t
	r.head = (r.head + 1) % TamperSeqLen
	if r.count < TamperSeqLen {
		r.count++
	}
}

// ExtractTensor writes right-aligned chronological [6][32] normalized features into out (0 allocs).
// Gravity-free acceleration channels are scaled by 1/1.5 g and gyro channels by 1/4.0 rad/s,
// each clamped to [-1, 1].
func (r *TamperWindowRing) ExtractTensor(out *[TamperChannels * TamperSeqLen]float32) {
	if out == nil {
		return
	}
	clear(out[:])
	if r.count == 0 {
		return
	}
	start := (r.head - r.count + TamperSeqLen) % TamperSeqLen
	offset := TamperSeqLen - r.count
	for i := range r.count {
		tk := r.buf[(start+i)%TamperSeqLen]
		t := offset + i
		out[0*TamperSeqLen+t] = clampRange(tk.DAxG/tamperAccelScaleG, -1.0, 1.0)
		out[1*TamperSeqLen+t] = clampRange(tk.DAyG/tamperAccelScaleG, -1.0, 1.0)
		out[2*TamperSeqLen+t] = clampRange(tk.DAzG/tamperAccelScaleG, -1.0, 1.0)
		out[3*TamperSeqLen+t] = clampRange(tk.GxRadS/tamperGyroScaleRadS, -1.0, 1.0)
		out[4*TamperSeqLen+t] = clampRange(tk.GyRadS/tamperGyroScaleRadS, -1.0, 1.0)
		out[5*TamperSeqLen+t] = clampRange(tk.GzRadS/tamperGyroScaleRadS, -1.0, 1.0)
	}
}

// TamperWorkspace holds pre-allocated scratch buffers for 0-alloc IMUTamperNet-1D inference.
type TamperWorkspace struct {
	qBuf   [32 * TamperSeqLen]int8
	bufA   [32 * TamperSeqLen]float32
	bufB   [32 * TamperSeqLen]float32
	pooled [64]float32
	neck   [24]float32
	logits [TamperNumClasses]float32
	probs  [TamperNumClasses]float32
}

// TamperResult holds one zero-allocation IMUTamperNet-1D prediction and tamper risk score.
type TamperResult struct {
	ClassIdx   int                       `json:"class_idx"`
	Label      string                    `json:"label"`
	Confidence float32                   `json:"confidence"`
	TamperRisk float32                   `json:"tamper_risk"`
	Logits     [TamperNumClasses]float32 `json:"-"`
	Valid      bool                      `json:"valid"`
}

// ValidateIMUTamperNet verifies the canonical 7-layer Domain 18 IMUTamperNet-1D topology.
func ValidateIMUTamperNet(m *CZMLModel) error {
	if m == nil || len(m.Layers) != 7 || len(m.Labels) != TamperNumClasses {
		return fmt.Errorf("%w: expected 7 IMUTamperNet layers and %d labels", ErrInvalidCZML, TamperNumClasses)
	}
	want := [7]struct {
		op         uint8
		ic, oc     uint16
		k, s, d, p uint8
		checkConv  bool
	}{
		{opConv1D, TamperChannels, 24, 3, 1, 1, 1, true},
		{opDepthwiseConv1D, 24, 24, 3, 1, 1, 1, true},
		{opPointwiseConv1D, 24, 32, 1, 1, 1, 0, false},
		{opDepthwiseConv1D, 32, 32, 3, 1, 2, 2, true},
		{opPointwiseConv1D, 32, 32, 1, 1, 1, 0, false},
		{opLinear, 64, 24, 1, 1, 1, 0, false},
		{opLinear, 24, TamperNumClasses, 1, 1, 1, 0, false},
	}
	for i, w := range want {
		ly := m.Layers[i]
		if ly.OpType != w.op || ly.InChannels != w.ic || ly.OutChannels != w.oc {
			return fmt.Errorf("%w: unexpected IMUTamperNet layer %d dims", ErrInvalidCZML, i)
		}
		if w.checkConv && (ly.KernelSize != w.k || ly.Stride != w.s || ly.Dilation != w.d || ly.Pad != w.p) {
			return fmt.Errorf("%w: unexpected IMUTamperNet layer %d conv params", ErrInvalidCZML, i)
		}
	}
	return nil
}

// InferTamper executes zero-allocation INT8 IMUTamperNet-1D inference (Domain 18).
// TamperRisk aggregates Door_Vibration + Knock_Tap + Pickup_Theft + Drop_Shock probabilities.
func InferTamper(
	m *CZMLModel,
	ws *TamperWorkspace,
	x *[TamperChannels * TamperSeqLen]float32,
) TamperResult {
	var res TamperResult
	if m == nil || ws == nil || x == nil || len(m.Layers) != 7 || len(m.Labels) != TamperNumClasses {
		return res
	}
	ls := m.Layers
	runConv1D(ws.bufA[:24*TamperSeqLen], x[:], ws.qBuf[:], TamperSeqLen, &ls[0])
	runDepthwiseConv1D(ws.bufB[:24*TamperSeqLen], ws.bufA[:24*TamperSeqLen], ws.qBuf[:], TamperSeqLen, &ls[1])
	runPointwiseConv1D(ws.bufA[:32*TamperSeqLen], ws.bufB[:24*TamperSeqLen], ws.qBuf[:], TamperSeqLen, &ls[2])
	runDepthwiseConv1D(ws.bufB[:32*TamperSeqLen], ws.bufA[:32*TamperSeqLen], ws.qBuf[:], TamperSeqLen, &ls[3])
	runPointwiseConv1D(ws.bufA[:32*TamperSeqLen], ws.bufB[:32*TamperSeqLen], ws.qBuf[:], TamperSeqLen, &ls[4])
	poolAvgMax1D(ws.pooled[:], ws.bufA[:32*TamperSeqLen], 32, TamperSeqLen)
	runLinear(ws.neck[:], ws.pooled[:], ws.qBuf[:], &ls[5])
	runLinear(ws.logits[:], ws.neck[:], ws.qBuf[:], &ls[6])

	clsIdx, conf := softmaxProbsTemp(ws.logits[:], ws.probs[:], m.TempFine)
	res.ClassIdx = clsIdx
	res.Label = m.Labels[clsIdx]
	res.Confidence = conf
	res.TamperRisk = clamp01(ws.probs[2] + ws.probs[3] + ws.probs[4] + ws.probs[5])
	res.Logits = ws.logits
	res.Valid = true
	return res
}
