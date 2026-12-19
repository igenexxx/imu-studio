package imuengine

import (
	"fmt"
	"math"
)

const (
	autoMagWindowCap    = 15
	autoMagFastLockMin  = 4
	autoMagMaxStdUT     = float32(3.0)
	autoMagMinMeanUT    = float32(20.0)
	autoMagMaxMeanUT    = float32(75.0)
	autoGyroQuietRadS   = float32(0.08)
	autoGyroQuietDynG   = float32(0.03)
	autoGyroQuietTicks  = 100
	autoGyroBlendWeight = float32(0.20)
	magAlertMinDeltaUT  = float32(4.0)
	magWarnMinDeltaUT   = float32(3.0)
)

// IsStrongMagAnomaly reports a high-confidence magnetic ALERT only when raw
// field deviation >= 40 uT or when IMUMagAnomalyAE (Z >= 5.0) coincides with a
// physically measurable disturbance (>= 4 uT delta or field distortion).
func IsStrongMagAnomaly(mag MagneticSnapshot) bool {
	if mag.DeltaNormUT >= 40.0 {
		return true
	}
	physDisturbed := mag.DeltaNormUT >= magAlertMinDeltaUT || mag.FieldDistorted
	return physDisturbed && mag.Anomaly.Valid && mag.Anomaly.IsAnomaly && mag.Anomaly.AnomalyZ >= 5.0
}

// IsMagDistortedWarn reports a moderate magnetic WARN when field distortion or
// >= 15 uT delta is present, or when IMUMagAnomalyAE flags an anomaly with >= 3 uT delta.
func IsMagDistortedWarn(mag MagneticSnapshot) bool {
	if mag.FieldDistorted || mag.DeltaNormUT >= 15.0 {
		return true
	}
	return mag.DeltaNormUT >= magWarnMinDeltaUT && mag.Anomaly.Valid && mag.Anomaly.IsAnomaly
}

func isStrongMagAnomaly(mag MagneticSnapshot) bool { return IsStrongMagAnomaly(mag) }
func isMagDistortedWarn(mag MagneticSnapshot) bool { return IsMagDistortedWarn(mag) }

// autoBaselineState locks ambient room geomagnetic magnitude/dip when uncalibrated
// and tracks quiet-desk session gyroscope zero-rate bias without persistent writes.
type autoBaselineState struct {
	magNorms     [autoMagWindowCap]float32
	magDips      [autoMagWindowCap]float32
	magHead      int
	magCount     int
	magLocked    bool
	refineCount  int
	refineDone   bool
	baseDipAuto  float32
	gyroSum      [3]float64
	gyroCount    int
	autoGyroBias [3]float32
	gyroLocked   bool
}

func (b *autoBaselineState) reset() { *b = autoBaselineState{} }

func (b *autoBaselineState) effectiveGyroBias(stored [3]float32) [3]float32 {
	if stored != [3]float32{} {
		return stored
	}
	return b.autoGyroBias
}

func (b *autoBaselineState) observeQuietGyro(rawGyro [3]float32, dynNorm float32, stored [3]float32) {
	if stored != [3]float32{} || norm3(rawGyro) >= autoGyroQuietRadS || dynNorm >= autoGyroQuietDynG {
		b.gyroCount = 0
		b.gyroSum = [3]float64{}
		return
	}
	for i := range 3 {
		b.gyroSum[i] += float64(rawGyro[i])
	}
	b.gyroCount++
	if b.gyroCount < autoGyroQuietTicks {
		return
	}
	var mean [3]float32
	for i := range 3 {
		mean[i] = float32(b.gyroSum[i] / autoGyroQuietTicks)
	}
	if !b.gyroLocked {
		b.autoGyroBias = mean
		b.gyroLocked = true
	} else {
		keep := float32(1.0) - autoGyroBlendWeight
		for i := range 3 {
			b.autoGyroBias[i] = keep*b.autoGyroBias[i] + autoGyroBlendWeight*mean[i]
		}
	}
	b.gyroSum = [3]float64{}
	b.gyroCount = 0
}

func (e *Engine) observeAutoMagBaselineLocked(magNorm, dipDeg float32) {
	if e.mag.snapshot.Calibrated || math.IsNaN(float64(magNorm)) || math.IsInf(float64(magNorm), 0) || magNorm <= 0 {
		return
	}
	b := &e.base
	if b.magLocked {
		if b.refineDone {
			return
		}
		if absF32(magNorm-e.mag.snapshot.EarthBaseUT) >= autoMagMaxStdUT ||
			magNorm < autoMagMinMeanUT || magNorm > autoMagMaxMeanUT {
			b.refineDone = true
			return
		}
		b.pushMagSample(magNorm, dipDeg)
		b.refineCount++
		mean, _, meanDip := b.windowStats()
		e.mag.snapshot.EarthBaseUT = mean
		b.baseDipAuto = meanDip
		if b.refineCount >= autoMagWindowCap {
			b.refineDone = true
		}
		e.refreshFieldDistortionLocked(magNorm)
		return
	}

	b.pushMagSample(magNorm, dipDeg)
	if b.magCount < autoMagFastLockMin {
		return
	}
	mean, std, meanDip := b.windowStats()
	if std < autoMagMaxStdUT && mean >= autoMagMinMeanUT && mean <= autoMagMaxMeanUT {
		b.magLocked = true
		b.refineCount = b.magCount
		b.baseDipAuto = meanDip
		e.mag.snapshot.EarthBaseUT = mean
		e.mag.peakDeltaUT = 0
		e.tel.autoBaseDone = true
		if b.refineCount >= autoMagWindowCap {
			b.refineDone = true
		}
		e.refreshFieldDistortionLocked(magNorm)
	}
}

func (b *autoBaselineState) pushMagSample(normUT, dipDeg float32) {
	b.magNorms[b.magHead], b.magDips[b.magHead] = normUT, dipDeg
	b.magHead = (b.magHead + 1) % autoMagWindowCap
	if b.magCount < autoMagWindowCap {
		b.magCount++
	}
}

func (b *autoBaselineState) windowStats() (mean, std, meanDip float32) {
	if b.magCount == 0 {
		return 0, 0, 0
	}
	start := (b.magHead - b.magCount + autoMagWindowCap) % autoMagWindowCap
	var sumN, sumD float64
	for i := range b.magCount {
		idx := (start + i) % autoMagWindowCap
		sumN += float64(b.magNorms[idx])
		sumD += float64(b.magDips[idx])
	}
	n := float64(b.magCount)
	m := sumN / n
	var varSum float64
	for i := range b.magCount {
		d := float64(b.magNorms[(start+i)%autoMagWindowCap]) - m
		varSum += d * d
	}
	return float32(m), float32(math.Sqrt(varSum / n)), float32(sumD / n)
}

func (e *Engine) refreshFieldDistortionLocked(magNorm float32) {
	earthBase := e.mag.snapshot.EarthBaseUT
	if earthBase <= 0 {
		earthBase = defaultEarthBaseUT
	}
	distorted := absF32(magNorm-earthBase) > fieldDistortDeltaUT || magNorm < fieldDistortMinUT || magNorm > fieldDistortMaxUT
	e.mag.snapshot.FieldDistorted, e.tel.attitude.FieldDistorted = distorted, distorted
}

// DiagnoseSnapshot generates plain-English actionable guidance for vibration,
// magnetic field, tamper sentinel, and highest-priority next step.
func DiagnoseSnapshot(
	vib VibrationSnapshot, mag MagneticSnapshot, tamper TamperSnapshot, shaper ShaperRecommendation,
) DiagnosisSnapshot {
	grade := nonEmpty(vib.Metrics.ISOGrade, "A")
	return DiagnosisSnapshot{
		VibAdvice:    diagnoseVibration(grade, vib, shaper),
		MagAdvice:    diagnoseMagnetic(mag),
		TamperAdvice: diagnoseTamper(tamper),
		NextAction:   pickNextAction(grade, mag, tamper, shaper),
	}
}

func diagnoseVibration(grade string, vib VibrationSnapshot, shaper ShaperRecommendation) string {
	switch grade {
	case "D", "F":
		return fmt.Sprintf("Severe %.1f Hz fault (ISO %s, %.2f mm/s) — inspect bearings, mounts, or slow machine.", vib.Metrics.PeakFreqHz, grade, vib.Metrics.RMSVelMMs)
	case "C":
		if vib.ML.Label == "3DPrinter_Resonance" || shaper.ShaperFreqHz >= 20 {
			return fmt.Sprintf("Elevated %.1f Hz resonance (ISO C) — try %s shaper @ %.1f Hz (max %d mm/s^2).", vib.Metrics.PeakFreqHz, shaper.RecommendedShaper, shaper.ShaperFreqHz, shaper.MaxAccelMMs2)
		}
		return fmt.Sprintf("Elevated %.1f Hz vibration (ISO C) — check fan balance, belts, or loose bolts.", vib.Metrics.PeakFreqHz)
	case "B":
		return "Acceptable vibration (ISO B) — save a Machine Baseline to track wear over time."
	default:
		return "Smooth surface or idle machine (ISO A) — no vibration faults detected."
	}
}

func diagnoseMagnetic(mag MagneticSnapshot) string {
	switch {
	case isStrongMagAnomaly(mag):
		return fmt.Sprintf("Strong magnetic source (d%.1f uT: %s) — sweep slowly in 2 cm steps to pinpoint.", mag.DeltaNormUT, nonEmpty(mag.Anomaly.FaultReason, "nearby dipole"))
	case isMagDistortedWarn(mag):
		return fmt.Sprintf("Magnetic distortion (d%.1f uT) — move away from steel/cables or press Tare.", mag.DeltaNormUT)
	case !mag.Calibrated:
		return "Ambient room field locked — run Figure-8 Mag Cal for true compass heading."
	default:
		return "Clean geomagnetic field — tilt-compensated compass heading is reliable."
	}
}

func diagnoseTamper(tamper TamperSnapshot) string {
	switch {
	case tamper.Armed && (tamper.STALTATriggered || tamper.ML.TamperRisk >= 0.60):
		return fmt.Sprintf("Tamper alert (%s, %.2fg) — inspect device and review BlackBox capture.", nonEmpty(tamper.ML.Label, "Motion"), tamper.PeakDynG)
	case tamper.Armed:
		return "Tamper Sentinel armed and quiet — pre-trigger BlackBox recorder standing by."
	default:
		return "Tamper Sentinel disarmed — arm before leaving hardware unattended."
	}
}

func pickNextAction(grade string, mag MagneticSnapshot, tamper TamperSnapshot, shaper ShaperRecommendation) string {
	switch {
	case tamper.Armed && (tamper.STALTATriggered || tamper.ML.TamperRisk >= 0.60):
		return "Inspect tamper alert and review saved BlackBox capture"
	case grade == "D" || grade == "F":
		return "Inspect mechanical fault or reduce machine speed"
	case isStrongMagAnomaly(mag):
		return "Pinpoint magnetic source or press Tare to zero offset"
	case grade == "C":
		return fmt.Sprintf("Apply %s shaper @ %.1f Hz or balance rotor", shaper.RecommendedShaper, shaper.ShaperFreqHz)
	case isMagDistortedWarn(mag):
		return "Move away from ferrous metal or press Tare"
	case !mag.Calibrated:
		return "Run Figure-8 Mag Cal or save a Machine Baseline"
	default:
		return "All nominal — save a Machine Baseline or run a Guided Mission"
	}
}
