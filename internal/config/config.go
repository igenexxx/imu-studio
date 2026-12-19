package config

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

const (
	// AppDirName is the canonical directory under $HOME/.config/ and $HOME/.
	AppDirName = "imu-studio"
	// ConfigFileName is the JSON settings filename.
	ConfigFileName = "config.json"

	// Mount presets orient raw BMI270/BMM150 axes into intuitive user coordinates.
	MountLandscape = "landscape"
	MountFlat      = "flat"
	MountPortrait  = "portrait"

	DefaultSampleRateHz = 100
	MinSampleRateHz     = 50
	MaxSampleRateHz     = 100

	DefaultTamperSensitivity = float32(1.0)
	MinTamperSensitivity     = float32(0.5)
	MaxTamperSensitivity     = float32(2.0)

	DefaultDeclinationDeg = float32(0.0)
	MinDeclinationDeg     = float32(-30.0)
	MaxDeclinationDeg     = float32(30.0)

	// DefaultMoonrakerPreset is the canonical Creality K1C Moonraker URL preset.
	DefaultMoonrakerPreset = "http://192.168.31.10:7125"
)

// Settings persists user-controlled imu-studio preferences at 0600 permissions.
// MCPEnabled MUST default to false (Default-Deny Opt-In Invariant).
type Settings struct {
	ExpertMode        bool    `json:"expert_mode"`
	MountPreset       string  `json:"mount_preset"`
	SampleRateHz      int     `json:"sample_rate_hz"`
	GeigerAudio       bool    `json:"geiger_audio"`
	TamperSound       bool    `json:"tamper_sound"`
	TamperSensitivity float32 `json:"tamper_sensitivity"`
	DeclinationDeg    float32 `json:"declination_deg"`
	MCPEnabled        bool    `json:"mcp_enabled"`
	BlackBoxAuto      bool    `json:"blackbox_auto"`
	MoonrakerURL      string  `json:"moonraker_url,omitempty"`
}

// DefaultSettings returns safe defaults with Simple Mode first and MCP disabled.
func DefaultSettings() Settings {
	return Settings{
		ExpertMode:        false,
		MountPreset:       MountLandscape,
		SampleRateHz:      DefaultSampleRateHz,
		GeigerAudio:       false,
		TamperSound:       false,
		TamperSensitivity: DefaultTamperSensitivity,
		DeclinationDeg:    DefaultDeclinationDeg,
		MCPEnabled:        false,
		BlackBoxAuto:      true,
		MoonrakerURL:      "",
	}
}

// Sanitize clamps and normalizes all fields to valid domain bounds.
func (s *Settings) Sanitize() {
	s.MountPreset = normalizeMountPreset(s.MountPreset)
	s.SampleRateHz = max(MinSampleRateHz, min(MaxSampleRateHz, s.SampleRateHz))
	s.TamperSensitivity = clampFinite(s.TamperSensitivity, MinTamperSensitivity, MaxTamperSensitivity, DefaultTamperSensitivity)
	s.DeclinationDeg = clampFinite(s.DeclinationDeg, MinDeclinationDeg, MaxDeclinationDeg, DefaultDeclinationDeg)
	s.MoonrakerURL = sanitizeMoonrakerURL(s.MoonrakerURL)
}

func sanitizeMoonrakerURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return ""
	}
	u = strings.TrimRight(u, "/")
	if u == "http:" || u == "https:" {
		return ""
	}
	return u
}

func normalizeMountPreset(preset string) string {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case MountLandscape:
		return MountLandscape
	case MountFlat:
		return MountFlat
	case MountPortrait:
		return MountPortrait
	default:
		return MountLandscape
	}
}

func clampFinite(v, lo, hi, fallback float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return fallback
	}
	return max(lo, min(hi, v))
}

func configSubPath(parts ...string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	elems := make([]string, 0, len(parts)+3)
	elems = append(elems, home, ".config", AppDirName)
	elems = append(elems, parts...)
	return filepath.Join(elems...), nil
}

func dataSubPath(parts ...string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	elems := make([]string, 0, len(parts)+2)
	elems = append(elems, home, AppDirName)
	elems = append(elems, parts...)
	return filepath.Join(elems...), nil
}

// DefaultPath returns $HOME/.config/imu-studio/config.json.
func DefaultPath() (string, error) { return configSubPath(ConfigFileName) }

// CalibrationPath returns $HOME/.config/imu-studio/calibration.json.
func CalibrationPath() (string, error) { return configSubPath("calibration.json") }

// MachinesPath returns $HOME/.config/imu-studio/known_machines.json.
func MachinesPath() (string, error) { return configSubPath("known_machines.json") }

// ModelsOverrideDir returns $HOME/.config/imu-studio/models for .czml hot-swap overrides.
func ModelsOverrideDir() (string, error) { return configSubPath("models") }

// CapturesDir returns $HOME/imu-studio/captures for saved .imujson captures.
func CapturesDir() (string, error) { return dataSubPath("captures") }

// ExportsDir returns $HOME/imu-studio/exports for CSV/Klipper exports.
func ExportsDir() (string, error) { return dataSubPath("exports") }

// TamperLogPath returns $HOME/imu-studio/tamper_log.jsonl.
func TamperLogPath() (string, error) { return dataSubPath("tamper_log.jsonl") }

// Load reads Settings from path, returning DefaultSettings when the file does not exist.
func Load(path string) (Settings, error) {
	def := DefaultSettings()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, fmt.Errorf("config: read %s: %w", path, err)
	}
	s := def
	if err := json.Unmarshal(data, &s); err != nil {
		return def, fmt.Errorf("config: decode %s: %w", path, err)
	}
	s.Sanitize()
	return s, nil
}

// Save atomically persists Settings to path with 0700 directory and 0600 file permissions.
func Save(path string, s Settings) error {
	s.Sanitize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("config: mkdir %s: %w", dir, err)
	}
	data, err := json.Marshal(s, jsontext.WithIndent("  "))
	if err != nil {
		return fmt.Errorf("config: encode: %w", err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("config: write temp %s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config: chmod temp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config: rename %s: %w", path, err)
	}
	return nil
}
