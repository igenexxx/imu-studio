package imuengine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

type stubTransport struct {
	mu      sync.Mutex
	samples []imudrv.RawSample
	idx     int
	readErr error
	infoErr error
	fn      func(tick int) imudrv.RawSample
}

func (s *stubTransport) SensorInfo(ctx context.Context) (imudrv.SensorInfo, error) {
	if s.infoErr != nil {
		return imudrv.SensorInfo{}, s.infoErr
	}
	return imudrv.SensorInfo{AccelDev: "stub-accel", MagDev: "stub-mag", AccelHz: 100, GyroHz: 100, MagHz: 10, IsSim: true}, nil
}

func (s *stubTransport) ReadSample(ctx context.Context) (imudrv.RawSample, error) {
	if err := ctx.Err(); err != nil {
		return imudrv.RawSample{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readErr != nil {
		return imudrv.RawSample{}, s.readErr
	}
	i := s.idx
	s.idx++
	if s.fn != nil {
		return s.fn(i), nil
	}
	if len(s.samples) == 0 {
		return imudrv.RawSample{
			Timestamp: time.Now(),
			AccelMS2:  [3]float32{-imudrv.GravityMS2, 0, 0},
			MagUT:     [3]float32{42.4, 0, 22.5},
			MagFresh:  i%10 == 0,
		}, nil
	}
	return s.samples[i%len(s.samples)], nil
}

func (s *stubTransport) Close() error { return nil }
func (s *stubTransport) IsSim() bool  { return true }

func newTestEngine(t *testing.T, tr imudrv.Transport, suite *imuml.Suite) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	captures := imustore.NewCaptureStore(filepath.Join(dir, "captures"))
	machines := imustore.NewMachineStore(filepath.Join(dir, "known_machines.json"))
	tamperLog := imustore.NewTamperLogStore(filepath.Join(dir, "tamper_log.jsonl"), imustore.MaxLogEntries)
	calPath := filepath.Join(dir, "calibration.json")
	exportsDir := filepath.Join(dir, "exports")
	eng := NewEngine(tr, suite, captures, machines, tamperLog, calPath, exportsDir, config.DefaultSettings())
	return eng, dir
}

func pumpTicks(t *testing.T, e *Engine, n int) {
	t.Helper()
	ctx := context.Background()
	for i := range n {
		if err := e.StepOnce(ctx); err != nil {
			t.Fatalf("StepOnce tick %d failed: %v", i, err)
		}
	}
}

func TestAllSixSimScenesAndPipelines(t *testing.T) {
	suite, err := imuml.LoadSuite("")
	if err != nil {
		t.Fatalf("LoadSuite failed: %v", err)
	}

	// Test both with loaded suite (nil or embedded) and explicit nil suite fallback.
	for _, tc := range []struct {
		name  string
		suite *imuml.Suite
	}{
		{"with_loaded_suite", suite},
		{"with_nil_suite_fallback", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sim := imudrv.NewSimTransport(imudrv.SceneQuietDesk)
			eng, _ := newTestEngine(t, sim, tc.suite)

			// 1. QuietDesk: level locked, ISO A, waterfall & waves populated.
			pumpTicks(t, eng, 200)
			snap := eng.Snapshot()
			if !snap.Attitude.LevelLocked {
				t.Errorf("QuietDesk expected LevelLocked=true, got Euler=%+v", snap.Attitude.Euler)
			}
			if snap.Vibration.Metrics.ISOGrade != "A" {
				t.Errorf("QuietDesk expected ISO A, got %s (%.2f mm/s)", snap.Vibration.Metrics.ISOGrade, snap.Vibration.Metrics.RMSVelMMs)
			}
			if len(snap.Vibration.WaveX) != waveDisplayCap || len(snap.Vibration.WaveY) != waveDisplayCap || len(snap.Vibration.WaveZ) != waveDisplayCap {
				t.Errorf("expected 64-sample waveforms, got %d/%d/%d", len(snap.Vibration.WaveX), len(snap.Vibration.WaveY), len(snap.Vibration.WaveZ))
			}
			if len(snap.Vibration.Waterfall) == 0 || len(snap.Vibration.Waterfall) > waterfallRowsCap {
				t.Errorf("unexpected waterfall row count: %d", len(snap.Vibration.Waterfall))
			}
			if snap.Verdict.Level != "OK" {
				t.Errorf("QuietDesk expected OK verdict, got %+v", snap.Verdict)
			}

			// 2. FanImbalance: 25 Hz dominant peak & elevated ISO grade.
			eng.SetSimScene(imudrv.SceneFanImbalance)
			pumpTicks(t, eng, 220)
			snap = eng.Snapshot()
			if snap.SimScene != imudrv.SceneFanImbalance {
				t.Errorf("expected SceneFanImbalance, got %v", snap.SimScene)
			}
			if snap.Vibration.Metrics.PeakFreqHz < 22.0 || snap.Vibration.Metrics.PeakFreqHz > 28.0 {
				t.Errorf("FanImbalance expected peak ~25 Hz, got %.2f Hz", snap.Vibration.Metrics.PeakFreqHz)
			}
			if snap.Vibration.Metrics.ISOGrade == "A" {
				t.Errorf("FanImbalance expected elevated ISO grade, got A")
			}
			if !snap.Vibration.ML.Valid || snap.Vibration.ML.Label == "" {
				t.Errorf("expected valid Vib ML result, got %+v", snap.Vibration.ML)
			}

			// 3. PrinterResonance: ~38 Hz dominant peak & Klipper shaper recommendation.
			eng.SetSimScene(imudrv.ScenePrinterResonance)
			pumpTicks(t, eng, 220)
			snap = eng.Snapshot()
			if snap.Vibration.Metrics.PeakFreqHz < 34.0 || snap.Vibration.Metrics.PeakFreqHz > 42.0 {
				t.Errorf("PrinterResonance expected peak ~38 Hz, got %.2f Hz", snap.Vibration.Metrics.PeakFreqHz)
			}
			if snap.Shaper.RecommendedShaper == "" || snap.Shaper.MaxAccelMMs2 < shaperMinAccelMMs2 {
				t.Errorf("unexpected shaper recommendation: %+v", snap.Shaper)
			}

			// 4. HiddenMagnet: strong magnetic dipole spike triggers field distortion & anomaly.
			eng.SetSimScene(imudrv.SceneHiddenMagnet)
			sawAnomaly := false
			sawDistorted := false
			for range 420 {
				if err := eng.StepOnce(context.Background()); err != nil {
					t.Fatal(err)
				}
				s := eng.Snapshot()
				if s.Magnetic.FieldDistorted {
					sawDistorted = true
				}
				if s.Magnetic.Anomaly.IsAnomaly && s.Magnetic.DeltaNormUT > 40.0 {
					sawAnomaly = true
				}
			}
			if !sawDistorted || !sawAnomaly {
				t.Errorf("HiddenMagnet expected FieldDistorted=%v and Anomaly=%v", sawDistorted, sawAnomaly)
			}
			if len(eng.Snapshot().Magnetic.History) > magHistoryCap {
				t.Errorf("mag history exceeded cap: %d", len(eng.Snapshot().Magnetic.History))
			}

			// 5. TamperPickup: armed tamper logs debounced events and detects shock.
			eng.SetSimScene(imudrv.SceneTamperPickup)
			eng.SetTamperArmed(true)
			eng.ResetGForce()
			pumpTicks(t, eng, 600)
			snap = eng.Snapshot()
			if len(snap.Tamper.Events) == 0 {
				t.Errorf("TamperPickup expected logged tamper events while armed")
			}
			if len(snap.Tamper.Events) > 3 {
				t.Errorf("expected 3 s debounce to cap tamper events in 6 s window, got %d", len(snap.Tamper.Events))
			}
			if len(eng.ListTamperEvents(1)) != 1 {
				t.Errorf("ListTamperEvents(1) expected 1 entry")
			}
			if len(snap.Tamper.SeismoHistory) != seismoHistoryCap {
				t.Errorf("expected 60 seismo samples, got %d", len(snap.Tamper.SeismoHistory))
			}
			if len(snap.GForce.Shocks) == 0 {
				t.Errorf("TamperPickup expected at least 1 shock event from 1.85g jolt")
			}
			if err := eng.ClearTamperEvents(); err != nil {
				t.Fatalf("ClearTamperEvents failed: %v", err)
			}
			if len(eng.ListTamperEvents(0)) != 0 {
				t.Errorf("expected 0 tamper events after ClearTamperEvents")
			}
			eng.SetTamperArmed(false)

			// 6. CarGForce: lateral slalom & longitudinal accel/brake traction peaks + trail.
			eng.SetSimScene(imudrv.SceneCarGForce)
			eng.ResetGForce()
			pumpTicks(t, eng, 450)
			snap = eng.Snapshot()
			if snap.GForce.MaxLatG < 0.30 || snap.GForce.MaxAccG < 0.20 || snap.GForce.MaxBrkG < 0.20 {
				t.Errorf("CarGForce expected strong traction peaks, got %+v", snap.GForce)
			}
			if len(snap.GForce.Trail) != gforceTrailCap {
				t.Errorf("expected %d trail points, got %d", gforceTrailCap, len(snap.GForce.Trail))
			}
			eng.ResetGForce()
			if eng.Snapshot().GForce.MaxTotalG != 0 || len(eng.Snapshot().GForce.Trail) != 0 {
				t.Errorf("ResetGForce did not clear state: %+v", eng.Snapshot().GForce)
			}
		})
	}
}

func TestPureAnalysisFunctions(t *testing.T) {
	t.Run("RecommendInputShaper", func(t *testing.T) {
		cases := []struct {
			name       string
			axis       string
			metrics    imudsp.VibMetrics
			wantShaper string
		}{
			{"quiet_desk", "", imudsp.VibMetrics{PeakFreqHz: 2.0, PeakMagG: 0.005, QFactor: 1.0}, "ZV"},
			{"low_q_zv", "X", imudsp.VibMetrics{PeakFreqHz: 35.0, PeakMagG: 0.12, QFactor: 3.0}, "ZV"},
			{"med_q_mzv", "Y", imudsp.VibMetrics{PeakFreqHz: 40.0, PeakMagG: 0.15, QFactor: 6.0}, "MZV"},
			{"high_q_ei", "Z", imudsp.VibMetrics{PeakFreqHz: 38.0, PeakMagG: 0.20, QFactor: 10.0}, "EI"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := RecommendInputShaper(tc.axis, tc.metrics)
				if got.RecommendedShaper != tc.wantShaper {
					t.Errorf("got shaper %q, want %q", got.RecommendedShaper, tc.wantShaper)
				}
				if got.Axis == "" || got.Summary == "" {
					t.Errorf("expected non-empty Axis and Summary, got %+v", got)
				}
				if got.DampingRatio <= 0 || got.MaxAccelMMs2 < shaperMinAccelMMs2 {
					t.Errorf("unexpected damping/accel: %+v", got)
				}
			})
		}
	})

	t.Run("CompareMachines", func(t *testing.T) {
		if got := CompareMachines(imuml.VibResult{}, imudsp.VibMetrics{}, nil); got != nil {
			t.Errorf("expected nil drifts for empty profiles, got %v", got)
		}
		embA := [16]float32{1, 0, 0, 0}
		embDrift := [16]float32{0.75, 0.6614, 0, 0}
		embOrth := [16]float32{0, 1, 0, 0}
		profiles := []imustore.MachineProfile{
			{Name: "HealthyFan", Embedding: embA, RMSVelMMs: 2.0, PeakFreqHz: 25.0},
			{Name: "RMSDriftFan", Embedding: embA, RMSVelMMs: 1.0, PeakFreqHz: 25.0},
			{Name: "CosDriftFan", Embedding: embDrift, RMSVelMMs: 2.0, PeakFreqHz: 25.0},
			{Name: "FaultPump", Embedding: embOrth, RMSVelMMs: 2.0, PeakFreqHz: 15.0},
			{Name: "ZeroBase", Embedding: embA, RMSVelMMs: 0.0, PeakFreqHz: 0.0},
		}
		live := imuml.VibResult{Embedding: embA, Valid: true}
		metrics := imudsp.VibMetrics{RMSVelMMs: 2.0, PeakFreqHz: 26.0}
		drifts := CompareMachines(live, metrics, profiles)
		want := []string{"HEALTHY", "DRIFT", "DRIFT", "FAULT", "DRIFT"}
		for i, w := range want {
			if drifts[i].Status != w {
				t.Errorf("profile %s: got status %s (cos=%.2f rmsDelta=%.1f%%), want %s",
					drifts[i].Name, drifts[i].Status, drifts[i].CosineSim, drifts[i].RMSDeltaPct, w)
			}
		}
	})

	t.Run("ComputeHomeVerdict", func(t *testing.T) {
		baseTel := TelemetrySnapshot{IMUTempC: 34.0, RailMV: 5010}
		baseAtt := AttitudeSnapshot{TrueHeadingDeg: 90, LevelLocked: true}
		baseVib := VibrationSnapshot{Metrics: imudsp.VibMetrics{ISOGrade: "A", RMSVelMMs: 0.2}}
		baseMag := MagneticSnapshot{NormUT: 48.0, DeltaNormUT: 1.0}
		baseTamper := TamperSnapshot{}

		if v := ComputeHomeVerdict(baseTel, baseAtt, baseVib, baseMag, baseTamper); v.Level != "OK" {
			t.Errorf("expected OK, got %+v", v)
		}
		attUnlocked := AttitudeSnapshot{TrueHeadingDeg: 90, LevelLocked: false}
		if v := ComputeHomeVerdict(baseTel, attUnlocked, baseVib, baseMag, baseTamper); v.Level != "OK" || v.Headline != "All Sensors Nominal" {
			t.Errorf("expected All Sensors Nominal, got %+v", v)
		}
		magWarn := MagneticSnapshot{NormUT: 68.0, DeltaNormUT: 20.0, FieldDistorted: true}
		if v := ComputeHomeVerdict(baseTel, baseAtt, baseVib, magWarn, baseTamper); v.Level != "WARN" {
			t.Errorf("expected WARN on mag distort, got %+v", v)
		}
		vibWarn := VibrationSnapshot{Metrics: imudsp.VibMetrics{ISOGrade: "C", RMSVelMMs: 3.1}}
		if v := ComputeHomeVerdict(baseTel, baseAtt, vibWarn, baseMag, baseTamper); v.Level != "WARN" {
			t.Errorf("expected WARN on ISO C, got %+v", v)
		}
		tamperWarn := TamperSnapshot{Armed: true, ML: imuml.TamperResult{TamperRisk: 0.45, Label: "Footstep_Floor"}}
		if v := ComputeHomeVerdict(baseTel, baseAtt, baseVib, baseMag, tamperWarn); v.Level != "WARN" {
			t.Errorf("expected WARN on tamper risk, got %+v", v)
		}
		magAlert := MagneticSnapshot{NormUT: 120.0, DeltaNormUT: 72.0}
		if v := ComputeHomeVerdict(baseTel, baseAtt, baseVib, magAlert, baseTamper); v.Level != "ALERT" {
			t.Errorf("expected ALERT on strong mag, got %+v", v)
		}
		vibAlert := VibrationSnapshot{Metrics: imudsp.VibMetrics{ISOGrade: "D", RMSVelMMs: 5.8}}
		if v := ComputeHomeVerdict(baseTel, baseAtt, vibAlert, baseMag, baseTamper); v.Level != "ALERT" {
			t.Errorf("expected ALERT on ISO D, got %+v", v)
		}
		tamperAlert := TamperSnapshot{Armed: true, STALTATriggered: true, STALTA: 6.2}
		if v := ComputeHomeVerdict(baseTel, baseAtt, baseVib, baseMag, tamperAlert); v.Level != "ALERT" {
			t.Errorf("expected ALERT on tamper trigger, got %+v", v)
		}
	})

	t.Run("FormatHeadingCardinal", func(t *testing.T) {
		cases := []struct {
			deg  float32
			want string
		}{
			{0, "N"}, {22, "N"}, {23, "NE"}, {45, "NE"}, {90, "E"},
			{135, "SE"}, {180, "S"}, {225, "SW"}, {270, "W"}, {315, "NW"},
			{359, "N"}, {-45, "NW"}, {405, "NE"},
		}
		for _, tc := range cases {
			if got := FormatHeadingCardinal(tc.deg); got != tc.want {
				t.Errorf("FormatHeadingCardinal(%.1f) = %q, want %q", tc.deg, got, tc.want)
			}
		}
	})
}

func TestCalibrationTareAndMountControls(t *testing.T) {
	wantBias := [3]float32{0.12, -0.05, 0.08}
	// Synthesize a clean 3D sphere of magnetometer readings centered at (+15, -10, +5) with radius 48 uT.
	tr := &stubTransport{
		fn: func(tick int) imudrv.RawSample {
			// Sweep azimuth rapidly over full elevation range so all 6 poles and 8 octants are covered.
			phi := float64(tick) * 0.65
			theta := math.Pi * float64(tick%36) / 35.0
			mx := 15.0 + 48.0*math.Sin(theta)*math.Cos(phi)
			my := -10.0 + 48.0*math.Sin(theta)*math.Sin(phi)
			mz := 5.0 + 48.0*math.Cos(theta)
			return imudrv.RawSample{
				Timestamp: time.Now(),
				AccelMS2:  [3]float32{-imudrv.GravityMS2 * 0.96, imudrv.GravityMS2 * 0.28, 0},
				GyroRadS:  wantBias,
				MagUT:     [3]float32{float32(mx), float32(my), float32(mz)},
				MagFresh:  true,
			}
		},
	}
	eng, dir := newTestEngine(t, tr, nil)

	// Gyro bias calibration averages 40 samples and persists.
	bias, err := eng.CalibrateGyroBias(context.Background())
	if err != nil {
		t.Fatalf("CalibrateGyroBias failed: %v", err)
	}
	for i := range 3 {
		if absF32(bias[i]-wantBias[i]) > 1e-4 {
			t.Errorf("bias[%d] = %.5f, want %.5f", i, bias[i], wantBias[i])
		}
	}

	// Verify bias is subtracted on subsequent steps.
	pumpTicks(t, eng, 10)
	if n := norm3(eng.Snapshot().Telemetry.GyroRadS); n > 1e-4 {
		t.Errorf("expected zeroed gyro after bias cal, got norm %.5f", n)
	}

	// Attitude tare & clear.
	if err := eng.TareAttitude(); err != nil {
		t.Fatalf("TareAttitude failed: %v", err)
	}
	if !eng.Snapshot().Attitude.LevelLocked {
		t.Errorf("expected LevelLocked=true right after TareAttitude")
	}
	if err := eng.ClearAttitudeTare(); err != nil {
		t.Fatalf("ClearAttitudeTare failed: %v", err)
	}

	// Magnetic calibration (insufficient samples first, then full sphere).
	eng.StartMagCal()
	resLow, err := eng.FinishMagCal()
	if err != nil || resLow.Calibrated {
		t.Errorf("expected uncalibrated result with 0 samples, got %+v err=%v", resLow, err)
	}
	eng.StartMagCal()
	pumpTicks(t, eng, 120)
	resCal, err := eng.FinishMagCal()
	if err != nil || !resCal.Calibrated || resCal.QualityPct < 70 {
		t.Fatalf("expected calibrated mag sphere, got %+v err=%v", resCal, err)
	}
	if absF32(resCal.HardIron[0]-15.0) > 2.5 || absF32(resCal.HardIron[1]+10.0) > 2.5 {
		t.Errorf("unexpected hard iron fit: %+v", resCal.HardIron)
	}

	// Magnetic tare & clear.
	eng.TareMagnetic()
	if !eng.Snapshot().Magnetic.Tared {
		t.Errorf("expected Magnetic.Tared=true")
	}
	eng.ClearMagneticTare()
	if eng.Snapshot().Magnetic.Tared {
		t.Errorf("expected Magnetic.Tared=false")
	}

	// Mount preset & PeakHold controls.
	eng.SetMountPreset("portrait")
	if eng.Settings().MountPreset != config.MountPortrait {
		t.Errorf("expected portrait preset, got %s", eng.Settings().MountPreset)
	}
	eng.SetMountPreset("invalid_preset")
	if eng.Settings().MountPreset != config.MountLandscape {
		t.Errorf("expected sanitized landscape preset, got %s", eng.Settings().MountPreset)
	}
	eng.SetPeakHold(false)
	eng.ResetPeakHold()
	eng.SetPeakHold(true)

	// Reload from disk to verify persistence, then reset calibration.
	calLoaded, err := imustore.LoadCalibration(filepath.Join(dir, "calibration.json"))
	if err != nil || !calLoaded.Mag.Calibrated {
		t.Fatalf("expected persisted calibration on disk, got %+v err=%v", calLoaded, err)
	}
	if err := eng.ResetCalibration(); err != nil {
		t.Fatalf("ResetCalibration failed: %v", err)
	}
	if eng.Snapshot().Magnetic.Calibrated {
		t.Errorf("expected Calibrated=false after ResetCalibration")
	}
}

func TestMachineProfilesCapturesAndCSVExport(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.SceneFanImbalance)
	eng, dir := newTestEngine(t, sim, nil)
	pumpTicks(t, eng, 260)

	if _, err := eng.LearnMachine("   "); err == nil {
		t.Errorf("expected error for blank machine name")
	}
	prof, err := eng.LearnMachine("ExhaustFan")
	if err != nil {
		t.Fatalf("LearnMachine failed: %v", err)
	}
	if prof.Name != "ExhaustFan" || prof.PeakFreqHz < 20 {
		t.Errorf("unexpected learned profile: %+v", prof)
	}
	snap := eng.Snapshot()
	if len(snap.Machines) != 1 || len(snap.Drifts) != 1 || snap.Drifts[0].Status != "HEALTHY" {
		t.Errorf("expected HEALTHY drift on same machine, got machines=%d drifts=%+v", len(snap.Machines), snap.Drifts)
	}

	// Switch scene to QuietDesk -> baseline drift should diverge from ExhaustFan.
	eng.SetSimScene(imudrv.SceneQuietDesk)
	pumpTicks(t, eng, 160)
	snap = eng.Snapshot()
	if len(snap.Drifts) != 1 || snap.Drifts[0].Status == "HEALTHY" {
		t.Errorf("expected DRIFT/FAULT after scene change, got %+v", snap.Drifts)
	}

	if err := eng.DeleteMachine("ExhaustFan"); err != nil {
		t.Fatalf("DeleteMachine failed: %v", err)
	}
	if len(eng.Snapshot().Machines) != 0 {
		t.Errorf("expected 0 machines after delete")
	}
	_, _ = eng.LearnMachine("Pump1")
	if err := eng.ClearMachines(); err != nil {
		t.Fatalf("ClearMachines failed: %v", err)
	}
	if len(eng.Snapshot().Machines) != 0 {
		t.Errorf("expected 0 machines after ClearMachines")
	}

	// Capture save / list / load / delete + path traversal check.
	if _, err := eng.SaveCapture("../escape", "bad"); !errors.Is(err, imustore.ErrInvalidName) {
		t.Errorf("expected ErrInvalidName on traversal, got %v", err)
	}
	rec, err := eng.SaveCapture("desk_run", "baseline test")
	if err != nil {
		t.Fatalf("SaveCapture failed: %v", err)
	}
	if len(rec.Samples) != sampleRingCap {
		t.Errorf("expected %d samples in capture, got %d", sampleRingCap, len(rec.Samples))
	}
	list, err := eng.ListCaptures()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListCaptures got len=%d err=%v", len(list), err)
	}
	loaded, err := eng.LoadCapture(rec.Name)
	if err != nil || loaded.Notes != "baseline test" {
		t.Fatalf("LoadCapture got %+v err=%v", loaded, err)
	}
	if err := eng.DeleteCapture(rec.Name); err != nil {
		t.Fatalf("DeleteCapture failed: %v", err)
	}

	// CSV export inside sandboxed exportsDir.
	if _, _, err := eng.ExportCSV("../evil.csv"); !errors.Is(err, imustore.ErrInvalidName) {
		t.Errorf("expected ErrInvalidName on CSV traversal, got %v", err)
	}
	csvPath, rows, err := eng.ExportCSV("printer_sweep")
	if err != nil {
		t.Fatalf("ExportCSV failed: %v", err)
	}
	if rows != sampleRingCap || !strings.HasPrefix(csvPath, filepath.Join(dir, "exports")) {
		t.Errorf("unexpected CSV export path=%q rows=%d", csvPath, rows)
	}
	rawCSV, err := os.ReadFile(csvPath)
	if err != nil || !strings.HasPrefix(string(rawCSV), "time_s,ax_g,") {
		t.Errorf("invalid CSV output: err=%v", err)
	}
}

func TestSecretKnockEnrollMatchAndPersist(t *testing.T) {
	// Tap ticks (10 ms each):
	// Enroll sequence: taps at tick 10 (100ms), 35 (350ms, dt=250ms), 85 (850ms, dt=500ms); timeout at 85+125=210.
	// Match sequence (1.2x slower tempo): taps at tick 230, 260 (dt=300ms), 320 (dt=600ms); timeout at 320+125=445.
	// Mismatch sequence: taps at tick 460, 510 (dt=500ms), 530 (dt=200ms); timeout at 530+125=655.
	tapTicks := map[int]bool{
		10: true, 35: true, 85: true,
		230: true, 260: true, 320: true,
		460: true, 510: true, 530: true,
	}
	tr := &stubTransport{
		fn: func(tick int) imudrv.RawSample {
			ax := -imudrv.GravityMS2
			if tapTicks[tick] {
				ax -= imudrv.GravityMS2 * 0.85 // Sharp +0.85g body-Z impulse
			}
			return imudrv.RawSample{
				Timestamp: time.Now(),
				AccelMS2:  [3]float32{ax, 0, 0},
				MagUT:     [3]float32{42.4, 0, 22.5},
				MagFresh:  tick%10 == 0,
			}
		},
	}
	eng, dir := newTestEngine(t, tr, nil)

	eng.StartKnockEnroll()
	if !eng.Snapshot().Knock.Enrolling {
		t.Fatalf("expected Knock.Enrolling=true")
	}
	pumpTicks(t, eng, 220)
	k := eng.Snapshot().Knock
	if !k.Enrolled || k.Enrolling || len(k.Template) != 2 {
		t.Fatalf("expected enrolled 2-interval template, got %+v", k)
	}

	// Verify matching rhythm increments MatchCount.
	pumpTicks(t, eng, 235)
	k = eng.Snapshot().Knock
	if !k.Matched || k.MatchCount != 1 || k.LastMatchAt == "" {
		t.Errorf("expected knock match at 1.2x tempo, got %+v", k)
	}

	// Verify mismatched rhythm fails match without incrementing MatchCount.
	pumpTicks(t, eng, 210)
	k = eng.Snapshot().Knock
	if k.Matched || k.MatchCount != 1 {
		t.Errorf("expected knock mismatch on reversed intervals, got %+v", k)
	}

	// Verify secret knock reloads on a fresh Engine instance.
	reloadedMachines := imustore.NewMachineStore(filepath.Join(dir, "known_machines.json"))
	eng2 := NewEngine(tr, nil, nil, reloadedMachines, nil, "", "", config.DefaultSettings())
	if !eng2.Snapshot().Knock.Enrolled || len(eng2.Snapshot().Knock.Template) != 2 {
		t.Errorf("expected secret knock persisted & reloaded, got %+v", eng2.Snapshot().Knock)
	}

	if err := eng.ClearKnock(); err != nil {
		t.Fatalf("ClearKnock failed: %v", err)
	}
	if eng.Snapshot().Knock.Enrolled {
		t.Errorf("expected Knock.Enrolled=false after ClearKnock")
	}
}

func TestStartStopRaceAndNilDependencyErrors(t *testing.T) {
	// Verify nil-dependency guard errors cleanly.
	bare := NewEngine(nil, nil, nil, nil, nil, "", "", config.DefaultSettings())
	if bare.ModelsInfo() != nil {
		t.Errorf("expected nil ModelsInfo on nil suite")
	}
	if err := bare.StepOnce(context.Background()); err == nil {
		t.Errorf("expected error on nil transport StepOnce")
	}
	if _, err := bare.SensorInfo(context.Background()); err == nil {
		t.Errorf("expected error on nil transport SensorInfo")
	}
	if _, err := bare.CalibrateGyroBias(context.Background()); err == nil {
		t.Errorf("expected error on nil transport CalibrateGyroBias")
	}
	if _, err := bare.LearnMachine("x"); err == nil {
		t.Errorf("expected error on nil machine store")
	}
	if err := bare.DeleteMachine("x"); err == nil {
		t.Errorf("expected error on nil machine store")
	}
	if err := bare.ClearMachines(); err == nil {
		t.Errorf("expected error on nil machine store")
	}
	if _, err := bare.SaveCapture("x", ""); err == nil {
		t.Errorf("expected error on nil capture store")
	}
	if _, err := bare.ListCaptures(); err == nil {
		t.Errorf("expected error on nil capture store")
	}
	if _, err := bare.LoadCapture("x"); err == nil {
		t.Errorf("expected error on nil capture store")
	}
	if err := bare.DeleteCapture("x"); err == nil {
		t.Errorf("expected error on nil capture store")
	}
	if _, _, err := bare.ExportCSV("x"); err == nil {
		t.Errorf("expected error on empty exportsDir")
	}
	if err := bare.ClearTamperEvents(); err != nil {
		t.Errorf("expected nil error clearing nil tamperLog, got %v", err)
	}
	if err := bare.ClearKnock(); err != nil {
		t.Errorf("expected nil error clearing knock on nil machineStore, got %v", err)
	}

	// Verify Start/Stop lifecycle under -race with concurrent readers & writers and no goroutine leak.
	beforeG := runtime.NumGoroutine()
	sim := imudrv.NewSimTransport(imudrv.SceneQuietDesk)
	eng, _ := newTestEngine(t, sim, &imuml.Suite{})

	info, err := eng.SensorInfo(context.Background())
	if err != nil || !info.IsSim {
		t.Fatalf("SensorInfo failed: %+v err=%v", info, err)
	}
	if got := eng.ModelsInfo(); len(got) != 0 {
		t.Errorf("expected 0 models in empty Suite, got %d", len(got))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start(ctx)
	eng.Start(ctx) // Idempotent double Start

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 40 {
			_ = eng.Snapshot()
			time.Sleep(time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 20 {
			eng.SetSimScene(imudrv.AllSimScenes()[i%len(imudrv.AllSimScenes())])
			cfg := eng.Settings()
			cfg.DeclinationDeg = 4.5
			cfg.TamperSensitivity = 1.5
			eng.UpdateSettings(cfg)
			eng.TareMagnetic()
			eng.ClearMagneticTare()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	wg.Wait()

	eng.Stop()
	eng.Stop() // Idempotent double Stop

	// Give runtime scheduler a brief moment to reap finished goroutine.
	time.Sleep(20 * time.Millisecond)
	afterG := runtime.NumGoroutine()
	if afterG > beforeG+1 {
		t.Errorf("possible goroutine leak: before=%d after=%d", beforeG, afterG)
	}
}

func TestAutoBaseline39uTDeskAndQuietGyroBias(t *testing.T) {
	suite, err := imuml.LoadSuite("")
	if err != nil {
		t.Fatalf("LoadSuite failed: %v", err)
	}
	for _, tc := range []struct {
		name  string
		suite *imuml.Suite
	}{
		{"loaded_suite", suite},
		{"nil_suite", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var magSpike bool
			tr := &stubTransport{
				fn: func(tick int) imudrv.RawSample {
					// Calm desk at 39.5 uT (hypot(34.0, 20.106) = 39.50 uT) + small steady gyro bias.
					mag := [3]float32{34.0, 0, 20.106}
					if magSpike {
						mag = [3]float32{105.0, 25.0, 35.0}
					}
					return imudrv.RawSample{
						Timestamp: time.Now(),
						AccelMS2:  [3]float32{-imudrv.GravityMS2, 0, 0},
						GyroRadS:  [3]float32{0.015, -0.010, 0.008},
						MagUT:     mag,
						IMUTempC:  34.5,
						MagFresh:  tick%10 == 0,
					}
				},
			}
			eng, _ := newTestEngine(t, tr, tc.suite)
			// 50 ticks = 5 MagFresh ticks -> fast-locks after 4 stable samples.
			pumpTicks(t, eng, 50)
			snap := eng.Snapshot()
			if !snap.AutoBaseDone {
				t.Fatal("expected AutoBaseDone=true after 4+ stable 39.5 uT samples")
			}
			if absF32(snap.Magnetic.EarthBaseUT-39.5) > 0.5 {
				t.Errorf("EarthBaseUT = %.2f, want ~39.5", snap.Magnetic.EarthBaseUT)
			}
			if snap.Magnetic.DeltaNormUT > 0.5 || snap.Magnetic.FieldDistorted {
				t.Errorf("expected calm 39.5 uT desk delta~0 and undistorted, got delta=%.2f dist=%v",
					snap.Magnetic.DeltaNormUT, snap.Magnetic.FieldDistorted)
			}
			if snap.Magnetic.Anomaly.AnomalyZ >= 2.0 {
				t.Errorf("expected AnomalyZ < 2.0 on locked 39.5 uT desk, got %.2f", snap.Magnetic.Anomaly.AnomalyZ)
			}
			if snap.Verdict.Level != "OK" {
				t.Errorf("expected Verdict.Level=OK on 39.5 uT desk, got %+v", snap.Verdict)
			}

			// After 100+ quiet ticks, session autoGyroBias zeroes out residual gyro drift.
			pumpTicks(t, eng, 80)
			if gNorm := norm3(eng.Snapshot().Telemetry.GyroRadS); gNorm > 0.005 {
				t.Errorf("expected autoGyroBias to zero quiet gyro, got norm %.5f", gNorm)
			}

			// Sudden magnet spike must NOT corrupt locked 39.5 uT baseline and MUST emit MAG_ANOMALY.
			magSpike = true
			pumpTicks(t, eng, 30)
			snap = eng.Snapshot()
			if absF32(snap.Magnetic.EarthBaseUT-39.5) > 0.5 {
				t.Errorf("baseline corrupted by magnet spike: %.2f uT", snap.Magnetic.EarthBaseUT)
			}
			if snap.Magnetic.DeltaNormUT < 50.0 {
				t.Errorf("expected large DeltaNormUT on magnet spike, got %.2f", snap.Magnetic.DeltaNormUT)
			}
			evs := eng.PollEvents(0, 10)
			if len(evs) == 0 || evs[len(evs)-1].Kind != EventMagAnomaly {
				t.Errorf("expected EventMagAnomaly, got %+v", evs)
			}
		})
	}
}

func TestEventBusCursorDebounceAndAllEventKinds(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.SceneTamperPickup)
	eng, _ := newTestEngine(t, sim, nil)
	eng.SetTamperArmed(true)
	eng.SetBlackBoxAuto(false)

	if eng.LatestEventID() != 0 || eng.PollEvents(0, 10) != nil {
		t.Fatal("expected empty initial event bus")
	}

	// TamperPickup produces both TAMPER_ALERT and DROP_SHOCK.
	pumpTicks(t, eng, 550)
	// HiddenMagnet produces MAG_ANOMALY.
	eng.SetSimScene(imudrv.SceneHiddenMagnet)
	pumpTicks(t, eng, 320)
	// FanImbalance produces VIB_FAULT (or learn QuietDesk and switch -> machine FAULT).
	eng.SetSimScene(imudrv.SceneQuietDesk)
	pumpTicks(t, eng, 160)
	_, _, err := eng.LearnMachineWithMetrics("DeskRef")
	if err != nil {
		t.Fatalf("LearnMachineWithMetrics failed: %v", err)
	}
	eng.SetSimScene(imudrv.SceneFanImbalance)
	pumpTicks(t, eng, 200)
	// Manual BlackBox dump produces BLACKBOX_SAVED.
	if _, err := eng.TriggerBlackBoxDump("test_event"); err != nil {
		t.Fatalf("TriggerBlackBoxDump failed: %v", err)
	}

	all := eng.PollEvents(0, 0)
	seen := make(map[string]int)
	for _, ev := range all {
		seen[ev.Kind]++
	}
	for _, kind := range []string{EventTamperAlert, EventDropShock, EventMagAnomaly, EventVibFault, EventBlackBoxSaved} {
		if seen[kind] == 0 {
			t.Errorf("missing expected event kind %s (seen=%v)", kind, seen)
		}
	}

	// Cursor pagination with limit=2 never skips or repeats IDs.
	var cursor uint64
	var paged []StudioEvent
	for {
		batch := eng.PollEvents(cursor, 2)
		if len(batch) == 0 {
			break
		}
		for _, ev := range batch {
			if ev.ID <= cursor {
				t.Fatalf("non-monotonic cursor ID %d <= %d", ev.ID, cursor)
			}
			cursor = ev.ID
			paged = append(paged, ev)
		}
	}
	if len(paged) != len(all) || cursor != eng.LatestEventID() {
		t.Fatalf("paged len=%d all=%d cursor=%d latest=%d", len(paged), len(all), cursor, eng.LatestEventID())
	}

	// Secret knock emits KNOCK_MATCH.
	tapTicks := map[int]bool{10: true, 35: true, 85: true, 230: true, 255: true, 305: true}
	tr := &stubTransport{
		fn: func(tick int) imudrv.RawSample {
			ax := -imudrv.GravityMS2
			if tapTicks[tick] {
				ax -= imudrv.GravityMS2 * 0.85
			}
			return imudrv.RawSample{Timestamp: time.Now(), AccelMS2: [3]float32{ax, 0, 0}, MagUT: [3]float32{42.4, 0, 22.5}, MagFresh: tick%10 == 0}
		},
	}
	kEng, _ := newTestEngine(t, tr, nil)
	kEng.StartKnockEnroll()
	pumpTicks(t, kEng, 460)
	kEvs := kEng.PollEvents(0, 10)
	if len(kEvs) == 0 || kEvs[len(kEvs)-1].Kind != EventKnockMatch {
		t.Errorf("expected EventKnockMatch, got %+v", kEvs)
	}
}

func TestBlackBoxAutoSaveAndPruning(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.SceneTamperPickup)
	eng, dir := newTestEngine(t, sim, nil)
	eng.SetTamperArmed(true)
	eng.SetBlackBoxAuto(true)

	// 400 ticks triggers tamper/shock around tick 305; +1050 more ticks completes 1000 post samples and flushes!
	pumpTicks(t, eng, 1450)
	bb := eng.BlackBoxStatus()
	if bb.AutoSaveCount < 1 || !strings.HasPrefix(bb.LastSavedName, "bb_") {
		t.Fatalf("expected auto-saved BlackBox capture, got %+v", bb)
	}
	rec, err := eng.LoadCapture(bb.LastSavedName)
	if err != nil || len(rec.Samples) < imudsp.PreTriggerPostSamples {
		t.Fatalf("loaded auto BlackBox capture err=%v samples=%d", err, len(rec.Samples))
	}

	// Manual dumps beyond 20 auto-prune to <= 20 bb_*.imujson files.
	for i := range 22 {
		if _, err := eng.TriggerBlackBoxDump(fmt.Sprintf("dump_%d", i)); err != nil {
			t.Fatalf("TriggerBlackBoxDump %d failed: %v", i, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "captures"))
	if err != nil {
		t.Fatal(err)
	}
	bbCount := 0
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), "bb_") && strings.HasSuffix(ent.Name(), ".imujson") {
			bbCount++
		}
	}
	if bbCount != maxAutoBlackBoxKeep {
		t.Fatalf("bb_*.imujson count = %d, want %d after pruning", bbCount, maxAutoBlackBoxKeep)
	}
}

func TestDualShaperExportMoonrakerPedometerAndDiagnosis(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.ScenePrinterResonance)
	eng, dir := newTestEngine(t, sim, nil)
	pumpTicks(t, eng, 220)

	// Export before recording must error cleanly.
	if _, err := eng.ExportKlipperBundle("empty"); err == nil {
		t.Error("expected error exporting Klipper bundle before recording any axis")
	}

	dsX := eng.RecordShaperAxis("X")
	dsY := eng.RecordShaperAxis("Y")
	if !dsX.HasX || !dsY.HasX || !dsY.HasY || dsY.MaxAccelMMs2 < shaperMinAccelMMs2 {
		t.Fatalf("unexpected DualShaper state: X=%+v Y=%+v", dsX, dsY)
	}
	if !strings.Contains(dsY.ConfigSnippet, "[input_shaper]") || !strings.Contains(dsY.ConfigSnippet, "[printer]") {
		t.Fatalf("missing Klipper sections in ConfigSnippet:\n%s", dsY.ConfigSnippet)
	}
	cfgPath, err := eng.ExportKlipperBundle("k1c_xy")
	if err != nil || !strings.HasPrefix(cfgPath, filepath.Join(dir, "exports")) {
		t.Fatalf("ExportKlipperBundle = (%q, %v)", cfgPath, err)
	}

	// Diagnostic Markdown export (live + from saved capture).
	liveMD, err := eng.ExportDiagnosticMarkdown("")
	if err != nil || !strings.HasSuffix(liveMD, ".md") {
		t.Fatalf("live ExportDiagnosticMarkdown = (%q, %v)", liveMD, err)
	}
	savedCap, err := eng.SaveCapture("diag_cap", "notes")
	if err != nil {
		t.Fatal(err)
	}
	capMD, err := eng.ExportDiagnosticMarkdown(savedCap.Name)
	if err != nil || !strings.HasSuffix(capMD, "_report.md") {
		t.Fatalf("capture ExportDiagnosticMarkdown = (%q, %v)", capMD, err)
	}

	// ProbeMoonraker in --sim mode returns simulated K1C without hitting network.
	simSt := eng.ProbeMoonraker(context.Background(), "")
	if !simSt.Online || simSt.Hostname != "creality-k1c" || !eng.DualShaperStatus().PrinterOnline {
		t.Fatalf("sim ProbeMoonraker = %+v, dual=%+v", simSt, eng.DualShaperStatus())
	}

	// ProbeMoonraker against httptest.NewServer performs strictly GET /printer/info.
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"hostname":"k1c-lab","state":"ready","software_version":"v0.12.0-123"}}`))
	}))
	defer srv.Close()
	liveSt := eng.ProbeMoonraker(context.Background(), srv.URL)
	if !liveSt.Online || liveSt.Hostname != "k1c-lab" || gotMethod != http.MethodGet || gotPath != "/printer/info" {
		t.Fatalf("httptest ProbeMoonraker = %+v (method=%s path=%s)", liveSt, gotMethod, gotPath)
	}
	if badSt := eng.ProbeMoonraker(context.Background(), "ftp://bad"); badSt.Online || badSt.Error == "" {
		t.Errorf("expected offline status on bad scheme, got %+v", badSt)
	}
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer errSrv.Close()
	if failSt := eng.ProbeMoonraker(context.Background(), errSrv.URL); failSt.Online || failSt.Error == "" {
		t.Errorf("expected offline status on HTTP 500, got %+v", failSt)
	}

	eng.ClearDualShaper()
	if cleared := eng.DualShaperStatus(); cleared.HasX || cleared.HasY {
		t.Errorf("ClearDualShaper did not reset X/Y: %+v", cleared)
	}

	// SampleAveragedVib returns stable peak near 38 Hz.
	avgM, avgML := eng.SampleAveragedVib()
	if avgM.PeakFreqHz < 34 || avgM.PeakFreqHz > 42 || !avgML.Valid {
		t.Errorf("SampleAveragedVib unexpected: metrics=%+v ml=%+v", avgM, avgML)
	}

	// Pedometer walking detection via Engine pipeline.
	walkTr := &stubTransport{
		fn: func(tick int) imudrv.RawSample {
			tSec := float64(tick) * 0.01
			// Landscape raw -X maps to body +Z (vertical).
			ax := -imudrv.GravityMS2 * (1.0 + 0.35*float32(math.Sin(2*math.Pi*2.0*tSec)))
			return imudrv.RawSample{Timestamp: time.Now(), AccelMS2: [3]float32{ax, 0, 0}, MagUT: [3]float32{42.4, 0, 22.5}, MagFresh: tick%10 == 0}
		},
	}
	walkEng, _ := newTestEngine(t, walkTr, nil)
	pumpTicks(t, walkEng, 500)
	pedo := walkEng.Snapshot().Pedometer
	if pedo.Steps < 7 || pedo.CadenceSPM < 100 || pedo.SymmetryPct < 80 {
		t.Errorf("walking Pedometer unexpected: %+v", pedo)
	}
	walkEng.ResetPedometer()
	if walkEng.Snapshot().Pedometer.Steps != 0 {
		t.Errorf("ResetPedometer did not zero steps")
	}

	// DiagnoseSnapshot covers every branch with non-empty plain-English guidance.
	diagCases := []struct {
		name   string
		vib    VibrationSnapshot
		mag    MagneticSnapshot
		tamper TamperSnapshot
	}{
		{"nominal_cal", VibrationSnapshot{Metrics: imudsp.VibMetrics{ISOGrade: "A"}}, MagneticSnapshot{Calibrated: true}, TamperSnapshot{}},
		{"iso_b_uncal", VibrationSnapshot{Metrics: imudsp.VibMetrics{ISOGrade: "B"}}, MagneticSnapshot{Calibrated: false}, TamperSnapshot{Armed: true}},
		{"iso_c_mag_distort", VibrationSnapshot{Metrics: imudsp.VibMetrics{ISOGrade: "C", PeakFreqHz: 38}, ML: imuml.VibResult{Label: "3DPrinter_Resonance"}}, MagneticSnapshot{FieldDistorted: true, DeltaNormUT: 22}, TamperSnapshot{}},
		{"iso_d_mag_alert_tamper", VibrationSnapshot{Metrics: imudsp.VibMetrics{ISOGrade: "D", PeakFreqHz: 25, RMSVelMMs: 6.1}}, MagneticSnapshot{DeltaNormUT: 55}, TamperSnapshot{Armed: true, STALTATriggered: true, PeakDynG: 1.5}},
	}
	shaper := RecommendInputShaper("X", imudsp.VibMetrics{PeakFreqHz: 38, PeakMagG: 0.15, QFactor: 6})
	for _, dc := range diagCases {
		d := DiagnoseSnapshot(dc.vib, dc.mag, dc.tamper, shaper)
		if d.VibAdvice == "" || d.MagAdvice == "" || d.TamperAdvice == "" || d.NextAction == "" {
			t.Errorf("DiagnoseSnapshot(%s) returned empty field: %+v", dc.name, d)
		}
	}
}
