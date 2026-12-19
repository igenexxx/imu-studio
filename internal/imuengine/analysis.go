package imuengine

import (
	"fmt"
	"math"

	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

const (
	shaperQuietMinHz     = float32(8.0)
	shaperQuietMinMagG   = float32(0.015)
	shaperDefaultMaxAcc  = 3000
	shaperMinAccelMMs2   = 500
	shaperMaxAccelMMs2   = 15000
	driftHealthyCosine   = float32(0.85)
	driftWarnCosine      = float32(0.65)
	driftHealthyRMSDelta = float32(25.0)
)

// RecommendInputShaper maps dominant structural resonance frequency and Q-factor
// into a Klipper-style Input Shaper recommendation (ZV, MZV, or EI).
func RecommendInputShaper(axis string, m imudsp.VibMetrics) ShaperRecommendation {
	if axis == "" {
		axis = "X"
	}
	f0 := m.PeakFreqHz
	q := m.QFactor
	damping := float32(0.10)
	if q > 0.5 {
		damping = max(float32(0.01), min(float32(0.50), 1.0/(2.0*q)))
	}
	if f0 < shaperQuietMinHz || m.PeakMagG < shaperQuietMinMagG {
		return ShaperRecommendation{
			Axis:              axis,
			DominantHz:        f0,
			DampingRatio:      damping,
			QFactor:           q,
			RecommendedShaper: "ZV",
			ShaperFreqHz:      f0,
			MaxAccelMMs2:      shaperDefaultMaxAcc,
			Summary:           fmt.Sprintf("%s axis quiet — no strong resonance detected", axis),
		}
	}

	shaper := "ZV"
	accelCoeff := float32(4.0)
	switch {
	case q > 8.0:
		shaper = "EI"
		accelCoeff = 1.85
	case q > 4.0:
		shaper = "MZV"
		accelCoeff = 2.90
	}

	rawAccel := int(math.Round(float64(accelCoeff*f0*f0)/100.0)) * 100
	maxAccel := max(shaperMinAccelMMs2, min(shaperMaxAccelMMs2, rawAccel))
	return ShaperRecommendation{
		Axis:              axis,
		DominantHz:        f0,
		DampingRatio:      damping,
		QFactor:           q,
		RecommendedShaper: shaper,
		ShaperFreqHz:      f0,
		MaxAccelMMs2:      maxAccel,
		Summary: fmt.Sprintf(
			"%s: %s @ %.1f Hz (Q=%.1f, max %d mm/s^2)",
			axis, shaper, f0, q, maxAccel,
		),
	}
}

// CompareMachines computes cosine similarity and RMS velocity drift against all
// learned MachineProfile baselines.
func CompareMachines(
	live imuml.VibResult,
	liveMetrics imudsp.VibMetrics,
	profiles []imustore.MachineProfile,
) []MachineDrift {
	if len(profiles) == 0 {
		return nil
	}
	out := make([]MachineDrift, len(profiles))
	for i, p := range profiles {
		cosSim := imuml.CosineSimilarity16(live.Embedding, p.Embedding)
		var rmsDeltaPct float32
		if p.RMSVelMMs > 1e-4 {
			rmsDeltaPct = (liveMetrics.RMSVelMMs - p.RMSVelMMs) / p.RMSVelMMs * 100.0
		} else if liveMetrics.RMSVelMMs > 0.1 {
			rmsDeltaPct = 100.0
		}
		absDelta := absF32(rmsDeltaPct)
		status := "FAULT"
		switch {
		case cosSim >= driftHealthyCosine && absDelta < driftHealthyRMSDelta:
			status = "HEALTHY"
		case cosSim >= driftWarnCosine:
			status = "DRIFT"
		}
		out[i] = MachineDrift{
			Name:        p.Name,
			CosineSim:   cosSim,
			RMSDeltaPct: rmsDeltaPct,
			BaseRMSMMs:  p.RMSVelMMs,
			LiveRMSMMs:  liveMetrics.RMSVelMMs,
			PeakHzDelta: liveMetrics.PeakFreqHz - p.PeakFreqHz,
			Status:      status,
		}
	}
	return out
}

// ComputeHomeVerdict derives the Simple Mode top-level health verdict and summary lines.
func ComputeHomeVerdict(
	tel TelemetrySnapshot,
	att AttitudeSnapshot,
	vib VibrationSnapshot,
	mag MagneticSnapshot,
	tamper TamperSnapshot,
) HomeVerdict {
	grade := vib.Metrics.ISOGrade
	if grade == "" {
		grade = "A"
	}
	v := HomeVerdict{
		Level:    "OK",
		Headline: "All Sensors Nominal",
		Subline:  fmt.Sprintf("Heading %.0f %s | Roll %+.1f Pitch %+.1f", att.TrueHeadingDeg, FormatHeadingCardinal(att.TrueHeadingDeg), att.Euler.RollDeg, att.Euler.PitchDeg),
		TempText: fmt.Sprintf("IMU %.1fC / %.0fmV", tel.IMUTempC, tel.RailMV),
		MagText:  fmt.Sprintf("%.1fuT (d%.1f)", mag.NormUT, mag.DeltaNormUT),
		VibText:  fmt.Sprintf("ISO %s %.2fmm/s", grade, vib.Metrics.RMSVelMMs),
	}

	switch {
	case tamper.Armed && (tamper.STALTATriggered || tamper.ML.TamperRisk >= 0.65):
		v.Level = "ALERT"
		v.Headline = "Tamper Motion Alert"
		v.Subline = fmt.Sprintf("%s (STA/LTA %.1fx, %.2fg)", nonEmpty(tamper.ML.Label, "Motion Detected"), tamper.STALTA, tamper.PeakDynG)
	case grade == "D" || grade == "F":
		v.Level = "ALERT"
		v.Headline = fmt.Sprintf("High Vibration (ISO %s)", grade)
		v.Subline = fmt.Sprintf("%.1f Hz / %.2f mm/s (%s)", vib.Metrics.PeakFreqHz, vib.Metrics.RMSVelMMs, nonEmpty(vib.ML.Label, vib.Metrics.Summary))
	case isStrongMagAnomaly(mag):
		v.Level = "ALERT"
		v.Headline = "Strong Magnetic Anomaly"
		v.Subline = fmt.Sprintf("Delta %.1f uT — %s", mag.DeltaNormUT, nonEmpty(mag.Anomaly.FaultReason, "Magnetic source nearby"))
	case tamper.Armed && tamper.ML.TamperRisk >= 0.35:
		v.Level = "WARN"
		v.Headline = "Elevated Seismic Activity"
		v.Subline = fmt.Sprintf("%s (risk %.0f%%)", nonEmpty(tamper.ML.Label, "Vibration"), tamper.ML.TamperRisk*100)
	case grade == "C":
		v.Level = "WARN"
		v.Headline = "Elevated Vibration (ISO C)"
		v.Subline = fmt.Sprintf("Peak %.1f Hz (%.2f mm/s)", vib.Metrics.PeakFreqHz, vib.Metrics.RMSVelMMs)
	case isMagDistortedWarn(mag):
		v.Level = "WARN"
		v.Headline = "Magnetic Field Distorted"
		v.Subline = fmt.Sprintf("Delta %.1f uT — %s", mag.DeltaNormUT, nonEmpty(mag.Anomaly.FaultReason, "Check compass surroundings"))
	case att.LevelLocked:
		v.Headline = "Level Locked & Quiet"
	}
	return v
}

// FormatHeadingCardinal maps any compass bearing in degrees into an 8-point cardinal label.
func FormatHeadingCardinal(deg float32) string {
	cardinals := [8]string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
	d := math.Mod(float64(deg), 360.0)
	if d < 0 {
		d += 360.0
	}
	idx := int(math.Floor((d+22.5)/45.0)) % 8
	return cardinals[idx]
}

// fallbackVibInfer provides deterministic physics classification and a 16D spectral embedding
// when IMUVibNet-1D .czml weights are not loaded.
func fallbackVibInfer(m imudsp.VibMetrics, spec [64]float32) imuml.VibResult {
	var emb [imuml.VibEmbedDim]float32
	var sumSq float64
	for b := range imuml.VibEmbedDim {
		var acc float32
		for j := range 4 {
			acc += imudsp.NormalizeLogFFTBin(spec[b*4+j], 20.0)
		}
		emb[b] = acc * 0.25
		sumSq += float64(emb[b]) * float64(emb[b])
	}
	if n := math.Sqrt(sumSq); n > 1e-8 {
		inv := float32(1.0 / n)
		for i := range emb {
			emb[i] *= inv
		}
	}

	clsIdx, label, conf := 0, "Quiet_Desk", float32(0.85)
	switch {
	case m.RMSVelMMs < 0.71:
		clsIdx, label, conf = 0, "Quiet_Desk", 0.90
	case m.PeakFreqHz >= 32.0 && m.QFactor >= 3.5:
		clsIdx, label, conf = 4, "3DPrinter_Resonance", 0.80
	case m.PeakFreqHz >= 18.0 && m.PeakFreqHz <= 32.0 && m.RMSVelMMs >= 1.8:
		clsIdx, label, conf = 2, "Fan_Imbalance", 0.80
	case m.PeakFreqHz >= 18.0 && m.PeakFreqHz <= 45.0:
		clsIdx, label, conf = 1, "Fan_Balanced", 0.72
	case m.RMSVelMMs >= 4.5:
		clsIdx, label, conf = 7, "Vehicle_Rough_Road", 0.70
	default:
		clsIdx, label, conf = 6, "Vehicle_Idle", 0.65
	}
	return imuml.VibResult{
		ClassIdx:   clsIdx,
		Label:      label,
		Confidence: conf,
		Embedding:  emb,
		Valid:      true,
	}
}

// fallbackTamperInfer provides deterministic tamper risk scoring when IMUTamperNet-1D is nil.
func fallbackTamperInfer(stalta float32, triggered bool, dynNorm, gyroNorm float32) imuml.TamperResult {
	clsIdx, label, risk, conf := 0, "Still_Guarded", float32(0.05), float32(0.90)
	switch {
	case dynNorm >= 1.2:
		clsIdx, label, risk, conf = 5, "Drop_Shock", 0.95, 0.88
	case gyroNorm >= 0.8 || (dynNorm >= 0.35 && gyroNorm >= 0.35):
		clsIdx, label, risk, conf = 4, "Pickup_Theft", 0.88, 0.85
	case triggered && dynNorm >= 0.25:
		clsIdx, label, risk, conf = 3, "Knock_Tap", 0.75, 0.78
	case triggered || stalta >= 3.0:
		clsIdx, label, risk, conf = 2, "Door_Vibration", 0.62, 0.72
	case dynNorm >= 0.05:
		clsIdx, label, risk, conf = 1, "Footstep_Floor", 0.28, 0.68
	}
	return imuml.TamperResult{
		ClassIdx:   clsIdx,
		Label:      label,
		Confidence: conf,
		TamperRisk: risk,
		Valid:      true,
	}
}

// fallbackMagInfer provides deterministic magnetic anomaly scoring when IMUMagAnomalyAE is nil.
func fallbackMagInfer(deltaNorm, gradDBdt, acRipple float32, distorted, calibrated bool) imuml.MagAnomalyResult {
	z := deltaNorm / 6.0
	if gradDBdt > 20.0 {
		z += 1.5
	}
	if acRipple > 5.0 {
		z += 1.2
	}
	isAnom := z >= imuml.MagAnomalyZThreshold || deltaNorm >= 20.0
	faultIdx := 0
	reason := "Ferrous metal / stud / rebar"
	switch {
	case acRipple >= 4.0:
		faultIdx, reason = 2, "AC power wire / coil ripple"
	case deltaNorm >= 35.0 || gradDBdt >= 25.0:
		faultIdx, reason = 1, "Permanent magnet / speaker / tracker"
	case !calibrated && distorted:
		faultIdx, reason = 3, "Compass distortion / uncalibrated field"
	}
	return imuml.MagAnomalyResult{
		MSE:         min(float32(1.0), (deltaNorm/80.0)*(deltaNorm/80.0)),
		AnomalyZ:    z,
		IsAnomaly:   isAnom,
		FaultIdx:    faultIdx,
		FaultReason: reason,
		Valid:       true,
	}
}

func nonEmpty(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func norm3(v [3]float32) float32 {
	return float32(math.Sqrt(float64(v[0])*float64(v[0]) + float64(v[1])*float64(v[1]) + float64(v[2])*float64(v[2])))
}
