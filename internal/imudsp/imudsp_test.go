package imudsp

import (
	"math"
	"math/bits"
	"testing"

	"imu-studio/internal/config"
)

func TestFFTPlanComputeMagnitudeAndVibMetrics(t *testing.T) {
	plan := NewFFTPlan()
	var samples [FFTSize]float32
	var mag [FFTBins]float32

	// 25 Hz pure sinusoid (exact bin 32 at 100 Hz / 128 = 0.78125 Hz/bin) with 0.10 g amplitude + 1.0 g DC offset.
	const freqHz = 25.0
	const ampG = 0.10
	for i := range FFTSize {
		samples[i] = 1.0 + float32(ampG*math.Sin(2*math.Pi*freqHz*float64(i)/NominalSampleRateHz))
	}
	plan.ComputeMagnitude(&samples, &mag)

	// DC must be removed; bin 32 must capture ~0.10 g peak.
	if mag[0] > 1e-4 {
		t.Fatalf("DC bin 0 = %v, want ~0 after mean subtraction", mag[0])
	}
	if math.Abs(float64(mag[32]-ampG)) > 0.008 {
		t.Fatalf("bin 32 mag = %v, want ~%v", mag[32], ampG)
	}

	m := ComputeVibMetrics(&mag, NominalSampleRateHz)
	if math.Abs(float64(m.PeakFreqHz-25.0)) > 0.25 {
		t.Errorf("PeakFreqHz = %v, want ~25.0", m.PeakFreqHz)
	}
	if math.Abs(float64(m.PeakRPM-1500.0)) > 15.0 {
		t.Errorf("PeakRPM = %v, want ~1500", m.PeakRPM)
	}
	// Expected RMS velocity: (0.10 * 9806.65 / (2*pi*25)) / sqrt(2) ~= 4.415 mm/s -> ISO Grade C (< 4.5).
	if m.RMSVelMMs < 3.8 || m.RMSVelMMs > 5.0 {
		t.Errorf("RMSVelMMs = %v, want ~4.42", m.RMSVelMMs)
	}
	if m.ISOGrade != "C" {
		t.Errorf("ISOGrade = %q, want C (RMSVel=%v)", m.ISOGrade, m.RMSVelMMs)
	}
	if m.QFactor < 5.0 {
		t.Errorf("QFactor = %v, expected high Q for sharp 25 Hz tone", m.QFactor)
	}

	// Nil safety and ISO grade boundary table.
	plan.ComputeMagnitude(nil, nil)
	if got := ComputeVibMetrics(nil, 0); got.ISOGrade != "A" {
		t.Errorf("nil mag ISOGrade = %q, want A", got.ISOGrade)
	}
	gradeTests := []struct {
		vel  float32
		want string
	}{
		{0.2, "A"},
		{1.2, "B"},
		{3.0, "C"},
		{5.5, "D"},
		{9.0, "F"},
	}
	for _, tc := range gradeTests {
		if got := classifyISO10816(VibMetrics{RMSVelMMs: tc.vel}); got.ISOGrade != tc.want {
			t.Errorf("classifyISO10816(%v) = %q, want %q", tc.vel, got.ISOGrade, tc.want)
		}
	}
}

func TestNormalizeLogFFTBin(t *testing.T) {
	tests := []struct {
		mag, scale float32
		wantMin    float32
		wantMax    float32
	}{
		{0, 100, 0, 0},
		{-0.5, 100, 0, 0},
		{float32(math.NaN()), 100, 0, 0},
		{0.09, 100, 0.39, 0.41},   // log10(1+9)/2.5 = 1.0/2.5 = 0.40
		{100.0, 100, 1.0, 1.0},    // clamped to 1.0
	}
	for _, tc := range tests {
		got := NormalizeLogFFTBin(tc.mag, tc.scale)
		if got < tc.wantMin || got > tc.wantMax {
			t.Errorf("NormalizeLogFFTBin(%v,%v) = %v, want [%v,%v]", tc.mag, tc.scale, got, tc.wantMin, tc.wantMax)
		}
	}
}

func TestMadgwickAHRS6DoF9DoFTareAndGravity(t *testing.T) {
	ahrs := NewMadgwickAHRS(0) // invalid beta defaults to 0.08
	if ahrs.Beta != DefaultMadgwickBeta {
		t.Fatalf("default Beta = %v, want %v", ahrs.Beta, DefaultMadgwickBeta)
	}

	// Converge to +20 deg pitch (stationary accel = (-sin(20), 0, cos(20))).
	pitchRad := 20.0 * math.Pi / 180.0
	ax := float32(-math.Sin(pitchRad))
	az := float32(math.Cos(pitchRad))
	for range 600 {
		ahrs.Update6DoF(0, 0, 0, ax, 0, az, 0.01)
	}
	e := ahrs.Euler()
	if math.Abs(float64(e.PitchDeg-20.0)) > 1.5 || math.Abs(float64(e.RollDeg)) > 1.0 {
		t.Fatalf("6DoF Euler = %+v, want Pitch~20, Roll~0", e)
	}

	// GravityVectorG must match the applied stationary acceleration vector.
	gv := ahrs.GravityVectorG()
	if math.Abs(float64(gv[0]-ax)) > 0.04 || math.Abs(float64(gv[2]-az)) > 0.04 {
		t.Fatalf("GravityVectorG = %v, want ~[%v 0 %v]", gv, ax, az)
	}

	// Tare zeroes out current pitch/roll; ClearTare restores them.
	ahrs.TareCurrent()
	tared := ahrs.Euler()
	if math.Abs(float64(tared.PitchDeg)) > 0.01 || math.Abs(float64(tared.RollDeg)) > 0.01 {
		t.Fatalf("tared Euler = %+v, want ~0", tared)
	}
	ahrs.ClearTare()
	if math.Abs(float64(ahrs.Euler().PitchDeg-20.0)) > 1.5 {
		t.Fatalf("ClearTare failed: %+v", ahrs.Euler())
	}

	// 9DoF convergence + fallback when mag is zero + non-positive dt no-op.
	ahrs.Reset()
	ahrs.Update9DoF(0, 0, 0, 0, 0, 1, 20, 0, -40, 0) // dt=0 no-op
	ahrs.Update9DoF(0, 0, 0, 0, 0, 1, 0, 0, 0, 0.01) // zero mag fallback to 6DoF
	for range 300 {
		ahrs.Update9DoF(0, 0, 0, 0, 0, 1, 22, 0, -42, 0.01)
	}
	q := ahrs.Q
	norm := math.Sqrt(float64(q.W*q.W + q.X*q.X + q.Y*q.Y + q.Z*q.Z))
	if math.Abs(norm-1.0) > 1e-4 {
		t.Fatalf("9DoF quaternion not unit length: %v", norm)
	}
}

// TestMadgwickAHRSFirstSampleGravitySnapInit verifies that launching or switching
// mount presets in any non-flat orientation immediately aligns GravityVectorG() on
// tick 1 (zero startup dynamic-acceleration spike in Vibration/Tap/GForce/Tamper).
func TestMadgwickAHRSFirstSampleGravitySnapInit(t *testing.T) {
	cases := []struct {
		name string
		a    [3]float32
	}{
		{name: "cardputer_raw_neg_x", a: [3]float32{-1.008, -0.031, 0.002}},
		{name: "portrait_neg_y", a: [3]float32{0, -1, 0}},
		{name: "upside_down_neg_z", a: [3]float32{0, 0, -1}},
		{name: "tilted_35_pitch", a: [3]float32{float32(-math.Sin(35 * math.Pi / 180)), 0, float32(math.Cos(35 * math.Pi / 180))}},
		{name: "rolled_40_roll", a: [3]float32{0, float32(math.Sin(40 * math.Pi / 180)), float32(math.Cos(40 * math.Pi / 180))}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ahrs := NewMadgwickAHRS(DefaultMadgwickBeta)
			// Degenerate zero sample must not lock initialized state prematurely.
			ahrs.Update6DoF(0, 0, 0, 0, 0, 0, 0.01)
			// First valid sample snaps immediately.
			ahrs.Update9DoF(0, 0, 0, tc.a[0], tc.a[1], tc.a[2], 2.5, -3.3, 55.9, 0.01)

			n := float32(math.Sqrt(float64(tc.a[0]*tc.a[0] + tc.a[1]*tc.a[1] + tc.a[2]*tc.a[2])))
			want := [3]float32{tc.a[0] / n, tc.a[1] / n, tc.a[2] / n}
			got := ahrs.GravityVectorG()
			for i := range 3 {
				if math.Abs(float64(got[i]-want[i])) > 1e-4 {
					t.Fatalf("tick-1 GravityVectorG[%d] = %v, want %v (full got=%v want=%v)", i, got[i], want[i], got, want)
				}
			}
			// Reset must re-arm snap-init for mount preset switches.
			ahrs.Reset()
			ahrs.Update6DoF(0, 0, 0, 0, 0, 1, 0.01)
			gotFlat := ahrs.GravityVectorG()
			if math.Abs(float64(gotFlat[2]-1.0)) > 1e-4 {
				t.Fatalf("post-Reset GravityVectorG = %v, want [0 0 1]", gotFlat)
			}
		})
	}
}

func TestRemapMountAxesAndTiltCompensatedHeading(t *testing.T) {
	// CardputerZero Landscape raw gravity (-1, 0, 0) -> body (0, 0, +1).
	if got := RemapMountAxes([3]float32{-1, 0, 0}, config.MountLandscape); got != [3]float32{0, 0, 1} {
		t.Fatalf("MountLandscape remap = %v, want [0 0 1]", got)
	}
	if got := RemapMountAxes([3]float32{0, -1, 0}, config.MountPortrait); got != [3]float32{0, 0, 1} {
		t.Fatalf("MountPortrait remap = %v, want [0 0 1]", got)
	}
	if got := RemapMountAxes([3]float32{0, 0, 1}, config.MountFlat); got != [3]float32{0, 0, 1} {
		t.Fatalf("MountFlat remap = %v, want [0 0 1]", got)
	}

	// Level facing North (+X=22, Y=0, Z=-42) with +5 deg declination -> mag=0, true=5, dip~62.35 deg.
	magH, trueH, dip := TiltCompensatedHeading(22, 0, -42, 0, 0, 5)
	if math.Abs(float64(magH)) > 0.5 || math.Abs(float64(trueH-5.0)) > 0.5 {
		t.Errorf("North heading = (mag=%v, true=%v), want (0, 5)", magH, trueH)
	}
	if dip < 60 || dip > 65 {
		t.Errorf("dip = %v, want ~62.35", dip)
	}

	// Facing East (X=0, Y=-22, Z=-42) -> mag=90 deg.
	magE, _, _ := TiltCompensatedHeading(0, -22, -42, 0, 0, 0)
	if math.Abs(float64(magE-90.0)) > 0.5 {
		t.Errorf("East heading = %v, want 90", magE)
	}
}

func TestMagCalibratorFigure8SphereFit(t *testing.T) {
	var cal MagCalibrator
	cal.Start()

	// Insufficient samples must stay uncalibrated.
	if res := cal.Finish(60); res.Calibrated {
		t.Fatal("empty calibrator must not mark Calibrated=true")
	}

	// Feed a sphere offset by hard-iron (+15, -20, +8) and stretched by soft-iron (1.2, 0.8, 1.0).
	hard := [3]float32{15, -20, 8}
	stretch := [3]float32{1.2, 0.8, 1.0}
	const radius = 50.0
	cal.Start()
	for i := range 96 {
		theta := 2.0 * math.Pi * float64(i) / 16.0
		phi := math.Pi*float64(i%6)/5.0 - math.Pi/2.0
		mx := hard[0] + float32(radius*math.Cos(phi)*math.Cos(theta))*stretch[0]
		my := hard[1] + float32(radius*math.Cos(phi)*math.Sin(theta))*stretch[1]
		mz := hard[2] + float32(radius*math.Sin(phi))*stretch[2]
		cal.Observe(mx, my, mz)
	}
	// NaN sample ignored safely.
	cal.Observe(float32(math.NaN()), 0, 0)

	if q := cal.QualityPct(); q < 90 {
		t.Fatalf("QualityPct = %d, want >= 90", q)
	}
	if octs := bits.OnesCount8(cal.OctantsMask()); octs < 6 {
		t.Fatalf("OctantsMask = 0x%02x (%d bits), want >= 6 visited octants", cal.OctantsMask(), octs)
	}
	fit := cal.Finish(62.5)
	if !fit.Calibrated {
		t.Fatal("expected Calibrated=true after full 3D sphere sweep")
	}
	for i := range 3 {
		if math.Abs(float64(fit.HardIron[i]-hard[i])) > 3.0 {
			t.Errorf("HardIron[%d] = %v, want ~%v", i, fit.HardIron[i], hard[i])
		}
	}

	// Applying calibration maps center back to ~0 and restores uniform sphere norm.
	centered := ApplyMagCalibration(hard, fit)
	for i := range 3 {
		if math.Abs(float64(centered[i])) > 3.5 {
			t.Errorf("centered[%d] = %v, want ~0", i, centered[i])
		}
	}
	// Uncalibrated pass-through.
	raw := [3]float32{1, 2, 3}
	if got := ApplyMagCalibration(raw, MagCalibration{}); got != raw {
		t.Fatalf("uncalibrated ApplyMagCalibration modified raw: %v", got)
	}
}

func TestSeismoSTALTAShockAndKnockMatcher(t *testing.T) {
	stalta := NewSTALTADetector(0)
	for range 120 {
		if _, trig := stalta.Update(0.005); trig {
			t.Fatal("quiet baseline should not trigger STA/LTA")
		}
	}
	triggered := false
	for range 5 {
		if r, trig := stalta.Update(0.45); trig && r >= 3.5 {
			triggered = true
		}
	}
	if !triggered {
		t.Fatal("expected STA/LTA trigger on sharp impulse")
	}
	stalta.Reset()

	// ShockDetector pulse accumulation and hysteresis release.
	shock := NewShockDetector(1.5)
	if _, ok := shock.Update([3]float32{0.1, 0.2, 0.1}, 0.5, 10); ok {
		t.Fatal("below threshold must not emit shock")
	}
	shock.Update([3]float32{0.2, -2.4, 0.3}, 2.4, 10)
	shock.Update([3]float32{0.1, -3.1, 0.2}, 3.1, 10)
	shock.Update([3]float32{0.1, -1.1, 0.1}, 1.1, 10) // hysteresis zone
	ev, ok := shock.Update([3]float32{0.0, -0.2, 0.0}, 0.2, 10)
	if !ok {
		t.Fatal("expected ShockEvent upon dropping below release threshold")
	}
	if ev.PeakG != 3.1 || ev.DurationMs != 30 || ev.Axis != "-Y" {
		t.Fatalf("ShockEvent = %+v, want PeakG=3.1 DurationMs=30 Axis=-Y", ev)
	}

	// KnockMatcher: "knock - knock - (pause) - knock" at 1.0x and 1.25x tempo.
	km := NewKnockMatcher(0.35)
	tapTimes := []int64{1000, 1050, 1250, 1850} // 1050 is within 140ms debounce -> ignored
	var seq []float32
	for _, ts := range tapTimes {
		tap, done, iv := km.Observe(0.8, ts)
		if ts == 1050 && tap {
			t.Fatal("tap within 140ms debounce must be ignored")
		}
		if done {
			seq = iv
		}
	}
	// Trigger timeout completion.
	_, done, seq := km.Observe(0.01, 3200)
	if !done || len(seq) != 2 {
		t.Fatalf("expected completed 2-interval sequence on timeout, done=%v seq=%v", done, seq)
	}
	// Tempo-shifted identical rhythm (250ms, 600ms -> 312ms, 750ms) must match!
	if score, matched := km.MatchPattern([]float32{312, 750}, seq); !matched || score < 0.99 {
		t.Fatalf("tempo-shifted knock failed match: score=%v matched=%v", score, matched)
	}
	// Different rhythm must fail.
	if _, matched := km.MatchPattern([]float32{600, 200}, seq); matched {
		t.Fatal("different knock rhythm must not match")
	}
	if _, matched := km.MatchPattern(nil, seq); matched {
		t.Fatal("empty pattern must not match")
	}
}

func TestZeroAllocHotPaths(t *testing.T) {
	plan := NewFFTPlan()
	ahrs := NewMadgwickAHRS(DefaultMadgwickBeta)
	stalta := NewSTALTADetector(3.5)
	var samples [FFTSize]float32
	var mag [FFTBins]float32
	for i := range FFTSize {
		samples[i] = float32(math.Sin(float64(i) * 0.4))
	}

	if allocs := testing.AllocsPerRun(200, func() {
		plan.ComputeMagnitude(&samples, &mag)
	}); allocs != 0 {
		t.Fatalf("FFTPlan.ComputeMagnitude allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(200, func() {
		ahrs.Update6DoF(0.01, -0.02, 0.005, 0, 0, 1, 0.01)
	}); allocs != 0 {
		t.Fatalf("MadgwickAHRS.Update6DoF allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(200, func() {
		ahrs.Update9DoF(0.01, -0.02, 0.005, 0, 0, 1, 22, 0, -42, 0.01)
	}); allocs != 0 {
		t.Fatalf("MadgwickAHRS.Update9DoF allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(200, func() {
		_, _ = stalta.Update(0.05)
	}); allocs != 0 {
		t.Fatalf("STALTADetector.Update allocs = %v, want 0", allocs)
	}
}

func BenchmarkFFTAndMadgwickZeroAlloc(b *testing.B) {
	plan := NewFFTPlan()
	ahrs := NewMadgwickAHRS(DefaultMadgwickBeta)
	var samples [FFTSize]float32
	var mag [FFTBins]float32
	for i := range FFTSize {
		samples[i] = float32(math.Sin(float64(i) * 0.35))
	}

	b.Run("FFT128", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			plan.ComputeMagnitude(&samples, &mag)
		}
	})
	b.Run("Madgwick6DoF", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ahrs.Update6DoF(0.01, -0.02, 0.005, 0, 0, 1, 0.01)
		}
	})
	b.Run("Madgwick9DoF", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ahrs.Update9DoF(0.01, -0.02, 0.005, 0, 0, 1, 22, 0, -42, 0.01)
		}
	})
}

func TestStepCounterWalkingCadenceAndSymmetry(t *testing.T) {
	sc := NewStepCounter()
	// Quiet desk + NaN/Inf must not count steps.
	for i := range 100 {
		if sc.Update(0.01*float32(math.Sin(float64(i)*0.2)), int64(i*10)) {
			t.Fatalf("quiet noise unexpectedly triggered step at tick %d", i)
		}
	}
	if sc.Update(float32(math.NaN()), 1010) || sc.Update(float32(math.Inf(1)), 1020) {
		t.Fatal("non-finite sample must not trigger step")
	}
	if st := sc.State(); st.Steps != 0 || st.CadenceSPM != 0 || st.SymmetryPct != 0 {
		t.Fatalf("quiet state = %+v, want all zero", st)
	}

	// Symmetric 2.0 Hz walking gait (120 spm) for 6 seconds at 100 Hz.
	sc.Reset()
	for i := range 600 {
		tSec := float64(i) * 0.01
		vertG := float32(0.32 * math.Sin(2*math.Pi*2.0*tSec))
		sc.Update(vertG, int64(i*10))
	}
	st := sc.State()
	if st.Steps < 10 || st.Steps > 13 {
		t.Fatalf("symmetric 2 Hz walk steps = %d, want 10..13", st.Steps)
	}
	if st.CadenceSPM < 110 || st.CadenceSPM > 130 {
		t.Errorf("symmetric cadence = %.1f spm, want ~120", st.CadenceSPM)
	}
	if st.SymmetryPct < 90 {
		t.Errorf("symmetric gait SymmetryPct = %d, want >= 90", st.SymmetryPct)
	}

	// Asymmetric limping gait (alternating 420 ms and 780 ms step pulses) lowers symmetry.
	sc.Reset()
	pulseTimes := []int{50, 47, 125, 167, 245, 287, 365, 407}
	_ = pulseTimes
	var tMs int64
	stepAt := map[int64]bool{500: true, 920: true, 1700: true, 2120: true, 2900: true, 3320: true}
	for tick := range 400 {
		tMs = int64(tick * 10)
		var g float32
		for center := range stepAt {
			dt := tMs - center
			if dt >= -40 && dt <= 40 {
				g = float32(0.42 * math.Cos(math.Pi*float64(dt)/80.0))
			}
		}
		sc.Update(g, tMs)
	}
	limp := sc.State()
	if limp.Steps < 5 || limp.SymmetryPct >= 80 {
		t.Errorf("asymmetric gait expected steps>=5 and SymmetryPct<80, got %+v", limp)
	}

	// Refractory period blocks >200 spm (5 Hz oscillation must clamp to <= 200 spm).
	sc.Reset()
	for i := range 400 {
		tSec := float64(i) * 0.01
		sc.Update(float32(0.45*math.Sin(2*math.Pi*5.0*tSec)), int64(i*10))
	}
	if fast := sc.State(); fast.CadenceSPM > 205 {
		t.Errorf("refractory period violated: cadence = %.1f spm (>200)", fast.CadenceSPM)
	}
	sc.Reset()
	if st := sc.State(); st.Steps != 0 || st.CadenceSPM != 0 {
		t.Fatalf("Reset did not clear StepCounter: %+v", st)
	}
}

func TestPreTriggerRingLifecycleAndChronology(t *testing.T) {
	r := NewPreTriggerRing()
	if r.Phase() != RingIdle || r.Phase().String() != "IDLE" || r.ProgressPct() != 0 {
		t.Fatalf("initial state = (%v, %d%%)", r.Phase(), r.ProgressPct())
	}

	// Push 700 samples so pre-buffer wraps around (retaining samples 200..699).
	for i := range 700 {
		if r.Push(RingSample{TimeS: float32(i) * 0.01, AccelG: [3]float32{0, 0, 1}}) {
			t.Fatalf("idle Push unexpectedly returned ready at %d", i)
		}
	}
	if !r.Trigger("shock", 2.4) {
		t.Fatal("Trigger from RingIdle returned false")
	}
	if r.Trigger("duplicate", 3.0) {
		t.Fatal("duplicate Trigger while capturing must return false")
	}
	if r.Phase() != RingPostCapture || r.Phase().String() != "CAPTURING" || r.Reason() != "shock" || r.PeakG() != 2.4 {
		t.Fatalf("post-trigger state mismatch: phase=%v reason=%q peak=%.2f", r.Phase(), r.Reason(), r.PeakG())
	}

	// Collect 999 post-trigger samples -> still capturing at 99%.
	for i := range PreTriggerPostSamples - 1 {
		if r.Push(RingSample{TimeS: float32(700+i) * 0.01}) {
			t.Fatalf("ready too early at post sample %d", i)
		}
	}
	if r.ProgressPct() != 99 {
		t.Errorf("ProgressPct at 999/1000 = %d, want 99", r.ProgressPct())
	}
	if !r.Push(RingSample{TimeS: float32(700+PreTriggerPostSamples-1) * 0.01}) {
		t.Fatal("expected Push to return true on 1000th post-trigger sample")
	}
	if r.Phase() != RingReady || r.Phase().String() != "READY" || r.ProgressPct() != 100 {
		t.Fatalf("ready state mismatch: phase=%v pct=%d", r.Phase(), r.ProgressPct())
	}

	buf := make([]RingSample, 0, PreTriggerTotalSamples)
	out := r.Extract(buf)
	if len(out) != PreTriggerTotalSamples {
		t.Fatalf("Extract len = %d, want %d", len(out), PreTriggerTotalSamples)
	}
	if math.Abs(float64(out[0].TimeS-2.00)) > 1e-4 || math.Abs(float64(out[len(out)-1].TimeS-16.99)) > 1e-3 {
		t.Errorf("chronology endpoints = [%.2f .. %.2f], want [2.00 .. 16.99]", out[0].TimeS, out[len(out)-1].TimeS)
	}
	for i := 1; i < len(out); i++ {
		if out[i].TimeS <= out[i-1].TimeS {
			t.Fatalf("non-monotonic TimeS at idx %d: %.3f <= %.3f", i, out[i].TimeS, out[i-1].TimeS)
		}
	}
	if r.Phase() != RingIdle {
		t.Fatalf("Phase after Extract = %v, want RingIdle", r.Phase())
	}

	// Manual ForceReady from RingIdle freezes available pre-buffer immediately.
	r.ForceReady("manual_dump", 0.9)
	if r.Phase() != RingReady || r.Reason() != "manual_dump" {
		t.Fatalf("ForceReady failed: phase=%v reason=%q", r.Phase(), r.Reason())
	}
	if dumped := r.Extract(buf); len(dumped) != PreTriggerPreSamples {
		t.Fatalf("manual dump len = %d, want %d", len(dumped), PreTriggerPreSamples)
	}
	r.Reset()
	if r.Phase() != RingIdle || len(r.Extract(buf)) != 0 {
		t.Fatal("Reset did not clear PreTriggerRing")
	}

	// Verify 0 allocs on StepCounter.Update, PreTriggerRing.Push, and PreTriggerRing.Trigger.
	sc := NewStepCounter()
	var tick int64
	if allocs := testing.AllocsPerRun(200, func() {
		tick += 10
		_ = sc.Update(0.25, tick)
	}); allocs != 0 {
		t.Fatalf("StepCounter.Update allocs = %v, want 0", allocs)
	}
	sample := RingSample{TimeS: 1.0, AccelG: [3]float32{0, 0, 1}}
	if allocs := testing.AllocsPerRun(200, func() {
		_ = r.Push(sample)
	}); allocs != 0 {
		t.Fatalf("PreTriggerRing.Push allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(50, func() {
		r.Trigger("bench", 1.5)
		_ = r.Extract(buf)
	}); allocs != 0 {
		t.Fatalf("PreTriggerRing.Trigger/Extract allocs = %v, want 0", allocs)
	}
}

func BenchmarkPedometerAndPreTriggerZeroAlloc(b *testing.B) {
	sc := NewStepCounter()
	r := NewPreTriggerRing()
	buf := make([]RingSample, 0, PreTriggerTotalSamples)
	sample := RingSample{TimeS: 1.23, AccelG: [3]float32{0.01, -0.02, 1.0}, MagUT: [3]float32{22, 0, -42}}

	b.Run("StepCounterUpdate", func(b *testing.B) {
		b.ReportAllocs()
		var ms int64
		for b.Loop() {
			ms += 10
			_ = sc.Update(0.22, ms)
		}
	})
	b.Run("PreTriggerPush", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = r.Push(sample)
		}
	})
	b.Run("PreTriggerTriggerExtract", func(b *testing.B) {
		for range PreTriggerPreSamples {
			r.Push(sample)
		}
		b.ReportAllocs()
		for b.Loop() {
			r.Trigger("shock", 2.0)
			buf = r.Extract(buf)
		}
	})
}
