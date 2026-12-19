package imuml

import (
	"fmt"
	"math"
)

const (
	// MagFeatDim is the canonical 24D magnetic anomaly feature vector length (Domain 19).
	MagFeatDim = 24
	// MagAnomalyZThreshold is the calibrated reconstruction-error Z-score threshold.
	MagAnomalyZThreshold float32 = 3.2
	// MagFaultGroups is the number of fault attribution feature groups in IMUMagAnomalyAE.
	MagFaultGroups = 4

	magDefaultEarthUT = float32(48.0)
)

// SSOT mapping of each of the 24 magnetic features to its fault attribution group (0..3):
//   - Group 0: [0, 1, 2, 9, 16, 19]         (6 features: Ferrous metal / stud / rebar)
//   - Group 1: [3, 4, 5, 6, 7, 8, 10]       (7 features: Permanent magnet / speaker / tracker)
//   - Group 2: [11, 15, 20, 21]             (4 features: AC power wire / coil ripple)
//   - Group 3: [12, 13, 14, 17, 18, 22, 23] (7 features: Compass distortion / uncalibrated field)
var (
	magFeatureGroup = [MagFeatDim]uint8{
		0, 0, 0, // 0..2
		1, 1, 1, 1, 1, 1, // 3..8
		0,       // 9
		1,       // 10
		2,       // 11
		3, 3, 3, // 12..14
		2,    // 15
		0,    // 16
		3, 3, // 17..18
		0,    // 19
		2, 2, // 20..21
		3, 3, // 22..23
	}
	magGroupCounts = [MagFaultGroups]float64{6, 7, 4, 7}
)

// MagFieldInput holds primary 3-axis magnetic field magnitude, baseline, and delta vectors.
type MagFieldInput struct {
	MagNormUT, EarthBaseUT float32
	Bx, By, Bz             float32
	DBx, DBy, DBz          float32
}

// MagDynamicsInput holds temporal gradient, dip/heading posture, ripple, and SNR metrics.
type MagDynamicsInput struct {
	VecDeltaNormUT, GradDBdt, RollingStdUT       float32
	DipDeg, BaseDipDeg, HeadingJitterDeg         float32
	ACRippleUT, PeakDeltaUT, HorizNormUT, VertUT float32
	SNRRatio                                     float32
}

// MagContextInput holds motion coupling, calibration state, and sensor die temperature.
type MagContextInput struct {
	GyroNormRadS, AccelDynG float32
	IsCalibrated            bool
	TempC                   float32
}

// MagFeatureInput aggregates all magnetometer and inertial context attributes for IMUMagAnomalyAE.
// Embedded domain sub-structs allow Go 1.27 promoted field literals directly on MagFeatureInput.
type MagFeatureInput struct {
	MagFieldInput
	MagDynamicsInput
	MagContextInput
}

// MagWorkspace holds pre-allocated scratch buffers for 0-alloc IMUMagAnomalyAE inference.
type MagWorkspace struct {
	qBuf  [36]int8
	b36a  [36]float32
	b18a  [18]float32
	b8    [8]float32
	b18b  [18]float32
	b36b  [36]float32
	recon [MagFeatDim]float32
}

// MagAnomalyResult holds zero-allocation autoencoder anomaly scoring and fault group attribution.
type MagAnomalyResult struct {
	MSE         float32             `json:"mse"`
	AnomalyZ    float32             `json:"anomaly_z"`
	IsAnomaly   bool                `json:"is_anomaly"`
	FaultIdx    int                 `json:"fault_idx"`
	FaultReason string              `json:"fault_reason,omitempty"`
	Recon       [MagFeatDim]float32 `json:"-"`
	Valid       bool                `json:"valid"`
}

// ExtractMagFeatures normalizes raw magnetic + inertial telemetry into [24]float32 with 0 allocations,
// matching ml-lab/imu_ml/datasets_mag.py encode_mag_features bit-for-bit.
func ExtractMagFeatures(in *MagFeatureInput, out *[MagFeatDim]float32) {
	if out == nil {
		return
	}
	clear(out[:])
	if in == nil {
		return
	}
	earthBase := in.EarthBaseUT
	if earthBase <= 0 {
		earthBase = magDefaultEarthUT
	}
	delta := in.MagNormUT - earthBase
	vecDelta := in.VecDeltaNormUT
	if vecDelta <= 0 {
		vecDelta = float32(math.Sqrt(float64(in.DBx*in.DBx + in.DBy*in.DBy + in.DBz*in.DBz)))
	}
	absDelta := float32(math.Abs(float64(delta)))
	absDip := float32(math.Abs(float64(in.DipDeg)))
	dipDelta := float32(math.Abs(float64(in.DipDeg - in.BaseDipDeg)))
	absVert := float32(math.Abs(float64(in.VertUT)))

	out[0] = clamp01(in.MagNormUT / 150.0)
	out[1] = clamp01(absDelta / 80.0)
	out[2] = clampSym01(delta, 80.0)
	out[3] = clampSym01(in.Bx, 100.0)
	out[4] = clampSym01(in.By, 100.0)
	out[5] = clampSym01(in.Bz, 100.0)
	out[6] = clampSym01(in.DBx, 50.0)
	out[7] = clampSym01(in.DBy, 50.0)
	out[8] = clampSym01(in.DBz, 50.0)
	out[9] = clamp01(vecDelta / 80.0)
	out[10] = clamp01(in.GradDBdt / 40.0)
	out[11] = clamp01(in.RollingStdUT / 20.0)
	out[12] = clamp01(absDip / 90.0)
	out[13] = clamp01(dipDelta / 45.0)
	out[14] = clamp01(in.HeadingJitterDeg / 30.0)
	out[15] = clamp01(in.ACRippleUT / 15.0)
	out[16] = clamp01(in.PeakDeltaUT / 100.0)
	out[17] = clamp01(in.HorizNormUT / 100.0)
	out[18] = clamp01(absVert / 100.0)
	out[19] = clamp01(in.SNRRatio / 10.0)
	out[20] = clamp01(in.GyroNormRadS / 4.0)
	out[21] = clamp01(in.AccelDynG / 1.0)
	out[22] = boolF32(in.IsCalibrated)
	out[23] = clamp01(in.TempC / 70.0)
}

func clampSym01(v, scale float32) float32 {
	return clampRange(v/scale, -1.0, 1.0)*0.5 + 0.5
}

// ValidateIMUMagAE verifies the canonical 6-layer symmetric autoencoder (24->36->18->8->18->36->24).
func ValidateIMUMagAE(m *CZMLModel) error {
	if m == nil || len(m.Layers) != 6 || len(m.Labels) != MagFaultGroups {
		return fmt.Errorf("%w: expected 6 IMUMagAnomalyAE layers and %d labels", ErrInvalidCZML, MagFaultGroups)
	}
	dims := [6][2]uint16{
		{MagFeatDim, 36}, {36, 18}, {18, 8},
		{8, 18}, {18, 36}, {36, MagFeatDim},
	}
	for i, d := range dims {
		ly := m.Layers[i]
		if ly.OpType != opLinear || ly.InChannels != d[0] || ly.OutChannels != d[1] {
			return fmt.Errorf("%w: unexpected IMUMagAnomalyAE layer %d dims", ErrInvalidCZML, i)
		}
	}
	return nil
}

// InferMagAnomaly executes zero-allocation INT8 IMUMagAnomalyAE inference and fault attribution (Domain 19).
func InferMagAnomaly(m *CZMLModel, ws *MagWorkspace, feat *[MagFeatDim]float32) MagAnomalyResult {
	var res MagAnomalyResult
	if m == nil || ws == nil || feat == nil || len(m.Layers) != 6 || len(m.Labels) != MagFaultGroups {
		return res
	}
	ls := m.Layers
	runLinear(ws.b36a[:], feat[:], ws.qBuf[:], &ls[0])
	runLinear(ws.b18a[:], ws.b36a[:], ws.qBuf[:], &ls[1])
	runLinear(ws.b8[:], ws.b18a[:], ws.qBuf[:], &ls[2])
	runLinear(ws.b18b[:], ws.b8[:], ws.qBuf[:], &ls[3])
	runLinear(ws.b36b[:], ws.b18b[:], ws.qBuf[:], &ls[4])
	runLinear(ws.recon[:], ws.b36b[:], ws.qBuf[:], &ls[5])

	var totalSq float64
	var groupSq [MagFaultGroups]float64
	for i := range MagFeatDim {
		d := float64(feat[i] - ws.recon[i])
		sq := d * d
		totalSq += sq
		groupSq[magFeatureGroup[i]] += sq
	}

	mse64 := totalSq / float64(MagFeatDim)
	mu := float64(m.TempFine)
	sigma := max(float64(m.TempCoarse), 1e-4)
	z64 := (mse64 - mu) / sigma

	faultIdx := bestMagFaultGroup(&groupSq)
	res.MSE = float32(mse64)
	res.AnomalyZ = float32(z64)
	res.IsAnomaly = res.AnomalyZ >= MagAnomalyZThreshold
	res.FaultIdx = faultIdx
	res.FaultReason = m.Labels[faultIdx]
	res.Recon = ws.recon
	res.Valid = true
	return res
}

func bestMagFaultGroup(groupSq *[MagFaultGroups]float64) int {
	bestIdx := 0
	bestMean := -1.0
	for g := range MagFaultGroups {
		meanSq := groupSq[g] / magGroupCounts[g]
		if meanSq > bestMean {
			bestMean = meanSq
			bestIdx = g
		}
	}
	return bestIdx
}
