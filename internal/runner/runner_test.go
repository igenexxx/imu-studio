package runner

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"imu-studio/internal/config"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imuml"
	"imu-studio/internal/mcpserver"
)

func TestRunnerMCPOptInRefusalAndSuccess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(home, ".config", "imu-studio", "config.json")

	// 1. Default config has mcp_enabled=false -> --mcp MUST refuse with ErrMCPDisabled.
	var out bytes.Buffer
	err := Run(context.Background(), Options{
		SimMode:    true,
		MCPMode:    true,
		ConfigPath: cfgPath,
		Stdin:      strings.NewReader(""),
		Stdout:     &out,
	})
	if !errors.Is(err, mcpserver.ErrMCPDisabled) {
		t.Fatalf("expected ErrMCPDisabled when mcp_enabled=false, got: %v", err)
	}
	if !strings.Contains(err.Error(), "Settings") {
		t.Fatalf("expected user-facing Settings opt-in guidance, got: %v", err)
	}

	// 2. Enabling mcp_enabled=true allows stdio initialize + tools/list (30 tools) + imu_status.
	cfg := config.DefaultSettings()
	cfg.MCPEnabled = true
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("config.Save: %v", err)
	}

	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"imu_status","arguments":{}}}`,
	}, "\n") + "\n"

	out.Reset()
	err = Run(context.Background(), Options{
		SimMode:    true,
		MCPMode:    true,
		ConfigPath: cfgPath,
		Stdin:      strings.NewReader(reqs),
		Stdout:     &out,
	})
	if err != nil {
		t.Fatalf("enabled --mcp run failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSON-RPC lines, got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"name":"imu-studio"`) || !strings.Contains(lines[0], `"version":"0.3.1"`) {
		t.Fatalf("unexpected initialize output: %s", lines[0])
	}
	var listResp struct {
		Result struct {
			Tools []mcpserver.ToolSchema `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listResp.Result.Tools) != 30 {
		t.Fatalf("expected 30 tools in runner --mcp mode, got %d", len(listResp.Result.Tools))
	}
	if !strings.Contains(lines[2], "sim-bmi270") {
		t.Fatalf("expected sim-bmi270 sensor info in imu_status response: %s", lines[2])
	}
}

func TestRunnerProbeSimAndSceneSelection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(home, ".config", "imu-studio", "config.json")

	var out bytes.Buffer
	err := Run(context.Background(), Options{
		SimMode:    true,
		SimScene:   "fan_imbalance",
		ProbeMode:  true,
		ConfigPath: cfgPath,
		Stdout:     &out,
	})
	if err != nil {
		t.Fatalf("--probe --sim failed: %v", err)
	}

	var rep map[string]any
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("probe output invalid JSON: %v\n%s", err, out.String())
	}
	for _, k := range []string{
		"sensor", "telemetry", "attitude", "vibration_metrics",
		"magnetic", "models", "settings", "verdict",
		"auto_base_done", "diagnosis", "blackbox", "pedometer",
	} {
		if _, ok := rep[k]; !ok {
			t.Fatalf("probe report missing key %q: %s", k, out.String())
		}
	}
	if _, ok := rep["auto_base_done"].(bool); !ok {
		t.Fatalf("expected boolean auto_base_done, got %T (%v)", rep["auto_base_done"], rep["auto_base_done"])
	}
	diag, _ := rep["diagnosis"].(map[string]any)
	if diag["vib_advice"] == "" || diag["next_action"] == "" {
		t.Fatalf("expected populated diagnosis block: %+v", diag)
	}
	bb, _ := rep["blackbox"].(map[string]any)
	if bb["phase"] == "" {
		t.Fatalf("expected non-empty blackbox phase: %+v", bb)
	}
	pedo, _ := rep["pedometer"].(map[string]any)
	if _, ok := pedo["steps"]; !ok {
		t.Fatalf("expected pedometer steps key: %+v", pedo)
	}
	if probeHWTicks != 45 {
		t.Fatalf("expected probeHWTicks == 45 for 4+ 10Hz BMM150 warmup samples, got %d", probeHWTicks)
	}
	sensor, _ := rep["sensor"].(map[string]any)
	if sensor["accel_dev"] != "sim-bmi270" || sensor["mag_dev"] != "sim-bmm150" {
		t.Fatalf("unexpected sensor block: %+v", sensor)
	}
	vib, _ := rep["vibration_metrics"].(map[string]any)
	if freq, _ := vib["peak_freq_hz"].(float64); freq < 20.0 || freq > 30.0 {
		t.Fatalf("expected ~25 Hz fan_imbalance peak in probe report, got %.2f Hz", freq)
	}
	models, ok := rep["models"].([]any)
	if !ok {
		t.Fatalf("expected models slice in probe report, got %T", rep["models"])
	}
	if len(models) != 6 || int(rep["model_count"].(float64)) != 6 {
		t.Fatalf("expected all 6 embedded .czml models (Domains 17-22), got len=%d count=%v", len(models), rep["model_count"])
	}
	wantDomains := map[uint16]string{
		imuml.DomainIMUVibNet:     "IMUVibNet-1D",
		imuml.DomainIMUTamperNet:  "IMUTamperNet-1D",
		imuml.DomainIMUMagAE:      "IMUMagAnomalyAE",
		imuml.DomainIMUTapNet:     "IMUTapNet-1D",
		imuml.DomainIMUBioNet:     "IMUBioNet-1D",
		imuml.DomainIMUGestureNet: "IMUGestureNet-1D",
	}
	seenDomains := make(map[uint16]bool, 6)
	for _, item := range models {
		m, _ := item.(map[string]any)
		dom := uint16(m["domain"].(float64))
		if wantName, ok := wantDomains[dom]; !ok || m["name"] != wantName {
			t.Fatalf("unexpected model entry domain=%d name=%v (want %q)", dom, m["name"], wantName)
		}
		sha, _ := m["sha256"].(string)
		if len(sha) != 64 {
			t.Fatalf("expected 64-char SHA-256 digest on model %v", m)
		}
		if _, err := hex.DecodeString(sha); err != nil {
			t.Fatalf("invalid hex SHA-256 digest on model %v: %v", m, err)
		}
		seenDomains[dom] = true
	}
	if len(seenDomains) != 6 {
		t.Fatalf("expected all 6 unique domains 17-22, got %+v", seenDomains)
	}
	verdict, _ := rep["verdict"].(map[string]any)
	if verdict["level"] == "" {
		t.Fatalf("expected non-empty verdict level: %+v", verdict)
	}
}

func TestRunnerSupportsAll9SimScenes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(home, ".config", "imu-studio", "config.json")

	cases := []struct {
		token string
		want  imudrv.SimScene
	}{
		{"quiet_desk", imudrv.SceneQuietDesk},
		{"fan_imbalance", imudrv.SceneFanImbalance},
		{"printer_resonance", imudrv.ScenePrinterResonance},
		{"hidden_magnet", imudrv.SceneHiddenMagnet},
		{"tamper_pickup", imudrv.SceneTamperPickup},
		{"car_gforce", imudrv.SceneCarGForce},
		{"tap_hollow_wall", imudrv.SceneTapHollowWall},
		{"bio_chest_pulse", imudrv.SceneBioChestPulse},
		{"gesture_circle", imudrv.SceneGestureCircle},
		{"", imudrv.SceneQuietDesk},
	}

	for _, tc := range cases {
		t.Run("scene_"+tc.token, func(t *testing.T) {
			var out bytes.Buffer
			err := Run(context.Background(), Options{
				SimMode:    true,
				SimScene:   tc.token,
				ProbeMode:  true,
				ConfigPath: cfgPath,
				Stdout:     &out,
			})
			if err != nil {
				t.Fatalf("--probe --sim --scene %q failed: %v", tc.token, err)
			}
			var rep map[string]any
			if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
				t.Fatalf("invalid JSON for scene %q: %v", tc.token, err)
			}
			wantName := imudrv.SceneName(tc.want)
			if rep["sim_scene"] != wantName {
				t.Fatalf("--scene %q resolved to %q, want %q", tc.token, rep["sim_scene"], wantName)
			}
			if tc.want == imudrv.SceneTapHollowWall {
				tap, _ := rep["tap"].(map[string]any)
				if tap["has_tap"] != true || tap["stud_detected"] != true {
					t.Fatalf("expected tap capture + stud on tap_hollow_wall probe, got %+v", tap)
				}
			}
		})
	}
}

func TestRunnerMalformedConfigReturnsError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	badCfg := filepath.Join(home, "bad_config.json")
	if err := os.WriteFile(badCfg, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), Options{SimMode: true, ProbeMode: true, ConfigPath: badCfg}); err == nil {
		t.Fatal("expected error for malformed config.json")
	}
}
