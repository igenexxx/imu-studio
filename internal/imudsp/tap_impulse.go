package imudsp

import "math"

const (
	// TapWindowLen is the 640 ms (64 @ 100 Hz) tap impulse capture window.
	TapWindowLen = 64
	// TapPreTicks retains 160 ms of pre-impact baseline before trigger onset.
	TapPreTicks = 16
	// TapPostTicks collects 480 ms of impact and ring-down starting at onset.
	TapPostTicks = 48
	// TapTriggerG is the dynamic acceleration magnitude threshold (g) that arms capture.
	// Tuned to 0.12 g (~15x above the 0.008 g quiet BMI270 noise floor) so normal
	// knuckle taps on solid wooden desks and walls trigger reliably at 100 Hz.
	TapTriggerG = float32(0.12)

	tapCooldownTicks = 35 // 350 ms @ 100 Hz
	tapPeakFloorG    = float32(0.10)
	keyMinMagG       = float32(0.04)
	keyMaxMagG       = float32(0.65)
	keyDebounceMs    = int64(55)
	keyMinGapMs      = int64(60)
	keyMaxGapMs      = int64(1200)
	keyIntervalCap   = 24
	keyEntropyBins   = 8
)

var keyGapEdges = [keyEntropyBins - 1]int64{100, 145, 200, 280, 400, 580, 850}

// TapMetrics summarizes physical impact dynamics extracted from a 64-tick tap impulse.
type TapMetrics struct {
	PeakG        float32 `json:"peak_g"`
	DecayMs      float32 `json:"decay_ms"`
	DrumHz       float32 `json:"drum_hz"`
	ReboundCount int     `json:"rebound_count"`
}

// TapCaptureBuffer captures a zero-allocation 16-pre + 48-post impulse window around a tap.
type TapCaptureBuffer struct {
	pre               [TapPreTicks][3]float32
	capture           [TapWindowLen][3]float32
	preHead, preCount int
	postCount         int
	cooldown          int
	capturing         bool
}

// NewTapCaptureBuffer constructs a clean TapCaptureBuffer (0 allocs on hot path).
func NewTapCaptureBuffer() *TapCaptureBuffer { return &TapCaptureBuffer{} }

// Reset clears the pre-buffer, active capture, and post-tap cooldown state.
func (b *TapCaptureBuffer) Reset() { *b = TapCaptureBuffer{} }

// Capturing reports whether a post-trigger impulse capture is currently in progress.
func (b *TapCaptureBuffer) Capturing() bool { return b.capturing }

// Push ingests one 100 Hz dynamic acceleration vector (g). Returns true once 48 post-ticks
// finish; enters a 350 ms cooldown so bounces cannot double-trigger.
func (b *TapCaptureBuffer) Push(dynG [3]float32) bool {
	if !isFinite3(dynG[0], dynG[1], dynG[2]) {
		return false
	}
	done := false
	switch {
	case b.capturing:
		b.capture[TapPreTicks+b.postCount] = dynG
		b.postCount++
		if b.postCount >= TapPostTicks {
			b.capturing, b.cooldown, done = false, tapCooldownTicks, true
		}
	case b.cooldown > 0:
		b.cooldown--
	case vecNorm3(dynG) >= TapTriggerG:
		clear(b.capture[:TapPreTicks])
		start := (b.preHead - b.preCount + TapPreTicks) % TapPreTicks
		for i := range b.preCount {
			b.capture[TapPreTicks-b.preCount+i] = b.pre[(start+i)%TapPreTicks]
		}
		b.capture[TapPreTicks], b.postCount, b.capturing = dynG, 1, true
	}
	b.pre[b.preHead] = dynG
	b.preHead = (b.preHead + 1) % TapPreTicks
	b.preCount = min(TapPreTicks, b.preCount+1)
	return done
}

// ExtractTensor writes the IMUTapNet-1D [4x64] CHW tensor into out (0 allocs) and returns
// physical TapMetrics (peak G, 20% decay time, zero-crossing drum Hz, and rebound count).
func (b *TapCaptureBuffer) ExtractTensor(out *[4 * TapWindowLen]float32) TapMetrics {
	var mags, env [TapWindowLen]float32
	var maxMag float32
	peakIdx := TapPreTicks
	for i := range TapWindowLen {
		if m := vecNorm3(b.capture[i]); m > maxMag {
			maxMag, peakIdx = m, i
		}
		mags[i] = vecNorm3(b.capture[i])
	}
	invPeak := float32(1.0) / max(maxMag, tapPeakFloorG)
	for i := range TapWindowLen {
		lo, hi := max(0, i-1), min(TapWindowLen-1, i+1)
		env[i] = clampF32((mags[lo]+mags[i]+mags[hi])*(invPeak/3.0), 0, 1)
		if out != nil {
			v := b.capture[i]
			out[i] = clampF32(v[0]*invPeak, -1, 1)
			out[TapWindowLen+i] = clampF32(v[1]*invPeak, -1, 1)
			out[2*TapWindowLen+i] = clampF32(v[2]*invPeak, -1, 1)
			out[3*TapWindowLen+i] = env[i]
		}
	}
	if maxMag < 1e-4 {
		return TapMetrics{}
	}
	return b.computeMetrics(maxMag, peakIdx, &env)
}

func (b *TapCaptureBuffer) computeMetrics(maxMag float32, peakIdx int, env *[TapWindowLen]float32) TapMetrics {
	lastAbove, domAxis := peakIdx, 0
	var axisMax [3]float32
	for i := peakIdx; i < TapWindowLen; i++ {
		if env[i] >= 0.20 {
			lastAbove = i
		}
		for c := range 3 {
			if a := absF32(b.capture[i][c]); a > axisMax[c] {
				axisMax[c] = a
				if a > axisMax[domAxis] {
					domAxis = c
				}
			}
		}
	}
	zcEnd := min(TapWindowLen-1, max(lastAbove+2, peakIdx+12))
	drumHz := estimateTapDrumHz(&b.capture, domAxis, peakIdx, zcEnd, maxMag)
	rebounds, lastPeak, dropped := 0, peakIdx, false
	for i := peakIdx + 2; i < TapWindowLen-1; i++ {
		dropped = dropped || env[i] < 0.45
		if dropped && i-lastPeak >= 4 && env[i] >= 0.22 && env[i] > env[i-1] && env[i] >= env[i+1] {
			rebounds, lastPeak = rebounds+1, i
		}
	}
	return TapMetrics{PeakG: maxMag, DecayMs: float32(lastAbove-peakIdx+1) * 10.0, DrumHz: drumHz, ReboundCount: rebounds}
}

func estimateTapDrumHz(cap *[TapWindowLen][3]float32, axis, start, end int, maxMag float32) float32 {
	if end <= start+2 {
		return 0
	}
	deadband := maxMag * 0.05
	var zc, lastSign int
	for i := start; i <= end; i++ {
		if v := cap[i][axis]; absF32(v) >= deadband {
			sign := 1
			if v < 0 {
				sign = -1
			}
			if lastSign != 0 && sign != lastSign {
				zc++
			}
			lastSign = sign
		}
	}
	return clampF32((float32(zc)*0.5)/(float32(end-start)*0.01), 0, NominalSampleRateHz*0.5)
}

// KeystrokeStats summarizes desk mechanical keystroke cadence and timing entropy.
type KeystrokeStats struct {
	KeyCount    uint32  `json:"key_count"`
	EstWPM      float32 `json:"est_wpm"`
	EntropyBits float32 `json:"entropy_bits"`
	MeanGapMs   float32 `json:"mean_gap_ms"`
	BurstActive bool    `json:"burst_active"`
}

// KeystrokeAnalyzer tracks desk vibration keystroke side-channel cadence with 0 allocs.
type KeystrokeAnalyzer struct {
	keyCount                        uint32
	lastKeyMs                       int64
	gaps                            [keyIntervalCap]int64
	gapHead, gapCount               int
	estWPM, entropyBits, meanGapMs  float32
	hasKey, burstActive             bool
}

// NewKeystrokeAnalyzer constructs a zero-allocation desk keystroke cadence analyzer.
func NewKeystrokeAnalyzer() *KeystrokeAnalyzer { return &KeystrokeAnalyzer{} }

// Reset clears all keystroke counters, timing rings, and entropy metrics.
func (k *KeystrokeAnalyzer) Reset() { *k = KeystrokeAnalyzer{} }

// Stats returns the latest KeystrokeStats snapshot without heap allocations.
func (k *KeystrokeAnalyzer) Stats() KeystrokeStats {
	return KeystrokeStats{k.keyCount, k.estWPM, k.entropyBits, k.meanGapMs, k.burstActive}
}

// Observe inspects one dynamic acceleration magnitude (g) at timestamp nowMs.
// Detects 0.04g..0.65g mechanical desk keystrokes with 55 ms debounce.
func (k *KeystrokeAnalyzer) Observe(dynMagG float32, nowMs int64) bool {
	if math.IsNaN(float64(dynMagG)) || math.IsInf(float64(dynMagG), 0) {
		return false
	}
	if k.hasKey && nowMs-k.lastKeyMs > keyMaxGapMs {
		k.burstActive = false
	}
	if dynMagG < keyMinMagG || dynMagG > keyMaxMagG || (k.hasKey && nowMs-k.lastKeyMs < keyDebounceMs) {
		return false
	}
	k.keyCount++
	if k.hasKey {
		if gap := nowMs - k.lastKeyMs; gap >= keyMinGapMs && gap <= keyMaxGapMs {
			k.gaps[k.gapHead] = gap
			k.gapHead = (k.gapHead + 1) % keyIntervalCap
			k.gapCount = min(keyIntervalCap, k.gapCount+1)
			k.recomputeCadence()
		}
	}
	k.lastKeyMs, k.hasKey, k.burstActive = nowMs, true, true
	return true
}

func (k *KeystrokeAnalyzer) recomputeCadence() {
	var sum, ent float64
	var bins [keyEntropyBins]int
	for i := range k.gapCount {
		g := k.gaps[i]
		sum += float64(g)
		bin := keyEntropyBins - 1
		for b, edge := range keyGapEdges {
			if g < edge {
				bin = b
				break
			}
		}
		bins[bin]++
	}
	mean := sum / float64(k.gapCount)
	k.meanGapMs, k.estWPM = float32(mean), float32((60000.0/mean)/5.0)
	invN := 1.0 / float64(k.gapCount)
	for _, c := range bins {
		if c > 0 {
			p := float64(c) * invN
			ent -= p * math.Log2(p)
		}
	}
	k.entropyBits = float32(ent)
}

func vecNorm3(v [3]float32) float32 {
	return float32(math.Sqrt(float64(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])))
}

func clampF32(v, lo, hi float32) float32 { return max(lo, min(hi, v)) }
