package imuengine

import (
	"context"
	"errors"
	"slices"

	"imu-studio/internal/config"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

// Snapshot returns a race-free deep copy of the complete engine state.
func (e *Engine) Snapshot() EngineSnapshot {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()

	vib := e.vib.snapshot
	vib.Waterfall = copyWaterfallRing(e.vib.waterfall[:], e.vib.wfHead, e.vib.wfCount)
	vib.WaveX = copyTailF32(e.vib.axRing[:], e.vib.ringIdx, e.vib.ringCount, waveDisplayCap)
	vib.WaveY = copyTailF32(e.vib.ayRing[:], e.vib.ringIdx, e.vib.ringCount, waveDisplayCap)
	vib.WaveZ = copyTailF32(e.vib.azRing[:], e.vib.ringIdx, e.vib.ringCount, waveDisplayCap)

	mag := e.mag.snapshot
	mag.Tared = e.mag.tared
	mag.CalActive = e.mag.calActive
	mag.History = copyRingF32(e.mag.deltaHist[:], e.mag.deltaIdx, e.mag.deltaCount)

	tamper := e.tamper.snapshot
	tamper.SeismoHistory = copyRingF32(e.tamper.seismoHist[:], e.tamper.seismoIdx, e.tamper.seismoCount)
	tamper.Events = slices.Clone(e.tamper.events)

	gf := e.gforce.snapshot
	gf.Trail = copyTrailRing(e.gforce.trail[:], e.gforce.trailIdx, e.gforce.trailCount)
	gf.Shocks = slices.Clone(e.gforce.shocks)

	knock := e.knock.snapshot
	knock.Template = slices.Clone(knock.Template)
	knock.LastIntervals = slices.Clone(knock.LastIntervals)

	var machines []imustore.MachineProfile
	if e.deps.machines != nil {
		machines = e.deps.machines.Snapshot().Machines
	}

	return EngineSnapshot{
		Sensor:       e.tel.sensor,
		Telemetry:    e.tel.latest,
		Attitude:     e.tel.attitude,
		Vibration:    vib,
		Shaper:       e.vib.shaper,
		Magnetic:     mag,
		Tamper:       tamper,
		GForce:       gf,
		Machines:     machines,
		Drifts:       slices.Clone(e.vib.drifts),
		Knock:        knock,
		Verdict:      e.life.verdict,
		Calibration:  e.tel.cal,
		SimScene:     e.tel.simScene,
		AutoBaseDone: e.tel.autoBaseDone,
		Diagnosis:    e.life.diagnosis,
		BlackBox:     e.blackBoxSnapshotLocked(),
		DualShaper:   e.shaper.snapshot,
		Pedometer:    e.pedometerSnapshotLocked(),
		Tap:          e.tapSnapshotLocked(),
		Bio:          e.bioSnapshotLocked(),
		Gesture:      e.gestureSnapshotLocked(),
	}
}

// Settings returns a copy of the active engine settings.
func (e *Engine) Settings() config.Settings {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()
	return e.tel.cfg
}

// UpdateSettings sanitizes and applies new settings at runtime.
func (e *Engine) UpdateSettings(cfg config.Settings) {
	cfg.Sanitize()
	e.life.mu.Lock()
	prevPreset := e.tel.cfg.MountPreset
	e.tel.cfg = cfg
	if cfg.MountPreset != prevPreset {
		e.dsp.ahrs.Reset()
	}
	e.life.mu.Unlock()
}

// ModelsInfo returns metadata for all loaded INT8 .czml models in the suite.
func (e *Engine) ModelsInfo() []imuml.ModelInfo {
	if e.deps.suite == nil {
		return nil
	}
	return e.deps.suite.Infos()
}

// SensorInfo queries the underlying transport for hardware/SIM metadata.
func (e *Engine) SensorInfo(ctx context.Context) (imudrv.SensorInfo, error) {
	if e.deps.tr == nil {
		return imudrv.SensorInfo{}, errors.New("imuengine: nil transport")
	}
	e.life.ioMu.Lock()
	info, err := e.deps.tr.SensorInfo(ctx)
	e.life.ioMu.Unlock()
	if err != nil {
		return imudrv.SensorInfo{}, err
	}
	e.life.mu.Lock()
	e.tel.sensor = info
	e.life.mu.Unlock()
	return info, nil
}

// SetSimScene switches the active simulation scenario if the transport supports it.
func (e *Engine) SetSimScene(scene imudrv.SimScene) {
	if sc, ok := e.deps.tr.(interface{ SetScene(imudrv.SimScene) }); ok {
		sc.SetScene(scene)
	}
	e.life.mu.Lock()
	e.tel.simScene = scene
	e.life.mu.Unlock()
}

// TareAttitude zeroes Roll and Pitch at the current attitude and persists calibration.json.
func (e *Engine) TareAttitude() error {
	e.life.mu.Lock()
	e.dsp.ahrs.TareCurrent()
	e.tel.cal.TareRoll = e.dsp.ahrs.TareRoll
	e.tel.cal.TarePitch = e.dsp.ahrs.TarePitch
	e.tel.cal.UpdatedAt = ""
	cal := e.tel.cal
	e.tel.attitude.Euler = e.dsp.ahrs.Euler()
	e.tel.attitude.LevelLocked = true
	e.life.mu.Unlock()
	return imustore.SaveCalibration(e.deps.calPath, cal)
}

// ClearAttitudeTare clears Roll/Pitch tare offsets and persists calibration.json.
func (e *Engine) ClearAttitudeTare() error {
	e.life.mu.Lock()
	e.dsp.ahrs.ClearTare()
	e.tel.cal.TareRoll = 0
	e.tel.cal.TarePitch = 0
	e.tel.cal.UpdatedAt = ""
	cal := e.tel.cal
	e.tel.attitude.Euler = e.dsp.ahrs.Euler()
	e.life.mu.Unlock()
	return imustore.SaveCalibration(e.deps.calPath, cal)
}

// SetMountPreset updates the BMI270/BMM150 mount orientation preset and resets AHRS.
func (e *Engine) SetMountPreset(preset string) {
	e.life.mu.Lock()
	cfg := e.tel.cfg
	cfg.MountPreset = preset
	cfg.Sanitize()
	e.tel.cfg = cfg
	e.dsp.ahrs.Reset()
	e.life.mu.Unlock()
}

// CalibrateGyroBias averages 40 raw gyroscope samples and persists the bias vector.
func (e *Engine) CalibrateGyroBias(ctx context.Context) ([3]float32, error) {
	if e.deps.tr == nil {
		return [3]float32{}, errors.New("imuengine: nil transport")
	}
	var sum [3]float64
	e.life.ioMu.Lock()
	for range gyroCalSampleCount {
		s, err := e.deps.tr.ReadSample(ctx)
		if err != nil {
			e.life.ioMu.Unlock()
			return [3]float32{}, err
		}
		sum[0] += float64(s.GyroRadS[0])
		sum[1] += float64(s.GyroRadS[1])
		sum[2] += float64(s.GyroRadS[2])
	}
	e.life.ioMu.Unlock()

	bias := [3]float32{
		float32(sum[0] / gyroCalSampleCount),
		float32(sum[1] / gyroCalSampleCount),
		float32(sum[2] / gyroCalSampleCount),
	}
	e.life.mu.Lock()
	e.tel.cal.GyroBias = bias
	e.tel.cal.UpdatedAt = ""
	cal := e.tel.cal
	e.life.mu.Unlock()
	return bias, imustore.SaveCalibration(e.deps.calPath, cal)
}

// StartMagCal begins an online Figure-8 hard-iron/soft-iron magnetic sphere calibration.
func (e *Engine) StartMagCal() {
	e.life.mu.Lock()
	e.dsp.magCal.Start()
	e.mag.calActive = true
	e.mag.snapshot.CalActive = true
	e.mag.snapshot.CalQualityPct = 0
	e.mag.snapshot.OctantsMask = 0
	e.life.mu.Unlock()
}

// FinishMagCal finalizes the sphere fit, applies calibration, and persists calibration.json.
func (e *Engine) FinishMagCal() (imudsp.MagCalibration, error) {
	e.life.mu.Lock()
	res := e.dsp.magCal.Finish(e.tel.attitude.DipDeg)
	e.mag.calActive = false
	e.mag.snapshot.CalActive = false
	e.mag.snapshot.CalQualityPct = res.QualityPct
	e.mag.snapshot.OctantsMask = e.dsp.magCal.OctantsMask()
	if res.Calibrated {
		e.tel.cal.Mag = res
		e.tel.cal.UpdatedAt = ""
		e.mag.snapshot.Calibrated = true
		e.mag.snapshot.EarthBaseUT = res.EarthNormUT
	}
	cal := e.tel.cal
	e.life.mu.Unlock()
	if !res.Calibrated {
		return res, nil
	}
	return res, imustore.SaveCalibration(e.deps.calPath, cal)
}

// ResetCalibration restores identity magnetic, gyro, and tare calibration and persists it.
func (e *Engine) ResetCalibration() error {
	e.life.mu.Lock()
	e.tel.cal = imustore.DefaultCalibrationFile()
	e.tel.autoBaseDone = false
	e.base.reset()
	e.dsp.ahrs.ClearTare()
	e.mag.tared = false
	e.mag.tareVec = [3]float32{}
	e.mag.calActive = false
	e.mag.snapshot.CalActive = false
	e.mag.snapshot.Calibrated = false
	e.mag.snapshot.CalQualityPct = 0
	e.mag.snapshot.OctantsMask = 0
	e.mag.snapshot.EarthBaseUT = e.tel.cal.Mag.EarthNormUT
	cal := e.tel.cal
	e.life.mu.Unlock()
	return imustore.SaveCalibration(e.deps.calPath, cal)
}

// TareMagnetic locks the current calibrated magnetic vector as the zero reference.
func (e *Engine) TareMagnetic() {
	e.life.mu.Lock()
	e.mag.tareVec = e.tel.latest.MagUT
	e.mag.tared = true
	e.mag.peakDeltaUT = 0
	e.mag.snapshot.Tared = true
	e.mag.snapshot.DeltaNormUT = 0
	e.life.mu.Unlock()
}

// ClearMagneticTare removes the active magnetic vector tare.
func (e *Engine) ClearMagneticTare() {
	e.life.mu.Lock()
	e.mag.tared = false
	e.mag.tareVec = [3]float32{}
	e.mag.snapshot.Tared = false
	e.life.mu.Unlock()
}

// SetPeakHold enables or disables FFT spectrum peak-hold tracking.
func (e *Engine) SetPeakHold(on bool) {
	e.life.mu.Lock()
	e.vib.snapshot.PeakHoldEnabled = on
	e.life.mu.Unlock()
}

// ResetPeakHold clears the FFT spectrum peak-hold envelope.
func (e *Engine) ResetPeakHold() {
	e.life.mu.Lock()
	clear(e.vib.snapshot.PeakHold[:])
	e.life.mu.Unlock()
}

// SetTamperArmed arms or disarms forensic tamper event logging.
func (e *Engine) SetTamperArmed(armed bool) {
	e.life.mu.Lock()
	e.tamper.snapshot.Armed = armed
	if armed {
		e.tamper.hasLogged = false
	}
	e.life.mu.Unlock()
}

// ClearTamperEvents clears forensic tamper alerts in memory and on disk.
func (e *Engine) ClearTamperEvents() error {
	e.life.mu.Lock()
	e.tamper.events = nil
	e.tamper.snapshot.PeakDynG = 0
	e.tamper.hasLogged = false
	e.life.mu.Unlock()
	if e.deps.tamperLog == nil {
		return nil
	}
	return e.deps.tamperLog.Clear()
}

// ListTamperEvents returns up to limit newest tamper events (all if limit <= 0).
func (e *Engine) ListTamperEvents(limit int) []imustore.TamperEvent {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()
	if limit > 0 && len(e.tamper.events) > limit {
		return slices.Clone(e.tamper.events[:limit])
	}
	return slices.Clone(e.tamper.events)
}

// ResetGForce clears recorded traction-circle peak G values, trail, and shock log.
func (e *Engine) ResetGForce() {
	e.life.mu.Lock()
	e.gforce.snapshot = GForceSnapshot{}
	clear(e.gforce.trail[:])
	e.gforce.trailIdx = 0
	e.gforce.trailCount = 0
	e.gforce.shocks = nil
	e.life.mu.Unlock()
}

// StartKnockEnroll arms the secret knock matcher to record the next tap sequence.
func (e *Engine) StartKnockEnroll() {
	e.life.mu.Lock()
	e.dsp.knock.Reset()
	e.knock.snapshot.Enrolling = true
	e.knock.snapshot.Matched = false
	e.life.mu.Unlock()
}

// ClearKnock deletes the enrolled secret knock pattern from memory and disk.
func (e *Engine) ClearKnock() error {
	e.life.mu.Lock()
	e.dsp.knock.Reset()
	e.knock.snapshot = KnockSnapshot{}
	e.life.mu.Unlock()
	if e.deps.machines == nil {
		return nil
	}
	return e.deps.machines.SetSecretKnock(nil)
}
