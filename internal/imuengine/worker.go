package imuengine

import (
	"context"
	"errors"
	"math"
	"time"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

// Start launches the background 100 Hz acquisition and DSP/ML worker goroutine.
func (e *Engine) Start(ctx context.Context) {
	e.life.mu.Lock()
	if e.life.running {
		e.life.mu.Unlock()
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	e.life.cancel = cancel
	e.life.running = true
	e.life.wg.Add(1)
	e.life.mu.Unlock()

	go e.sampleLoop(workerCtx)
}

// Stop cleanly cancels the background worker and waits for it to exit.
func (e *Engine) Stop() {
	e.life.mu.Lock()
	cancel := e.life.cancel
	e.life.cancel = nil
	e.life.running = false
	e.life.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	e.life.wg.Wait()
}

func (e *Engine) sampleLoop(ctx context.Context) {
	defer e.life.wg.Done()
	e.life.mu.RLock()
	rateHz := max(1, e.tel.cfg.SampleRateHz)
	e.life.mu.RUnlock()

	ticker := time.NewTicker(time.Second / time.Duration(rateHz))
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = e.StepOnce(ctx)
		}
	}
}

// StepOnce reads one IMU sample from the transport and advances all DSP, AHRS,
// FFT, ML, tamper, G-Force, and secret knock pipelines deterministically.
func (e *Engine) StepOnce(ctx context.Context) error {
	if e.deps.tr == nil {
		return errors.New("imuengine: nil transport")
	}
	e.life.ioMu.Lock()
	raw, err := e.deps.tr.ReadSample(ctx)
	e.life.ioMu.Unlock()
	if err != nil {
		return err
	}

	e.life.mu.Lock()
	tamperEv, knockTpl, pendingBB := e.processSampleLocked(raw)
	e.life.mu.Unlock()

	if tamperEv != nil && e.deps.tamperLog != nil {
		_ = e.deps.tamperLog.Append(*tamperEv)
	}
	if len(knockTpl) > 0 && e.deps.machines != nil {
		_ = e.deps.machines.SetSecretKnock(knockTpl)
	}
	if pendingBB != nil && e.deps.captures != nil {
		_, _ = e.flushBlackBoxCapture(pendingBB, false)
	}
	return nil
}

func (e *Engine) processSampleLocked(raw imudrv.RawSample) (*imustore.TamperEvent, []float32, *pendingBlackBox) {
	rateHz := float32(max(1, e.tel.cfg.SampleRateHz))
	dt := 1.0 / rateHz
	dtMs := max(1, int(math.Round(float64(dt)*1000.0)))
	e.tel.tickCount++
	e.tel.simTimeSec += float64(dt)

	now := raw.Timestamp
	if now.IsZero() {
		now = time.Now()
	}
	achievedHz := rateHz
	if !e.tel.prevTickTime.IsZero() {
		if wallDt := now.Sub(e.tel.prevTickTime).Seconds(); wallDt > 0.002 && wallDt < 0.5 {
			achievedHz = float32(1.0 / wallDt)
		}
	}
	e.tel.prevTickTime = now

	preset := e.tel.cfg.MountPreset
	accelRawG := [3]float32{
		raw.AccelMS2[0] / imudrv.GravityMS2,
		raw.AccelMS2[1] / imudrv.GravityMS2,
		raw.AccelMS2[2] / imudrv.GravityMS2,
	}
	gyroBias := e.base.effectiveGyroBias(e.tel.cal.GyroBias)
	gyroRaw := [3]float32{
		raw.GyroRadS[0] - gyroBias[0],
		raw.GyroRadS[1] - gyroBias[1],
		raw.GyroRadS[2] - gyroBias[2],
	}
	accelG := imudsp.RemapMountAxes(accelRawG, preset)
	gyroRadS := imudsp.RemapMountAxes(gyroRaw, preset)
	magCalRaw := imudsp.ApplyMagCalibration(raw.MagUT, e.tel.cal.Mag)
	magBody := imudsp.RemapMountAxes(magCalRaw, preset)

	e.updateAttitudeLocked(accelG, gyroRadS, magBody, raw.MagFresh, dt)

	gravG := e.dsp.ahrs.GravityVectorG()
	dynG := [3]float32{accelG[0] - gravG[0], accelG[1] - gravG[1], accelG[2] - gravG[2]}
	dynNorm := norm3(dynG)
	gyroNorm := norm3(gyroRadS)

	e.base.observeQuietGyro(raw.GyroRadS, dynNorm, e.tel.cal.GyroBias)
	nowMs := int64(math.Round(e.tel.simTimeSec * 1000.0))
	if e.dsp.pedo != nil {
		e.dsp.pedo.Update(dynG[2], nowMs)
	}

	magAlert := false
	if raw.MagFresh {
		magAlert = e.updateMagneticLocked(now, raw.MagUT, magBody, gyroNorm, dynNorm, raw.IMUTempC)
	}

	e.recordTelemetryLocked(now, achievedHz, accelG, dynG, gyroRadS, magBody, raw)
	e.pushVibrationSampleLocked(dynG, gyroNorm)
	vibFault := false
	if e.vib.ringCount >= imudsp.FFTSize && (!e.vib.ranOnce || e.tel.tickCount%fftStrideTicks == 0) {
		vibFault = e.updateVibrationLocked(now, rateHz)
	}

	tamperEv := e.updateTamperLocked(now, dynG, gyroRadS, dynNorm, gyroNorm)
	shockEv := e.updateGForceLocked(now, dynG, dynNorm, dtMs)
	knockTpl := e.updateKnockLocked(now, dynG, dtMs)
	e.updateEDCLabsLocked(now, nowMs, dynG, gyroRadS, e.tel.attitude.Euler.PitchDeg)

	rs := imudsp.RingSample{
		TimeS:    float32(e.tel.simTimeSec),
		AccelG:   accelG,
		GyroRadS: gyroRadS,
		MagUT:    magBody,
	}
	pendingBB := e.updateBlackBoxLocked(now, rs, tamperEv, shockEv, vibFault, magAlert, dynNorm, e.tel.latest.MagDeltaNormUT)

	e.life.verdict = ComputeHomeVerdict(
		e.tel.latest, e.tel.attitude, e.vib.snapshot, e.mag.snapshot, e.tamper.snapshot,
	)
	e.life.diagnosis = DiagnoseSnapshot(e.vib.snapshot, e.mag.snapshot, e.tamper.snapshot, e.vib.shaper)
	return tamperEv, knockTpl, pendingBB
}

func (e *Engine) updateAttitudeLocked(accelG, gyroRadS, magBody [3]float32, magFresh bool, dt float32) {
	magNorm := norm3(magBody)
	earthBase := e.mag.snapshot.EarthBaseUT
	if earthBase <= 0 {
		earthBase = defaultEarthBaseUT
	}
	distorted := absF32(magNorm-earthBase) > fieldDistortDeltaUT || magNorm < fieldDistortMinUT || magNorm > fieldDistortMaxUT

	if magFresh && !distorted {
		e.dsp.ahrs.Update9DoF(
			gyroRadS[0], gyroRadS[1], gyroRadS[2],
			accelG[0], accelG[1], accelG[2],
			magBody[0], magBody[1], magBody[2], dt,
		)
	} else {
		e.dsp.ahrs.Update6DoF(
			gyroRadS[0], gyroRadS[1], gyroRadS[2],
			accelG[0], accelG[1], accelG[2], dt,
		)
	}

	euler := e.dsp.ahrs.Euler()
	magH, trueH, dip := imudsp.TiltCompensatedHeading(
		magBody[0], magBody[1], magBody[2],
		euler.RollDeg, euler.PitchDeg, e.tel.cfg.DeclinationDeg,
	)
	e.tel.attitude = AttitudeSnapshot{
		Q:              e.dsp.ahrs.Q,
		Euler:          euler,
		MagHeadingDeg:  magH,
		TrueHeadingDeg: trueH,
		DipDeg:         dip,
		FieldDistorted: distorted,
		LevelLocked:    absF32(euler.RollDeg) <= levelLockThresholdDg && absF32(euler.PitchDeg) <= levelLockThresholdDg,
	}
	e.mag.snapshot.FieldDistorted = distorted
}

func (e *Engine) recordTelemetryLocked(
	now time.Time, achievedHz float32,
	accelG, dynG, gyroRadS, magBody [3]float32, raw imudrv.RawSample,
) {
	magNorm := norm3(magBody)
	deltaVec, deltaNorm := e.magDeltaLocked(magBody, magNorm)
	e.tel.latest = TelemetrySnapshot{
		Timestamp:      now,
		AchievedHz:     achievedHz,
		AccelG:         accelG,
		DynAccelG:      dynG,
		GyroDegS:       [3]float32{gyroRadS[0] * radToDegF32, gyroRadS[1] * radToDegF32, gyroRadS[2] * radToDegF32},
		GyroRadS:       gyroRadS,
		MagUT:          magBody,
		MagDeltaUT:     deltaVec,
		MagNormUT:      magNorm,
		MagDeltaNormUT: deltaNorm,
		EarthBaseUT:    e.mag.snapshot.EarthBaseUT,
		IMUTempC:       raw.IMUTempC,
		BoardTempC:     raw.BoardTempC,
		RailMV:         raw.RailMV,
	}
	e.tel.sampleRing[e.tel.sampleHead] = imustore.SamplePoint{
		TimeS:    float32(e.tel.simTimeSec),
		AccelG:   accelG,
		GyroRadS: gyroRadS,
		MagUT:    magBody,
	}
	e.tel.sampleHead = (e.tel.sampleHead + 1) % sampleRingCap
	if e.tel.sampleCount < sampleRingCap {
		e.tel.sampleCount++
	}
}

func (e *Engine) pushVibrationSampleLocked(dynG [3]float32, gyroNorm float32) {
	i := e.vib.ringIdx
	e.vib.axRing[i] = dynG[0]
	e.vib.ayRing[i] = dynG[1]
	e.vib.azRing[i] = dynG[2]
	e.vib.gNormRing[i] = gyroNorm
	e.vib.ringIdx = (i + 1) % imudsp.FFTSize
	if e.vib.ringCount < imudsp.FFTSize {
		e.vib.ringCount++
	}
}

func (e *Engine) updateVibrationLocked(now time.Time, rateHz float32) bool {
	e.vib.ranOnce = true
	e.runAxisFFTLocked(&e.vib.axRing, &e.vib.snapshot.SpectrumX)
	e.runAxisFFTLocked(&e.vib.ayRing, &e.vib.snapshot.SpectrumY)
	e.runAxisFFTLocked(&e.vib.azRing, &e.vib.snapshot.SpectrumZ)
	e.runAxisFFTLocked(&e.vib.gNormRing, &e.ml.fftGyro)

	for k := range imudsp.FFTBins {
		sx, sy, sz := e.vib.snapshot.SpectrumX[k], e.vib.snapshot.SpectrumY[k], e.vib.snapshot.SpectrumZ[k]
		mag := float32(math.Sqrt(float64(sx*sx + sy*sy + sz*sz)))
		e.vib.snapshot.SpectrumMag[k] = mag
		if e.vib.snapshot.PeakHoldEnabled && mag > e.vib.snapshot.PeakHold[k] {
			e.vib.snapshot.PeakHold[k] = mag
		}
		e.ml.vibSpec[0*imudsp.FFTBins+k] = imudsp.NormalizeLogFFTBin(sx, 20.0)
		e.ml.vibSpec[1*imudsp.FFTBins+k] = imudsp.NormalizeLogFFTBin(sy, 20.0)
		e.ml.vibSpec[2*imudsp.FFTBins+k] = imudsp.NormalizeLogFFTBin(sz, 20.0)
		e.ml.vibSpec[3*imudsp.FFTBins+k] = imudsp.NormalizeLogFFTBin(e.ml.fftGyro[k], 5.0)
	}

	e.vib.waterfall[e.vib.wfHead] = e.vib.snapshot.SpectrumMag
	e.vib.wfHead = (e.vib.wfHead + 1) % waterfallRowsCap
	if e.vib.wfCount < waterfallRowsCap {
		e.vib.wfCount++
	}

	e.vib.snapshot.Metrics = imudsp.ComputeVibMetrics(&e.vib.snapshot.SpectrumMag, rateHz)
	e.vib.snapshot.MetricsX = imudsp.ComputeVibMetrics(&e.vib.snapshot.SpectrumX, rateHz)
	e.vib.snapshot.MetricsY = imudsp.ComputeVibMetrics(&e.vib.snapshot.SpectrumY, rateHz)
	e.vib.snapshot.MetricsZ = imudsp.ComputeVibMetrics(&e.vib.snapshot.SpectrumZ, rateHz)

	if e.deps.suite != nil && e.deps.suite.VibNet != nil {
		e.vib.snapshot.ML = imuml.InferVib(e.deps.suite.VibNet, &e.ml.vibWS, &e.ml.vibSpec)
	} else {
		e.vib.snapshot.ML = fallbackVibInfer(e.vib.snapshot.Metrics, e.vib.snapshot.SpectrumMag)
	}

	domAxis, domMetrics := dominantAxisMetrics(
		e.vib.snapshot.MetricsX, e.vib.snapshot.MetricsY, e.vib.snapshot.MetricsZ,
	)
	e.vib.shaper = RecommendInputShaper(domAxis, domMetrics)
	e.recomputeDriftsLocked()

	grade := e.vib.snapshot.Metrics.ISOGrade
	faultMachine := ""
	for _, d := range e.vib.drifts {
		if d.Status == "FAULT" {
			faultMachine = d.Name
			break
		}
	}
	isFault := grade == "D" || grade == "F"
	if isFault || faultMachine != "" {
		e.emitEventLocked(
			now, EventVibFault, "ALERT", faultMachine, e.vib.snapshot.Metrics.RMSVelMMs,
			nonEmpty(e.vib.snapshot.ML.Label, e.vib.snapshot.Metrics.Summary),
		)
	}
	return isFault
}

func (e *Engine) runAxisFFTLocked(ring *[imudsp.FFTSize]float32, out *[imudsp.FFTBins]float32) {
	start := e.vib.ringIdx
	for i := range imudsp.FFTSize {
		e.ml.fftScratch[i] = ring[(start+i)%imudsp.FFTSize]
	}
	e.dsp.fft.ComputeMagnitude(&e.ml.fftScratch, out)
}

func dominantAxisMetrics(mx, my, mz imudsp.VibMetrics) (string, imudsp.VibMetrics) {
	if my.PeakMagG >= mx.PeakMagG && my.PeakMagG >= mz.PeakMagG {
		return "Y", my
	}
	if mz.PeakMagG >= mx.PeakMagG && mz.PeakMagG >= my.PeakMagG {
		return "Z", mz
	}
	return "X", mx
}
