package imudsp

const (
	// GestureMaxRaw caps one recorded 3D air-writing stroke at 1.8 s (@ 100 Hz).
	GestureMaxRaw = 180
	// GestureResampleLen is the fixed resampled length for IMUGestureNet-1D and LCD ribbons.
	GestureResampleLen = 32
	// GestureMinRaw is the minimum valid raw stroke duration (100 ms @ 100 Hz).
	GestureMinRaw = 10

	gesturePeakAFloor = float32(0.5)
	gesturePeakGFloor = float32(1.0)
)

// StrokeSample holds one 6-DoF dynamic acceleration + angular rate tick for air-writing.
type StrokeSample struct {
	DynG     [3]float32 `json:"dyn_g"`
	GyroRadS [3]float32 `json:"gyro_rads"`
}

// StrokeRecorder captures variable-length 3D air-writing gestures into a fixed buffer
// and projects resampled neural tensors and 2D LCD ribbons with zero heap allocations.
type StrokeRecorder struct {
	buf    [GestureMaxRaw]StrokeSample
	length int
	active bool
}

// NewStrokeRecorder constructs a clean zero-allocation StrokeRecorder.
func NewStrokeRecorder() *StrokeRecorder { return &StrokeRecorder{} }

// Start resets any previous stroke and arms the recorder for incoming 100 Hz samples.
func (r *StrokeRecorder) Start() {
	r.length = 0
	r.active = true
}

// Stop ends the active stroke recording while retaining captured samples for extraction.
func (r *StrokeRecorder) Stop() { r.active = false }

// Active reports whether the recorder is currently capturing samples.
func (r *StrokeRecorder) Active() bool { return r.active }

// Len returns the number of raw samples captured in the current or last stroke.
func (r *StrokeRecorder) Len() int { return r.length }

// Push appends one 6-DoF sample while Active. Returns false when inactive, non-finite, or full.
// Automatically disarms once GestureMaxRaw samples are recorded.
func (r *StrokeRecorder) Push(s StrokeSample) bool {
	if !r.active || r.length >= GestureMaxRaw {
		return false
	}
	if !isFinite3(s.DynG[0], s.DynG[1], s.DynG[2]) || !isFinite3(s.GyroRadS[0], s.GyroRadS[1], s.GyroRadS[2]) {
		return false
	}
	r.buf[r.length] = s
	r.length++
	if r.length >= GestureMaxRaw {
		r.active = false
	}
	return true
}

// ExtractTensorAndRibbon linearly resamples the captured stroke to 32 ticks, writes the
// IMUGestureNet-1D [6x32] CHW tensor into tensorOut (if non-nil), and integrates a
// normalized [-1..+1] 2D LCD ribbon into ribbonOut (if non-nil). Zero heap allocations.
func (r *StrokeRecorder) ExtractTensorAndRibbon(
	tensorOut *[6 * GestureResampleLen]float32,
	ribbonOut *[GestureResampleLen][2]float32,
) bool {
	if r.length < GestureMinRaw {
		return false
	}
	var res [GestureResampleLen]StrokeSample
	r.resampleLinear(&res)

	var peakA, peakG float32
	for i := range GestureResampleLen {
		for c := range 3 {
			if a := absF32(res[i].DynG[c]); a > peakA {
				peakA = a
			}
			if g := absF32(res[i].GyroRadS[c]); g > peakG {
				peakG = g
			}
		}
	}
	invA := float32(1.0) / max(peakA, gesturePeakAFloor)
	invG := float32(1.0) / max(peakG, gesturePeakGFloor)

	if tensorOut != nil {
		for i := range GestureResampleLen {
			for c := range 3 {
				tensorOut[c*GestureResampleLen+i] = clampF32(res[i].DynG[c]*invA, -1, 1)
				tensorOut[(3+c)*GestureResampleLen+i] = clampF32(res[i].GyroRadS[c]*invG, -1, 1)
			}
		}
	}
	if ribbonOut != nil {
		dt := float32(r.length) * 0.01 / float32(GestureResampleLen)
		projectRibbon2D(&res, dt, ribbonOut)
	}
	return true
}

func (r *StrokeRecorder) resampleLinear(dst *[GestureResampleLen]StrokeSample) {
	span := float32(r.length - 1)
	denom := float32(GestureResampleLen - 1)
	for i := range GestureResampleLen {
		u := float32(i) * span / denom
		i0 := int(u)
		i1 := min(i0+1, r.length-1)
		frac := u - float32(i0)
		a, b := r.buf[i0], r.buf[i1]
		for c := range 3 {
			dst[i].DynG[c] = a.DynG[c] + frac*(b.DynG[c]-a.DynG[c])
			dst[i].GyroRadS[c] = a.GyroRadS[c] + frac*(b.GyroRadS[c]-a.GyroRadS[c])
		}
	}
}

func projectRibbon2D(res *[GestureResampleLen]StrokeSample, dt float32, out *[GestureResampleLen][2]float32) {
	var axSum, azSum, gySum float32
	for i := range GestureResampleLen {
		axSum += absF32(res[i].DynG[0])
		azSum += absF32(res[i].DynG[2])
		gySum += absF32(res[i].GyroRadS[1])
	}
	useXY := axSum > 1.5*azSum && gySum < 6.0

	var accX, accY, gyrX, gyrY [GestureResampleLen]float32
	for i := range GestureResampleLen {
		if useXY {
			accX[i] = res[i].DynG[0]
			accY[i] = res[i].DynG[1]
		} else {
			accX[i] = res[i].DynG[1]
			accY[i] = res[i].DynG[2]
		}
		gyrX[i] = -res[i].GyroRadS[2]
		gyrY[i] = res[i].GyroRadS[1]
	}

	var paX, paY, pgX, pgY [GestureResampleLen]float32
	doubleIntegrateCentered(&accX, dt, &paX)
	doubleIntegrateCentered(&accY, dt, &paY)
	singleIntegrateCentered(&gyrX, dt, &pgX)
	singleIntegrateCentered(&gyrY, dt, &pgY)

	var px, py [GestureResampleLen]float32
	minX, maxX := float32(1e9), float32(-1e9)
	minY, maxY := float32(1e9), float32(-1e9)
	for i := range GestureResampleLen {
		px[i] = paX[i] + 0.35*pgX[i]
		py[i] = paY[i] + 0.35*pgY[i]
		minX, maxX = min(minX, px[i]), max(maxX, px[i])
		minY, maxY = min(minY, py[i]), max(maxY, py[i])
	}
	midX, midY := 0.5*(minX+maxX), 0.5*(minY+maxY)
	halfSpan := max(0.5*max(maxX-minX, maxY-minY), float32(1e-4))
	invSpan := float32(1.0) / halfSpan
	for i := range GestureResampleLen {
		out[i][0] = clampF32((px[i]-midX)*invSpan, -1, 1)
		out[i][1] = clampF32((py[i]-midY)*invSpan, -1, 1)
	}
}

func singleIntegrateCentered(in *[GestureResampleLen]float32, dt float32, out *[GestureResampleLen]float32) {
	var sum float32
	for i := range GestureResampleLen {
		sum += in[i]
	}
	mean := sum / float32(GestureResampleLen)
	var acc float32
	for i := range GestureResampleLen {
		acc += (in[i] - mean) * dt
		out[i] = acc
	}
}

func doubleIntegrateCentered(in *[GestureResampleLen]float32, dt float32, out *[GestureResampleLen]float32) {
	var vel [GestureResampleLen]float32
	singleIntegrateCentered(in, dt, &vel)
	singleIntegrateCentered(&vel, dt, out)
}
