package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"imu-studio/internal/config"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

func newTestServer(t *testing.T, scene imudrv.SimScene) (*Server, *imuengine.Engine, string) {
	t.Helper()
	dir := t.TempDir()
	capDir := filepath.Join(dir, "captures")
	expDir := filepath.Join(dir, "exports")
	calPath := filepath.Join(dir, "calibration.json")
	machPath := filepath.Join(dir, "known_machines.json")
	tamperPath := filepath.Join(dir, "tamper_log.jsonl")

	suite, err := imuml.LoadSuite("")
	if err != nil {
		t.Fatalf("LoadSuite: %v", err)
	}
	tr := imudrv.NewSimTransport(scene)
	t.Cleanup(func() { _ = tr.Close() })

	eng := imuengine.NewEngine(
		tr, suite,
		imustore.NewCaptureStore(capDir),
		imustore.NewMachineStore(machPath),
		imustore.NewTamperLogStore(tamperPath, imustore.MaxLogEntries),
		calPath, expDir, config.DefaultSettings(),
	)
	return NewServer(eng, expDir), eng, dir
}

func callToolJSON(t *testing.T, srv *Server, id int, name string, args any) (map[string]any, bool, *rpcError) {
	t.Helper()
	var argRaw json.RawMessage
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatalf("marshal args: %v", err)
		}
		argRaw = b
	}
	params, err := json.Marshal(toolCallParams{Name: name, Arguments: argRaw})
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	reqBytes, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      json.RawMessage(string(rune('0' + (id % 10)))),
		Method:  "tools/call",
		Params:  params,
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}

	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), bytes.NewReader(append(reqBytes, '\n')), &out); err != nil {
		t.Fatalf("ServeStdio(%s): %v", name, err)
	}
	var resp rpcResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("decode response(%s): %v\nraw=%s", name, err, out.String())
	}
	if resp.Error != nil {
		return nil, false, resp.Error
	}
	resMap, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected result shape for %s: %#v", name, resp.Result)
	}
	isErr, _ := resMap["isError"].(bool)
	content, _ := resMap["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("empty content for %s: %#v", name, resMap)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	if isErr {
		return map[string]any{"error": text}, true, nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("decode tool payload(%s): %v\ntext=%s", name, err, text)
	}
	return payload, false, nil
}

func TestCheckOptInAndInitializeAndToolsListParity(t *testing.T) {
	if err := CheckOptIn(false); !errors.Is(err, ErrMCPDisabled) {
		t.Fatalf("expected ErrMCPDisabled, got %v", err)
	}
	if err := CheckOptIn(true); err != nil {
		t.Fatalf("expected nil when opted in, got %v", err)
	}

	srv, _, _ := newTestServer(t, imudrv.SceneQuietDesk)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"unknown/method"}`,
		`{not-valid-json`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 responses (notification skipped), got %d:\n%s", len(lines), out.String())
	}

	// Verify initialize serverInfo
	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("decode initialize: %v", err)
	}
	if initResp.Result.ServerInfo.Name != "imu-studio" || initResp.Result.ServerInfo.Version != "0.3.1" {
		t.Fatalf("unexpected serverInfo: %+v", initResp.Result.ServerInfo)
	}

	// Verify exact 30 tools with 1:1 handler parity
	var listResp struct {
		Result struct {
			Tools []ToolSchema `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[2]), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listResp.Result.Tools) != 30 {
		t.Fatalf("expected exact 30 tools, got %d", len(listResp.Result.Tools))
	}
	if len(srv.handlers) != 30 {
		t.Fatalf("expected exact 30 registered handlers, got %d", len(srv.handlers))
	}
	seen := make(map[string]struct{}, 30)
	for _, ts := range listResp.Result.Tools {
		if _, dup := seen[ts.Name]; dup {
			t.Fatalf("duplicate tool schema %q", ts.Name)
		}
		seen[ts.Name] = struct{}{}
		if _, ok := srv.handlers[ts.Name]; !ok {
			t.Fatalf("tool schema %q missing registered handler", ts.Name)
		}
	}
	for name := range srv.handlers {
		if _, ok := seen[name]; !ok {
			t.Fatalf("registered handler %q missing from ToolSchemas()", name)
		}
	}

	// Verify unsupported method and parse error codes
	if !strings.Contains(lines[3], "-32601") {
		t.Fatalf("expected -32601 for unknown method, got %s", lines[3])
	}
	if !strings.Contains(lines[4], "-32700") {
		t.Fatalf("expected -32700 for parse error, got %s", lines[4])
	}
}

func TestDestructiveGatesAndPathTraversalRejection(t *testing.T) {
	srv, eng, _ := newTestServer(t, imudrv.SceneFanImbalance)
	for range 135 {
		_ = eng.StepOnce(context.Background())
	}
	if _, err := eng.LearnMachine("k1c_fan"); err != nil {
		t.Fatalf("LearnMachine: %v", err)
	}
	if _, _, err := eng.ExportCSV("legit.csv"); err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}

	cases := []struct {
		name      string
		tool      string
		args      map[string]any
		wantInErr string
	}{
		{"machines_delete_no_confirm", "imu_machines_manage", map[string]any{"action": "delete", "name": "k1c_fan"}, "confirm=true"},
		{"machines_clear_no_confirm", "imu_machines_manage", map[string]any{"action": "clear"}, "confirm=true"},
		{"machines_learn_no_name", "imu_machines_manage", map[string]any{"action": "learn"}, "name is required"},
		{"machines_bad_action", "imu_machines_manage", map[string]any{"action": "explode"}, "unsupported action"},
		{"calibration_reset_no_confirm", "imu_calibration_reset", map[string]any{}, "confirm=true"},
		{"captures_delete_no_confirm", "imu_captures_delete", map[string]any{"name": "legit.csv"}, "confirm=true"},
		{"captures_delete_dotdot", "imu_captures_delete", map[string]any{"name": "../evil.csv", "confirm": true}, "path traversal"},
		{"captures_delete_slash", "imu_captures_delete", map[string]any{"name": "sub/evil.csv", "confirm": true}, "path traversal"},
		{"captures_delete_backslash", "imu_captures_delete", map[string]any{"name": `sub\evil.csv`, "confirm": true}, "path traversal"},
		{"captures_delete_empty", "imu_captures_delete", map[string]any{"name": "   ", "confirm": true}, "path traversal"},
		{"export_csv_traversal", "imu_export_csv", map[string]any{"name": "../escape.csv"}, "path traversal"},
		{"mount_set_invalid", "imu_mount_set", map[string]any{"preset": "upside_down"}, "invalid mount preset"},
		{"shaper_bad_axis", "imu_shaper_analyze", map[string]any{"axis": "w"}, "invalid axis"},
		{"tamper_arm_missing_bool", "imu_tamper_arm", map[string]any{"sensitivity": "high"}, "armed"},
		{"tamper_arm_bad_sens_str", "imu_tamper_arm", map[string]any{"armed": true, "sensitivity": "extreme"}, "invalid sensitivity"},
		{"tamper_arm_bad_sens_num", "imu_tamper_arm", map[string]any{"armed": true, "sensitivity": 9.5}, "out of range"},
		{"gforce_bad_action", "imu_gforce_status", map[string]any{"action": "boom"}, "unsupported action"},
		{"knock_bad_action", "imu_knock_status", map[string]any{"action": "boom"}, "unsupported action"},
		{"machines_compare_missing", "imu_machines_compare", map[string]any{"name": "nonexistent"}, "not found"},
		{"events_poll_negative_limit", "imu_events_poll", map[string]any{"limit": -5}, "limit must be >= 0"},
		{"blackbox_bad_action", "imu_blackbox_control", map[string]any{"action": "explode"}, "unsupported action"},
		{"shaper_dual_bad_action", "imu_shaper_dual", map[string]any{"action": "explode"}, "unsupported action"},
		{"shaper_dual_moonraker_no_confirm", "imu_shaper_dual", map[string]any{"action": "moonraker_status"}, "confirm_net=true"},
		{"shaper_dual_moonraker_false_confirm", "imu_shaper_dual", map[string]any{"action": "moonraker_status", "confirm_net": false}, "confirm_net=true"},
		{"shaper_dual_export_before_record", "imu_shaper_dual", map[string]any{"action": "export_cfg"}, "record at least one shaper axis"},
		{"shaper_dual_export_traversal", "imu_shaper_dual", map[string]any{"action": "export_cfg", "name": "../evil.cfg"}, "path traversal"},
		{"pedometer_bad_action", "imu_pedometer_status", map[string]any{"action": "boom"}, "unsupported action"},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload, isErr, rpcErr := callToolJSON(t, srv, i+1, tc.tool, tc.args)
			if rpcErr != nil {
				t.Fatalf("unexpected protocol rpcError: %+v", rpcErr)
			}
			if !isErr {
				t.Fatalf("expected tool error for %s, got success: %+v", tc.name, payload)
			}
			errText, _ := payload["error"].(string)
			if !strings.Contains(strings.ToLower(errText), strings.ToLower(tc.wantInErr)) {
				t.Fatalf("expected error containing %q, got %q", tc.wantInErr, errText)
			}
		})
	}
}

func TestAll26ToolsHappyPathInSimMode(t *testing.T) {
	srv, eng, _ := newTestServer(t, imudrv.ScenePrinterResonance)
	if _, err := eng.SaveCapture("baseline_cap", "test capture"); err != nil {
		t.Fatalf("SaveCapture: %v", err)
	}

	// 1-6: Sensing & Attitude
	status, isErr, _ := callToolJSON(t, srv, 1, "imu_status", map[string]any{})
	if isErr || status["is_sim"] != true {
		t.Fatalf("imu_status failed: isErr=%v payload=%+v", isErr, status)
	}
	for _, k := range []string{"auto_base_done", "diagnosis", "blackbox", "pedometer"} {
		if _, ok := status[k]; !ok {
			t.Fatalf("imu_status missing v0.2.0 field %q: %+v", k, status)
		}
	}
	dof, isErr, _ := callToolJSON(t, srv, 2, "imu_read_9dof", nil)
	if isErr || dof["accel_g"] == nil || dof["mag_ut"] == nil {
		t.Fatalf("imu_read_9dof failed: isErr=%v payload=%+v", isErr, dof)
	}
	att, isErr, _ := callToolJSON(t, srv, 3, "imu_attitude_snapshot", nil)
	if isErr || att["quaternion"] == nil || att["euler"] == nil {
		t.Fatalf("imu_attitude_snapshot failed: isErr=%v payload=%+v", isErr, att)
	}
	comp, isErr, _ := callToolJSON(t, srv, 4, "imu_compass_read", nil)
	if isErr || comp["cardinal"] == "" {
		t.Fatalf("imu_compass_read failed: isErr=%v payload=%+v", isErr, comp)
	}
	tare, isErr, _ := callToolJSON(t, srv, 5, "imu_tare_attitude", nil)
	if isErr || tare["tared"] != true {
		t.Fatalf("imu_tare_attitude failed: isErr=%v payload=%+v", isErr, tare)
	}
	// Test mount aliases + restore landscape
	for _, pair := range [][2]string{
		{"vertical", config.MountPortrait},
		{"printer_y", config.MountFlat},
		{"printer_x", config.MountLandscape},
	} {
		res, isErr, _ := callToolJSON(t, srv, 6, "imu_mount_set", map[string]any{"preset": pair[0]})
		if isErr || res["mount_preset"] != pair[1] {
			t.Fatalf("imu_mount_set(%s) failed: isErr=%v payload=%+v", pair[0], isErr, res)
		}
	}

	// 7-10: Vibration & Engineering
	vib, isErr, _ := callToolJSON(t, srv, 7, "imu_vib_snapshot", nil)
	if isErr || vib["iso_grade"] == "" {
		t.Fatalf("imu_vib_snapshot failed: isErr=%v payload=%+v", isErr, vib)
	}
	mlMap, _ := vib["ml"].(map[string]any)
	emb, _ := mlMap["embedding"].([]any)
	if len(emb) != imuml.VibEmbedDim {
		t.Fatalf("expected 16D embedding in imu_vib_snapshot, got %d", len(emb))
	}
	for _, axis := range []string{"", "mag", "x", "y", "z"} {
		shaper, isErr, _ := callToolJSON(t, srv, 8, "imu_shaper_analyze", map[string]any{"axis": axis})
		if isErr || shaper["recommended_shaper"] == "" {
			t.Fatalf("imu_shaper_analyze(%q) failed: isErr=%v payload=%+v", axis, isErr, shaper)
		}
	}
	learn, isErr, _ := callToolJSON(t, srv, 9, "imu_machines_manage", map[string]any{"action": "learn", "name": "k1c_gantry"})
	if isErr || learn["action"] != "learn" {
		t.Fatalf("imu_machines_manage learn failed: %+v", learn)
	}
	cmpRes, isErr, _ := callToolJSON(t, srv, 10, "imu_machines_compare", map[string]any{"name": "k1c_gantry"})
	if isErr || int(cmpRes["machine_count"].(float64)) != 1 {
		t.Fatalf("imu_machines_compare failed: %+v", cmpRes)
	}
	if res, isErr, _ := callToolJSON(t, srv, 10, "imu_machines_manage", map[string]any{"action": "status"}); isErr || int(res["machine_count"].(float64)) != 1 {
		t.Fatalf("imu_machines_manage status failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 10, "imu_machines_manage", map[string]any{"action": "delete", "name": "k1c_gantry", "confirm": true}); isErr || res["deleted"] != "k1c_gantry" {
		t.Fatalf("imu_machines_manage delete failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 10, "imu_machines_manage", map[string]any{"action": "clear", "confirm": true}); isErr || res["cleared"] != true {
		t.Fatalf("imu_machines_manage clear failed: %+v", res)
	}

	// 11-16: Magnetics, Security & EDC
	if res, isErr, _ := callToolJSON(t, srv, 11, "imu_mag_scan", nil); isErr || res["norm_ut"] == nil {
		t.Fatalf("imu_mag_scan failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 12, "imu_mag_tare", nil); isErr || res["tared"] != true {
		t.Fatalf("imu_mag_tare failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 13, "imu_tamper_arm", map[string]any{"armed": true, "sensitivity": "high"}); isErr || res["armed"] != true {
		t.Fatalf("imu_tamper_arm(high) failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 14, "imu_tamper_arm", map[string]any{"armed": false, "sensitivity": 1.25}); isErr || res["armed"] != false {
		t.Fatalf("imu_tamper_arm(numeric) failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 14, "imu_tamper_status", map[string]any{"limit": 10}); isErr || res["silent_mode"] != true {
		t.Fatalf("imu_tamper_status failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 15, "imu_gforce_status", map[string]any{"action": "status"}); isErr || res["total_g"] == nil {
		t.Fatalf("imu_gforce_status status failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 15, "imu_gforce_status", map[string]any{"action": "reset"}); isErr || res["action"] != "reset" {
		t.Fatalf("imu_gforce_status reset failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 16, "imu_knock_status", map[string]any{"action": "enroll"}); isErr || res["enrolling"] != true {
		t.Fatalf("imu_knock_status enroll failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 16, "imu_knock_status", map[string]any{"action": "status"}); isErr || res["action"] != "status" {
		t.Fatalf("imu_knock_status status failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 16, "imu_knock_status", map[string]any{"action": "clear"}); isErr || res["enrolled"] != false {
		t.Fatalf("imu_knock_status clear failed: %+v", res)
	}

	// 17-22: Calibration, Exports & Storage
	if res, isErr, _ := callToolJSON(t, srv, 17, "imu_calibration_status", nil); isErr || res["mag"] == nil {
		t.Fatalf("imu_calibration_status failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 18, "imu_calibration_gyro_bias", nil); isErr || int(res["sample_count"].(float64)) != 40 {
		t.Fatalf("imu_calibration_gyro_bias failed: %+v", res)
	}
	if res, isErr, _ := callToolJSON(t, srv, 19, "imu_calibration_reset", map[string]any{"confirm": true}); isErr || res["reset"] != true {
		t.Fatalf("imu_calibration_reset failed: %+v", res)
	}
	expRes, isErr, _ := callToolJSON(t, srv, 20, "imu_export_csv", map[string]any{"name": "test_run.csv"})
	if isErr || expRes["filename"] != "test_run.csv" {
		t.Fatalf("imu_export_csv failed: %+v", expRes)
	}
	// Also test auto-generated default filename when name omitted
	if autoExp, isErr, _ := callToolJSON(t, srv, 20, "imu_export_csv", map[string]any{}); isErr || !strings.HasSuffix(autoExp["filename"].(string), ".csv") {
		t.Fatalf("imu_export_csv default name failed: %+v", autoExp)
	}
	listRes, isErr, _ := callToolJSON(t, srv, 21, "imu_captures_list", nil)
	if isErr || int(listRes["capture_count"].(float64)) < 1 || int(listRes["export_count"].(float64)) < 2 {
		t.Fatalf("imu_captures_list failed: %+v", listRes)
	}
	if delCSV, isErr, _ := callToolJSON(t, srv, 22, "imu_captures_delete", map[string]any{"name": "test_run.csv", "confirm": true}); isErr || delCSV["kind"] != "csv" {
		t.Fatalf("imu_captures_delete csv failed: %+v", delCSV)
	}
	if delCap, isErr, _ := callToolJSON(t, srv, 22, "imu_captures_delete", map[string]any{"name": "baseline_cap.imujson", "confirm": true}); isErr || delCap["kind"] != "imujson" {
		t.Fatalf("imu_captures_delete imujson failed: %+v", delCap)
	}
}

func TestConcurrentToolCallsRaceFree(t *testing.T) {
	srv, eng, _ := newTestServer(t, imudrv.SceneCarGForce)
	ctx, cancel := context.WithCancel(context.Background())
	eng.Start(ctx)
	defer func() {
		cancel()
		eng.Stop()
	}()

	tools := []string{
		"imu_status", "imu_read_9dof", "imu_attitude_snapshot",
		"imu_compass_read", "imu_vib_snapshot", "imu_mag_scan",
		"imu_tamper_status", "imu_gforce_status", "imu_knock_status",
		"imu_calibration_status", "imu_captures_list",
		"imu_events_poll", "imu_blackbox_control", "imu_shaper_dual",
		"imu_pedometer_status", "imu_tap_inspect", "imu_bio_assess",
		"imu_gesture_assess", "imu_neural_suite",
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			tool := tools[idx%len(tools)]
			if _, isErr, rpcErr := callToolJSON(t, srv, idx+1, tool, nil); isErr || rpcErr != nil {
				t.Errorf("concurrent call %s failed: isErr=%v rpcErr=%+v", tool, isErr, rpcErr)
			}
		}(i)
	}
	wg.Wait()
}

func TestAdversarialProtocolAndEdgeCases(t *testing.T) {
	t.Run("nil_engine_and_protocol_errors", func(t *testing.T) {
		srv := NewServer(nil, "")
		reqs := strings.Join([]string{
			"",
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":"not-an-object"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"imu_nonexistent"}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"imu_status","arguments":{}}}`,
		}, "\n") + "\n"
		var out bytes.Buffer
		if err := srv.ServeStdio(context.Background(), strings.NewReader(reqs), &out); err != nil {
			t.Fatalf("ServeStdio: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 3 {
			t.Fatalf("expected 3 responses, got %d:\n%s", len(lines), out.String())
		}
		if !strings.Contains(lines[0], "-32602") {
			t.Fatalf("expected -32602 invalid params, got %s", lines[0])
		}
		if !strings.Contains(lines[1], "-32601") {
			t.Fatalf("expected -32601 unknown tool, got %s", lines[1])
		}
		if !strings.Contains(lines[2], "engine unavailable") {
			t.Fatalf("expected nil engine error, got %s", lines[2])
		}
	})

	t.Run("canceled_context_stops_stdio", func(t *testing.T) {
		srv, _, _ := newTestServer(t, imudrv.SceneQuietDesk)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var out bytes.Buffer
		if err := srv.ServeStdio(ctx, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out); err != nil {
			t.Fatalf("ServeStdio canceled ctx: %v", err)
		}
		if out.Len() != 0 {
			t.Fatalf("expected no output on pre-canceled ctx, got %s", out.String())
		}
	})

	t.Run("edge_arguments_and_storage_errors", func(t *testing.T) {
		srv, eng, _ := newTestServer(t, imudrv.SceneQuietDesk)
		// Also exercise NewServer default exportsDir constructor path.
		t.Setenv("HOME", t.TempDir())
		_ = NewServer(eng)

		// Malformed argument types across tools
		for _, tc := range []struct {
			tool string
			args any
		}{
			{"imu_mount_set", map[string]any{"preset": 123}},
			{"imu_shaper_analyze", map[string]any{"axis": 42}},
			{"imu_machines_compare", map[string]any{"name": 42}},
			{"imu_machines_manage", map[string]any{"action": 42}},
			{"imu_tamper_status", map[string]any{"limit": "bad"}},
			{"imu_tamper_arm", map[string]any{"armed": "yes"}},
			{"imu_tamper_arm", map[string]any{"armed": true, "sensitivity": true}},
			{"imu_gforce_status", map[string]any{"action": 123}},
			{"imu_knock_status", map[string]any{"action": 123}},
			{"imu_calibration_reset", map[string]any{"confirm": "yes"}},
			{"imu_export_csv", map[string]any{"name": 123}},
			{"imu_captures_delete", map[string]any{"name": 123, "confirm": true}},
			{"imu_events_poll", map[string]any{"since_id": "bad"}},
			{"imu_events_poll", map[string]any{"since_id": -1}},
			{"imu_blackbox_control", map[string]any{"action": 123}},
			{"imu_shaper_dual", map[string]any{"action": 123}},
			{"imu_pedometer_status", map[string]any{"action": 123}},
		} {
			if _, isErr, _ := callToolJSON(t, srv, 1, tc.tool, tc.args); !isErr {
				t.Fatalf("expected error for malformed args on %s", tc.tool)
			}
		}

		// Sensitivity presets low & medium, default/clamped tamper limit, default actions
		for _, preset := range []string{"low", "medium"} {
			if _, isErr, _ := callToolJSON(t, srv, 2, "imu_tamper_arm", map[string]any{"armed": true, "sensitivity": preset}); isErr {
				t.Fatalf("imu_tamper_arm(%s) failed", preset)
			}
		}
		if _, isErr, _ := callToolJSON(t, srv, 3, "imu_tamper_status", map[string]any{"limit": 999}); isErr {
			t.Fatal("imu_tamper_status(limit=999) failed")
		}
		if _, isErr, _ := callToolJSON(t, srv, 4, "imu_gforce_status", map[string]any{}); isErr {
			t.Fatal("imu_gforce_status default failed")
		}
		if _, isErr, _ := callToolJSON(t, srv, 5, "imu_knock_status", map[string]any{}); isErr {
			t.Fatal("imu_knock_status default failed")
		}
		if _, isErr, _ := callToolJSON(t, srv, 6, "imu_machines_manage", map[string]any{}); isErr {
			t.Fatal("imu_machines_manage default failed")
		}
		if _, isErr, _ := callToolJSON(t, srv, 7, "imu_machines_compare", map[string]any{}); isErr {
			t.Fatal("imu_machines_compare unfiltered failed")
		}
		if _, isErr, _ := callToolJSON(t, srv, 8, "imu_machines_manage", map[string]any{"action": "delete", "confirm": true}); !isErr {
			t.Fatal("expected error deleting machine with empty name")
		}
		if _, isErr, _ := callToolJSON(t, srv, 9, "imu_machines_manage", map[string]any{"action": "delete", "name": "ghost", "confirm": true}); !isErr {
			t.Fatal("expected error deleting nonexistent machine")
		}
		if _, isErr, _ := callToolJSON(t, srv, 10, "imu_captures_delete", map[string]any{"name": "missing.csv", "confirm": true}); !isErr {
			t.Fatal("expected error deleting nonexistent csv")
		}
		if _, isErr, _ := callToolJSON(t, srv, 11, "imu_captures_delete", map[string]any{"name": "missing.imujson", "confirm": true}); !isErr {
			t.Fatal("expected error deleting nonexistent imujson")
		}

		// Empty exportsDir edge case
		noExpSrv := NewServer(eng, "")
		if _, isErr, _ := callToolJSON(t, noExpSrv, 12, "imu_captures_list", nil); isErr {
			t.Fatal("imu_captures_list with empty exportsDir should succeed")
		}
		if _, isErr, _ := callToolJSON(t, noExpSrv, 13, "imu_captures_delete", map[string]any{"name": "x.csv", "confirm": true}); !isErr {
			t.Fatal("expected error deleting csv with empty exportsDir")
		}
	})
}

func TestV02ToolsEventsBlackBoxDualShaperPedometer(t *testing.T) {
	t.Run("events_poll_and_blackbox_control", func(t *testing.T) {
		srv, _, _ := newTestServer(t, imudrv.SceneQuietDesk)

		// Initially no events buffered.
		emptyPoll, isErr, _ := callToolJSON(t, srv, 1, "imu_events_poll", nil)
		if isErr || int(emptyPoll["count"].(float64)) != 0 || int(emptyPoll["latest_id"].(float64)) != 0 {
			t.Fatalf("expected empty initial event poll, got isErr=%v payload=%+v", isErr, emptyPoll)
		}

		// BlackBox status -> disarm -> arm -> two dump_now calls.
		stRes, isErr, _ := callToolJSON(t, srv, 2, "imu_blackbox_control", map[string]any{})
		bb, _ := stRes["blackbox"].(map[string]any)
		if isErr || stRes["action"] != "status" || bb["auto_enabled"] != true {
			t.Fatalf("imu_blackbox_control status failed: isErr=%v payload=%+v", isErr, stRes)
		}
		disRes, isErr, _ := callToolJSON(t, srv, 3, "imu_blackbox_control", map[string]any{"action": "disarm"})
		bb, _ = disRes["blackbox"].(map[string]any)
		if isErr || disRes["action"] != "disarm" || bb["auto_enabled"] != false {
			t.Fatalf("imu_blackbox_control disarm failed: isErr=%v payload=%+v", isErr, disRes)
		}
		armRes, isErr, _ := callToolJSON(t, srv, 4, "imu_blackbox_control", map[string]any{"action": "arm"})
		bb, _ = armRes["blackbox"].(map[string]any)
		if isErr || armRes["action"] != "arm" || bb["auto_enabled"] != true {
			t.Fatalf("imu_blackbox_control arm failed: isErr=%v payload=%+v", isErr, armRes)
		}

		dump1, isErr, _ := callToolJSON(t, srv, 5, "imu_blackbox_control", map[string]any{"action": "dump_now", "reason": "tamper_check"})
		cap1, _ := dump1["capture"].(map[string]any)
		bb, _ = dump1["blackbox"].(map[string]any)
		if isErr || !strings.HasPrefix(cap1["name"].(string), "bb_tamper_check_") || int(bb["auto_save_count"].(float64)) != 1 {
			t.Fatalf("imu_blackbox_control dump_now #1 failed: isErr=%v payload=%+v", isErr, dump1)
		}
		dump2, isErr, _ := callToolJSON(t, srv, 6, "imu_blackbox_control", map[string]any{"action": "dump_now"})
		cap2, _ := dump2["capture"].(map[string]any)
		bb, _ = dump2["blackbox"].(map[string]any)
		if isErr || !strings.HasPrefix(cap2["name"].(string), "bb_manual_") || int(bb["auto_save_count"].(float64)) != 2 {
			t.Fatalf("imu_blackbox_control dump_now #2 failed: isErr=%v payload=%+v", isErr, dump2)
		}

		// Cursor pagination across the 2 BLACKBOX_SAVED events.
		page1, isErr, _ := callToolJSON(t, srv, 7, "imu_events_poll", map[string]any{"since_id": 0, "limit": 1})
		if isErr || int(page1["count"].(float64)) != 1 || int(page1["latest_id"].(float64)) < 2 {
			t.Fatalf("imu_events_poll page1 failed: isErr=%v payload=%+v", isErr, page1)
		}
		evs1, _ := page1["events"].([]any)
		firstEv, _ := evs1[0].(map[string]any)
		firstID := uint64(firstEv["id"].(float64))
		if firstEv["kind"] != imuengine.EventBlackBoxSaved {
			t.Fatalf("expected BLACKBOX_SAVED event, got %+v", firstEv)
		}

		page2, isErr, _ := callToolJSON(t, srv, 8, "imu_events_poll", map[string]any{"since_id": firstID, "limit": 500})
		if isErr || int(page2["count"].(float64)) < 1 {
			t.Fatalf("imu_events_poll page2 failed: isErr=%v payload=%+v", isErr, page2)
		}
		latestID := uint64(page2["latest_id"].(float64))
		page3, isErr, _ := callToolJSON(t, srv, 9, "imu_events_poll", map[string]any{"since_id": latestID})
		if isErr || int(page3["count"].(float64)) != 0 {
			t.Fatalf("expected 0 events past latest_id, got %+v", page3)
		}
	})

	t.Run("shaper_dual_workflow_and_moonraker_gate", func(t *testing.T) {
		srv, eng, _ := newTestServer(t, imudrv.ScenePrinterResonance)

		// Default status has neither axis recorded.
		st, isErr, _ := callToolJSON(t, srv, 1, "imu_shaper_dual", map[string]any{})
		bundle, _ := st["bundle"].(map[string]any)
		if isErr || bundle["has_x"] != false || bundle["has_y"] != false {
			t.Fatalf("initial imu_shaper_dual status failed: %+v", st)
		}

		// Record X and Y axes.
		rx, isErr, _ := callToolJSON(t, srv, 2, "imu_shaper_dual", map[string]any{"action": "record_x"})
		bx, _ := rx["bundle"].(map[string]any)
		if isErr || bx["has_x"] != true {
			t.Fatalf("imu_shaper_dual record_x failed: %+v", rx)
		}
		ry, isErr, _ := callToolJSON(t, srv, 3, "imu_shaper_dual", map[string]any{"action": "record_y"})
		by, _ := ry["bundle"].(map[string]any)
		if isErr || by["has_x"] != true || by["has_y"] != true || !strings.Contains(by["config_snippet"].(string), "[input_shaper]") {
			t.Fatalf("imu_shaper_dual record_y failed: %+v", ry)
		}

		// Export named and default .cfg files.
		expNamed, isErr, _ := callToolJSON(t, srv, 4, "imu_shaper_dual", map[string]any{"action": "export_cfg", "name": "k1c_shaper.cfg"})
		if isErr || expNamed["filename"] != "k1c_shaper.cfg" {
			t.Fatalf("imu_shaper_dual export_cfg named failed: %+v", expNamed)
		}
		if _, err := os.Stat(expNamed["path"].(string)); err != nil {
			t.Fatalf("exported cfg missing on disk: %v", err)
		}
		expDef, isErr, _ := callToolJSON(t, srv, 5, "imu_shaper_dual", map[string]any{"action": "export_cfg"})
		if isErr || !strings.HasSuffix(expDef["filename"].(string), ".cfg") {
			t.Fatalf("imu_shaper_dual export_cfg default failed: %+v", expDef)
		}

		// Moonraker probe MUST refuse without confirm_net=true.
		refused, isErr, _ := callToolJSON(t, srv, 6, "imu_shaper_dual", map[string]any{"action": "moonraker_status"})
		if !isErr || !strings.Contains(refused["error"].(string), "confirm_net=true") {
			t.Fatalf("expected confirm_net=true refusal, got isErr=%v payload=%+v", isErr, refused)
		}

		// Moonraker probe WITH confirm_net=true succeeds using default preset in sim mode.
		simProbe, isErr, _ := callToolJSON(t, srv, 7, "imu_shaper_dual", map[string]any{"action": "moonraker_status", "confirm_net": true})
		mr, _ := simProbe["moonraker"].(map[string]any)
		if isErr || mr["online"] != true || mr["url"] != config.DefaultMoonrakerPreset {
			t.Fatalf("imu_shaper_dual moonraker_status default preset failed: isErr=%v payload=%+v", isErr, simProbe)
		}

		// Moonraker probe WITH confirm_net=true against loopback httptest server verifies strictly GET /printer/info.
		var gotMethod, gotPath string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"hostname":"k1c-bench","state":"ready","software_version":"v0.12.0"}}`))
		}))
		defer ts.Close()

		cfg := eng.Settings()
		cfg.MoonrakerURL = ts.URL
		eng.UpdateSettings(cfg)

		liveProbe, isErr, _ := callToolJSON(t, srv, 8, "imu_shaper_dual", map[string]any{"action": "moonraker_status", "confirm_net": true})
		mr, _ = liveProbe["moonraker"].(map[string]any)
		if isErr || mr["online"] != true || mr["hostname"] != "k1c-bench" || gotMethod != http.MethodGet || gotPath != "/printer/info" {
			t.Fatalf("loopback moonraker_status failed: method=%s path=%s payload=%+v", gotMethod, gotPath, liveProbe)
		}

		// Clear recorded X/Y sweeps.
		clr, isErr, _ := callToolJSON(t, srv, 9, "imu_shaper_dual", map[string]any{"action": "clear"})
		bc, _ := clr["bundle"].(map[string]any)
		if isErr || clr["cleared"] != true || bc["has_x"] != false || bc["has_y"] != false {
			t.Fatalf("imu_shaper_dual clear failed: %+v", clr)
		}
	})

	t.Run("pedometer_status_and_reset", func(t *testing.T) {
		srv, _, _ := newTestServer(t, imudrv.SceneCarGForce)

		st, isErr, _ := callToolJSON(t, srv, 1, "imu_pedometer_status", map[string]any{})
		if isErr || st["action"] != "status" || st["steps"] == nil || st["cadence_spm"] == nil || st["symmetry_pct"] == nil {
			t.Fatalf("imu_pedometer_status status failed: isErr=%v payload=%+v", isErr, st)
		}
		rst, isErr, _ := callToolJSON(t, srv, 2, "imu_pedometer_status", map[string]any{"action": "reset"})
		if isErr || rst["action"] != "reset" || int(rst["steps"].(float64)) != 0 || rst["cadence_spm"].(float64) != 0 {
			t.Fatalf("imu_pedometer_status reset failed: isErr=%v payload=%+v", isErr, rst)
		}
	})
}
