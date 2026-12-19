package imudsp

import (
	"math"
	"testing"
)

func TestTapCaptureBufferHollowVsSolidAndCooldown(t *testing.T) {
	buf := NewTapCaptureBuffer()
	if buf.Capturing() {
		t.Fatal("fresh TapCaptureBuffer must not be Capturing")
	}
	// Empty buffer extraction must be safe and return zero metrics.
	var tensor [4 * TapWindowLen]float32
	if m := buf.ExtractTensor(&tensor); m.PeakG != 0 || m.DecayMs != 0 {
		t.Fatalf("empty ExtractTensor = %+v, want zero", m)
	}
	// Nil tensor pointer and NaN/Inf inputs must never panic.
	if buf.Push([3]float32{float32(math.NaN()), 0, 0}) || buf.Push([3]float32{0, float32(math.Inf(1)), 0}) {
		t.Fatal("non-finite push must return false")
	}
	_ = buf.ExtractTensor(nil)

	// Feed 20 quiet pre-trigger ticks (0.01g noise).
	for range 20 {
		if buf.Push([3]float32{0.005, -0.005, 0.004}) {
			t.Fatal("quiet baseline unexpectedly completed capture")
		}
	}

	// Hollow drywall tap: 28 Hz slow-decay ring-down (tau = 160 ms) + secondary bounce.
	doneCount := 0
	for i := range TapPostTicks {
		u := float64(i) * 0.01
		amp := 1.15 * math.Exp(-u/0.16) * math.Cos(2*math.Pi*28.0*u)
		if i >= 18 && i <= 22 {
			amp += 0.45 * math.Sin(math.Pi*float64(i-18)/4.0)
		}
		done := buf.Push([3]float32{0.15 * float32(amp), 0.10 * float32(amp), float32(amp)})
		if i == 0 && !buf.Capturing() {
			t.Fatal("expected Capturing() == true right after trigger tick")
		}
		if done {
			doneCount++
		}
	}
	if doneCount != 1 || buf.Capturing() {
		t.Fatalf("hollow tap doneCount=%d capturing=%v, want 1, false", doneCount, buf.Capturing())
	}
	hollow := buf.ExtractTensor(&tensor)
	if hollow.PeakG < 1.0 || hollow.DecayMs < 150 || hollow.DrumHz < 20 || hollow.DrumHz > 36 {
		t.Fatalf("hollow TapMetrics out of expected range: %+v", hollow)
	}
	if hollow.ReboundCount < 1 {
		t.Errorf("expected secondary ReboundCount >= 1, got %+v", hollow)
	}
	// Verify IMUTapNet-1D tensor bounds: ch0..2 in [-1, 1], ch3 envelope in [0, 1].
	for i := range 3 * TapWindowLen {
		if tensor[i] < -1.0 || tensor[i] > 1.0 {
			t.Fatalf("tensor[%d] = %v outside [-1,1]", i, tensor[i])
		}
	}
	for i := 3 * TapWindowLen; i < 4*TapWindowLen; i++ {
		if tensor[i] < 0.0 || tensor[i] > 1.0 {
			t.Fatalf("env tensor[%d] = %v outside [0,1]", i, tensor[i])
		}
	}

	// Cooldown (350 ms = 35 ticks) MUST suppress immediate bounce retriggers!
	for range 34 {
		if buf.Push([3]float32{0, 0, 0.9}) || buf.Capturing() {
			t.Fatal("bounce during 350 ms cooldown must not trigger capture")
		}
	}
	// 35th tick finishes cooldown; 36th sharp tap should arm again!
	_ = buf.Push([3]float32{0, 0, 0.01})
	if buf.Capturing() {
		t.Fatal("quiet tick on cooldown end must not arm")
	}

	// Solid stud tap: sharp 20 ms decay -> much shorter DecayMs than hollow wall.
	var solidDone bool
	for i := range TapPostTicks {
		u := float64(i) * 0.01
		amp := float32(1.1 * math.Exp(-u/0.02))
		if buf.Push([3]float32{0, 0, amp}) {
			solidDone = true
		}
	}
	if !solidDone {
		t.Fatal("solid tap after cooldown did not complete")
	}
	solid := buf.ExtractTensor(&tensor)
	if solid.DecayMs >= hollow.DecayMs {
		t.Errorf("solid DecayMs (%.1f) should be shorter than hollow (%.1f)", solid.DecayMs, hollow.DecayMs)
	}

	buf.Reset()
	if buf.Capturing() || buf.ExtractTensor(&tensor).PeakG != 0 {
		t.Fatal("Reset did not clear TapCaptureBuffer")
	}
}

func TestKeystrokeAnalyzerCadenceEntropyAndGuards(t *testing.T) {
	ka := NewKeystrokeAnalyzer()
	// Reject noise (<0.04g), slams (>0.65g), and non-finite inputs.
	for _, bad := range []float32{0.0, 0.03, 0.70, -0.2, float32(math.NaN()), float32(math.Inf(1))} {
		if ka.Observe(bad, 100) {
			t.Errorf("Observe(%v) unexpectedly detected keystroke", bad)
		}
	}

	// Robotic constant typing at 200 ms/key = 60 WPM, 0.0 bits entropy.
	now := int64(1000)
	for i := range 12 {
		if !ka.Observe(0.18, now) {
			t.Fatalf("key %d at %d ms not detected", i, now)
		}
		// Bounce 30 ms later (< 55 ms debounce) MUST be ignored!
		if ka.Observe(0.15, now+30) {
			t.Fatalf("debounce failed at %d ms", now+30)
		}
		now += 200
	}
	st := ka.Stats()
	if st.KeyCount != 12 || !st.BurstActive {
		t.Fatalf("robotic stats = %+v, want KeyCount=12 BurstActive=true", st)
	}
	if math.Abs(float64(st.EstWPM-60.0)) > 0.5 || math.Abs(float64(st.MeanGapMs-200.0)) > 0.5 {
		t.Errorf("robotic WPM/Gap = (%.2f, %.2f), want (60, 200)", st.EstWPM, st.MeanGapMs)
	}
	if st.EntropyBits > 0.01 {
		t.Errorf("constant interval EntropyBits = %.3f, want 0", st.EntropyBits)
	}

	// Idle gap > 1200 ms clears BurstActive.
	ka.Observe(0.01, now+2000)
	if ka.Stats().BurstActive {
		t.Error("expected BurstActive=false after >1200 ms idle")
	}

	// Varied human prose intervals across all 8 bins yield high Shannon entropy > 2.2 bits.
	ka.Reset()
	gaps := []int64{80, 120, 170, 240, 330, 480, 700, 950, 90, 130, 180, 250, 350, 500, 720, 980}
	ts := int64(500)
	ka.Observe(0.20, ts)
	for _, g := range gaps {
		ts += g
		ka.Observe(0.20, ts)
	}
	human := ka.Stats()
	if human.EntropyBits < 2.2 || human.EntropyBits > 3.01 {
		t.Errorf("human EntropyBits = %.3f, want in [2.2, 3.0]", human.EntropyBits)
	}
}

func TestBioFilterBankPulseBreathingTremorAndMotionGate(t *testing.T) {
	bio := NewBioFilterBank()
	if bio.Ready() {
		t.Fatal("empty BioFilterBank must not be Ready")
	}
	if bio.Push100Hz([3]float32{float32(math.NaN()), 0, 0}, [3]float32{}, 0) {
		t.Fatal("NaN input must return false")
	}

	// Synthesize 8 seconds @ 100 Hz: 68 BPM BCG J-K wave (8 mg) + 14 BR/m pitch (1.1 deg).
	const (
		hrPeriod = 60.0 / 68.0
		brFreq   = 14.0 / 60.0
	)
	frames := 0
	for tick := range 800 {
		tSec := float64(tick) * 0.01
		u := math.Mod(tSec, hrPeriod) / hrPeriod
		bcgG := float32(0.0085*math.Exp(-math.Pow((u-0.20)/0.04, 2)) -
			0.0065*math.Exp(-math.Pow((u-0.30)/0.045, 2)) +
			0.0020*math.Sin(2*math.Pi*(68.0/60.0)*tSec))
		pitchDeg := float32(1.1 * math.Sin(2*math.Pi*brFreq*tSec))
		if bio.Push100Hz([3]float32{0, 0, bcgG}, [3]float32{0.002, 0.02, 0.002}, pitchDeg) {
			frames++
		}
	}
	if frames != 80 || !bio.Ready() {
		t.Fatalf("decimated frames=%d Ready=%v, want 80, true", frames, bio.Ready())
	}

	var tensor [4 * BioWindowLen]float32
	m := bio.ExtractTensor(&tensor)
	if !m.MotionValid {
		t.Fatalf("quiet chest signal expected MotionValid=true: %+v", m)
	}
	if math.Abs(float64(m.HeartRateBPM-68.0)) > 4.0 {
		t.Errorf("HeartRateBPM = %.2f, want ~68 BPM", m.HeartRateBPM)
	}
	if math.Abs(float64(m.BreathRPM-14.0)) > 2.5 {
		t.Errorf("BreathRPM = %.2f, want ~14 BR/m", m.BreathRPM)
	}
	if m.SteadinessGrade != "A" || m.SteadinessScore < 85 {
		t.Errorf("quiet hand steadiness = (%d, %q), want >=85 / A", m.SteadinessScore, m.SteadinessGrade)
	}

	var bcgWave, brWave [BioWindowLen]float32
	bio.Waveforms(&bcgWave, &brWave)
	var maxBCG, maxBr float32
	for i := range BioWindowLen {
		maxBCG = max(maxBCG, absF32(bcgWave[i]))
		maxBr = max(maxBr, absF32(brWave[i]))
	}
	if maxBCG < 1.5 || maxBr < 0.3 {
		t.Errorf("Waveforms too flat: maxBCG=%.2f mg, maxBr=%.2f deg", maxBCG, maxBr)
	}

	// Strong 8 Hz hand tremor (55 mg RMS) lowers steadiness grade and estimates ~8 Hz.
	bio.Reset()
	for tick := range 450 {
		tSec := float64(tick) * 0.01
		tr := float32(0.08 * math.Sin(2*math.Pi*8.0*tSec))
		bio.Push100Hz([3]float32{0, 0, tr}, [3]float32{0.02, 0.02, 0.02}, 0)
	}
	tm := bio.ExtractTensor(nil)
	if tm.TremorRMSMg < 25 || tm.SteadinessGrade == "A" || math.Abs(float64(tm.TremorPeakHz-8.0)) > 2.0 {
		t.Errorf("8 Hz tremor metrics unexpected: %+v", tm)
	}

	// Slow 9 BR/m breathing exercises half-period negative trough estimator.
	bio.Reset()
	for tick := range 700 {
		tSec := float64(tick) * 0.01
		pitchDeg := float32(1.4 * math.Sin(2*math.Pi*(9.0/60.0)*tSec))
		bio.Push100Hz([3]float32{}, [3]float32{0.01, 0.01, 0.01}, pitchDeg)
	}
	slow := bio.ExtractTensor(nil)
	if math.Abs(float64(slow.BreathRPM-9.0)) > 2.5 {
		t.Errorf("slow 9 BR/m BreathRPM = %.2f, want ~9", slow.BreathRPM)
	}

	// Vigorous waving (gyro > 1.0 rad/s) MUST invalidate MotionValid and zero HR/Breath.
	for tick := range 250 {
		bio.Push100Hz([3]float32{0.2, 0.1, 0.1}, [3]float32{1.2, -0.8, 0.9}, float32(tick%5))
	}
	mv := bio.ExtractTensor(&tensor)
	if mv.MotionValid || mv.HeartRateBPM != 0 || mv.BreathRPM != 0 {
		t.Errorf("vigorous motion must set MotionValid=false and zero HR/Breath: %+v", mv)
	}

	// Grade boundary table.
	for _, tc := range []struct {
		mg   float32
		want string
	}{
		{0, "A"}, {15, "B"}, {30, "C"}, {50, "D"}, {90, "F"},
	} {
		if _, g := gradeSteadiness(tc.mg); g != tc.want {
			t.Errorf("gradeSteadiness(%v) = %q, want %q", tc.mg, g, tc.want)
		}
	}
}

func TestStrokeRecorderResampleNormalizeAndRibbon(t *testing.T) {
	rec := NewStrokeRecorder()
	if rec.Active() || rec.Len() != 0 {
		t.Fatal("fresh StrokeRecorder must be inactive and empty")
	}
	if rec.Push(StrokeSample{DynG: [3]float32{0, 1, 0}}) {
		t.Fatal("Push while inactive must return false")
	}

	rec.Start()
	if !rec.Active() {
		t.Fatal("Start must set Active=true")
	}
	// Reject NaN samples cleanly.
	if rec.Push(StrokeSample{DynG: [3]float32{float32(math.NaN()), 0, 0}}) {
		t.Fatal("non-finite StrokeSample must be rejected")
	}
	// Too few samples (< GestureMinRaw) must fail ExtractTensorAndRibbon.
	for range GestureMinRaw - 1 {
		rec.Push(StrokeSample{DynG: [3]float32{0, 0.2, 0}})
	}
	var tensor [6 * GestureResampleLen]float32
	var ribbon [GestureResampleLen][2]float32
	if rec.ExtractTensorAndRibbon(&tensor, &ribbon) {
		t.Fatal("ExtractTensorAndRibbon must fail below GestureMinRaw")
	}

	// Record a smooth 120-tick Circle_CW stroke in YZ plane.
	rec.Start()
	for i := range 120 {
		w := 2 * math.Pi * float64(i) / 120.0
		ok := rec.Push(StrokeSample{
			DynG:     [3]float32{0.1 * float32(math.Sin(2*w)), -0.65 * float32(math.Sin(w)), -0.65 * float32(math.Cos(w))},
			GyroRadS: [3]float32{0.3 * float32(math.Cos(w)), -1.6 * float32(math.Sin(w)), -1.6 * float32(math.Cos(w))},
		})
		if !ok {
			t.Fatalf("Push failed at tick %d", i)
		}
	}
	rec.Stop()
	if rec.Active() || rec.Len() != 120 {
		t.Fatalf("after Stop: active=%v len=%d, want false, 120", rec.Active(), rec.Len())
	}
	if !rec.ExtractTensorAndRibbon(&tensor, &ribbon) {
		t.Fatal("ExtractTensorAndRibbon returned false for valid 120-tick circle")
	}
	for i, v := range tensor {
		if v < -1.0 || v > 1.0 || math.IsNaN(float64(v)) {
			t.Fatalf("tensor[%d] = %v out of [-1, 1]", i, v)
		}
	}
	var minX, maxX, minY, maxY float32 = 1, -1, 1, -1
	for i, pt := range ribbon {
		if pt[0] < -1.0 || pt[0] > 1.0 || pt[1] < -1.0 || pt[1] > 1.0 {
			t.Fatalf("ribbon[%d] = %v out of [-1, 1]", i, pt)
		}
		minX, maxX = min(minX, pt[0]), max(maxX, pt[0])
		minY, maxY = min(minY, pt[1]), max(maxY, pt[1])
	}
	if maxX-minX < 1.2 || maxY-minY < 1.2 {
		t.Errorf("circle ribbon span too narrow: X=[%.2f,%.2f] Y=[%.2f,%.2f]", minX, maxX, minY, maxY)
	}

	// Auto-stop at GestureMaxRaw (180) samples.
	rec.Start()
	for i := range GestureMaxRaw + 5 {
		ok := rec.Push(StrokeSample{DynG: [3]float32{0.5, 0.2, 0.0}})
		if i < GestureMaxRaw && !ok {
			t.Fatalf("Push %d failed before GestureMaxRaw", i)
		}
		if i >= GestureMaxRaw && ok {
			t.Fatalf("Push %d succeeded after GestureMaxRaw", i)
		}
	}
	if rec.Active() || rec.Len() != GestureMaxRaw {
		t.Fatalf("auto-stop state active=%v len=%d, want false, %d", rec.Active(), rec.Len(), GestureMaxRaw)
	}
	if !rec.ExtractTensorAndRibbon(nil, &ribbon) {
		t.Fatal("XY ribbon extraction with nil tensor failed")
	}
}

func TestV03DSPZeroAllocAssertions(t *testing.T) {
	tap := NewTapCaptureBuffer()
	ka := NewKeystrokeAnalyzer()
	bio := NewBioFilterBank()
	rec := NewStrokeRecorder()
	var tapOut [4 * TapWindowLen]float32
	var bioOut [4 * BioWindowLen]float32
	var bcgW, brW [BioWindowLen]float32
	var gestOut [6 * GestureResampleLen]float32
	var ribbon [GestureResampleLen][2]float32

	// Pre-populate bio & gesture buffers so Extract runs full code paths.
	for i := range 640 {
		bio.Push100Hz([3]float32{0, 0, 0.01 * float32(math.Sin(float64(i)*0.07))}, [3]float32{0.01, 0.01, 0.01}, float32(math.Sin(float64(i)*0.015)))
	}
	rec.Start()
	for i := range 60 {
		rec.Push(StrokeSample{DynG: [3]float32{0, float32(math.Sin(float64(i) * 0.1)), float32(math.Cos(float64(i) * 0.1))}, GyroRadS: [3]float32{0, 1.0, -1.0}})
	}

	if a := testing.AllocsPerRun(100, func() {
		_ = tap.Push([3]float32{0.01, 0.02, 0.5})
		_ = tap.ExtractTensor(&tapOut)
	}); a != 0 {
		t.Fatalf("TapCaptureBuffer allocs = %v, want 0", a)
	}
	var ms int64
	if a := testing.AllocsPerRun(100, func() {
		ms += 140
		_ = ka.Observe(0.18, ms)
		_ = ka.Stats()
	}); a != 0 {
		t.Fatalf("KeystrokeAnalyzer allocs = %v, want 0", a)
	}
	if a := testing.AllocsPerRun(100, func() {
		_ = bio.Push100Hz([3]float32{0, 0, 0.008}, [3]float32{0.01, 0.01, 0.01}, 0.5)
		_ = bio.ExtractTensor(&bioOut)
		bio.Waveforms(&bcgW, &brW)
	}); a != 0 {
		t.Fatalf("BioFilterBank allocs = %v, want 0", a)
	}
	if a := testing.AllocsPerRun(100, func() {
		_ = rec.ExtractTensorAndRibbon(&gestOut, &ribbon)
	}); a != 0 {
		t.Fatalf("StrokeRecorder allocs = %v, want 0", a)
	}
}

func BenchmarkV03DSPZeroAlloc(b *testing.B) {
	tap := NewTapCaptureBuffer()
	ka := NewKeystrokeAnalyzer()
	bio := NewBioFilterBank()
	rec := NewStrokeRecorder()
	var tapOut [4 * TapWindowLen]float32
	var bioOut [4 * BioWindowLen]float32
	var gestOut [6 * GestureResampleLen]float32
	var ribbon [GestureResampleLen][2]float32

	for i := range 640 {
		bio.Push100Hz([3]float32{0, 0, 0.008 * float32(math.Sin(float64(i)*0.07))}, [3]float32{0.01, 0.01, 0.01}, float32(math.Sin(float64(i)*0.015)))
	}
	rec.Start()
	for i := range 80 {
		rec.Push(StrokeSample{DynG: [3]float32{0, float32(math.Sin(float64(i) * 0.1)), float32(math.Cos(float64(i) * 0.1))}, GyroRadS: [3]float32{0, 1.2, -1.2}})
	}

	b.Run("TapCaptureBuffer", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tap.Push([3]float32{0.05, 0.05, 0.6})
			_ = tap.ExtractTensor(&tapOut)
		}
	})
	b.Run("KeystrokeAnalyzer", func(b *testing.B) {
		b.ReportAllocs()
		var ms int64
		for b.Loop() {
			ms += 135
			_ = ka.Observe(0.18, ms)
			_ = ka.Stats()
		}
	})
	b.Run("BioFilterBank", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = bio.Push100Hz([3]float32{0, 0, 0.008}, [3]float32{0.01, 0.01, 0.01}, 0.8)
			_ = bio.ExtractTensor(&bioOut)
		}
	})
	b.Run("StrokeRecorder", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = rec.ExtractTensorAndRibbon(&gestOut, &ribbon)
		}
	})
}

func FuzzKeystrokeAndTapCapture(f *testing.F) {
	f.Add(float32(0.1), float32(0.5), float32(-0.4), int64(150))
	f.Add(float32(0), float32(0), float32(0), int64(0))
	f.Fuzz(func(t *testing.T, x, y, z float32, dt int64) {
		tap := NewTapCaptureBuffer()
		ka := NewKeystrokeAnalyzer()
		var out [4 * TapWindowLen]float32
		tap.Push([3]float32{x, y, z})
		_ = tap.ExtractTensor(&out)
		ka.Observe(x, dt)
		_ = ka.Stats()
	})
}
