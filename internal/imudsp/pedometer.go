package imudsp

import "math"

const (
	pedoFastAlpha     = float32(0.22)
	pedoSlowAlpha     = float32(0.03)
	pedoPeakThreshG   = float32(0.14)
	pedoRefractoryMs  = int64(300)
	pedoMaxIntervalMs = int64(2500)
	pedoIntervalCap   = 8
)

// PedometerState summarizes step count, walking cadence (steps/min), and gait symmetry.
type PedometerState struct {
	Steps       uint32  `json:"steps"`
	CadenceSPM  float32 `json:"cadence_spm"`
	SymmetryPct int     `json:"symmetry_pct"`
}

// StepCounter detects walking steps with zero heap allocations using a dual-EMA
// 0.8-3.2 Hz bandpass filter, downward peak crossing, and 300 ms refractory gating.
type StepCounter struct {
	initialized  bool
	fastEMA      float32
	slowEMA      float32
	prevFiltered float32
	rising       bool
	steps        uint32
	hasLastStep  bool
	lastStepMs   int64
	intervals    [pedoIntervalCap]int64
	ivHead       int
	ivCount      int
	cadenceSPM   float32
	symmetryPct  int
}

// NewStepCounter allocates a clean StepCounter ready for 100 Hz dynamic vertical acceleration.
func NewStepCounter() *StepCounter { return &StepCounter{} }

// Reset clears all filter accumulators, step counts, cadence, and gait symmetry state.
func (s *StepCounter) Reset() { *s = StepCounter{} }

// State returns the current PedometerState snapshot without allocations.
func (s *StepCounter) State() PedometerState {
	return PedometerState{Steps: s.steps, CadenceSPM: s.cadenceSPM, SymmetryPct: s.symmetryPct}
}

// Update processes one vertical dynamic acceleration sample (in g) at nowMs milliseconds.
// Returns true on the exact tick a new debounced walking step is detected.
func (s *StepCounter) Update(vertDynG float32, nowMs int64) bool {
	if math.IsNaN(float64(vertDynG)) || math.IsInf(float64(vertDynG), 0) {
		return false
	}
	if !s.initialized {
		s.fastEMA, s.slowEMA, s.prevFiltered, s.initialized = vertDynG, vertDynG, 0, true
		return false
	}

	s.fastEMA += pedoFastAlpha * (vertDynG - s.fastEMA)
	s.slowEMA += pedoSlowAlpha * (vertDynG - s.slowEMA)
	filtered := s.fastEMA - s.slowEMA

	detected := false
	if s.rising && filtered < s.prevFiltered && s.prevFiltered > pedoPeakThreshG {
		if !s.hasLastStep || nowMs-s.lastStepMs >= pedoRefractoryMs {
			s.recordStep(nowMs)
			detected = true
		}
		s.rising = false
	} else if filtered > s.prevFiltered {
		s.rising = true
	} else if filtered < s.prevFiltered {
		s.rising = false
	}

	s.prevFiltered = filtered
	return detected
}

func (s *StepCounter) recordStep(nowMs int64) {
	s.steps++
	if s.hasLastStep {
		dt := nowMs - s.lastStepMs
		if dt >= pedoRefractoryMs && dt <= pedoMaxIntervalMs {
			s.intervals[s.ivHead] = dt
			s.ivHead = (s.ivHead + 1) % pedoIntervalCap
			if s.ivCount < pedoIntervalCap {
				s.ivCount++
			}
			s.recomputeMetrics()
		}
	}
	s.lastStepMs = nowMs
	s.hasLastStep = true
}

func (s *StepCounter) recomputeMetrics() {
	if s.ivCount == 0 {
		s.cadenceSPM, s.symmetryPct = 0, 0
		return
	}
	start := (s.ivHead - s.ivCount + pedoIntervalCap) % pedoIntervalCap
	var total, evenSum, oddSum float64
	var evenN, oddN int
	for i := range s.ivCount {
		dt := float64(s.intervals[(start+i)%pedoIntervalCap])
		total += dt
		if i%2 == 0 {
			evenSum += dt
			evenN++
		} else {
			oddSum += dt
			oddN++
		}
	}
	mean := total / float64(s.ivCount)
	if mean > 0 {
		s.cadenceSPM = float32(60000.0 / mean)
	}
	if evenN == 0 || oddN == 0 {
		s.symmetryPct = 100
		return
	}
	diff := math.Abs(oddSum/float64(oddN) - evenSum/float64(evenN))
	sym := int(math.Round(100.0 - 100.0*diff/max(mean, 1.0)))
	s.symmetryPct = max(0, min(100, sym))
}
