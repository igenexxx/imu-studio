package imudsp

import "math"

const (
	// BioWindowLen is the 6.4 s (64 @ 10 Hz) BCG, breathing, and tremor analysis window.
	BioWindowLen = 64
	// BioSampleRateHz is the decimated output rate of BioFilterBank.
	BioSampleRateHz = float32(10.0)

	bioDecimation   = 10
	bioReadyMin     = 32
	bioTremorBlocks = 10
)

// BioMetrics summarizes BCG pulse, respiration rate, physiological tremor, and steadiness.
type BioMetrics struct {
	HeartRateBPM    float32 `json:"heart_rate_bpm"`
	BreathRPM       float32 `json:"breath_rpm"`
	TremorRMSMg     float32 `json:"tremor_rms_mg"`
	TremorPeakHz    float32 `json:"tremor_peak_hz"`
	SteadinessScore int     `json:"steadiness_score"`
	SteadinessGrade string  `json:"steadiness_grade"`
	MotionValid     bool    `json:"motion_valid"`
}

// BioFilterBank decimates 100 Hz IMU frames to 10 Hz across four physiological sub-bands
// using fixed ring buffers with zero heap allocations.
type BioFilterBank struct {
	bcgBuf, breathBuf  [BioWindowLen]float32
	tremorBuf, swayBuf [BioWindowLen]float32
	head, count        int
	subTick            int
	bcgFast, bcgSlow   float32
	bcgAcc, pitchAcc   float32
	breathFast, brSlow float32
	tremorLP, tremorBP [3]float32
	tremorSq, swayAcc  float32
	prevTremZ          float32
	zcRing             [bioTremorBlocks]uint8
	blockZC            uint8
	zcHead, zcCount    int
	init, breathInit   bool
}

// NewBioFilterBank allocates a clean BioFilterBank ready for 100 Hz IMU streams.
func NewBioFilterBank() *BioFilterBank { return &BioFilterBank{} }

// Reset clears all ring buffers and filter accumulators.
func (b *BioFilterBank) Reset() { *b = BioFilterBank{} }

// Ready reports true once at least 3.2 s (32 decimated frames) have accumulated.
func (b *BioFilterBank) Ready() bool { return b.count >= bioReadyMin }

// Push100Hz ingests one 100 Hz dynamic acceleration (g), gyro (rad/s), and chest pitch (deg).
// Returns true every 10th tick when a new decimated 10 Hz bio frame is committed.
func (b *BioFilterBank) Push100Hz(dynG [3]float32, gyroRadS [3]float32, pitchDeg float32) bool {
	if !isFinite3(dynG[0], dynG[1], dynG[2]) || !isFinite3(gyroRadS[0], gyroRadS[1], gyroRadS[2]) ||
		math.IsNaN(float64(pitchDeg)) || math.IsInf(float64(pitchDeg), 0) {
		return false
	}
	vertMg := dynG[2] * 1000.0
	if !b.init {
		b.bcgFast, b.bcgSlow, b.tremorLP, b.init = vertMg, vertMg, dynG, true
	}
	b.bcgFast += 0.55 * (vertMg - b.bcgFast)
	b.bcgSlow += 0.06 * (vertMg - b.bcgSlow)
	b.bcgAcc += b.bcgFast - b.bcgSlow
	b.pitchAcc += pitchDeg
	b.swayAcc += vecNorm3(gyroRadS)
	for c := range 3 {
		b.tremorLP[c] += 0.20 * (dynG[c] - b.tremorLP[c])
		hp := dynG[c] - b.tremorLP[c]
		b.tremorBP[c] += 0.55 * (hp - b.tremorBP[c])
		b.tremorSq += b.tremorBP[c] * b.tremorBP[c]
	}
	if curZ := b.tremorBP[2]; (b.prevTremZ < 0 && curZ > 0) || (b.prevTremZ > 0 && curZ < 0) {
		b.blockZC++
	}
	b.prevTremZ = b.tremorBP[2]
	if b.subTick++; b.subTick < bioDecimation {
		return false
	}
	b.commitFrame()
	return true
}

func (b *BioFilterBank) commitFrame() {
	const inv = float32(1.0 / bioDecimation)
	pitchMean := b.pitchAcc * inv
	if !b.breathInit {
		b.breathFast, b.brSlow, b.breathInit = pitchMean, pitchMean, true
	}
	b.breathFast += 0.28 * (pitchMean - b.breathFast)
	b.brSlow += 0.03 * (pitchMean - b.brSlow)
	b.bcgBuf[b.head] = b.bcgAcc * inv
	b.breathBuf[b.head] = b.breathFast - b.brSlow
	b.tremorBuf[b.head] = float32(math.Sqrt(float64(b.tremorSq*inv))) * 1000.0
	b.swayBuf[b.head] = b.swayAcc * inv
	b.head = (b.head + 1) % BioWindowLen
	b.count = min(BioWindowLen, b.count+1)
	b.zcRing[b.zcHead], b.zcHead = b.blockZC, (b.zcHead+1)%bioTremorBlocks
	b.zcCount = min(bioTremorBlocks, b.zcCount+1)
	b.subTick, b.blockZC, b.bcgAcc, b.pitchAcc, b.tremorSq, b.swayAcc = 0, 0, 0, 0, 0, 0
}

// Waveforms copies chronological BCG (mg) and breathing (deg) windows for LCD plotting (0 allocs).
func (b *BioFilterBank) Waveforms(bcgOut, breathOut *[BioWindowLen]float32) {
	if bcgOut != nil {
		copyChronoRing(&b.bcgBuf, b.head, b.count, bcgOut)
	}
	if breathOut != nil {
		copyChronoRing(&b.breathBuf, b.head, b.count, breathOut)
	}
}

// ExtractTensor writes the IMUBioNet-1D [4x64] CHW tensor into out (0 allocs) and returns
// autocorrelation heart rate, breathing rate, hand tremor RMS/Hz, and steadiness grade.
func (b *BioFilterBank) ExtractTensor(out *[4 * BioWindowLen]float32) BioMetrics {
	var bcg, breath, tremor, sway [BioWindowLen]float32
	copyChronoRing(&b.bcgBuf, b.head, b.count, &bcg)
	copyChronoRing(&b.breathBuf, b.head, b.count, &breath)
	copyChronoRing(&b.tremorBuf, b.head, b.count, &tremor)
	copyChronoRing(&b.swayBuf, b.head, b.count, &sway)
	if out != nil {
		for i := range BioWindowLen {
			out[i] = clampF32(bcg[i]/20.0, -1, 1)
			out[BioWindowLen+i] = clampF32(breath[i]/3.0, -1, 1)
			out[2*BioWindowLen+i] = clampF32(tremor[i]/80.0, 0, 1)
			out[3*BioWindowLen+i] = clampF32(sway[i]/1.5, 0, 1)
		}
	}
	tremorRMS, swayMean := recentMean(&tremor, b.count, 20), recentMean(&sway, b.count, 20)
	score, grade := gradeSteadiness(tremorRMS)
	valid := b.Ready() && swayMean < 0.35 && tremorRMS < 250.0
	m := BioMetrics{
		TremorRMSMg: tremorRMS, TremorPeakHz: b.estimateTremorHz(tremorRMS),
		SteadinessScore: score, SteadinessGrade: grade, MotionValid: valid,
	}
	if valid {
		m.HeartRateBPM = estimateHeartRateBPM(&bcg, b.count)
		m.BreathRPM = estimateBreathRPM(&breath, b.count)
	}
	return m
}

func (b *BioFilterBank) estimateTremorHz(tremorRMSMg float32) float32 {
	if tremorRMSMg < 2.0 || b.zcCount == 0 {
		return 0
	}
	var total int
	for i := range b.zcCount {
		total += int(b.zcRing[i])
	}
	return clampF32((float32(total)*0.5)/(float32(b.zcCount)*0.1), 0, 25)
}

func estimateHeartRateBPM(bcg *[BioWindowLen]float32, count int) float32 {
	start := BioWindowLen - count
	var centered [BioWindowLen]float32
	if count < bioReadyMin || removeMean(bcg, start, count, &centered) < 1.0 {
		return 0
	}
	var corr [16]float32
	maxR := float32(-1)
	for lag := 3; lag <= 15; lag++ {
		corr[lag] = normAutocorr(&centered, start, count, lag)
		if lag <= 14 {
			maxR = max(maxR, corr[lag])
		}
	}
	if maxR < 0.20 {
		return 0
	}
	best := 3
	for lag := 4; lag <= 14; lag++ {
		if corr[lag] >= 0.85*maxR && corr[lag] >= corr[lag-1] && corr[lag] >= corr[lag+1] {
			best = lag
			break
		}
		if corr[lag] > corr[best] {
			best = lag
		}
	}
	return clampF32(60.0*BioSampleRateHz/parabolicLag(corr[best-1], corr[best], corr[best+1], best), 42, 165)
}

func estimateBreathRPM(breath *[BioWindowLen]float32, count int) float32 {
	start := BioWindowLen - count
	var centered [BioWindowLen]float32
	if count < bioReadyMin || removeMean(breath, start, count, &centered) < 0.08 {
		return 0
	}
	var corr [52]float32
	maxLag := min(48, count-14)
	bestPos, bestPosR := -1, float32(0.30)
	for lag := 20; lag <= maxLag+1 && lag < len(corr); lag++ {
		corr[lag] = normAutocorr(&centered, start, count, lag)
	}
	for lag := 21; lag <= maxLag; lag++ {
		if corr[lag] > bestPosR && corr[lag] >= corr[lag-1] && corr[lag] >= corr[lag+1] {
			bestPos, bestPosR = lag, corr[lag]
		}
	}
	if bestPos > 0 {
		return clampF32(60.0*BioSampleRateHz/parabolicLag(corr[bestPos-1], corr[bestPos], corr[bestPos+1], bestPos), 6, 28)
	}
	bestNeg, bestNegR := -1, float32(-0.35)
	for lag := 24; lag <= min(50, count-10); lag++ {
		if r := normAutocorr(&centered, start, count, lag); r < bestNegR {
			bestNeg, bestNegR = lag, r
		}
	}
	if bestNeg > 0 {
		return clampF32(60.0*BioSampleRateHz/float32(2*bestNeg), 6, 28)
	}
	return 0
}

func copyChronoRing(ring *[BioWindowLen]float32, head, count int, out *[BioWindowLen]float32) {
	clear(out[:])
	start := (head - count + BioWindowLen) % BioWindowLen
	for i := range count {
		out[BioWindowLen-count+i] = ring[(start+i)%BioWindowLen]
	}
}

func recentMean(chrono *[BioWindowLen]float32, count, window int) float32 {
	n := min(count, window)
	if n <= 0 {
		return 0
	}
	var sum float32
	for i := BioWindowLen - n; i < BioWindowLen; i++ {
		sum += chrono[i]
	}
	return sum / float32(n)
}

func removeMean(src *[BioWindowLen]float32, start, count int, dst *[BioWindowLen]float32) float32 {
	var sum, sq float64
	for i := start; i < start+count; i++ {
		sum += float64(src[i])
	}
	mean := float32(sum / float64(count))
	for i := start; i < start+count; i++ {
		v := src[i] - mean
		dst[i] = v
		sq += float64(v * v)
	}
	return float32(math.Sqrt(sq / float64(count)))
}

func normAutocorr(x *[BioWindowLen]float32, start, count, lag int) float32 {
	n := count - lag
	if n < 8 {
		return 0
	}
	var num, e1, e2 float64
	for i := start; i < start+n; i++ {
		a, b := float64(x[i]), float64(x[i+lag])
		num, e1, e2 = num+a*b, e1+a*a, e2+b*b
	}
	if denom := math.Sqrt(e1 * e2); denom >= 1e-9 {
		return float32(num / denom)
	}
	return 0
}

func parabolicLag(left, mid, right float32, idx int) float32 {
	if denom := left - 2*mid + right; absF32(denom) >= 1e-6 {
		return float32(idx) + clampF32(0.5*(left-right)/denom, -0.5, 0.5)
	}
	return float32(idx)
}

func gradeSteadiness(tremorRMSMg float32) (int, string) {
	score := max(0, min(100, int(math.Round(100.0*math.Exp(-float64(max(tremorRMSMg, 0))/65.0)))))
	for _, g := range [...]struct {
		min   int
		grade string
	}{{85, "A"}, {70, "B"}, {55, "C"}, {40, "D"}} {
		if score >= g.min {
			return score, g.grade
		}
	}
	return score, "F"
}
