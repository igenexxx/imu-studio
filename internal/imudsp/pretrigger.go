package imudsp

const (
	// PreTriggerPreSamples retains 5 seconds of pre-event history at 100 Hz.
	PreTriggerPreSamples = 500
	// PreTriggerPostSamples collects 10 seconds of post-event history at 100 Hz.
	PreTriggerPostSamples = 1000
	// PreTriggerTotalSamples is the total 15-second BlackBox window at 100 Hz.
	PreTriggerTotalSamples = PreTriggerPreSamples + PreTriggerPostSamples
)

// RingPhase tracks the pre/post-trigger BlackBox flight-recorder state machine.
type RingPhase int

const (
	RingIdle RingPhase = iota
	RingPostCapture
	RingReady
)

// String returns a concise uppercase label for UI badges and JSON snapshots.
func (p RingPhase) String() string {
	switch p {
	case RingPostCapture:
		return "CAPTURING"
	case RingReady:
		return "READY"
	default:
		return "IDLE"
	}
}

// RingSample stores one fixed-width 9-DoF sample inside the zero-alloc BlackBox ring.
type RingSample struct {
	TimeS    float32    `json:"time_s"`
	AccelG   [3]float32 `json:"accel_g"`
	GyroRadS [3]float32 `json:"gyro_rads"`
	MagUT    [3]float32 `json:"mag_ut"`
}

// PreTriggerRing maintains a continuous 5 s pre-trigger ring and captures 10 s
// post-trigger into fixed arrays with zero heap allocations on Push and Trigger.
type PreTriggerRing struct {
	pre           [PreTriggerPreSamples]RingSample
	capture       [PreTriggerTotalSamples]RingSample
	preHead       int
	preCount      int
	capLen        int
	postCollected int
	phase         RingPhase
	reason        string
	peakG         float32
}

// NewPreTriggerRing allocates a zero-alloc pre/post-trigger flight recorder ring.
func NewPreTriggerRing() *PreTriggerRing {
	return &PreTriggerRing{}
}

// Reset clears both buffers and returns the ring to RingIdle.
func (r *PreTriggerRing) Reset() {
	r.preHead = 0
	r.preCount = 0
	r.capLen = 0
	r.postCollected = 0
	r.phase = RingIdle
	r.reason = ""
	r.peakG = 0
}

// Phase returns the current capture state (RingIdle, RingPostCapture, RingReady).
func (r *PreTriggerRing) Phase() RingPhase { return r.phase }

// Reason returns the trigger reason string for the active or ready capture.
func (r *PreTriggerRing) Reason() string { return r.reason }

// PeakG returns the peak dynamic acceleration (or anomaly magnitude) that triggered capture.
func (r *PreTriggerRing) PeakG() float32 { return r.peakG }

// ProgressPct returns 0 when idle, 0..99 during post-trigger capture, and 100 when ready.
func (r *PreTriggerRing) ProgressPct() int {
	switch r.phase {
	case RingReady:
		return 100
	case RingPostCapture:
		return min(99, (r.postCollected*100)/PreTriggerPostSamples)
	default:
		return 0
	}
}

// Push records one sample into the rolling pre-trigger buffer and, when armed in
// RingPostCapture, appends to the post-trigger window. Returns true on the exact tick
// the capture transitions to RingReady.
func (r *PreTriggerRing) Push(s RingSample) bool {
	r.pre[r.preHead] = s
	r.preHead = (r.preHead + 1) % PreTriggerPreSamples
	if r.preCount < PreTriggerPreSamples {
		r.preCount++
	}

	if r.phase != RingPostCapture {
		return false
	}
	if r.capLen < PreTriggerTotalSamples {
		r.capture[r.capLen] = s
		r.capLen++
	}
	r.postCollected++
	if r.postCollected >= PreTriggerPostSamples || r.capLen >= PreTriggerTotalSamples {
		r.phase = RingReady
		return true
	}
	return false
}

// Trigger snapshots the rolling pre-trigger buffer chronologically and starts collecting
// PreTriggerPostSamples post-trigger samples. Returns false if already active or ready.
func (r *PreTriggerRing) Trigger(reason string, peakG float32) bool {
	if r.phase != RingIdle {
		return false
	}
	r.snapshotPreLocked()
	r.postCollected = 0
	r.phase = RingPostCapture
	r.reason = reason
	r.peakG = peakG
	return true
}

// ForceReady immediately freezes available pre/post samples into RingReady for manual dumps.
func (r *PreTriggerRing) ForceReady(reason string, peakG float32) bool {
	if r.phase == RingIdle {
		r.snapshotPreLocked()
		r.reason = reason
		r.peakG = peakG
	} else if r.reason == "" {
		r.reason = reason
	}
	if peakG > r.peakG {
		r.peakG = peakG
	}
	r.phase = RingReady
	return true
}

// Extract copies the chronological captured samples into dst (reusing its backing array
// when capacity suffices) and resets the capture state back to RingIdle.
func (r *PreTriggerRing) Extract(dst []RingSample) []RingSample {
	out := append(dst[:0], r.capture[:r.capLen]...)
	r.capLen = 0
	r.postCollected = 0
	r.phase = RingIdle
	r.reason = ""
	r.peakG = 0
	return out
}

func (r *PreTriggerRing) snapshotPreLocked() {
	n := r.preCount
	if n == 0 {
		r.capLen = 0
		return
	}
	start := (r.preHead - n + PreTriggerPreSamples) % PreTriggerPreSamples
	first := min(n, PreTriggerPreSamples-start)
	copy(r.capture[:first], r.pre[start:start+first])
	if first < n {
		copy(r.capture[first:n], r.pre[:n-first])
	}
	r.capLen = n
}
