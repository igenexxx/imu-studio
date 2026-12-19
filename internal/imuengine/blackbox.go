package imuengine

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

const (
	maxAutoBlackBoxKeep = 20
	avgVibWindowFrames  = 8
)

type blackBoxState struct {
	ring          *imudsp.PreTriggerRing
	autoSaveCount int
	lastSavedName string
	saveSeq       uint64
}

type pendingBlackBox struct {
	reason     string
	peakG      float32
	now        time.Time
	scene      string
	summary    string
	peakFreqHz float32
	rmsVelMMs  float32
	isoGrade   string
	vibClass   string
	magNormUT  float32
	samples    []imudsp.RingSample
}

func (e *Engine) updateBlackBoxLocked(
	now time.Time,
	rs imudsp.RingSample,
	tamperEv *imustore.TamperEvent,
	shockEv *imudsp.ShockEvent,
	vibFault, magAlert bool,
	dynNorm, deltaNorm float32,
) *pendingBlackBox {
	if e.bb.ring == nil {
		return nil
	}
	if e.tel.cfg.BlackBoxAuto && e.bb.ring.Phase() == imudsp.RingIdle {
		switch {
		case tamperEv != nil:
			e.bb.ring.Trigger("tamper", tamperEv.PeakG)
		case shockEv != nil:
			e.bb.ring.Trigger("shock", shockEv.PeakG)
		case vibFault:
			e.bb.ring.Trigger("vib_fault", dynNorm)
		case magAlert:
			e.bb.ring.Trigger("mag_anomaly", deltaNorm)
		}
	}
	if !e.bb.ring.Push(rs) {
		return nil
	}
	return e.extractPendingBlackBoxLocked(now)
}

func (e *Engine) extractPendingBlackBoxLocked(now time.Time) *pendingBlackBox {
	if now.IsZero() {
		now = time.Now()
	}
	reason := nonEmpty(e.bb.ring.Reason(), "manual")
	peakG := e.bb.ring.PeakG()
	return &pendingBlackBox{
		reason:     reason,
		peakG:      peakG,
		now:        now,
		scene:      imudrv.SceneName(e.tel.simScene),
		summary:    fmt.Sprintf("BlackBox %s (peak %.2f)", reason, peakG),
		peakFreqHz: e.vib.snapshot.Metrics.PeakFreqHz,
		rmsVelMMs:  e.vib.snapshot.Metrics.RMSVelMMs,
		isoGrade:   e.vib.snapshot.Metrics.ISOGrade,
		vibClass:   e.vib.snapshot.ML.Label,
		magNormUT:  e.mag.snapshot.NormUT,
		samples:    e.bb.ring.Extract(nil),
	}
}

func (e *Engine) flushBlackBoxCapture(p *pendingBlackBox, bypassDebounce bool) (imustore.CaptureRecord, error) {
	if p == nil {
		return imustore.CaptureRecord{}, nil
	}
	if e.deps.captures == nil {
		return imustore.CaptureRecord{}, errors.New("imuengine: capture store unavailable")
	}
	pts := make([]imustore.SamplePoint, len(p.samples))
	for i, s := range p.samples {
		pts[i] = imustore.SamplePoint{TimeS: s.TimeS, AccelG: s.AccelG, GyroRadS: s.GyroRadS, MagUT: s.MagUT}
	}
	e.life.mu.Lock()
	e.bb.saveSeq++
	seq := e.bb.saveSeq
	e.life.mu.Unlock()

	name := fmt.Sprintf("bb_%s_%s_%03d", sanitizeBlackBoxTag(p.reason), p.now.UTC().Format("20060102_150405"), seq%1000)
	saved, err := e.deps.captures.Save(imustore.CaptureRecord{
		Name:       name,
		CreatedAt:  p.now.UTC().Format(time.RFC3339),
		Scene:      p.scene,
		Notes:      fmt.Sprintf("Auto BlackBox trigger: %s", p.reason),
		Summary:    p.summary,
		PeakFreqHz: p.peakFreqHz,
		RMSVelMMs:  p.rmsVelMMs,
		ISOGrade:   p.isoGrade,
		VibClass:   p.vibClass,
		MagNormUT:  p.magNormUT,
		Samples:    pts,
	})
	if err != nil {
		return imustore.CaptureRecord{}, err
	}
	imustore.PruneAutoBlackBox(e.deps.captures.Dir(), maxAutoBlackBoxKeep)

	e.life.mu.Lock()
	e.bb.autoSaveCount++
	e.bb.lastSavedName = saved.Name
	e.emitEventWithPolicyLocked(
		p.now, EventBlackBoxSaved, "INFO", "", p.peakG,
		fmt.Sprintf("Saved %s (%d samples)", saved.Name, len(pts)), bypassDebounce,
	)
	e.life.mu.Unlock()
	return saved, nil
}

func (e *Engine) blackBoxSnapshotLocked() BlackBoxSnapshot {
	if e.bb.ring == nil {
		return BlackBoxSnapshot{AutoEnabled: e.tel.cfg.BlackBoxAuto, Phase: imudsp.RingIdle.String()}
	}
	return BlackBoxSnapshot{
		AutoEnabled:   e.tel.cfg.BlackBoxAuto,
		Phase:         e.bb.ring.Phase().String(),
		Reason:        e.bb.ring.Reason(),
		ProgressPct:   e.bb.ring.ProgressPct(),
		AutoSaveCount: e.bb.autoSaveCount,
		LastSavedName: e.bb.lastSavedName,
	}
}

func (e *Engine) pedometerSnapshotLocked() PedometerSnapshot {
	if e.dsp.pedo == nil {
		return PedometerSnapshot{}
	}
	ps := e.dsp.pedo.State()
	return PedometerSnapshot{Steps: ps.Steps, CadenceSPM: ps.CadenceSPM, SymmetryPct: ps.SymmetryPct}
}

// BlackBoxStatus returns the current pre/post-trigger BlackBox recorder status.
func (e *Engine) BlackBoxStatus() BlackBoxSnapshot {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()
	return e.blackBoxSnapshotLocked()
}

// SetBlackBoxAuto enables or disables automatic anomaly-triggered BlackBox recording.
func (e *Engine) SetBlackBoxAuto(on bool) {
	e.life.mu.Lock()
	e.tel.cfg.BlackBoxAuto = on
	e.life.mu.Unlock()
}

// TriggerBlackBoxDump immediately freezes the pre-trigger ring and persists a bb_*.imujson capture.
func (e *Engine) TriggerBlackBoxDump(reason string) (imustore.CaptureRecord, error) {
	if e.deps.captures == nil {
		return imustore.CaptureRecord{}, errors.New("imuengine: capture store unavailable")
	}
	reason = nonEmpty(strings.TrimSpace(reason), "manual")
	e.life.mu.Lock()
	if e.bb.ring == nil {
		e.life.mu.Unlock()
		return imustore.CaptureRecord{}, errors.New("imuengine: blackbox ring unavailable")
	}
	e.bb.ring.ForceReady(reason, e.tamper.snapshot.PeakDynG)
	pending := e.extractPendingBlackBoxLocked(time.Now())
	e.life.mu.Unlock()
	return e.flushBlackBoxCapture(pending, true)
}

// ResetPedometer clears the step counter, walking cadence, and gait symmetry metrics.
func (e *Engine) ResetPedometer() {
	e.life.mu.Lock()
	if e.dsp.pedo != nil {
		e.dsp.pedo.Reset()
	}
	e.life.mu.Unlock()
}

// SampleAveragedVib averages up to 8 recent waterfall FFT frames for low-variance
// vibration metrics used by Guided Missions and Machine Baseline enrollment.
func (e *Engine) SampleAveragedVib() (imudsp.VibMetrics, imuml.VibResult) {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()
	if e.vib.wfCount == 0 {
		return e.vib.snapshot.Metrics, e.vib.snapshot.ML
	}
	n := min(e.vib.wfCount, avgVibWindowFrames)
	var avg [imudsp.FFTBins]float32
	start := (e.vib.wfHead - n + waterfallRowsCap) % waterfallRowsCap
	for i := range n {
		row := &e.vib.waterfall[(start+i)%waterfallRowsCap]
		for k := range imudsp.FFTBins {
			avg[k] += row[k]
		}
	}
	inv := float32(1.0) / float32(n)
	for k := range imudsp.FFTBins {
		avg[k] *= inv
	}
	return imudsp.ComputeVibMetrics(&avg, float32(max(1, e.tel.cfg.SampleRateHz))), e.vib.snapshot.ML
}

func sanitizeBlackBoxTag(reason string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(reason)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		} else if sb.Len() > 0 {
			sb.WriteByte('_')
		}
		if sb.Len() >= 16 {
			break
		}
	}
	return nonEmpty(strings.Trim(sb.String(), "_"), "event")
}
