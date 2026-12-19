package imustore

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"imu-studio/internal/imudsp"
)

// CalibrationFile persists BMM150 magnetic sphere calibration, BMI270 gyro bias,
// and user Roll/Pitch tare offsets at ~/.config/imu-studio/calibration.json (0600).
type CalibrationFile struct {
	Mag       imudsp.MagCalibration `json:"mag"`
	GyroBias  [3]float32            `json:"gyro_bias"`
	TareRoll  float32               `json:"tare_roll"`
	TarePitch float32               `json:"tare_pitch"`
	UpdatedAt string                `json:"updated_at,omitempty"`
}

// DefaultCalibrationFile returns clean identity calibration parameters.
func DefaultCalibrationFile() CalibrationFile {
	return CalibrationFile{
		Mag: imudsp.DefaultMagCalibration(),
	}
}

// LoadCalibration reads CalibrationFile from path, returning defaults when missing.
func LoadCalibration(path string) (CalibrationFile, error) {
	def := DefaultCalibrationFile()
	if path == "" {
		return def, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, fmt.Errorf("imustore: read calibration %s: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return def, nil
	}
	cal := def
	if err := json.Unmarshal(raw, &cal); err != nil {
		return def, fmt.Errorf("imustore: decode calibration %s: %w", path, err)
	}
	return cal, nil
}

// SaveCalibration atomically persists cal to path with 0700/0600 permissions.
func SaveCalibration(path string, cal CalibrationFile) error {
	if path == "" {
		return nil
	}
	if cal.UpdatedAt == "" {
		cal.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	data, err := json.Marshal(cal, jsontext.WithIndent("  "))
	if err != nil {
		return fmt.Errorf("imustore: encode calibration: %w", err)
	}
	return atomicWriteFile(path, append(data, '\n'))
}

// MachineProfile stores a learned 16D vibration fingerprint for a named machine.
type MachineProfile struct {
	Name       string      `json:"name"`
	LearnedAt  string      `json:"learned_at,omitempty"`
	Embedding  [16]float32 `json:"embedding"`
	RMSVelMMs  float32     `json:"rms_vel_mms,omitzero"`
	PeakFreqHz float32     `json:"peak_freq_hz,omitzero"`
	VibClass   string      `json:"vib_class,omitempty"`
}

// SurfaceProfile stores a learned 16D acoustic tap fingerprint for a wall or material.
type SurfaceProfile struct {
	Name       string      `json:"name"`
	LearnedAt  string      `json:"learned_at,omitempty"`
	Material   string      `json:"material,omitempty"`
	Hollowness float32     `json:"hollowness,omitzero"`
	DecayMs    float32     `json:"decay_ms,omitzero"`
	Embedding  [16]float32 `json:"embedding"`
}

// CustomGesture stores a learned 16D 3D air-writing gesture template.
type CustomGesture struct {
	Name       string      `json:"name"`
	LearnedAt  string      `json:"learned_at,omitempty"`
	ActionHint string      `json:"action_hint,omitempty"`
	Embedding  [16]float32 `json:"embedding"`
}

// MachineData is the JSON schema for ~/.config/imu-studio/known_machines.json.
type MachineData struct {
	Machines    []MachineProfile `json:"machines"`
	SecretKnock []float32        `json:"secret_knock,omitempty"`
	Surfaces    []SurfaceProfile `json:"surfaces,omitempty"`
	Gestures    []CustomGesture  `json:"gestures,omitempty"`
	UpdatedAt   string           `json:"updated_at,omitempty"`
}

// MachineStore persists learned machine vibration fingerprints and secret knock patterns
// atomically at 0600 permissions.
type MachineStore struct {
	mu   sync.RWMutex
	path string
	data MachineData
}

// NewMachineStore opens or initializes a MachineStore backed by path (empty = in-memory).
func NewMachineStore(path string) *MachineStore {
	s := &MachineStore{path: path}
	_ = s.Load()
	return s
}

// Load reads known_machines.json from disk. Missing or empty files yield a clean empty store.
func (s *MachineStore) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.data = MachineData{}
			return nil
		}
		return fmt.Errorf("imustore: read machines %s: %w", s.path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		s.data = MachineData{}
		return nil
	}
	var loaded MachineData
	if err := json.Unmarshal(raw, &loaded); err != nil {
		s.data = MachineData{}
		return fmt.Errorf("imustore: decode machines %s: %w", s.path, err)
	}
	s.data = loaded
	return nil
}

// Upsert validates and adds or replaces a MachineProfile (case-insensitive by Name).
func (s *MachineStore) Upsert(p MachineProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("imustore: machine profile name is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if p.LearnedAt == "" {
		p.LearnedAt = now
	}
	if idx := slices.IndexFunc(s.data.Machines, func(m MachineProfile) bool {
		return strings.EqualFold(m.Name, p.Name)
	}); idx >= 0 {
		s.data.Machines[idx] = p
	} else {
		s.data.Machines = append(s.data.Machines, p)
	}
	s.data.UpdatedAt = now
	return s.saveLocked()
}

// Delete removes the named MachineProfile (case-insensitive) and saves atomically.
func (s *MachineStore) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("imustore: machine profile name is required")
	}
	idx := slices.IndexFunc(s.data.Machines, func(m MachineProfile) bool {
		return strings.EqualFold(m.Name, name)
	})
	if idx < 0 {
		return fmt.Errorf("imustore: machine %q not found", name)
	}
	s.data.Machines = slices.Delete(s.data.Machines, idx, idx+1)
	s.data.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveLocked()
}

// Clear resets all machine profiles and secret knock data and removes the backing file.
func (s *MachineStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = MachineData{}
	if s.path == "" {
		return nil
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("imustore: remove machines %s: %w", s.path, err)
	}
	return nil
}

// Snapshot returns a defensive deep copy of all stored machines, surfaces, gestures, and knock data.
func (s *MachineStore) Snapshot() MachineData {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return MachineData{
		Machines:    slices.Clone(s.data.Machines),
		SecretKnock: slices.Clone(s.data.SecretKnock),
		Surfaces:    slices.Clone(s.data.Surfaces),
		Gestures:    slices.Clone(s.data.Gestures),
		UpdatedAt:   s.data.UpdatedAt,
	}
}

// SecretKnock returns a defensive copy of the enrolled secret knock interval template.
func (s *MachineStore) SecretKnock() []float32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.data.SecretKnock)
}

// SetSecretKnock saves a new enrolled secret knock interval template atomically at 0600.
func (s *MachineStore) SetSecretKnock(intervals []float32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.SecretKnock = slices.Clone(intervals)
	s.data.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveLocked()
}

func (s *MachineStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.Marshal(s.data, jsontext.WithIndent("  "))
	if err != nil {
		return fmt.Errorf("imustore: encode machines: %w", err)
	}
	return atomicWriteFile(s.path, append(raw, '\n'))
}
