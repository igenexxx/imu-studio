package imuengine

import (
	"errors"
	"strings"
	"time"

	"imu-studio/internal/imudsp"
	"imu-studio/internal/imustore"
)

// EnrollSurface saves the latest captured tap's 16D acoustic embedding and material metadata
// into MachineStore as a named SurfaceProfile.
func (e *Engine) EnrollSurface(name string) (imustore.SurfaceProfile, error) {
	if e.deps.machines == nil {
		return imustore.SurfaceProfile{}, errors.New("imuengine: machine store unavailable")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return imustore.SurfaceProfile{}, errors.New("imuengine: surface profile name is required")
	}

	e.life.mu.RLock()
	hasTap := e.edc.tapSnap.HasTap
	p := imustore.SurfaceProfile{
		Name:       name,
		LearnedAt:  time.Now().UTC().Format(time.RFC3339),
		Material:   e.edc.tapSnap.ML.Label,
		Hollowness: e.edc.tapSnap.ML.Hollowness,
		DecayMs:    e.edc.tapSnap.Metrics.DecayMs,
		Embedding:  e.edc.tapSnap.ML.Embedding,
	}
	e.life.mu.RUnlock()

	if !hasTap {
		return imustore.SurfaceProfile{}, errors.New("imuengine: no tap captured yet")
	}
	if err := e.deps.machines.UpsertSurface(p); err != nil {
		return imustore.SurfaceProfile{}, err
	}

	surfaces := e.storedSurfaces()
	e.life.mu.Lock()
	bestName, bestCos := matchBestSurface(e.edc.tapSnap.ML.Embedding, surfaces)
	e.edc.tapSnap.BestSurfaceName = bestName
	e.edc.tapSnap.BestSurfaceCos = bestCos
	e.life.mu.Unlock()
	return p, nil
}

// ClearSurfaces deletes all enrolled surface tap profiles from disk and memory.
func (e *Engine) ClearSurfaces() error {
	if e.deps.machines != nil {
		if err := e.deps.machines.ClearSurfaces(); err != nil {
			return err
		}
	}
	e.life.mu.Lock()
	e.edc.tapSnap.BestSurfaceName = ""
	e.edc.tapSnap.BestSurfaceCos = 0
	e.edc.tapSnap.Surfaces = nil
	e.life.mu.Unlock()
	return nil
}

// ResetTap clears the tap impulse capture buffer and last TapSnapshot result.
func (e *Engine) ResetTap() {
	e.life.mu.Lock()
	if e.edc.tapBuf != nil {
		e.edc.tapBuf.Reset()
	}
	e.edc.tapPeakMagDeltaUT = 0
	e.edc.tapSnap = TapSnapshot{}
	e.life.mu.Unlock()
}

// ResetBio clears the BioFilterBank ring buffers and physiological BCG/breath metrics
// while preserving desk keystroke cadence stats.
func (e *Engine) ResetBio() {
	e.life.mu.Lock()
	if e.edc.bioBank != nil {
		e.edc.bioBank.Reset()
	}
	ks := e.edc.bioSnap.Keystroke
	e.edc.bioSnap = BioSnapshot{Keystroke: ks}
	e.life.mu.Unlock()
}

// ResetKeystroke clears the desk keystroke side-channel cadence counters and entropy stats.
func (e *Engine) ResetKeystroke() {
	e.life.mu.Lock()
	if e.edc.keystroke != nil {
		e.edc.keystroke.Reset()
	}
	e.edc.bioSnap.Keystroke = imudsp.KeystrokeStats{}
	e.life.mu.Unlock()
}

// StartGestureCapture arms the 3D air-writing StrokeRecorder for a new stroke.
func (e *Engine) StartGestureCapture() {
	e.life.mu.Lock()
	if e.edc.stroke != nil {
		e.edc.stroke.Start()
	}
	e.edc.gestSnap.Recording = true
	e.edc.gestSnap.RawSamples = 0
	e.edc.gestSnap.MatchedCustom = ""
	e.edc.gestSnap.MatchedCustomCos = 0
	e.life.mu.Unlock()
}

// FinishGestureCapture finalizes an active 3D air-writing stroke, runs IMUGestureNet-1D
// (or physics fallback), matches custom templates, emits EventGestureMatch, and returns
// the updated GestureSnapshot.
func (e *Engine) FinishGestureCapture() GestureSnapshot {
	e.life.mu.Lock()
	defer e.life.mu.Unlock()
	if e.edc.gestSnap.Recording {
		now := e.tel.latest.Timestamp
		if now.IsZero() {
			now = time.Now()
		}
		e.finalizeGestureLocked(now)
	}
	return e.gestureSnapshotLocked()
}

// EnrollCustomGesture saves the latest captured gesture's 16D embedding as a named
// CustomGesture template in MachineStore.
func (e *Engine) EnrollCustomGesture(name, actionHint string) (imustore.CustomGesture, error) {
	if e.deps.machines == nil {
		return imustore.CustomGesture{}, errors.New("imuengine: machine store unavailable")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return imustore.CustomGesture{}, errors.New("imuengine: custom gesture name is required")
	}

	e.life.mu.RLock()
	hasGest := e.edc.gestSnap.HasGesture
	g := imustore.CustomGesture{
		Name:       name,
		LearnedAt:  time.Now().UTC().Format(time.RFC3339),
		ActionHint: strings.TrimSpace(actionHint),
		Embedding:  e.edc.gestSnap.ML.Embedding,
	}
	e.life.mu.RUnlock()

	if !hasGest {
		return imustore.CustomGesture{}, errors.New("imuengine: no gesture captured yet")
	}
	if err := e.deps.machines.UpsertGesture(g); err != nil {
		return imustore.CustomGesture{}, err
	}

	gestures := e.storedGestures()
	e.life.mu.Lock()
	bestName, bestCos := matchBestGesture(e.edc.gestSnap.ML.Embedding, gestures)
	if bestCos >= gestureCustomMinCos {
		e.edc.gestSnap.MatchedCustom = bestName
	} else {
		e.edc.gestSnap.MatchedCustom = ""
	}
	e.edc.gestSnap.MatchedCustomCos = bestCos
	e.life.mu.Unlock()
	return g, nil
}

// ClearCustomGestures deletes all enrolled custom 3D gesture templates from disk and memory.
func (e *Engine) ClearCustomGestures() error {
	if e.deps.machines != nil {
		if err := e.deps.machines.ClearGestures(); err != nil {
			return err
		}
	}
	e.life.mu.Lock()
	e.edc.gestSnap.MatchedCustom = ""
	e.edc.gestSnap.MatchedCustomCos = 0
	e.edc.gestSnap.CustomGestures = nil
	e.life.mu.Unlock()
	return nil
}
