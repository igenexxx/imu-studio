package imuengine

import (
	"errors"
	"strings"
	"time"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imustore"
)

// LearnMachine saves the current vibration 16D embedding and ISO metrics as a named baseline.
func (e *Engine) LearnMachine(name string) (imustore.MachineProfile, error) {
	if e.deps.machines == nil {
		return imustore.MachineProfile{}, errors.New("imuengine: machine store unavailable")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return imustore.MachineProfile{}, errors.New("imuengine: machine name is required")
	}

	e.life.mu.RLock()
	profile := imustore.MachineProfile{
		Name:       name,
		LearnedAt:  time.Now().UTC().Format(time.RFC3339),
		Embedding:  e.vib.snapshot.ML.Embedding,
		RMSVelMMs:  e.vib.snapshot.Metrics.RMSVelMMs,
		PeakFreqHz: e.vib.snapshot.Metrics.PeakFreqHz,
		VibClass:   e.vib.snapshot.ML.Label,
	}
	e.life.mu.RUnlock()

	if err := e.deps.machines.Upsert(profile); err != nil {
		return imustore.MachineProfile{}, err
	}
	e.life.mu.Lock()
	e.recomputeDriftsLocked()
	e.life.mu.Unlock()
	return profile, nil
}

// LearnMachineWithMetrics saves a named MachineProfile using Welch-averaged FFT metrics
// from recent waterfall frames and returns both the saved profile and averaged metrics.
func (e *Engine) LearnMachineWithMetrics(name string) (imustore.MachineProfile, imudsp.VibMetrics, error) {
	if e.deps.machines == nil {
		return imustore.MachineProfile{}, imudsp.VibMetrics{}, errors.New("imuengine: machine store unavailable")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return imustore.MachineProfile{}, imudsp.VibMetrics{}, errors.New("imuengine: machine name is required")
	}
	metrics, mlRes := e.SampleAveragedVib()
	profile := imustore.MachineProfile{
		Name:       name,
		LearnedAt:  time.Now().UTC().Format(time.RFC3339),
		Embedding:  mlRes.Embedding,
		RMSVelMMs:  metrics.RMSVelMMs,
		PeakFreqHz: metrics.PeakFreqHz,
		VibClass:   mlRes.Label,
	}
	if err := e.deps.machines.Upsert(profile); err != nil {
		return imustore.MachineProfile{}, imudsp.VibMetrics{}, err
	}
	e.life.mu.Lock()
	e.recomputeDriftsLocked()
	e.life.mu.Unlock()
	return profile, metrics, nil
}

// DeleteMachine removes one named MachineProfile and refreshes drift metrics.
func (e *Engine) DeleteMachine(name string) error {
	if e.deps.machines == nil {
		return errors.New("imuengine: machine store unavailable")
	}
	if err := e.deps.machines.Delete(name); err != nil {
		return err
	}
	e.life.mu.Lock()
	e.recomputeDriftsLocked()
	e.life.mu.Unlock()
	return nil
}

// ClearMachines removes all stored machine profiles and clears active drift comparisons.
func (e *Engine) ClearMachines() error {
	if e.deps.machines == nil {
		return errors.New("imuengine: machine store unavailable")
	}
	if err := e.deps.machines.Clear(); err != nil {
		return err
	}
	e.life.mu.Lock()
	e.vib.drifts = nil
	e.knock.snapshot.Enrolled = false
	e.knock.snapshot.Template = nil
	e.life.mu.Unlock()
	return nil
}

// SaveCapture persists the latest telemetry summary and recent 256 samples as .imujson.
func (e *Engine) SaveCapture(name, notes string) (imustore.CaptureRecord, error) {
	if e.deps.captures == nil {
		return imustore.CaptureRecord{}, errors.New("imuengine: capture store unavailable")
	}
	e.life.mu.RLock()
	samples := e.copySampleRingLocked()
	rec := imustore.CaptureRecord{
		Name:       name,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		Scene:      imudrv.SceneName(e.tel.simScene),
		Notes:      strings.TrimSpace(notes),
		Summary:    e.life.verdict.Headline,
		PeakFreqHz: e.vib.snapshot.Metrics.PeakFreqHz,
		RMSVelMMs:  e.vib.snapshot.Metrics.RMSVelMMs,
		ISOGrade:   e.vib.snapshot.Metrics.ISOGrade,
		VibClass:   e.vib.snapshot.ML.Label,
		MagNormUT:  e.mag.snapshot.NormUT,
		Samples:    samples,
	}
	e.life.mu.RUnlock()
	return e.deps.captures.Save(rec)
}

// ListCaptures returns all saved .imujson captures sorted newest-first.
func (e *Engine) ListCaptures() ([]imustore.CaptureRecord, error) {
	if e.deps.captures == nil {
		return nil, errors.New("imuengine: capture store unavailable")
	}
	return e.deps.captures.List()
}

// LoadCapture reads one saved .imujson capture by name.
func (e *Engine) LoadCapture(name string) (imustore.CaptureRecord, error) {
	if e.deps.captures == nil {
		return imustore.CaptureRecord{}, errors.New("imuengine: capture store unavailable")
	}
	return e.deps.captures.Load(name)
}

// DeleteCapture removes one saved .imujson capture by name.
func (e *Engine) DeleteCapture(name string) error {
	if e.deps.captures == nil {
		return errors.New("imuengine: capture store unavailable")
	}
	return e.deps.captures.Delete(name)
}

// ExportCSV exports up to 256 recent IMU samples as a sandboxed CSV file inside exportsDir.
func (e *Engine) ExportCSV(name string) (string, int, error) {
	if e.deps.exportsDir == "" {
		return "", 0, errors.New("imuengine: exports directory unavailable")
	}
	e.life.mu.RLock()
	samples := e.copySampleRingLocked()
	e.life.mu.RUnlock()
	return imustore.ExportCSV(e.deps.exportsDir, name, samples)
}

func (e *Engine) recomputeDriftsLocked() {
	if e.deps.machines == nil {
		e.vib.drifts = nil
		return
	}
	profiles := e.deps.machines.Snapshot().Machines
	e.vib.drifts = CompareMachines(e.vib.snapshot.ML, e.vib.snapshot.Metrics, profiles)
}

func (e *Engine) copySampleRingLocked() []imustore.SamplePoint {
	n := e.tel.sampleCount
	if n == 0 {
		return nil
	}
	out := make([]imustore.SamplePoint, n)
	start := (e.tel.sampleHead - n + sampleRingCap) % sampleRingCap
	for i := range n {
		out[i] = e.tel.sampleRing[(start+i)%sampleRingCap]
	}
	return out
}

func copyRingF32(buf []float32, head, count int) []float32 {
	if count == 0 {
		return nil
	}
	capN := len(buf)
	out := make([]float32, count)
	start := (head - count + capN) % capN
	for i := range count {
		out[i] = buf[(start+i)%capN]
	}
	return out
}

func copyTailF32(buf []float32, head, count, limit int) []float32 {
	n := min(count, limit)
	if n == 0 {
		return nil
	}
	capN := len(buf)
	out := make([]float32, n)
	start := (head - n + capN) % capN
	for i := range n {
		out[i] = buf[(start+i)%capN]
	}
	return out
}

func copyWaterfallRing(buf [][imudsp.FFTBins]float32, head, count int) [][imudsp.FFTBins]float32 {
	if count == 0 {
		return nil
	}
	capN := len(buf)
	out := make([][imudsp.FFTBins]float32, count)
	start := (head - count + capN) % capN
	for i := range count {
		out[i] = buf[(start+i)%capN]
	}
	return out
}

func copyTrailRing(buf [][2]float32, head, count int) [][2]float32 {
	if count == 0 {
		return nil
	}
	capN := len(buf)
	out := make([][2]float32, count)
	start := (head - count + capN) % capN
	for i := range count {
		out[i] = buf[(start+i)%capN]
	}
	return out
}
