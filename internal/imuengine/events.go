package imuengine

import (
	"time"
)

const (
	// Canonical structured event kinds emitted on the IMU Studio event bus.
	EventTamperAlert   = "TAMPER_ALERT"
	EventDropShock     = "DROP_SHOCK"
	EventMagAnomaly    = "MAG_ANOMALY"
	EventVibFault      = "VIB_FAULT"
	EventKnockMatch    = "KNOCK_MATCH"
	EventBlackBoxSaved = "BLACKBOX_SAVED"
	EventTapMaterial   = "TAP_MATERIAL"
	EventGestureMatch  = "GESTURE_MATCH"

	eventRingCap     = 128
	eventDebounceSec = 3.0
)

type eventBusState struct {
	ring     [eventRingCap]StudioEvent
	head     int
	count    int
	nextID   uint64
	lastEmit map[string]float64
}

func newEventBusState() eventBusState {
	return eventBusState{
		lastEmit: make(map[string]float64, 8),
	}
}

func (e *Engine) emitEventLocked(
	now time.Time,
	kind, severity, machine string,
	val float32,
	detail string,
) bool {
	return e.emitEventWithPolicyLocked(now, kind, severity, machine, val, detail, false)
}

func (e *Engine) emitEventWithPolicyLocked(
	now time.Time,
	kind, severity, machine string,
	val float32,
	detail string,
	bypassDebounce bool,
) bool {
	return e.pushEventLocked(now, StudioEvent{
		Kind:     kind,
		Severity: severity,
		Machine:  machine,
		Value:    val,
		Detail:   detail,
	}, bypassDebounce)
}

func (e *Engine) emitGestureEventLocked(
	now time.Time,
	gesture string,
	val float32,
	detail string,
) bool {
	return e.pushEventLocked(now, StudioEvent{
		Kind:     EventGestureMatch,
		Severity: "INFO",
		Gesture:  gesture,
		Value:    val,
		Detail:   detail,
	}, true)
}

func (e *Engine) pushEventLocked(now time.Time, ev StudioEvent, bypassDebounce bool) bool {
	if ev.Kind == "" {
		return false
	}
	if e.events.lastEmit == nil {
		e.events.lastEmit = make(map[string]float64, 8)
	}
	nowSec := e.tel.simTimeSec
	if !bypassDebounce {
		if prev, ok := e.events.lastEmit[ev.Kind]; ok && nowSec-prev < eventDebounceSec {
			return false
		}
	}
	if now.IsZero() {
		now = time.Now()
	}
	e.events.lastEmit[ev.Kind] = nowSec
	e.events.nextID++
	ev.ID = e.events.nextID
	ev.Timestamp = now.UTC().Format(time.RFC3339)
	e.events.ring[e.events.head] = ev
	e.events.head = (e.events.head + 1) % eventRingCap
	if e.events.count < eventRingCap {
		e.events.count++
	}
	return true
}

// PollEvents returns chronologically ordered StudioEvents with ID > sinceID.
// When limit > 0, at most limit events are returned so cursor polling never skips entries.
func (e *Engine) PollEvents(sinceID uint64, limit int) []StudioEvent {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()

	if e.events.count == 0 {
		return nil
	}
	start := (e.events.head - e.events.count + eventRingCap) % eventRingCap
	out := make([]StudioEvent, 0, min(e.events.count, max(1, limit)))
	for i := range e.events.count {
		ev := e.events.ring[(start+i)%eventRingCap]
		if ev.ID <= sinceID {
			continue
		}
		out = append(out, ev)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// LatestEventID returns the monotonic ID of the most recently emitted StudioEvent (0 if none).
func (e *Engine) LatestEventID() uint64 {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()
	return e.events.nextID
}
