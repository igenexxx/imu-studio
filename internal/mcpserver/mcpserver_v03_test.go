package mcpserver

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imuml"
)

func TestV03TapInspectWorkflowAndGuards(t *testing.T) {
	srv, _, _ := newTestServer(t, imudrv.SceneTapHollowWall)

	// Default status warms up SceneTapHollowWall and returns full impulse + IMUTapNet-1D + BMM150 stud fusion.
	st, isErr, rpcErr := callToolJSON(t, srv, 1, "imu_tap_inspect", map[string]any{})
	if isErr || rpcErr != nil {
		t.Fatalf("imu_tap_inspect status failed: isErr=%v rpcErr=%+v payload=%+v", isErr, rpcErr, st)
	}
	if st["action"] != "status" || st["has_tap"] != true || st["stud_detected"] != true {
		t.Fatalf("expected has_tap=true & stud_detected=true on SceneTapHollowWall, got %+v", st)
	}
	mlMap, _ := st["ml"].(map[string]any)
	emb, _ := mlMap["embedding"].([]any)
	if mlMap["valid"] != true || mlMap["label"] == "" || len(emb) != imuml.TapEmbedDim {
		t.Fatalf("unexpected tap ML payload: %+v", mlMap)
	}

	// Enroll requires non-empty label.
	if res, isErr, _ := callToolJSON(t, srv, 2, "imu_tap_inspect", map[string]any{"action": "enroll"}); !isErr || !strings.Contains(res["error"].(string), "label is required") {
		t.Fatalf("expected label required error, got isErr=%v payload=%+v", isErr, res)
	}
	enr, isErr, _ := callToolJSON(t, srv, 3, "imu_tap_inspect", map[string]any{"action": "enroll", "label": "Hallway_Drywall"})
	if isErr || enr["action"] != "enroll" || int(enr["surface_count"].(float64)) != 1 {
		t.Fatalf("imu_tap_inspect enroll failed: isErr=%v payload=%+v", isErr, enr)
	}

	// Compare unfiltered, filtered (case-insensitive), and missing label.
	cmpAll, isErr, _ := callToolJSON(t, srv, 4, "imu_tap_inspect", map[string]any{"action": "compare"})
	if isErr || int(cmpAll["surface_count"].(float64)) != 1 {
		t.Fatalf("imu_tap_inspect compare failed: isErr=%v payload=%+v", isErr, cmpAll)
	}
	items, _ := cmpAll["comparisons"].([]any)
	first, _ := items[0].(map[string]any)
	if first["name"] != "Hallway_Drywall" || first["cosine_sim"].(float64) < 0.95 {
		t.Fatalf("unexpected tap comparison match: %+v", first)
	}
	cmpOne, isErr, _ := callToolJSON(t, srv, 5, "imu_tap_inspect", map[string]any{"action": "compare", "label": "hallway_drywall"})
	if isErr || int(cmpOne["surface_count"].(float64)) != 1 {
		t.Fatalf("imu_tap_inspect filtered compare failed: %+v", cmpOne)
	}
	if res, isErr, _ := callToolJSON(t, srv, 6, "imu_tap_inspect", map[string]any{"action": "compare", "label": "missing_wall"}); !isErr || !strings.Contains(res["error"].(string), "not found") {
		t.Fatalf("expected missing surface error, got isErr=%v payload=%+v", isErr, res)
	}

	// Clear MUST enforce confirm=true.
	if res, isErr, _ := callToolJSON(t, srv, 7, "imu_tap_inspect", map[string]any{"action": "clear"}); !isErr || !strings.Contains(res["error"].(string), "confirm=true") {
		t.Fatalf("expected confirm=true guard on tap clear, got isErr=%v payload=%+v", isErr, res)
	}
	clr, isErr, _ := callToolJSON(t, srv, 8, "imu_tap_inspect", map[string]any{"action": "clear", "confirm": true})
	if isErr || clr["cleared"] != true || int(clr["surface_count"].(float64)) != 0 {
		t.Fatalf("imu_tap_inspect clear failed: isErr=%v payload=%+v", isErr, clr)
	}

	// Premature enroll on quiet desk without tap must fail cleanly.
	quietSrv, _, _ := newTestServer(t, imudrv.SceneQuietDesk)
	if res, isErr, _ := callToolJSON(t, quietSrv, 9, "imu_tap_inspect", map[string]any{"action": "enroll", "label": "TooSoon"}); !isErr || !strings.Contains(res["error"].(string), "no tap captured") {
		t.Fatalf("expected no tap captured error, got isErr=%v payload=%+v", isErr, res)
	}
}

func TestV03BioAssessAllModesResetAndDisclaimer(t *testing.T) {
	srv, _, _ := newTestServer(t, imudrv.SceneBioChestPulse)

	const wantDisclaimer = "Wellness and physics research demo only - not a medical device."

	// Default mode ("bcg") warms up 6.4 s on SceneBioChestPulse.
	bcg, isErr, _ := callToolJSON(t, srv, 1, "imu_bio_assess", map[string]any{})
	if isErr {
		t.Fatalf("imu_bio_assess default bcg failed: %+v", bcg)
	}
	if bcg["mode"] != "bcg" || bcg["disclaimer"] != wantDisclaimer || bcg["ready"] != true {
		t.Fatalf("unexpected bcg payload: %+v", bcg)
	}
	hr, _ := bcg["heart_rate_bpm"].(float64)
	br, _ := bcg["breath_rpm"].(float64)
	if hr < 52 || hr > 85 || br < 9 || br > 20 {
		t.Fatalf("expected ~68 BPM and ~14 BR/m on SceneBioChestPulse, got hr=%.1f br=%.1f", hr, br)
	}

	// Tremor mode returns steadiness grade A..F + disclaimer.
	tremor, isErr, _ := callToolJSON(t, srv, 2, "imu_bio_assess", map[string]any{"mode": "tremor"})
	if isErr || tremor["mode"] != "tremor" || tremor["disclaimer"] != wantDisclaimer {
		t.Fatalf("imu_bio_assess tremor failed: isErr=%v payload=%+v", isErr, tremor)
	}
	grade, _ := tremor["steadiness_grade"].(string)
	if !strings.Contains("ABCDF", grade) || grade == "" {
		t.Fatalf("unexpected steadiness_grade %q in %+v", grade, tremor)
	}

	// Side-channel mode returns keystroke WPM & entropy + disclaimer.
	sc, isErr, _ := callToolJSON(t, srv, 3, "imu_bio_assess", map[string]any{"mode": "sidechannel"})
	if isErr || sc["mode"] != "sidechannel" || sc["disclaimer"] != wantDisclaimer {
		t.Fatalf("imu_bio_assess sidechannel failed: isErr=%v payload=%+v", isErr, sc)
	}
	if _, ok := sc["est_wpm"]; !ok {
		t.Fatalf("missing est_wpm in sidechannel response: %+v", sc)
	}
	if _, ok := sc["entropy_bits"]; !ok {
		t.Fatalf("missing entropy_bits in sidechannel response: %+v", sc)
	}

	// Reset=true clears BioFilterBank (bcg/tremor) or KeystrokeAnalyzer (sidechannel), keeping disclaimer.
	rstBio, isErr, _ := callToolJSON(t, srv, 4, "imu_bio_assess", map[string]any{"mode": "bcg", "reset": true})
	if isErr || rstBio["reset"] != true || rstBio["ready"] != false || rstBio["disclaimer"] != wantDisclaimer {
		t.Fatalf("imu_bio_assess reset bcg failed: isErr=%v payload=%+v", isErr, rstBio)
	}
	rstKS, isErr, _ := callToolJSON(t, srv, 5, "imu_bio_assess", map[string]any{"mode": "sidechannel", "reset": true})
	if isErr || rstKS["reset"] != true || int(rstKS["key_count"].(float64)) != 0 || rstKS["disclaimer"] != wantDisclaimer {
		t.Fatalf("imu_bio_assess reset sidechannel failed: isErr=%v payload=%+v", isErr, rstKS)
	}
}

func TestV03GestureAssessCaptureEnrollClearAndGuards(t *testing.T) {
	srv, eng, _ := newTestServer(t, imudrv.SceneGestureCircle)

	// Initial status has no captured gesture.
	st, isErr, _ := callToolJSON(t, srv, 1, "imu_gesture_assess", nil)
	if isErr || st["action"] != "status" || st["has_gesture"] != false || st["recording"] != false {
		t.Fatalf("initial imu_gesture_assess status failed: isErr=%v payload=%+v", isErr, st)
	}

	// Enroll before any capture fails cleanly.
	if res, isErr, _ := callToolJSON(t, srv, 2, "imu_gesture_assess", map[string]any{"action": "enroll", "name": "EarlySpell"}); !isErr || !strings.Contains(res["error"].(string), "no gesture captured") {
		t.Fatalf("expected premature enroll error, got isErr=%v payload=%+v", isErr, res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 3, "imu_gesture_assess", map[string]any{"action": "enroll"}); !isErr || !strings.Contains(res["error"].(string), "name is required") {
		t.Fatalf("expected blank name error, got isErr=%v payload=%+v", isErr, res)
	}

	// Capture executes bounded 3D stroke in sim mode and classifies via IMUGestureNet-1D.
	cap1, isErr, _ := callToolJSON(t, srv, 4, "imu_gesture_assess", map[string]any{"action": "capture"})
	if isErr || cap1["has_gesture"] != true || cap1["recording"] != false || int(cap1["cast_count"].(float64)) != 1 {
		t.Fatalf("imu_gesture_assess capture #1 failed: isErr=%v payload=%+v", isErr, cap1)
	}
	mlMap, _ := cap1["ml"].(map[string]any)
	emb, _ := mlMap["embedding"].([]any)
	if mlMap["valid"] != true || mlMap["label"] == "" || len(emb) != imuml.GestureEmbedDim {
		t.Fatalf("unexpected gesture ML payload: %+v", mlMap)
	}

	// Capture when already recording finalizes the active capture without restarting.
	eng.StartGestureCapture()
	for range 50 {
		_ = eng.StepOnce(context.Background())
	}
	cap2, isErr, _ := callToolJSON(t, srv, 5, "imu_gesture_assess", map[string]any{"action": "capture"})
	if isErr || cap2["recording"] != false || int(cap2["cast_count"].(float64)) != 2 {
		t.Fatalf("imu_gesture_assess finish active capture failed: isErr=%v payload=%+v", isErr, cap2)
	}

	// Enroll custom spell with action_hint and verify custom match on subsequent capture.
	enr, isErr, _ := callToolJSON(t, srv, 6, "imu_gesture_assess", map[string]any{
		"action":      "enroll",
		"name":        "Portal_Open",
		"action_hint": "ir_toggle_tv",
	})
	if isErr || enr["action"] != "enroll" || int(enr["custom_count"].(float64)) != 1 {
		t.Fatalf("imu_gesture_assess enroll failed: isErr=%v payload=%+v", isErr, enr)
	}
	gObj, _ := enr["gesture"].(map[string]any)
	if gObj["name"] != "Portal_Open" || gObj["action_hint"] != "ir_toggle_tv" {
		t.Fatalf("unexpected enrolled gesture object: %+v", gObj)
	}

	// Clear MUST enforce confirm=true.
	if res, isErr, _ := callToolJSON(t, srv, 7, "imu_gesture_assess", map[string]any{"action": "clear"}); !isErr || !strings.Contains(res["error"].(string), "confirm=true") {
		t.Fatalf("expected confirm=true guard on gesture clear, got isErr=%v payload=%+v", isErr, res)
	}
	clr, isErr, _ := callToolJSON(t, srv, 8, "imu_gesture_assess", map[string]any{"action": "clear", "confirm": true})
	if isErr || clr["cleared"] != true || int(clr["custom_count"].(float64)) != 0 {
		t.Fatalf("imu_gesture_assess clear failed: isErr=%v payload=%+v", isErr, clr)
	}
}

func TestV03NeuralSuiteAll6EmbeddedModelsDomains17To22(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	srv, _, _ := newTestServer(t, imudrv.SceneQuietDesk)

	res, isErr, rpcErr := callToolJSON(t, srv, 1, "imu_neural_suite", nil)
	if isErr || rpcErr != nil {
		t.Fatalf("imu_neural_suite failed: isErr=%v rpcErr=%+v payload=%+v", isErr, rpcErr, res)
	}
	if int(res["model_count"].(float64)) != 6 {
		t.Fatalf("expected model_count=6, got %+v", res["model_count"])
	}
	wantOverride := filepath.Join(home, ".config", "imu-studio", "models")
	if res["override_dir"] != wantOverride {
		t.Fatalf("expected override_dir=%q, got %q", wantOverride, res["override_dir"])
	}

	wantModels := map[uint16]string{
		imuml.DomainIMUVibNet:     "IMUVibNet-1D",
		imuml.DomainIMUTamperNet:  "IMUTamperNet-1D",
		imuml.DomainIMUMagAE:      "IMUMagAnomalyAE",
		imuml.DomainIMUTapNet:     "IMUTapNet-1D",
		imuml.DomainIMUBioNet:     "IMUBioNet-1D",
		imuml.DomainIMUGestureNet: "IMUGestureNet-1D",
	}

	models, _ := res["models"].([]any)
	if len(models) != 6 {
		t.Fatalf("expected 6 models in suite, got %d", len(models))
	}
	sumBytes := 0
	seenDomains := make(map[uint16]bool, 6)
	for _, raw := range models {
		m, _ := raw.(map[string]any)
		dom := uint16(m["domain"].(float64))
		wantName, ok := wantModels[dom]
		if !ok {
			t.Fatalf("unexpected model domain %d in %+v", dom, m)
		}
		if m["name"] != wantName {
			t.Fatalf("domain %d: got name %q, want %q", dom, m["name"], wantName)
		}
		sha, _ := m["sha256"].(string)
		if len(sha) != 64 {
			t.Fatalf("domain %d (%s): expected 64-char sha256, got %q", dom, wantName, sha)
		}
		if _, err := hex.DecodeString(sha); err != nil {
			t.Fatalf("domain %d (%s): sha256 not valid hex: %v", dom, wantName, err)
		}
		sz := int(m["byte_size"].(float64))
		if sz <= 0 {
			t.Fatalf("domain %d (%s): expected byte_size > 0, got %d", dom, wantName, sz)
		}
		classes, _ := m["classes"].([]any)
		if len(classes) == 0 {
			t.Fatalf("domain %d (%s): expected non-empty class list", dom, wantName)
		}
		sumBytes += sz
		seenDomains[dom] = true
	}
	if len(seenDomains) != 6 {
		t.Fatalf("expected all 6 unique domains 17-22, got %+v", seenDomains)
	}
	if gotTotal := int(res["total_byte_size"].(float64)); gotTotal != sumBytes || gotTotal <= 0 {
		t.Fatalf("expected total_byte_size=%d, got %d", sumBytes, gotTotal)
	}
}

func TestV03AdversarialInvalidArgsAndActions(t *testing.T) {
	srv, _, _ := newTestServer(t, imudrv.SceneQuietDesk)
	cases := []struct {
		name      string
		tool      string
		args      any
		wantInErr string
	}{
		{"tap_bad_action", "imu_tap_inspect", map[string]any{"action": "explode"}, "unsupported action"},
		{"tap_bad_type", "imu_tap_inspect", map[string]any{"action": 123}, "invalid arguments"},
		{"bio_bad_mode", "imu_bio_assess", map[string]any{"mode": "ekg"}, "unsupported mode"},
		{"bio_bad_type", "imu_bio_assess", map[string]any{"mode": 123}, "invalid arguments"},
		{"gesture_bad_action", "imu_gesture_assess", map[string]any{"action": "explode"}, "unsupported action"},
		{"gesture_bad_type", "imu_gesture_assess", map[string]any{"action": 123}, "invalid arguments"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, isErr, rpcErr := callToolJSON(t, srv, i+1, tc.tool, tc.args)
			if rpcErr != nil {
				t.Fatalf("unexpected rpcErr: %+v", rpcErr)
			}
			if !isErr || !strings.Contains(strings.ToLower(res["error"].(string)), strings.ToLower(tc.wantInErr)) {
				t.Fatalf("expected error containing %q, got isErr=%v payload=%+v", tc.wantInErr, isErr, res)
			}
		})
	}
}
