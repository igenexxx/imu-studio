package config

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultSettings(t *testing.T) {
	s := DefaultSettings()
	// Default-Deny Opt-In Invariant: MCP and audio/expert toggles MUST be false.
	if s.ExpertMode || s.GeigerAudio || s.TamperSound || s.MCPEnabled {
		t.Fatalf("expected all opt-in flags disabled by default, got %+v", s)
	}
	if s.MountPreset != MountLandscape {
		t.Fatalf("MountPreset = %q, want %q", s.MountPreset, MountLandscape)
	}
	if s.SampleRateHz != DefaultSampleRateHz {
		t.Fatalf("SampleRateHz = %d, want %d", s.SampleRateHz, DefaultSampleRateHz)
	}
	if s.TamperSensitivity != DefaultTamperSensitivity {
		t.Fatalf("TamperSensitivity = %v, want %v", s.TamperSensitivity, DefaultTamperSensitivity)
	}
	if s.DeclinationDeg != DefaultDeclinationDeg {
		t.Fatalf("DeclinationDeg = %v, want %v", s.DeclinationDeg, DefaultDeclinationDeg)
	}
	if !s.BlackBoxAuto {
		t.Fatal("BlackBoxAuto must default to true")
	}
	if s.MoonrakerURL != "" {
		t.Fatalf("MoonrakerURL = %q, want empty default", s.MoonrakerURL)
	}
	if DefaultMoonrakerPreset != "http://192.168.31.10:7125" {
		t.Fatalf("DefaultMoonrakerPreset = %q", DefaultMoonrakerPreset)
	}
}

func TestSettingsSanitize(t *testing.T) {
	tests := []struct {
		name      string
		in        Settings
		wantMount string
		wantRate  int
		wantSens  float32
		wantDecl  float32
		wantURL   string
	}{
		{
			name:      "below lower bounds clamped",
			in:        Settings{MountPreset: "  FLAT ", SampleRateHz: 10, TamperSensitivity: -1.0, DeclinationDeg: -99.0, MoonrakerURL: "  http://192.168.31.10:7125/  "},
			wantMount: MountFlat,
			wantRate:  MinSampleRateHz,
			wantSens:  MinTamperSensitivity,
			wantDecl:  MinDeclinationDeg,
			wantURL:   DefaultMoonrakerPreset,
		},
		{
			name:      "above upper bounds clamped",
			in:        Settings{MountPreset: "Portrait", SampleRateHz: 999, TamperSensitivity: 9.5, DeclinationDeg: 85.0, MoonrakerURL: "https://k1c.local:7125"},
			wantMount: MountPortrait,
			wantRate:  MaxSampleRateHz,
			wantSens:  MaxTamperSensitivity,
			wantDecl:  MaxDeclinationDeg,
			wantURL:   "https://k1c.local:7125",
		},
		{
			name:      "unknown mount preset invalid URL and NaN reset to defaults",
			in:        Settings{MountPreset: "upside_down", SampleRateHz: 75, TamperSensitivity: float32(math.NaN()), DeclinationDeg: float32(math.Inf(1)), MoonrakerURL: "ftp://192.168.31.10:7125"},
			wantMount: MountLandscape,
			wantRate:  75,
			wantSens:  DefaultTamperSensitivity,
			wantDecl:  DefaultDeclinationDeg,
			wantURL:   "",
		},
		{
			name:      "negative Inf and bare scheme URL reset to defaults",
			in:        Settings{MountPreset: MountLandscape, SampleRateHz: 60, TamperSensitivity: float32(math.Inf(-1)), DeclinationDeg: float32(math.NaN()), MoonrakerURL: "http://"},
			wantMount: MountLandscape,
			wantRate:  60,
			wantSens:  DefaultTamperSensitivity,
			wantDecl:  DefaultDeclinationDeg,
			wantURL:   "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.in
			s.Sanitize()
			if s.MountPreset != tc.wantMount {
				t.Errorf("MountPreset = %q, want %q", s.MountPreset, tc.wantMount)
			}
			if s.SampleRateHz != tc.wantRate {
				t.Errorf("SampleRateHz = %d, want %d", s.SampleRateHz, tc.wantRate)
			}
			if s.TamperSensitivity != tc.wantSens {
				t.Errorf("TamperSensitivity = %v, want %v", s.TamperSensitivity, tc.wantSens)
			}
			if s.DeclinationDeg != tc.wantDecl {
				t.Errorf("DeclinationDeg = %v, want %v", s.DeclinationDeg, tc.wantDecl)
			}
			if s.MoonrakerURL != tc.wantURL {
				t.Errorf("MoonrakerURL = %q, want %q", s.MoonrakerURL, tc.wantURL)
			}
		})
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "config.json")

	def, err := Load(path)
	if err != nil {
		t.Fatalf("Load missing file error: %v", err)
	}
	if def != DefaultSettings() {
		t.Fatalf("Load missing = %+v, want defaults", def)
	}

	want := Settings{
		ExpertMode:        true,
		MountPreset:       MountFlat,
		SampleRateHz:      80,
		GeigerAudio:       true,
		TamperSound:       true,
		TamperSensitivity: 1.6,
		DeclinationDeg:    -12.5,
		MCPEnabled:        true,
		BlackBoxAuto:      false,
		MoonrakerURL:      DefaultMoonrakerPreset,
	}
	if err := Save(path, want); err != nil {
		t.Fatalf("Save error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat saved config: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("file perm = %o, want 0600", perm)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("Stat config dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("dir perm = %o, want 0700", perm)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved error: %v", err)
	}
	if got != want {
		t.Fatalf("Load = %+v, want %+v", got, want)
	}
}

func TestLoadPartialAndMalformedJSON(t *testing.T) {
	dir := t.TempDir()

	// Partial JSON must preserve Default-Deny MCPEnabled=false and sanitize out-of-range values.
	partialPath := filepath.Join(dir, "partial.json")
	if err := os.WriteFile(partialPath, []byte(`{"expert_mode": true, "sample_rate_hz": 12}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(partialPath)
	if err != nil {
		t.Fatalf("Load partial error: %v", err)
	}
	if !got.ExpertMode || got.MCPEnabled || !got.BlackBoxAuto || got.SampleRateHz != MinSampleRateHz || got.MountPreset != MountLandscape {
		t.Fatalf("unexpected partial load result: %+v", got)
	}

	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{corrupt`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = Load(badPath)
	if err == nil {
		t.Fatal("expected decode error for corrupt JSON")
	}
	if got != DefaultSettings() {
		t.Fatalf("expected defaults on error, got %+v", got)
	}

	if _, err := Load(dir); err == nil {
		t.Fatal("expected error reading directory as config file")
	}
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(filepath.Join(blocker, "config.json"), DefaultSettings()); err == nil {
		t.Fatal("expected mkdir error when parent path is a regular file")
	}
}

func TestCanonicalPaths(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	cases := []struct {
		name   string
		fn     func() (string, error)
		suffix string
	}{
		{"DefaultPath", DefaultPath, filepath.Join(".config", "imu-studio", "config.json")},
		{"CalibrationPath", CalibrationPath, filepath.Join(".config", "imu-studio", "calibration.json")},
		{"MachinesPath", MachinesPath, filepath.Join(".config", "imu-studio", "known_machines.json")},
		{"ModelsOverrideDir", ModelsOverrideDir, filepath.Join(".config", "imu-studio", "models")},
		{"CapturesDir", CapturesDir, filepath.Join("imu-studio", "captures")},
		{"ExportsDir", ExportsDir, filepath.Join("imu-studio", "exports")},
		{"TamperLogPath", TamperLogPath, filepath.Join("imu-studio", "tamper_log.jsonl")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := tc.fn()
			if err != nil {
				t.Fatalf("%s error: %v", tc.name, err)
			}
			want := filepath.Join(fakeHome, tc.suffix)
			if p != want || !strings.HasPrefix(p, fakeHome) {
				t.Errorf("%s = %q, want %q", tc.name, p, want)
			}
		})
	}
}
