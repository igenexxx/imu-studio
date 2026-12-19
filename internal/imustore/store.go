package imustore

import (
	"cmp"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// MaxLogEntries bounds JSONL tamper logs on flash storage.
	MaxLogEntries = 200
	captureExt    = ".imujson"
	csvExt        = ".csv"
)

// ErrInvalidName is returned when a capture or export filename fails path-sandbox validation.
var ErrInvalidName = errors.New("imustore: invalid filename")

// SamplePoint stores one normalized IMU sample for capture persistence and CSV export.
type SamplePoint struct {
	TimeS    float32    `json:"time_s"`
	AccelG   [3]float32 `json:"accel_g"`
	GyroRadS [3]float32 `json:"gyro_rads"`
	MagUT    [3]float32 `json:"mag_ut"`
}

// CaptureRecord persists one IMU vibration/magnetic/motion capture snapshot as .imujson.
type CaptureRecord struct {
	Name       string        `json:"name"`
	CreatedAt  string        `json:"created_at"`
	Scene      string        `json:"scene,omitempty"`
	Notes      string        `json:"notes,omitempty"`
	Summary    string        `json:"summary,omitempty"`
	PeakFreqHz float32       `json:"peak_freq_hz,omitzero"`
	RMSVelMMs  float32       `json:"rms_vel_mms,omitzero"`
	ISOGrade   string        `json:"iso_grade,omitempty"`
	VibClass   string        `json:"vib_class,omitempty"`
	MagNormUT  float32       `json:"mag_norm_ut,omitzero"`
	Samples    []SamplePoint `json:"samples,omitempty"`
}

// CaptureStore manages path-sandboxed .imujson captures under ~/imu-studio/captures/.
type CaptureStore struct {
	mu  sync.Mutex
	dir string
}

// NewCaptureStore constructs a path-sandboxed capture repository rooted at dir.
func NewCaptureStore(dir string) *CaptureStore {
	return &CaptureStore{dir: dir}
}

// Dir returns the sandboxed capture directory.
func (s *CaptureStore) Dir() string { return s.dir }

// Save atomically persists rec as <sanitized>.imujson inside s.dir with 0600 permissions.
func (s *CaptureStore) Save(rec CaptureRecord) (CaptureRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean, err := sanitizeFilename(rec.Name)
	if err != nil {
		return CaptureRecord{}, err
	}
	if !strings.HasSuffix(clean, captureExt) {
		clean += captureExt
	}
	rec.Name = clean
	if rec.CreatedAt == "" {
		rec.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	data, err := json.Marshal(rec, jsontext.WithIndent("  "))
	if err != nil {
		return CaptureRecord{}, fmt.Errorf("imustore: encode capture: %w", err)
	}
	if err := atomicWriteFile(filepath.Join(s.dir, clean), append(data, '\n')); err != nil {
		return CaptureRecord{}, err
	}
	return rec, nil
}

// Load reads one sandboxed .imujson capture by filename.
func (s *CaptureStore) Load(name string) (CaptureRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean, err := sanitizeFilename(name)
	if err != nil {
		return CaptureRecord{}, err
	}
	if !strings.HasSuffix(clean, captureExt) {
		clean += captureExt
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, clean))
	if err != nil {
		return CaptureRecord{}, fmt.Errorf("imustore: read capture %s: %w", clean, err)
	}
	var rec CaptureRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return CaptureRecord{}, fmt.Errorf("imustore: decode capture %s: %w", clean, err)
	}
	rec.Name = clean
	return rec, nil
}

// List returns all valid .imujson captures sorted newest-first.
func (s *CaptureStore) List() ([]CaptureRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]CaptureRecord, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), captureExt) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var rec CaptureRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue
		}
		rec.Name = e.Name()
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b CaptureRecord) int {
		if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

// Delete removes one .imujson file strictly within s.dir (path-sandboxed).
func (s *CaptureStore) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean, err := sanitizeFilename(name)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(clean, captureExt) {
		clean += captureExt
	}
	return os.Remove(filepath.Join(s.dir, clean))
}

// ExportCSV atomically writes a Klipper/Excel-compatible CSV file inside exportsDir (0600).
// Returns the written file path and row count.
func ExportCSV(exportsDir, name string, samples []SamplePoint) (string, int, error) {
	clean, err := sanitizeFilename(name)
	if err != nil {
		return "", 0, err
	}
	if !strings.HasSuffix(clean, csvExt) {
		clean += csvExt
	}
	var sb strings.Builder
	sb.Grow(64 + len(samples)*96)
	sb.WriteString("time_s,ax_g,ay_g,az_g,gx_rads,gy_rads,gz_rads,mx_ut,my_ut,mz_ut\n")
	for _, pt := range samples {
		appendF32(&sb, pt.TimeS)
		for i := range 3 {
			sb.WriteByte(',')
			appendF32(&sb, pt.AccelG[i])
		}
		for i := range 3 {
			sb.WriteByte(',')
			appendF32(&sb, pt.GyroRadS[i])
		}
		for i := range 3 {
			sb.WriteByte(',')
			appendF32(&sb, pt.MagUT[i])
		}
		sb.WriteByte('\n')
	}
	dst := filepath.Join(exportsDir, clean)
	if err := atomicWriteFile(dst, []byte(sb.String())); err != nil {
		return "", 0, err
	}
	return dst, len(samples), nil
}

func appendF32(sb *strings.Builder, v float32) {
	var tmp [24]byte
	sb.Write(strconv.AppendFloat(tmp[:0], float64(v), 'f', 5, 32))
}

func sanitizeFilename(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || strings.Contains(n, "..") || strings.ContainsAny(n, `/\`) || strings.ContainsRune(n, '\x00') {
		return "", fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	var sb strings.Builder
	for _, r := range n {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	out := sb.String()
	if out == "" || out == "." || out == ".." {
		return "", ErrInvalidName
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out, nil
}

func atomicWriteFile(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("imustore: mkdir %s: %w", filepath.Dir(dst), err)
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("imustore: write temp %s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("imustore: chmod temp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("imustore: rename %s: %w", dst, err)
	}
	return nil
}

// TamperEvent is one forensic entry persisted to ~/imu-studio/tamper_log.jsonl.
type TamperEvent struct {
	Timestamp  string  `json:"timestamp"`
	Kind       string  `json:"kind"`
	Confidence float32 `json:"confidence"`
	PeakG      float32 `json:"peak_g,omitzero"`
	STALTA     float32 `json:"sta_lta,omitzero"`
	Detail     string  `json:"detail,omitempty"`
}

// JSONLLogStore persists bounded newest-first JSONL forensic logs atomically at 0600.
type JSONLLogStore[T any] struct {
	mu   sync.Mutex
	path string
	capN int
}

// NewJSONLLogStore creates a bounded JSONL store capped at capN entries.
func NewJSONLLogStore[T any](path string, capN int) *JSONLLogStore[T] {
	if capN <= 0 {
		capN = MaxLogEntries
	}
	return &JSONLLogStore[T]{path: path, capN: capN}
}

// NewTamperLogStore creates a bounded JSONL store for ~/imu-studio/tamper_log.jsonl.
func NewTamperLogStore(path string, capN int) *JSONLLogStore[TamperEvent] {
	return NewJSONLLogStore[TamperEvent](path, capN)
}

// Append prepends item to the log and trims it to capN newest entries.
func (l *JSONLLogStore[T]) Append(item T) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path == "" {
		return nil
	}
	list := l.readLocked()
	list = append([]T{item}, list...)
	if len(list) > l.capN {
		list = list[:l.capN]
	}
	return l.writeLocked(list)
}

// List returns up to limit newest entries (all entries if limit <= 0).
func (l *JSONLLogStore[T]) List(limit int) []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := l.readLocked()
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list
}

// Clear removes the backing JSONL file if present.
func (l *JSONLLogStore[T]) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path == "" {
		return nil
	}
	if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (l *JSONLLogStore[T]) readLocked() []T {
	raw, err := os.ReadFile(l.path)
	if err != nil {
		return nil
	}
	var out []T
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var item T
		if json.Unmarshal([]byte(line), &item) == nil {
			out = append(out, item)
		}
	}
	return out
}

func (l *JSONLLogStore[T]) writeLocked(list []T) error {
	var sb strings.Builder
	for _, item := range list {
		b, err := json.Marshal(item)
		if err != nil {
			continue
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return atomicWriteFile(l.path, []byte(sb.String()))
}
