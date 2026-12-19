package imudsp

import (
	"math"
	"slices"
	"time"
)

const (
	staWindowLen        = 10
	ltaWindowLen        = 100
	staltaWarmupSamples = 20
	staltaDefaultThresh = float32(3.5)
	staltaEnergyFloor   = float32(1e-5)
	staltaMinDynG       = float32(0.02)

	shockDefaultThreshG = float32(1.5)
	shockReleaseRatio   = float32(0.6)

	knockDefaultJerkG   = float32(0.35)
	knockDebounceMs     = int64(140)
	knockTimeoutMs      = int64(1200)
	knockMaxIntervals   = 8
	knockMatchMinCosine = float32(0.92)
	knockMaxRelError    = float32(0.35)
)

// STALTADetector computes a classic seismology Short-Term / Long-Term Average energy ratio
// with fixed stack buffers (0 heap allocations on Update).
type STALTADetector struct {
	Threshold float32
	staBuf    [staWindowLen]float32
	ltaBuf    [ltaWindowLen]float32
	staIdx    int
	ltaIdx    int
	staSum    float32
	ltaSum    float32
	count     int
}

// NewSTALTADetector creates a zero-allocation STA/LTA detector with the given ratio threshold.
func NewSTALTADetector(threshold float32) *STALTADetector {
	if threshold <= 0 {
		threshold = staltaDefaultThresh
	}
	return &STALTADetector{Threshold: threshold}
}

// Reset clears the STA/LTA energy ring buffers.
func (d *STALTADetector) Reset() {
	clear(d.staBuf[:])
	clear(d.ltaBuf[:])
	d.staIdx = 0
	d.ltaIdx = 0
	d.staSum = 0
	d.ltaSum = 0
	d.count = 0
}

// Update ingests one scalar dynamic acceleration magnitude (in g) and returns the
// current STA/LTA ratio plus whether an impulsive arrival was triggered.
func (d *STALTADetector) Update(dynG float32) (ratio float32, triggered bool) {
	if d.Threshold <= 0 {
		d.Threshold = staltaDefaultThresh
	}
	e := dynG * dynG
	d.staSum -= d.staBuf[d.staIdx]
	d.staBuf[d.staIdx] = e
	d.staSum += e
	d.staIdx = (d.staIdx + 1) % staWindowLen

	d.ltaSum -= d.ltaBuf[d.ltaIdx]
	d.ltaBuf[d.ltaIdx] = e
	d.ltaSum += e
	d.ltaIdx = (d.ltaIdx + 1) % ltaWindowLen
	d.count++

	staN := min(d.count, staWindowLen)
	ltaN := min(d.count, ltaWindowLen)
	sta := max(float32(0), d.staSum) / float32(staN)
	lta := max(staltaEnergyFloor, d.ltaSum/float32(ltaN))
	ratio = sta / lta
	if d.count < staltaWarmupSamples {
		return ratio, false
	}
	return ratio, ratio >= d.Threshold && dynG >= staltaMinDynG
}

// ShockEvent summarizes one detected mechanical impact or drop shock pulse.
type ShockEvent struct {
	PeakG      float32 `json:"peak_g"`
	DurationMs int     `json:"duration_ms"`
	Axis       string  `json:"axis"`
	Timestamp  int64   `json:"timestamp"`
}

// ShockDetector tracks high-G impact pulses with hysteresis release.
type ShockDetector struct {
	ThresholdG float32
	active     bool
	peakG      float32
	durationMs int
	peakDyn    [3]float32
}

// NewShockDetector creates a ShockDetector with the specified trigger threshold in g.
func NewShockDetector(thresholdG float32) *ShockDetector {
	if thresholdG <= 0 {
		thresholdG = shockDefaultThreshG
	}
	return &ShockDetector{ThresholdG: thresholdG}
}

// Update processes one dynamic acceleration vector and scalar total G magnitude.
// Emits a completed ShockEvent once the impact pulse drops below release hysteresis.
func (s *ShockDetector) Update(dynG [3]float32, totalG float32, dtMs int) (ShockEvent, bool) {
	thresh := s.ThresholdG
	if thresh <= 0 {
		thresh = shockDefaultThreshG
	}
	if dtMs <= 0 {
		dtMs = 10
	}
	if totalG >= thresh {
		if !s.active {
			s.active = true
			s.peakG = totalG
			s.durationMs = dtMs
			s.peakDyn = dynG
		} else {
			s.durationMs += dtMs
			if totalG > s.peakG {
				s.peakG = totalG
				s.peakDyn = dynG
			}
		}
		return ShockEvent{}, false
	}
	if s.active && totalG < thresh*shockReleaseRatio {
		ev := ShockEvent{
			PeakG:      s.peakG,
			DurationMs: s.durationMs,
			Axis:       dominantAxisLabel(s.peakDyn),
			Timestamp:  time.Now().UnixMilli(),
		}
		s.active = false
		s.peakG = 0
		s.durationMs = 0
		return ev, true
	}
	if s.active {
		s.durationMs += dtMs
	}
	return ShockEvent{}, false
}

func dominantAxisLabel(v [3]float32) string {
	ax, ay, az := absF32(v[0]), absF32(v[1]), absF32(v[2])
	switch {
	case ax >= ay && ax >= az:
		if v[0] < 0 {
			return "-X"
		}
		return "+X"
	case ay >= ax && ay >= az:
		if v[1] < 0 {
			return "-Y"
		}
		return "+Y"
	default:
		if v[2] < 0 {
			return "-Z"
		}
		return "+Z"
	}
}

// KnockMatcher detects debounced jerk taps and normalizes inter-tap intervals
// by median gap for tempo-invariant secret knock matching.
type KnockMatcher struct {
	JerkThreshold float32
	lastTapMs     int64
	hasTap        bool
	intervals     [knockMaxIntervals]float32
	nIntervals    int
}

// NewKnockMatcher creates a KnockMatcher with the given jerk threshold (g per sample).
func NewKnockMatcher(jerkThreshold float32) *KnockMatcher {
	if jerkThreshold <= 0 {
		jerkThreshold = knockDefaultJerkG
	}
	return &KnockMatcher{JerkThreshold: jerkThreshold}
}

// Reset clears any in-progress knock sequence.
func (k *KnockMatcher) Reset() {
	k.lastTapMs = 0
	k.hasTap = false
	k.nIntervals = 0
}

// Observe inspects one jerk sample at timestamp nowMs (milliseconds).
// Returns tap=true when a new debounced knock registers, and sequenceDone=true with
// median-normalized intervals when the inter-knock timeout expires or buffer fills.
func (k *KnockMatcher) Observe(jerkG float32, nowMs int64) (tap bool, sequenceDone bool, intervals []float32) {
	thresh := k.JerkThreshold
	if thresh <= 0 {
		thresh = knockDefaultJerkG
	}
	if k.hasTap && nowMs-k.lastTapMs >= knockTimeoutMs {
		if k.nIntervals > 0 {
			intervals = normalizeIntervals(k.intervals[:k.nIntervals])
			k.Reset()
			return false, true, intervals
		}
		k.Reset()
	}

	if absF32(jerkG) < thresh {
		return false, false, nil
	}
	if k.hasTap {
		dt := nowMs - k.lastTapMs
		if dt < knockDebounceMs {
			return false, false, nil
		}
		k.intervals[k.nIntervals] = float32(dt)
		k.nIntervals++
		k.lastTapMs = nowMs
		if k.nIntervals >= knockMaxIntervals {
			intervals = normalizeIntervals(k.intervals[:k.nIntervals])
			k.Reset()
			return true, true, intervals
		}
		return true, false, nil
	}
	k.hasTap = true
	k.lastTapMs = nowMs
	return true, false, nil
}

// MatchPattern compares two knock interval vectors using median normalization,
// cosine similarity, and per-gap relative tolerance.
func (k *KnockMatcher) MatchPattern(got, template []float32) (score float32, matched bool) {
	if len(got) == 0 || len(got) != len(template) {
		return 0, false
	}
	a := normalizeIntervals(got)
	b := normalizeIntervals(template)

	var dot, normA, normB float64
	var maxRelErr float32
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
		denom := max(absF32(b[i]), 0.1)
		rel := absF32(a[i]-b[i]) / denom
		if rel > maxRelErr {
			maxRelErr = rel
		}
	}
	if normA < 1e-9 || normB < 1e-9 {
		return 0, false
	}
	score = float32(dot / math.Sqrt(normA*normB))
	return score, score >= knockMatchMinCosine && maxRelErr <= knockMaxRelError
}

func normalizeIntervals(raw []float32) []float32 {
	out := make([]float32, len(raw))
	copy(out, raw)
	sorted := make([]float32, len(raw))
	copy(sorted, raw)
	slices.Sort(sorted)
	med := sorted[len(sorted)/2]
	if len(sorted)%2 == 0 {
		med = 0.5 * (sorted[len(sorted)/2-1] + sorted[len(sorted)/2])
	}
	if med <= 1e-6 {
		return out
	}
	for i := range out {
		out[i] /= med
	}
	return out
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
