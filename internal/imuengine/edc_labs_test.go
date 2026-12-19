package imuengine

import (
	"context"
	"math"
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

func TestEDCTapHollowWallAndSurfaceEnrollment(t *testing.T) {
	suite, err := imuml.LoadSuite("")
	if err != nil {
		t.Fatalf("LoadSuite failed: %v", err)
	}

	for _, tc := range []struct {
		name  string
		suite *imuml.Suite
	}{
		{"loaded_suite", suite},
		{"nil_suite_fallback", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sim := imudrv.NewSimTransport(imudrv.SceneTapHollowWall)
			eng, _ := newTestEngine(t, sim, tc.suite)

			// Enrolling before any tap must fail cleanly.
			if _, err := eng.EnrollSurface("Premature"); err == nil {
				t.Fatal("expected error enrolling surface before any tap")
			}

			// Pump 160 ticks (1.6 s) to capture at least one full hollow drywall tap.
			pumpTicks(t, eng, 160)
			snap := eng.Snapshot()

			if !snap.Tap.HasTap {
				t.Fatalf("expected Tap.HasTap=true after SceneTapHollowWall, got %+v", snap.Tap)
			}
			if snap.Tap.Metrics.PeakG < 0.5 || snap.Tap.Metrics.DecayMs < 100.0 {
				t.Errorf("unexpected hollow wall TapMetrics: %+v", snap.Tap.Metrics)
			}
			if snap.Tap.Metrics.DrumHz < 14.0 || snap.Tap.Metrics.DrumHz > 40.0 {
				t.Errorf("expected hollow wall drum ~28 Hz, got %.1f Hz", snap.Tap.Metrics.DrumHz)
			}
			if !snap.Tap.ML.Valid || snap.Tap.ML.Label == "" {
				t.Errorf("expected valid Tap ML result, got %+v", snap.Tap.ML)
			}
			if !snap.Tap.StudDetected || snap.Tap.MagDeltaUT < tapStudThresholdUT {
				t.Errorf("expected StudDetected=true (>= %.1f uT), got delta=%.2f stud=%v",
					tapStudThresholdUT, snap.Tap.MagDeltaUT, snap.Tap.StudDetected)
			}
			var wavePeak float32
			for _, v := range snap.Tap.Waveform {
				wavePeak = max(wavePeak, absF32(v))
			}
			if wavePeak < 0.2 {
				t.Errorf("expected non-flat Tap waveform, got peak=%.3f", wavePeak)
			}

			// Verify EventTapMaterial was emitted on StudioEventBus.
			events := eng.PollEvents(0, 64)
			foundTapEv := false
			for _, ev := range events {
				if ev.Kind == EventTapMaterial {
					foundTapEv = true
					if ev.Detail == "" {
						t.Errorf("expected non-empty EventTapMaterial detail: %+v", ev)
					}
				}
			}
			if !foundTapEv {
				t.Errorf("expected %s event on bus, got %+v", EventTapMaterial, events)
			}

			// Enroll the captured surface and verify subsequent tap cosine match.
			if _, err := eng.EnrollSurface("   "); err == nil {
				t.Fatal("expected error for blank surface name")
			}
			prof, err := eng.EnrollSurface("Hallway_Drywall")
			if err != nil {
				t.Fatalf("EnrollSurface failed: %v", err)
			}
			if prof.Name != "Hallway_Drywall" || prof.Material == "" || prof.DecayMs <= 0 {
				t.Errorf("unexpected enrolled SurfaceProfile: %+v", prof)
			}

			pumpTicks(t, eng, 140)
			snap = eng.Snapshot()
			if len(snap.Tap.Surfaces) != 1 || snap.Tap.Surfaces[0].Name != "Hallway_Drywall" {
				t.Fatalf("expected 1 enrolled surface, got %+v", snap.Tap.Surfaces)
			}
			if snap.Tap.BestSurfaceName != "Hallway_Drywall" || snap.Tap.BestSurfaceCos < 0.85 {
				t.Errorf("expected high cosine match to Hallway_Drywall, got name=%q cos=%.3f",
					snap.Tap.BestSurfaceName, snap.Tap.BestSurfaceCos)
			}

			if err := eng.ClearSurfaces(); err != nil {
				t.Fatalf("ClearSurfaces failed: %v", err)
			}
			snap = eng.Snapshot()
			if len(snap.Tap.Surfaces) != 0 || snap.Tap.BestSurfaceName != "" {
				t.Errorf("expected cleared surfaces, got %+v", snap.Tap)
			}

			eng.ResetTap()
			snap = eng.Snapshot()
			if snap.Tap.HasTap || snap.Tap.Metrics.PeakG != 0 {
				t.Errorf("expected reset TapSnapshot, got %+v", snap.Tap)
			}
		})
	}
}

func TestEDCBioChestPulseAndKeystrokeSideChannel(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.SceneBioChestPulse)
	eng, _ := newTestEngine(t, sim, nil)

	// Pump 650 ticks (6.5 s) so BioFilterBank fills the full 6.4 s BCG/breath window.
	pumpTicks(t, eng, 650)
	snap := eng.Snapshot()

	if !snap.Bio.Ready {
		t.Fatalf("expected Bio.Ready=true after 6.5 s, got %+v", snap.Bio)
	}
	if !snap.Bio.Metrics.MotionValid {
		t.Errorf("expected Bio.Metrics.MotionValid=true, got %+v", snap.Bio.Metrics)
	}
	if snap.Bio.Metrics.HeartRateBPM < 52.0 || snap.Bio.Metrics.HeartRateBPM > 85.0 {
		t.Errorf("expected chest pulse near 68 BPM, got %.1f BPM", snap.Bio.Metrics.HeartRateBPM)
	}
	if snap.Bio.Metrics.BreathRPM < 9.0 || snap.Bio.Metrics.BreathRPM > 20.0 {
		t.Errorf("expected breathing near 14 BR/m, got %.1f BR/m", snap.Bio.Metrics.BreathRPM)
	}
	if snap.Bio.Metrics.SteadinessGrade == "" {
		t.Errorf("expected steadiness grade, got %+v", snap.Bio.Metrics)
	}
	if !snap.Bio.ML.Valid || snap.Bio.ML.Label != "Resting_Pulse" {
		t.Errorf("expected Resting_Pulse Bio ML result, got %+v", snap.Bio.ML)
	}
	var bcgPeak, breathPeak float32
	for i := range 64 {
		bcgPeak = max(bcgPeak, absF32(snap.Bio.BCGWave[i]))
		breathPeak = max(breathPeak, absF32(snap.Bio.BreathWave[i]))
	}
	if bcgPeak < 0.5 || breathPeak < 0.1 {
		t.Errorf("expected non-zero BCG (%.2f) and Breath (%.2f) waves", bcgPeak, breathPeak)
	}

	// Synthetic desk keystroke cadence via stubTransport (0.18 g impulses every 150 ms).
	ksStub := &stubTransport{
		fn: func(tick int) imudrv.RawSample {
			az := float32(0)
			if tick >= 50 && tick%15 == 0 {
				az = 0.18 * imudrv.GravityMS2
			}
			return imudrv.RawSample{
				Timestamp: time.Now(),
				AccelMS2:  [3]float32{-imudrv.GravityMS2 - az, 0, 0},
				MagUT:     [3]float32{42.4, 0, 22.5},
				MagFresh:  tick%10 == 0,
			}
		},
	}
	ksEng, _ := newTestEngine(t, ksStub, nil)
	pumpTicks(t, ksEng, 260)
	ksSnap := ksEng.Snapshot()
	if ksSnap.Bio.Keystroke.KeyCount < 8 {
		t.Errorf("expected >= 8 detected keystrokes, got %+v", ksSnap.Bio.Keystroke)
	}
	if ksSnap.Bio.Keystroke.EstWPM < 40.0 || ksSnap.Bio.Keystroke.EstWPM > 120.0 {
		t.Errorf("expected ~80 WPM (150 ms cadence), got %.1f WPM", ksSnap.Bio.Keystroke.EstWPM)
	}

	// ResetBio must clear BioFilterBank while preserving Keystroke stats.
	prevKeys := ksSnap.Bio.Keystroke.KeyCount
	ksEng.ResetBio()
	afterResetBio := ksEng.Snapshot()
	if afterResetBio.Bio.Ready || afterResetBio.Bio.Metrics.HeartRateBPM != 0 {
		t.Errorf("expected Bio cleared after ResetBio, got %+v", afterResetBio.Bio)
	}
	if afterResetBio.Bio.Keystroke.KeyCount != prevKeys {
		t.Errorf("expected ResetBio to preserve keystrokes (%d), got %d", prevKeys, afterResetBio.Bio.Keystroke.KeyCount)
	}

	// ResetKeystroke must clear Keystroke counters.
	ksEng.ResetKeystroke()
	if got := ksEng.Snapshot().Bio.Keystroke.KeyCount; got != 0 {
		t.Errorf("expected KeyCount=0 after ResetKeystroke, got %d", got)
	}
}

func TestEDCGestureCircleCaptureEnrollAndAutoFinalize(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.SceneGestureCircle)
	eng, _ := newTestEngine(t, sim, nil)

	// Enrolling before any gesture must error.
	if _, err := eng.EnrollCustomGesture("Early", "noop"); err == nil {
		t.Fatal("expected error enrolling custom gesture before capture")
	}

	// Warm up AHRS briefly.
	pumpTicks(t, eng, 20)

	// Too-short capture (< GestureMinRaw) must cleanly stop without casting.
	eng.StartGestureCapture()
	pumpTicks(t, eng, 4)
	shortSnap := eng.FinishGestureCapture()
	if shortSnap.Recording || shortSnap.HasGesture || shortSnap.CastCount != 0 {
		t.Errorf("expected short stroke to be ignored, got %+v", shortSnap)
	}

	// Capture a full 1.2 s Circle_CW stroke.
	sinceID := eng.LatestEventID()
	eng.StartGestureCapture()
	if !eng.Snapshot().Gesture.Recording {
		t.Fatal("expected Recording=true after StartGestureCapture")
	}
	pumpTicks(t, eng, 120)
	if got := eng.Snapshot().Gesture.RawSamples; got != 120 {
		t.Fatalf("expected 120 raw samples, got %d", got)
	}

	gSnap := eng.FinishGestureCapture()
	if gSnap.Recording || !gSnap.HasGesture || gSnap.CastCount != 1 {
		t.Fatalf("unexpected GestureSnapshot after finish: %+v", gSnap)
	}
	if !gSnap.ML.Valid || gSnap.ML.Label != "Circle_CW" {
		t.Errorf("expected Circle_CW classification, got %+v", gSnap.ML)
	}

	// Verify ribbon spans non-trivial 2D area.
	var maxAbs float32
	for _, pt := range gSnap.Ribbon {
		maxAbs = max(maxAbs, max(absF32(pt[0]), absF32(pt[1])))
	}
	if maxAbs < 0.5 {
		t.Errorf("expected normalized 2D ribbon spanning [-1..1], got maxAbs=%.3f", maxAbs)
	}

	// Verify GESTURE_MATCH event with Gesture field populated.
	evs := eng.PollEvents(sinceID, 32)
	matchedEv := false
	for _, ev := range evs {
		if ev.Kind == EventGestureMatch && ev.Gesture == "Circle_CW" {
			matchedEv = true
		}
	}
	if !matchedEv {
		t.Errorf("expected %s event with Gesture=Circle_CW, got %+v", EventGestureMatch, evs)
	}

	// Enroll custom gesture and verify subsequent cast matches with cosine >= 0.80.
	if _, err := eng.EnrollCustomGesture(" ", "noop"); err == nil {
		t.Fatal("expected error for blank custom gesture name")
	}
	cg, err := eng.EnrollCustomGesture("Portal_Open", "toggle_relay")
	if err != nil {
		t.Fatalf("EnrollCustomGesture failed: %v", err)
	}
	if cg.Name != "Portal_Open" || cg.ActionHint != "toggle_relay" {
		t.Errorf("unexpected CustomGesture: %+v", cg)
	}

	sinceID = eng.LatestEventID()
	eng.StartGestureCapture()
	pumpTicks(t, eng, 120)
	gSnap2 := eng.FinishGestureCapture()
	if gSnap2.MatchedCustom != "Portal_Open" || gSnap2.MatchedCustomCos < gestureCustomMinCos {
		t.Errorf("expected custom match Portal_Open (>=%.2f), got name=%q cos=%.3f",
			gestureCustomMinCos, gSnap2.MatchedCustom, gSnap2.MatchedCustomCos)
	}
	if gSnap2.CastCount != 2 || len(gSnap2.CustomGestures) != 1 {
		t.Errorf("expected CastCount=2 and 1 CustomGesture, got count=%d len=%d",
			gSnap2.CastCount, len(gSnap2.CustomGestures))
	}

	evs2 := eng.PollEvents(sinceID, 32)
	matchedCustomEv := false
	for _, ev := range evs2 {
		if ev.Kind == EventGestureMatch && ev.Gesture == "Portal_Open" {
			matchedCustomEv = true
		}
	}
	if !matchedCustomEv {
		t.Errorf("expected %s event with Gesture=Portal_Open, got %+v", EventGestureMatch, evs2)
	}

	// Auto-finalize when reaching GestureMaxRaw (180 ticks); calling FinishGestureCapture
	// afterwards must NOT double-increment CastCount.
	eng.StartGestureCapture()
	pumpTicks(t, eng, imudsp.GestureMaxRaw+10)
	autoSnap := eng.Snapshot().Gesture
	if autoSnap.Recording || autoSnap.RawSamples != imudsp.GestureMaxRaw || autoSnap.CastCount != 3 {
		t.Errorf("expected auto-finalize at %d samples with CastCount=3, got %+v", imudsp.GestureMaxRaw, autoSnap)
	}
	dupSnap := eng.FinishGestureCapture()
	if dupSnap.CastCount != 3 {
		t.Errorf("FinishGestureCapture after auto-finalize double-counted: %d", dupSnap.CastCount)
	}

	if err := eng.ClearCustomGestures(); err != nil {
		t.Fatalf("ClearCustomGestures failed: %v", err)
	}
	cleared := eng.Snapshot().Gesture
	if len(cleared.CustomGestures) != 0 || cleared.MatchedCustom != "" {
		t.Errorf("expected cleared custom gestures, got %+v", cleared)
	}
}

func TestEDCNilMachineStoreErrors(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.SceneTapHollowWall)
	eng := NewEngine(sim, nil, nil, nil, nil, "", "", config.DefaultSettings())
	pumpTicks(t, eng, 120)

	if _, err := eng.EnrollSurface("Wall"); err == nil || !strings.Contains(err.Error(), "machine store") {
		t.Errorf("expected machine store unavailable error for EnrollSurface, got %v", err)
	}
	if _, err := eng.EnrollCustomGesture("Wave", ""); err == nil || !strings.Contains(err.Error(), "machine store") {
		t.Errorf("expected machine store unavailable error for EnrollCustomGesture, got %v", err)
	}
	if err := eng.ClearSurfaces(); err != nil {
		t.Errorf("ClearSurfaces with nil store should return nil, got %v", err)
	}
	if err := eng.ClearCustomGestures(); err != nil {
		t.Errorf("ClearCustomGestures with nil store should return nil, got %v", err)
	}
}

func TestEDCFallbackClassifiersAllBranches(t *testing.T) {
	// Tap fallback classes across physical regimes.
	var tapTensor [4 * imudsp.TapWindowLen]float32
	for i := range imudsp.TapWindowLen {
		tapTensor[3*imudsp.TapWindowLen+i] = 0.5
	}
	tapCases := []struct {
		name    string
		metrics imudsp.TapMetrics
		want    string
	}{
		{"hollow_drywall", imudsp.TapMetrics{PeakG: 1.1, DecayMs: 180, DrumHz: 26}, "Hollow_Drywall"},
		{"metal_hollow", imudsp.TapMetrics{PeakG: 1.0, DecayMs: 190, DrumHz: 42}, "Metal_Hollow"},
		{"concrete_brick", imudsp.TapMetrics{PeakG: 1.2, DecayMs: 40, DrumHz: 36}, "Concrete_Brick"},
		{"glass_ceramic", imudsp.TapMetrics{PeakG: 0.6, DecayMs: 50, DrumHz: 44}, "Glass_Ceramic"},
		{"composite_foam", imudsp.TapMetrics{PeakG: 0.4, DecayMs: 60, DrumHz: 12}, "Composite_Foam"},
		{"plastic_acrylic", imudsp.TapMetrics{PeakG: 0.7, DecayMs: 100, DrumHz: 32}, "Plastic_Acrylic"},
		{"metal_solid", imudsp.TapMetrics{PeakG: 0.9, DecayMs: 75, DrumHz: 22}, "Metal_Solid"},
		{"solid_wood", imudsp.TapMetrics{PeakG: 0.5, DecayMs: 105, DrumHz: 22}, "Solid_Wood"},
	}
	for _, tc := range tapCases {
		t.Run("tap_"+tc.name, func(t *testing.T) {
			res := fallbackTapInfer(tc.metrics, &tapTensor)
			if !res.Valid || res.Label != tc.want {
				t.Errorf("fallbackTapInfer(%+v) = %q, want %q", tc.metrics, res.Label, tc.want)
			}
		})
	}

	// Bio fallback classes.
	bioCases := []struct {
		name    string
		metrics imudsp.BioMetrics
		want    string
	}{
		{"motion_artifact", imudsp.BioMetrics{MotionValid: false}, "Motion_Artifact"},
		{"heart_elevated", imudsp.BioMetrics{MotionValid: true, HeartRateBPM: 112}, "Heart_Elevated"},
		{"resting_pulse", imudsp.BioMetrics{MotionValid: true, HeartRateBPM: 68}, "Resting_Pulse"},
		{"deep_breath", imudsp.BioMetrics{MotionValid: true, BreathRPM: 9}, "Deep_Breath"},
		{"shallow_breath", imudsp.BioMetrics{MotionValid: true, BreathRPM: 18}, "Shallow_Breath"},
		{"no_contact", imudsp.BioMetrics{MotionValid: true}, "No_Contact"},
	}
	for _, tc := range bioCases {
		t.Run("bio_"+tc.name, func(t *testing.T) {
			res := fallbackBioInfer(tc.metrics)
			if !res.Valid || res.Label != tc.want {
				t.Errorf("fallbackBioInfer(%+v) = %q, want %q", tc.metrics, res.Label, tc.want)
			}
		})
	}

	// Gesture shape classifier branches.
	shapeCases := []struct {
		name string
		e, l, d, area, dx, dy, tw float32
		rev  int
		want string
	}{
		{"idle", 0.01, 0.2, 0.1, 0, 0, 0, 0, 0, "Idle_Still"},
		{"circle", 0.3, 6.0, 0.2, 2.8, 0.1, 0.1, 0, 2, "Circle_CW"},
		{"twist_cw", 0.3, 1.0, 0.8, 0.1, 0.5, 0.1, 0.6, 0, "Twist_CW"},
		{"twist_ccw", 0.3, 1.0, 0.8, 0.1, 0.5, 0.1, -0.6, 0, "Twist_CCW"},
		{"shake", 0.3, 4.0, 0.2, 0.1, 0.1, 0.1, 0.1, 4, "Shake_Double"},
		{"flick_right", 0.3, 2.0, 1.9, 0.05, 1.8, 0.2, 0.1, 0, "Flick_Right"},
		{"flick_left", 0.3, 2.0, 1.9, 0.05, -1.8, 0.2, 0.1, 0, "Flick_Left"},
		{"flick_up", 0.3, 2.0, 1.9, 0.05, 0.2, 1.8, 0.1, 0, "Flick_Up"},
		{"flick_down", 0.3, 2.0, 1.9, 0.05, 0.2, -1.8, 0.1, 0, "Flick_Down"},
	}
	for _, tc := range shapeCases {
		t.Run("gesture_"+tc.name, func(t *testing.T) {
			_, got, _ := classifyGestureShape(tc.e, tc.l, tc.d, tc.area, tc.dx, tc.dy, tc.tw, tc.rev)
			if got != tc.want {
				t.Errorf("classifyGestureShape = %q, want %q", got, tc.want)
			}
		})
	}

	// copyTapWaveform fallback to dominant non-Z axis and envelope.
	var xDom [4 * imudsp.TapWindowLen]float32
	xDom[10] = 0.9
	var out [imudsp.TapWindowLen]float32
	copyTapWaveform(&xDom, &out)
	if out[10] != 0.9 {
		t.Errorf("expected X dominant channel copied, got %.2f", out[10])
	}
	var envOnly [4 * imudsp.TapWindowLen]float32
	envOnly[3*imudsp.TapWindowLen+5] = 0.42
	copyTapWaveform(&envOnly, &out)
	if out[5] != 0.42 {
		t.Errorf("expected envelope fallback copied, got %.2f", out[5])
	}

	// Empty matcher edge cases.
	if name, cos := matchBestSurface([16]float32{1}, nil); name != "" || cos != 0 {
		t.Errorf("expected empty surface match, got %q %.2f", name, cos)
	}
	if name, cos := matchBestGesture([16]float32{1}, nil); name != "" || cos != 0 {
		t.Errorf("expected empty gesture match, got %q %.2f", name, cos)
	}

	// Multi-reversal ribbon helper check.
	var zig [imudsp.GestureResampleLen][2]float32
	for i := range zig {
		zig[i][0] = float32(math.Sin(float64(i) * 0.9))
	}
	if rev := countRibbonReversals(&zig); rev < 3 {
		t.Errorf("expected >= 3 reversals in sine zigzag, got %d", rev)
	}
}

func TestEDCLabsConcurrencyRaceFree(t *testing.T) {
	sim := imudrv.NewSimTransport(imudrv.SceneTapHollowWall)
	eng, _ := newTestEngine(t, sim, nil)

	ctx, cancel := context.WithCancel(context.Background())
	eng.Start(ctx)
	defer func() {
		cancel()
		eng.Stop()
	}()

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for range 25 {
			_ = eng.Snapshot()
			_ = eng.PollEvents(0, 16)
			time.Sleep(2 * time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		for range 10 {
			eng.StartGestureCapture()
			time.Sleep(5 * time.Millisecond)
			_ = eng.FinishGestureCapture()
			_, _ = eng.EnrollCustomGesture("Race_Gest", "test")
			_ = eng.ClearCustomGestures()
		}
	}()
	go func() {
		defer wg.Done()
		for range 10 {
			_, _ = eng.EnrollSurface("Race_Wall")
			eng.ResetBio()
			eng.ResetKeystroke()
			time.Sleep(4 * time.Millisecond)
			_ = eng.ClearSurfaces()
			eng.ResetTap()
		}
	}()
	wg.Wait()

	// Ensure store remains valid after concurrent mutations.
	var _ []imustore.SurfaceProfile = eng.Snapshot().Tap.Surfaces
	var _ []imustore.CustomGesture = eng.Snapshot().Gesture.CustomGestures
}

func TestMagneticNoiseFloorPreventsFalseAlert(t *testing.T) {
	cases := []struct {
		name      string
		mag       MagneticSnapshot
		wantLevel string
	}{
		{
			name: "sub_noise_desk_dip_not_alert",
			mag: MagneticSnapshot{
				NormUT:      40.2,
				DeltaNormUT: 0.16,
				Anomaly:     imuml.MagAnomalyResult{Valid: true, IsAnomaly: true, AnomalyZ: 8.9, FaultReason: "Permanent magnet"},
			},
			wantLevel: "OK",
		},
		{
			name: "real_ae_anomaly_with_delta_alerts",
			mag: MagneticSnapshot{
				NormUT:      52.0,
				DeltaNormUT: 12.0,
				Anomaly:     imuml.MagAnomalyResult{Valid: true, IsAnomaly: true, AnomalyZ: 6.2, FaultReason: "Permanent magnet"},
			},
			wantLevel: "ALERT",
		},
		{
			name: "moderate_delta_warns",
			mag: MagneticSnapshot{
				NormUT:      45.0,
				DeltaNormUT: 3.5,
				Anomaly:     imuml.MagAnomalyResult{Valid: true, IsAnomaly: true, AnomalyZ: 3.8},
			},
			wantLevel: "WARN",
		},
		{
			name: "raw_large_delta_always_alerts",
			mag: MagneticSnapshot{
				NormUT:      90.0,
				DeltaNormUT: 42.0,
			},
			wantLevel: "ALERT",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := ComputeHomeVerdict(TelemetrySnapshot{}, AttitudeSnapshot{}, VibrationSnapshot{}, tc.mag, TamperSnapshot{})
			if v.Level != tc.wantLevel {
				t.Errorf("ComputeHomeVerdict() level = %q, want %q (headline=%q subline=%q)", v.Level, tc.wantLevel, v.Headline, v.Subline)
			}
		})
	}
}
