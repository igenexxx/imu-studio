package imudrv

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// SimScene identifies a deterministic physical IMU simulation scenario.
type SimScene int

const (
	SceneQuietDesk SimScene = iota
	SceneFanImbalance
	ScenePrinterResonance
	SceneHiddenMagnet
	SceneTamperPickup
	SceneCarGForce
	SceneTapHollowWall
	SceneBioChestPulse
	SceneGestureCircle
	SceneCount
)

// AllSimScenes returns all supported simulation scenes in canonical order.
func AllSimScenes() []SimScene {
	return []SimScene{
		SceneQuietDesk,
		SceneFanImbalance,
		ScenePrinterResonance,
		SceneHiddenMagnet,
		SceneTamperPickup,
		SceneCarGForce,
		SceneTapHollowWall,
		SceneBioChestPulse,
		SceneGestureCircle,
	}
}

// SceneName returns the human-readable English name for a SimScene.
func SceneName(s SimScene) string {
	switch s {
	case SceneQuietDesk:
		return "Quiet Desk"
	case SceneFanImbalance:
		return "Fan Imbalance (25 Hz)"
	case ScenePrinterResonance:
		return "3D Printer Resonance (38 Hz)"
	case SceneHiddenMagnet:
		return "Hidden Magnet Sweep"
	case SceneTamperPickup:
		return "Tamper Pickup & Jolt"
	case SceneCarGForce:
		return "Car G-Force Slalom"
	case SceneTapHollowWall:
		return "Tap Hollow Wall (28 Hz)"
	case SceneBioChestPulse:
		return "Bio Chest Pulse (68 BPM)"
	case SceneGestureCircle:
		return "Air-Write Circle CW"
	default:
		return "Quiet Desk"
	}
}

// ParseSimScene parses a CLI/MCP scene token (case-insensitive) into a SimScene.
func ParseSimScene(raw string) (SimScene, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "quiet", "quiet_desk", "desk", "default":
		return SceneQuietDesk, true
	case "fan", "fan_imbalance", "imbalance":
		return SceneFanImbalance, true
	case "printer", "printer_resonance", "resonance", "k1c":
		return ScenePrinterResonance, true
	case "magnet", "hidden_magnet", "mag":
		return SceneHiddenMagnet, true
	case "tamper", "tamper_pickup", "pickup":
		return SceneTamperPickup, true
	case "car", "car_gforce", "gforce", "slalom":
		return SceneCarGForce, true
	case "tap", "tap_hollow", "tap_hollow_wall", "hollow_wall", "wall", "xray":
		return SceneTapHollowWall, true
	case "bio", "bio_chest", "bio_chest_pulse", "chest_pulse", "pulse", "bcg":
		return SceneBioChestPulse, true
	case "gesture", "gesture_circle", "circle", "circle_cw", "airwrite":
		return SceneGestureCircle, true
	default:
		return SceneQuietDesk, false
	}
}

// SimTransport synthesizes physically authentic 100 Hz BMI270 + 10 Hz BMM150 waveforms
// in CardputerZero raw landscape axes (gravity along -X) for headless demos and tests.
type SimTransport struct {
	mu      sync.Mutex
	scene   SimScene
	tick    uint64
	rng     uint64
	closed  bool
	lastMag [3]float32
}

// NewSimTransport creates a deterministic SIM transport starting in scene.
func NewSimTransport(scene SimScene) *SimTransport {
	if scene < 0 || scene >= SceneCount {
		scene = SceneQuietDesk
	}
	return &SimTransport{
		scene: scene,
		rng:   0x9e3779b97f4a7c15,
	}
}

// IsSim reports true for the simulated transport.
func (s *SimTransport) IsSim() bool { return true }

// SetScene switches the active simulation waveform immediately.
func (s *SimTransport) SetScene(scene SimScene) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if scene < 0 || scene >= SceneCount {
		scene = SceneQuietDesk
	}
	s.scene = scene
}

// Scene returns the currently active simulation scene.
func (s *SimTransport) Scene() SimScene {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scene
}

// SensorInfo reports virtual BMI270 + BMM150 + M5IOE1 characteristics.
func (s *SimTransport) SensorInfo(ctx context.Context) (SensorInfo, error) {
	if err := ctx.Err(); err != nil {
		return SensorInfo{}, err
	}
	return SensorInfo{
		AccelDev:   "sim-bmi270",
		MagDev:     "sim-bmm150",
		AuxDev:     "sim-m5ioe1",
		AccelHz:    100.0,
		GyroHz:     100.0,
		MagHz:      10.0,
		AccelScale: defaultBMI270AccelScale,
		GyroScale:  defaultBMI270GyroScale,
		MagScaleUT: defaultBMM150MagScaleUT,
		IsSim:      true,
	}, nil
}

// ReadSample advances simulation time by 10 ms (100 Hz) and synthesizes one RawSample.
func (s *SimTransport) ReadSample(ctx context.Context) (RawSample, error) {
	if err := ctx.Err(); err != nil {
		return RawSample{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return RawSample{}, errors.New("imudrv: sim transport closed")
	}

	tSec := float64(s.tick) * 0.01
	magFresh := s.tick%magDecimationTicks == 0
	sample := synthesizeScene(s.scene, tSec, magFresh, &s.lastMag, &s.rng)
	sample.Timestamp = time.Now()
	s.tick++
	return sample, nil
}

// Close marks the simulated transport closed.
func (s *SimTransport) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}
