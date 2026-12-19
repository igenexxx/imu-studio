package imuengine

import (
	"fmt"
	"time"

	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

const (
	tapStudThresholdUT  = float32(12.0)
	gestureCustomMinCos = float32(0.80)
)

type edcLabsState struct {
	tapBuf    *imudsp.TapCaptureBuffer
	keystroke *imudsp.KeystrokeAnalyzer
	bioBank   *imudsp.BioFilterBank
	stroke    *imudsp.StrokeRecorder

	tapWS      imuml.TapWorkspace
	tapTensor  [4 * imudsp.TapWindowLen]float32
	bioWS      imuml.BioWorkspace
	bioTensor  [4 * imudsp.BioWindowLen]float32
	gestWS     imuml.GestureWorkspace
	gestTensor [6 * imudsp.GestureResampleLen]float32

	tapPeakMagDeltaUT float32
	tapSnap           TapSnapshot
	bioSnap           BioSnapshot
	gestSnap          GestureSnapshot
}

func newEDCLabsState() edcLabsState {
	return edcLabsState{
		tapBuf:    imudsp.NewTapCaptureBuffer(),
		keystroke: imudsp.NewKeystrokeAnalyzer(),
		bioBank:   imudsp.NewBioFilterBank(),
		stroke:    imudsp.NewStrokeRecorder(),
	}
}

// updateEDCLabsLocked advances the Tap X-Ray, Bio/BCG/Keystroke, and 3D Gesture pipelines
// on every 100 Hz tick with zero heap allocations on steady-state ticks.
func (e *Engine) updateEDCLabsLocked(
	now time.Time,
	nowMs int64,
	dynG, gyroRadS [3]float32,
	pitchDeg float32,
) {
	if e.edc.keystroke != nil {
		e.edc.keystroke.Observe(norm3(dynG), nowMs)
		e.edc.bioSnap.Keystroke = e.edc.keystroke.Stats()
	}

	if e.edc.tapBuf != nil {
		e.updateTapLocked(now, dynG)
	}

	if e.edc.bioBank != nil {
		e.updateBioLocked(dynG, gyroRadS, pitchDeg)
	}

	if e.edc.stroke != nil && e.edc.stroke.Active() {
		e.edc.stroke.Push(imudsp.StrokeSample{DynG: dynG, GyroRadS: gyroRadS})
		e.edc.gestSnap.RawSamples = e.edc.stroke.Len()
		if !e.edc.stroke.Active() {
			e.finalizeGestureLocked(now)
		}
	}
}

func (e *Engine) updateTapLocked(now time.Time, dynG [3]float32) {
	wasCapturing := e.edc.tapBuf.Capturing()
	completed := e.edc.tapBuf.Push(dynG)
	nowCapturing := e.edc.tapBuf.Capturing()
	e.edc.tapSnap.Capturing = nowCapturing

	liveDelta := e.tel.latest.MagDeltaNormUT
	switch {
	case !wasCapturing && nowCapturing:
		e.edc.tapPeakMagDeltaUT = liveDelta
	case nowCapturing || completed:
		e.edc.tapPeakMagDeltaUT = max(e.edc.tapPeakMagDeltaUT, liveDelta)
	case !e.edc.tapSnap.HasTap:
		e.edc.tapSnap.MagDeltaUT = liveDelta
		e.edc.tapSnap.StudDetected = liveDelta >= tapStudThresholdUT
	}
	if !completed {
		return
	}

	metrics := e.edc.tapBuf.ExtractTensor(&e.edc.tapTensor)
	copyTapWaveform(&e.edc.tapTensor, &e.edc.tapSnap.Waveform)

	var mlRes imuml.TapResult
	if e.deps.suite != nil && e.deps.suite.TapNet != nil {
		mlRes = imuml.InferTap(e.deps.suite.TapNet, &e.edc.tapWS, &e.edc.tapTensor)
	} else {
		mlRes = fallbackTapInfer(metrics, &e.edc.tapTensor)
	}

	magDelta := e.edc.tapPeakMagDeltaUT
	stud := magDelta >= tapStudThresholdUT
	bestName, bestCos := matchBestSurface(mlRes.Embedding, e.storedSurfaces())

	e.edc.tapSnap.HasTap = true
	e.edc.tapSnap.Metrics = metrics
	e.edc.tapSnap.ML = mlRes
	e.edc.tapSnap.MagDeltaUT = magDelta
	e.edc.tapSnap.StudDetected = stud
	e.edc.tapSnap.BestSurfaceName = bestName
	e.edc.tapSnap.BestSurfaceCos = bestCos

	detail := fmt.Sprintf(
		"%s (hollow %.0f%%, %.0fms, %.1fHz)",
		nonEmpty(mlRes.Label, "Unknown"), mlRes.Hollowness*100, metrics.DecayMs, metrics.DrumHz,
	)
	if stud {
		detail += fmt.Sprintf(" [STUD +%.0fuT]", magDelta)
	}
	e.emitEventWithPolicyLocked(now, EventTapMaterial, "INFO", "", mlRes.Hollowness, detail, true)
}

func (e *Engine) updateBioLocked(dynG, gyroRadS [3]float32, pitchDeg float32) {
	if !e.edc.bioBank.Push100Hz(dynG, gyroRadS, pitchDeg) {
		return
	}
	e.edc.bioSnap.Ready = e.edc.bioBank.Ready()
	e.edc.bioBank.Waveforms(&e.edc.bioSnap.BCGWave, &e.edc.bioSnap.BreathWave)
	if !e.edc.bioSnap.Ready {
		return
	}

	metrics := e.edc.bioBank.ExtractTensor(&e.edc.bioTensor)
	var mlRes imuml.BioResult
	if e.deps.suite != nil && e.deps.suite.BioNet != nil {
		mlRes = imuml.InferBio(e.deps.suite.BioNet, &e.edc.bioWS, &e.edc.bioTensor)
	} else {
		mlRes = fallbackBioInfer(metrics)
	}
	e.edc.bioSnap.Metrics = metrics
	e.edc.bioSnap.ML = mlRes
}

func (e *Engine) finalizeGestureLocked(now time.Time) {
	if e.edc.stroke != nil {
		e.edc.stroke.Stop()
		e.edc.gestSnap.RawSamples = e.edc.stroke.Len()
	}
	e.edc.gestSnap.Recording = false
	if e.edc.stroke == nil || !e.edc.stroke.ExtractTensorAndRibbon(&e.edc.gestTensor, &e.edc.gestSnap.Ribbon) {
		return
	}

	var mlRes imuml.GestureResult
	if e.deps.suite != nil && e.deps.suite.GestureNet != nil {
		mlRes = imuml.InferGesture(e.deps.suite.GestureNet, &e.edc.gestWS, &e.edc.gestTensor)
	} else {
		mlRes = fallbackGestureInfer(&e.edc.gestTensor, &e.edc.gestSnap.Ribbon)
	}

	bestName, bestCos := matchBestGesture(mlRes.Embedding, e.storedGestures())
	matchedCustom := ""
	if bestCos >= gestureCustomMinCos {
		matchedCustom = bestName
	}

	e.edc.gestSnap.HasGesture = true
	e.edc.gestSnap.ML = mlRes
	e.edc.gestSnap.MatchedCustom = matchedCustom
	e.edc.gestSnap.MatchedCustomCos = bestCos
	e.edc.gestSnap.CastCount++

	gestureName := nonEmpty(matchedCustom, nonEmpty(mlRes.Label, "Gesture"))
	score := mlRes.Confidence
	if matchedCustom != "" {
		score = bestCos
	}
	detail := fmt.Sprintf("Cast %s (score %.0f%%, %d ticks)", gestureName, score*100, e.edc.gestSnap.RawSamples)
	e.emitGestureEventLocked(now, gestureName, score, detail)
}

func (e *Engine) storedSurfaces() []imustore.SurfaceProfile {
	if e.deps.machines == nil {
		return nil
	}
	return e.deps.machines.Surfaces()
}

func (e *Engine) storedGestures() []imustore.CustomGesture {
	if e.deps.machines == nil {
		return nil
	}
	return e.deps.machines.Gestures()
}

func (e *Engine) tapSnapshotLocked() TapSnapshot {
	snap := e.edc.tapSnap
	snap.Surfaces = e.storedSurfaces()
	return snap
}

func (e *Engine) bioSnapshotLocked() BioSnapshot {
	return e.edc.bioSnap
}

func (e *Engine) gestureSnapshotLocked() GestureSnapshot {
	snap := e.edc.gestSnap
	snap.CustomGestures = e.storedGestures()
	return snap
}
