package imuengine

import (
	"fmt"
	"math"
	"slices"
	"time"

	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

func (e *Engine) updateMagneticLocked(
	now time.Time, rawMag, magBody [3]float32, gyroNorm, dynNorm, tempC float32,
) bool {
	if e.mag.calActive {
		e.dsp.magCal.Observe(rawMag[0], rawMag[1], rawMag[2])
		e.mag.snapshot.CalQualityPct = e.dsp.magCal.QualityPct()
		e.mag.snapshot.OctantsMask = e.dsp.magCal.OctantsMask()
	}

	magNorm := norm3(magBody)
	e.observeAutoMagBaselineLocked(magNorm, e.tel.attitude.DipDeg)
	deltaVec, deltaNorm := e.magDeltaLocked(magBody, magNorm)
	if deltaNorm > e.mag.peakDeltaUT {
		e.mag.peakDeltaUT = deltaNorm
	} else {
		e.mag.peakDeltaUT *= 0.995
	}

	var gradDBdt float32
	if e.mag.hasPrevMag {
		diff := [3]float32{
			magBody[0] - e.mag.prevMag[0],
			magBody[1] - e.mag.prevMag[1],
			magBody[2] - e.mag.prevMag[2],
		}
		gradDBdt = norm3(diff) * 10.0
	}
	e.mag.prevMag = magBody
	e.mag.hasPrevMag = true

	e.mag.normHist[e.mag.normIdx] = magNorm
	e.mag.normIdx = (e.mag.normIdx + 1) % magStatWindowCap
	if e.mag.normCount < magStatWindowCap {
		e.mag.normCount++
	}
	e.mag.headHist[e.mag.headIdx] = e.tel.attitude.MagHeadingDeg
	e.mag.headIdx = (e.mag.headIdx + 1) % magStatWindowCap
	if e.mag.headCount < magStatWindowCap {
		e.mag.headCount++
	}
	e.mag.deltaHist[e.mag.deltaIdx] = deltaNorm
	e.mag.deltaIdx = (e.mag.deltaIdx + 1) % magHistoryCap
	if e.mag.deltaCount < magHistoryCap {
		e.mag.deltaCount++
	}

	rollingStd, acRipple := ringStdAndRipple(e.mag.normHist[:], e.mag.normIdx, e.mag.normCount)
	headJitter := ringHeadingSpread(e.mag.headHist[:], e.mag.headCount)
	snr := deltaNorm / max(float32(0.5), rollingStd)
	horiz := float32(math.Hypot(float64(magBody[0]), float64(magBody[1])))

	baseDip := e.tel.cal.Mag.BaseDipDeg
	if !e.mag.snapshot.Calibrated {
		if e.base.magLocked {
			baseDip = e.base.baseDipAuto
		} else {
			baseDip = e.tel.attitude.DipDeg
		}
	}
	in := imuml.MagFeatureInput{
		MagFieldInput: imuml.MagFieldInput{
			MagNormUT: magNorm, EarthBaseUT: e.mag.snapshot.EarthBaseUT,
			Bx: magBody[0], By: magBody[1], Bz: magBody[2],
			DBx: deltaVec[0], DBy: deltaVec[1], DBz: deltaVec[2],
		},
		MagDynamicsInput: imuml.MagDynamicsInput{
			VecDeltaNormUT: deltaNorm, GradDBdt: gradDBdt, RollingStdUT: rollingStd,
			DipDeg: e.tel.attitude.DipDeg, BaseDipDeg: baseDip,
			HeadingJitterDeg: headJitter, ACRippleUT: acRipple,
			PeakDeltaUT: e.mag.peakDeltaUT, HorizNormUT: horiz, VertUT: magBody[2], SNRRatio: snr,
		},
		MagContextInput: imuml.MagContextInput{
			GyroNormRadS: gyroNorm, AccelDynG: dynNorm,
			IsCalibrated: true, TempC: resolveMLTempC(tempC),
		},
	}
	imuml.ExtractMagFeatures(&in, &e.ml.magFeat)

	if e.deps.suite != nil && e.deps.suite.MagAE != nil {
		e.mag.snapshot.Anomaly = imuml.InferMagAnomaly(e.deps.suite.MagAE, &e.ml.magWS, &e.ml.magFeat)
	} else {
		e.mag.snapshot.Anomaly = fallbackMagInfer(
			deltaNorm, gradDBdt, acRipple, e.mag.snapshot.FieldDistorted, e.mag.snapshot.Calibrated,
		)
	}
	e.mag.snapshot.NormUT = magNorm
	e.mag.snapshot.DeltaNormUT = deltaNorm
	warmingUp := !e.mag.snapshot.Calibrated && !e.base.magLocked
	magAlert := !warmingUp && isStrongMagAnomaly(e.mag.snapshot)
	if magAlert {
		e.emitEventLocked(
			now, EventMagAnomaly, "ALERT", "", deltaNorm,
			fmt.Sprintf("Delta %.1f uT — %s", deltaNorm, nonEmpty(e.mag.snapshot.Anomaly.FaultReason, "Magnetic anomaly")),
		)
	}
	return magAlert
}

func (e *Engine) magDeltaLocked(magBody [3]float32, magNorm float32) ([3]float32, float32) {
	if e.mag.tared {
		dv := [3]float32{
			magBody[0] - e.mag.tareVec[0],
			magBody[1] - e.mag.tareVec[1],
			magBody[2] - e.mag.tareVec[2],
		}
		return dv, norm3(dv)
	}
	earthBase := e.mag.snapshot.EarthBaseUT
	if earthBase <= 0 {
		earthBase = defaultEarthBaseUT
	}
	deltaScalar := absF32(magNorm - earthBase)
	if magNorm < 1e-4 {
		return [3]float32{}, deltaScalar
	}
	scale := (magNorm - earthBase) / magNorm
	return [3]float32{magBody[0] * scale, magBody[1] * scale, magBody[2] * scale}, deltaScalar
}

func (e *Engine) updateTamperLocked(
	now time.Time, dynG, gyroRadS [3]float32, dynNorm, gyroNorm float32,
) *imustore.TamperEvent {
	ratio, triggered := e.dsp.stalta.Update(dynNorm)
	e.tamper.snapshot.STALTA = ratio
	e.tamper.snapshot.STALTATriggered = triggered
	if dynNorm > e.tamper.snapshot.PeakDynG {
		e.tamper.snapshot.PeakDynG = dynNorm
	} else {
		e.tamper.snapshot.PeakDynG *= 0.996
	}

	e.tamper.seismoHist[e.tamper.seismoIdx] = signedMaxAxis(dynG)
	e.tamper.seismoIdx = (e.tamper.seismoIdx + 1) % seismoHistoryCap
	if e.tamper.seismoCount < seismoHistoryCap {
		e.tamper.seismoCount++
	}

	if e.tel.tickCount%tamperDecimateTicks == 0 {
		e.tamper.ring.Push(imuml.TamperTick{
			DAxG: dynG[0], DAyG: dynG[1], DAzG: dynG[2],
			GxRadS: gyroRadS[0], GyRadS: gyroRadS[1], GzRadS: gyroRadS[2],
		})
		if e.tamper.ring.Ready() {
			e.tamper.ring.ExtractTensor(&e.ml.tamperIn)
			var res imuml.TamperResult
			if e.deps.suite != nil && e.deps.suite.TamperNet != nil {
				res = imuml.InferTamper(e.deps.suite.TamperNet, &e.ml.tamperWS, &e.ml.tamperIn)
			} else {
				res = fallbackTamperInfer(ratio, triggered, dynNorm, gyroNorm)
			}
			res.TamperRisk = clamp01(res.TamperRisk * e.tel.cfg.TamperSensitivity)
			e.tamper.snapshot.ML = res
		}
	}

	if !e.tamper.snapshot.Armed {
		return nil
	}
	alert := triggered || e.tamper.snapshot.ML.TamperRisk >= 0.60
	if !alert {
		return nil
	}
	if e.tamper.hasLogged && e.tel.simTimeSec-e.tamper.lastLogSec < tamperDebounceSec {
		return nil
	}
	e.tamper.hasLogged = true
	e.tamper.lastLogSec = e.tel.simTimeSec

	kind := nonEmpty(e.tamper.snapshot.ML.Label, "Seismic_Alert")
	conf := max(e.tamper.snapshot.ML.TamperRisk, e.tamper.snapshot.ML.Confidence)
	ev := imustore.TamperEvent{
		Timestamp:  now.UTC().Format(time.RFC3339),
		Kind:       kind,
		Confidence: conf,
		PeakG:      dynNorm,
		STALTA:     ratio,
		Detail:     fmt.Sprintf("Peak %.2fg, STA/LTA %.1fx", dynNorm, ratio),
	}
	e.tamper.events = append([]imustore.TamperEvent{ev}, e.tamper.events...)
	if len(e.tamper.events) > imustore.MaxLogEntries {
		e.tamper.events = e.tamper.events[:imustore.MaxLogEntries]
	}
	e.emitEventLocked(now, EventTamperAlert, "ALERT", "", dynNorm, ev.Detail)
	return &ev
}

func (e *Engine) updateGForceLocked(now time.Time, dynG [3]float32, dynNorm float32, dtMs int) *imudsp.ShockEvent {
	lonG, latG := dynG[0], dynG[1]
	totalG := float32(math.Hypot(float64(latG), float64(lonG)))
	g := &e.gforce.snapshot
	g.LatG = latG
	g.LongG = lonG
	g.TotalG = totalG
	g.MaxLatG = max(g.MaxLatG, absF32(latG))
	g.MaxAccG = max(g.MaxAccG, max(float32(0), lonG))
	g.MaxBrkG = max(g.MaxBrkG, max(float32(0), -lonG))
	g.MaxTotalG = max(g.MaxTotalG, totalG)

	e.gforce.trail[e.gforce.trailIdx] = [2]float32{latG, lonG}
	e.gforce.trailIdx = (e.gforce.trailIdx + 1) % gforceTrailCap
	if e.gforce.trailCount < gforceTrailCap {
		e.gforce.trailCount++
	}

	if ev, ok := e.dsp.shock.Update(dynG, dynNorm, dtMs); ok {
		e.gforce.shocks = append([]imudsp.ShockEvent{ev}, e.gforce.shocks...)
		if len(e.gforce.shocks) > gforceShocksCap {
			e.gforce.shocks = e.gforce.shocks[:gforceShocksCap]
		}
		e.emitEventLocked(
			now, EventDropShock, "ALERT", "", ev.PeakG,
			fmt.Sprintf("Impact %.2fg (%s, %dms)", ev.PeakG, ev.Axis, ev.DurationMs),
		)
		return &ev
	}
	return nil
}

func (e *Engine) updateKnockLocked(now time.Time, dynG [3]float32, dtMs int) []float32 {
	var jerkG float32
	if e.tel.hasPrevDyn {
		diff := [3]float32{
			dynG[0] - e.tel.prevDynG[0],
			dynG[1] - e.tel.prevDynG[1],
			dynG[2] - e.tel.prevDynG[2],
		}
		jerkG = norm3(diff)
	}
	e.tel.prevDynG = dynG
	e.tel.hasPrevDyn = true
	e.knock.knockTimeMs += int64(dtMs)

	_, seqDone, intervals := e.dsp.knock.Observe(jerkG, e.knock.knockTimeMs)
	if !seqDone || len(intervals) == 0 {
		return nil
	}
	e.knock.snapshot.LastIntervals = slices.Clone(intervals)
	if e.knock.snapshot.Enrolling {
		e.knock.snapshot.Template = slices.Clone(intervals)
		e.knock.snapshot.Enrolled = true
		e.knock.snapshot.Enrolling = false
		return slices.Clone(intervals)
	}
	if e.knock.snapshot.Enrolled && len(e.knock.snapshot.Template) > 0 {
		score, matched := e.dsp.knock.MatchPattern(intervals, e.knock.snapshot.Template)
		e.knock.snapshot.LastScore = score
		e.knock.snapshot.Matched = matched
		if matched {
			e.knock.snapshot.MatchCount++
			e.knock.snapshot.LastMatchAt = now.UTC().Format(time.RFC3339)
			e.emitEventLocked(now, EventKnockMatch, "INFO", "", score, fmt.Sprintf("Secret knock matched (score %.2f)", score))
		}
	}
	return nil
}

func resolveMLTempC(tempC float32) float32 {
	if tempC <= 0 {
		return 30.0
	}
	return tempC
}

func signedMaxAxis(v [3]float32) float32 {
	best := v[0]
	if absF32(v[1]) > absF32(best) {
		best = v[1]
	}
	if absF32(v[2]) > absF32(best) {
		best = v[2]
	}
	return best
}

func ringStdAndRipple(buf []float32, head, count int) (float32, float32) {
	if count < 2 {
		return 0, 0
	}
	capN := len(buf)
	start := (head - count + capN) % capN
	var sum float64
	for i := range count {
		sum += float64(buf[(start+i)%capN])
	}
	mean := sum / float64(count)
	var varSum, diffSum float64
	prev := float64(buf[start])
	for i := range count {
		cur := float64(buf[(start+i)%capN])
		d := cur - mean
		varSum += d * d
		if i > 0 {
			diffSum += math.Abs(cur - prev)
		}
		prev = cur
	}
	std := float32(math.Sqrt(varSum / float64(count)))
	ripple := float32(diffSum / float64(count-1))
	return std, ripple
}

func ringHeadingSpread(buf []float32, count int) float32 {
	if count < 2 {
		return 0
	}
	var sumSin, sumCos float64
	for i := range count {
		rad := float64(buf[i]) * math.Pi / 180.0
		sumSin += math.Sin(rad)
		sumCos += math.Cos(rad)
	}
	r := math.Hypot(sumSin, sumCos) / float64(count)
	r = max(1e-6, min(1.0, r))
	return float32(math.Sqrt(-2.0*math.Log(r)) * 180.0 / math.Pi)
}
