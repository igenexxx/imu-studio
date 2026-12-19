package imustore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"imu-studio/internal/imudsp"
)

func TestCaptureStoreCRUDAndPathSandbox(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "captures")
	store := NewCaptureStore(dir)
	if store.Dir() != dir {
		t.Fatalf("Dir() = %q, want %q", store.Dir(), dir)
	}

	// Empty missing directory returns nil slice and nil error.
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatalf("empty List = (%v, %v)", list, err)
	}

	// Path traversal attacks MUST be rejected with ErrInvalidName.
	badNames := []string{"", "   ", "../evil", "a/b", `a\b`, "bad\x00name", ".."}
	for _, bad := range badNames {
		if _, err := store.Save(CaptureRecord{Name: bad}); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Save(%q) err = %v, want ErrInvalidName", bad, err)
		}
		if _, err := store.Load(bad); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Load(%q) err = %v, want ErrInvalidName", bad, err)
		}
		if err := store.Delete(bad); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Delete(%q) err = %v, want ErrInvalidName", bad, err)
		}
	}

	rec1, err := store.Save(CaptureRecord{
		Name:       "fan_run_1",
		CreatedAt:  "2026-11-25T10:00:00Z",
		Scene:      "Fan Imbalance",
		PeakFreqHz: 25.0,
		RMSVelMMs:  3.8,
		ISOGrade:   "C",
		VibClass:   "Imbalance_1X",
		MagNormUT:  48.2,
		Samples: []SamplePoint{
			{TimeS: 0.0, AccelG: [3]float32{0, 0, 1}, GyroRadS: [3]float32{0.01, 0, 0}, MagUT: [3]float32{22, 0, -42}},
		},
	})
	if err != nil {
		t.Fatalf("Save rec1 error: %v", err)
	}
	if rec1.Name != "fan_run_1.imujson" {
		t.Fatalf("saved Name = %q, want fan_run_1.imujson", rec1.Name)
	}
	info, err := os.Stat(filepath.Join(dir, rec1.Name))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("capture file perm = %o, err=%v, want 0600", info.Mode().Perm(), err)
	}

	if _, err := store.Save(CaptureRecord{Name: "fan_run_2", CreatedAt: "2026-11-25T11:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load("fan_run_1")
	if err != nil || loaded.ISOGrade != "C" || len(loaded.Samples) != 1 {
		t.Fatalf("Load rec1 = %+v, err=%v", loaded, err)
	}

	list, err := store.List()
	if err != nil || len(list) != 2 || list[0].Name != "fan_run_2.imujson" {
		t.Fatalf("List newest-first mismatch: %+v, err=%v", list, err)
	}
	if err := store.Delete("fan_run_1"); err != nil {
		t.Fatalf("Delete error: %v", err)
	}
	if _, err := store.Load("fan_run_1"); err == nil {
		t.Fatal("expected error loading deleted capture")
	}
}

func TestExportCSVFormatAndSandbox(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "exports")
	samples := []SamplePoint{
		{TimeS: 0.00, AccelG: [3]float32{0.01, -0.02, 1.0}, GyroRadS: [3]float32{0.1, 0.2, 0.3}, MagUT: [3]float32{22, 1, -42}},
		{TimeS: 0.01, AccelG: [3]float32{0.02, -0.01, 0.99}, GyroRadS: [3]float32{0.1, 0.2, 0.3}, MagUT: [3]float32{22, 1, -42}},
	}
	if _, _, err := ExportCSV(dir, "../escape", samples); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("ExportCSV traversal err = %v, want ErrInvalidName", err)
	}
	path, rows, err := ExportCSV(dir, "klipper_shaper_x", samples)
	if err != nil {
		t.Fatalf("ExportCSV error: %v", err)
	}
	if rows != 2 || !strings.HasSuffix(path, "klipper_shaper_x.csv") {
		t.Fatalf("ExportCSV = (%q, %d)", path, rows)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("CSV file perm = %o, err=%v, want 0600", info.Mode().Perm(), err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	wantHeader := "time_s,ax_g,ay_g,az_g,gx_rads,gy_rads,gz_rads,mx_ut,my_ut,mz_ut"
	if len(lines) != 3 || lines[0] != wantHeader {
		t.Fatalf("CSV content mismatch:\n%s", string(raw))
	}
}

func TestJSONLLogStoreBoundedAndTamperEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tamper_log.jsonl")
	logStore := NewTamperLogStore(path, 3)

	for i := range 5 {
		if err := logStore.Append(TamperEvent{
			Timestamp:  "2026-11-25T12:00:00Z",
			Kind:       "PICKUP",
			Confidence: 0.91,
			PeakG:      float32(i + 1),
			STALTA:     5.2,
			Detail:     "test event",
		}); err != nil {
			t.Fatalf("Append %d error: %v", i, err)
		}
	}
	all := logStore.List(0)
	if len(all) != 3 || all[0].PeakG != 5 || all[2].PeakG != 3 {
		t.Fatalf("bounded List(0) = %+v, want newest 3 (5,4,3)", all)
	}
	if top := logStore.List(1); len(top) != 1 || top[0].PeakG != 5 {
		t.Fatalf("List(1) = %+v", top)
	}
	if err := logStore.Clear(); err != nil {
		t.Fatalf("Clear error: %v", err)
	}
	if len(logStore.List(0)) != 0 {
		t.Fatal("expected empty log after Clear")
	}
}

func TestCalibrationFileAndMachineStore(t *testing.T) {
	dir := t.TempDir()
	calPath := filepath.Join(dir, "calibration.json")

	// Missing calibration returns identity defaults.
	def, err := LoadCalibration(calPath)
	if err != nil || def.Mag.Calibrated || def.Mag.SoftIron != [3]float32{1, 1, 1} {
		t.Fatalf("LoadCalibration missing = %+v, err=%v", def, err)
	}

	cal := CalibrationFile{
		Mag: imudsp.MagCalibration{
			HardIron:    [3]float32{10, -5, 3},
			SoftIron:    [3]float32{1.05, 0.95, 1.0},
			EarthNormUT: 48.5,
			BaseDipDeg:  61.2,
			Calibrated:  true,
			QualityPct:  95,
		},
		GyroBias:  [3]float32{0.001, -0.002, 0.0005},
		TareRoll:  1.2,
		TarePitch: -0.8,
	}
	if err := SaveCalibration(calPath, cal); err != nil {
		t.Fatalf("SaveCalibration error: %v", err)
	}
	loadedCal, err := LoadCalibration(calPath)
	if err != nil || !loadedCal.Mag.Calibrated || loadedCal.TareRoll != 1.2 || loadedCal.UpdatedAt == "" {
		t.Fatalf("LoadCalibration round-trip = %+v, err=%v", loadedCal, err)
	}

	// Corrupt calibration file returns error.
	badCal := filepath.Join(dir, "bad_cal.json")
	_ = os.WriteFile(badCal, []byte("{bad"), 0o600)
	if _, err := LoadCalibration(badCal); err == nil {
		t.Fatal("expected error decoding corrupt calibration")
	}

	// MachineStore Upsert, Delete, SecretKnock, Snapshot, Clear, and concurrency.
	mPath := filepath.Join(dir, "known_machines.json")
	ms := NewMachineStore(mPath)
	if err := ms.Upsert(MachineProfile{Name: "   "}); err == nil {
		t.Fatal("expected error for empty machine name")
	}
	if err := ms.Upsert(MachineProfile{Name: "Printer K1C", RMSVelMMs: 1.4, PeakFreqHz: 38.0, VibClass: "Normal"}); err != nil {
		t.Fatal(err)
	}
	// Case-insensitive update.
	if err := ms.Upsert(MachineProfile{Name: "printer k1c", RMSVelMMs: 2.1, PeakFreqHz: 38.2, VibClass: "Resonance"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.SetSecretKnock([]float32{1.0, 2.0, 1.0}); err != nil {
		t.Fatal(err)
	}

	// Reload from disk to verify persistence & 0600 permissions.
	info, err := os.Stat(mPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("machines file perm = %o, err=%v, want 0600", info.Mode().Perm(), err)
	}
	ms2 := NewMachineStore(mPath)
	snap := ms2.Snapshot()
	if len(snap.Machines) != 1 || snap.Machines[0].RMSVelMMs != 2.1 || len(ms2.SecretKnock()) != 3 {
		t.Fatalf("reloaded MachineStore mismatch: %+v", snap)
	}

	// Concurrent reads/writes under -race.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_ = ms2.Snapshot()
			_ = ms2.SecretKnock()
			if id%2 == 0 {
				_ = ms2.Upsert(MachineProfile{Name: "HVAC Fan", RMSVelMMs: float32(id)})
			}
		}(i)
	}
	wg.Wait()

	if err := ms2.Delete("hvac fan"); err != nil {
		t.Fatalf("Delete existing machine error: %v", err)
	}
	if err := ms2.Delete("missing"); err == nil {
		t.Fatal("expected error deleting missing machine")
	}
	if err := ms2.Clear(); err != nil {
		t.Fatalf("Clear error: %v", err)
	}
	if len(ms2.Snapshot().Machines) != 0 || len(ms2.SecretKnock()) != 0 {
		t.Fatal("expected empty store after Clear")
	}
}

func TestStoreEdgeCasesAndInMemoryMode(t *testing.T) {
	dir := t.TempDir()

	// CaptureStore skips subdirectories, non-.imujson files, and corrupt JSON in List.
	cs := NewCaptureStore(dir)
	_ = os.MkdirAll(filepath.Join(dir, "subdir"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("ignore"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "corrupt.imujson"), []byte("{bad"), 0o600)
	if list, err := cs.List(); err != nil || len(list) != 0 {
		t.Fatalf("List with junk files = (%v, %v)", list, err)
	}
	if _, err := cs.Load("corrupt"); err == nil {
		t.Fatal("expected decode error loading corrupt capture")
	}
	// Long filename > 64 chars gets safely truncated; special chars sanitized.
	longName := strings.Repeat("a", 80) + " !@#"
	saved, err := cs.Save(CaptureRecord{Name: longName})
	if err != nil || len(saved.Name) > 64+len(captureExt) {
		t.Fatalf("long filename save = (%+v, %v)", saved, err)
	}

	// In-memory (empty path) stores must be safe no-ops on disk ops.
	if cal, err := LoadCalibration(""); err != nil || cal.Mag.Calibrated {
		t.Fatalf("LoadCalibration empty path = (%+v, %v)", cal, err)
	}
	if err := SaveCalibration("", DefaultCalibrationFile()); err != nil {
		t.Fatalf("SaveCalibration empty path err = %v", err)
	}
	emptyCal := filepath.Join(dir, "empty_cal.json")
	_ = os.WriteFile(emptyCal, []byte("   \n"), 0o600)
	if _, err := LoadCalibration(emptyCal); err != nil {
		t.Fatalf("LoadCalibration whitespace file err = %v", err)
	}

	memLog := NewTamperLogStore("", 0)
	if err := memLog.Append(TamperEvent{Kind: "TEST"}); err != nil {
		t.Fatalf("in-memory log Append err = %v", err)
	}
	if err := memLog.Clear(); err != nil {
		t.Fatalf("in-memory log Clear err = %v", err)
	}
	// JSONL with blank and corrupt lines skips invalid lines cleanly.
	logPath := filepath.Join(dir, "mixed.jsonl")
	_ = os.WriteFile(logPath, []byte("\n{corrupt}\n{\"kind\":\"JOLT\",\"confidence\":0.8}\n"), 0o600)
	mixedLog := NewTamperLogStore(logPath, 10)
	if items := mixedLog.List(0); len(items) != 1 || items[0].Kind != "JOLT" {
		t.Fatalf("mixed JSONL List = %+v", items)
	}

	// MachineStore in-memory + empty/corrupt file handling + empty delete error.
	memMS := NewMachineStore("")
	if err := memMS.Upsert(MachineProfile{Name: "Pump"}); err != nil {
		t.Fatal(err)
	}
	if err := memMS.Delete(""); err == nil {
		t.Fatal("expected error deleting empty name")
	}
	if err := memMS.Clear(); err != nil {
		t.Fatal(err)
	}
	badM := filepath.Join(dir, "bad_machines.json")
	_ = os.WriteFile(badM, []byte("{corrupt"), 0o600)
	if err := NewMachineStore(badM).Load(); err == nil {
		t.Fatal("expected error decoding corrupt machines file")
	}
	emptyM := filepath.Join(dir, "empty_machines.json")
	_ = os.WriteFile(emptyM, []byte("  "), 0o600)
	if err := NewMachineStore(emptyM).Load(); err != nil {
		t.Fatalf("empty machines file load err = %v", err)
	}
}

func FuzzSanitizeFilename(f *testing.F) {
	for _, s := range []string{"fan_run", "../etc/passwd", "a/b", `a\b`, "ok-1.2", "", "   "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		out, err := sanitizeFilename(name)
		if err == nil {
			if strings.Contains(out, "..") || strings.ContainsAny(out, `/\`) || out == "" {
				t.Fatalf("unsafe sanitized filename %q from %q", out, name)
			}
		}
	})
}

func TestShaperConfigMarkdownExportAndBlackBoxPruning(t *testing.T) {
	dir := t.TempDir()
	exportsDir := filepath.Join(dir, "exports")

	bundle := DualShaperBundle{
		PrinterName: "Creality K1C",
		CreatedAt:   "2026-11-25T12:00:00Z",
		AxisX:       ShaperAxisResult{Axis: "X", ShaperType: "MZV", ShaperFreqHz: 38.4, QFactor: 6.2, DampingRatio: 0.081, MaxAccelMMs2: 4300},
		AxisY:       ShaperAxisResult{Axis: "Y", ShaperType: "EI", ShaperFreqHz: 34.2, QFactor: 9.1, DampingRatio: 0.055, MaxAccelMMs2: 2200},
	}
	snippet := FormatKlipperSnippet(bundle)
	for _, want := range []string{"[input_shaper]", "shaper_type_x: mzv", "shaper_freq_x: 38.4", "shaper_type_y: ei", "shaper_freq_y: 34.2", "[printer]", "max_accel: 2200"} {
		if !strings.Contains(snippet, want) {
			t.Errorf("FormatKlipperSnippet missing %q:\n%s", want, snippet)
		}
	}
	// Empty bundle uses safe defaults.
	defSnippet := FormatKlipperSnippet(DualShaperBundle{})
	if !strings.Contains(defSnippet, "max_accel: 3000") || !strings.Contains(defSnippet, "shaper_type_x: mzv") {
		t.Errorf("default FormatKlipperSnippet unexpected:\n%s", defSnippet)
	}

	// Path traversal and empty dir checks for Klipper & Markdown export.
	if _, err := ExportKlipperConfig("", "k1c", bundle); err == nil {
		t.Error("expected error for empty exportsDir in ExportKlipperConfig")
	}
	if _, err := ExportKlipperConfig(exportsDir, "../evil", bundle); !errors.Is(err, ErrInvalidName) {
		t.Errorf("ExportKlipperConfig traversal err = %v, want ErrInvalidName", err)
	}
	cfgPath, err := ExportKlipperConfig(exportsDir, "k1c_shaper", bundle)
	if err != nil || !strings.HasSuffix(cfgPath, "k1c_shaper.cfg") {
		t.Fatalf("ExportKlipperConfig = (%q, %v)", cfgPath, err)
	}
	if info, err := os.Stat(cfgPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cfg perm = %o err=%v, want 0600", info.Mode().Perm(), err)
	}

	rec := CaptureRecord{
		Name: "printer_test.imujson", CreatedAt: "2026-11-25T12:00:00Z", Scene: "Printer Resonance",
		Summary: "Elevated Vibration", PeakFreqHz: 38.4, RMSVelMMs: 3.6, ISOGrade: "C", VibClass: "3DPrinter_Resonance",
		MagNormUT: 40.1, Notes: "CoreXY X sweep",
		Samples: []SamplePoint{{TimeS: 0.01}},
	}
	if _, err := ExportDiagnosticMarkdown("", "rep", rec, "advice"); err == nil {
		t.Error("expected error for empty exportsDir in ExportDiagnosticMarkdown")
	}
	if _, err := ExportDiagnosticMarkdown(exportsDir, "../evil", rec, "advice"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("ExportDiagnosticMarkdown traversal err = %v, want ErrInvalidName", err)
	}
	mdPath, err := ExportDiagnosticMarkdown(exportsDir, "k1c_report", rec, "Apply MZV @ 38.4 Hz")
	if err != nil || !strings.HasSuffix(mdPath, "k1c_report.md") {
		t.Fatalf("ExportDiagnosticMarkdown = (%q, %v)", mdPath, err)
	}
	if info, err := os.Stat(mdPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("md perm = %o err=%v, want 0600", info.Mode().Perm(), err)
	}
	mdRaw, err := os.ReadFile(mdPath)
	if err != nil || !strings.Contains(string(mdRaw), "Apply MZV @ 38.4 Hz") || !strings.Contains(string(mdRaw), "38.40 Hz") {
		t.Fatalf("unexpected Markdown content:\n%s", string(mdRaw))
	}

	// PruneAutoBlackBox retains newest 20 bb_*.imujson and never deletes manual captures.
	capDir := filepath.Join(dir, "captures")
	if err := os.MkdirAll(capDir, 0o700); err != nil {
		t.Fatal(err)
	}
	baseTime := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	for i := range 25 {
		p := filepath.Join(capDir, fmt.Sprintf("bb_shock_20261125_%06d.imujson", i))
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := baseTime.Add(time.Duration(i) * time.Second)
		_ = os.Chtimes(p, ts, ts)
	}
	manualPath := filepath.Join(capDir, "manual_important.imujson")
	if err := os.WriteFile(manualPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(manualPath, baseTime.Add(-time.Hour), baseTime.Add(-time.Hour))

	if removed := PruneAutoBlackBox("", 20); removed != 0 {
		t.Errorf("empty dir prune removed %d, want 0", removed)
	}
	if removed := PruneAutoBlackBox(capDir, -1); removed != 0 {
		t.Errorf("negative maxKeep removed %d, want 0", removed)
	}
	if removed := PruneAutoBlackBox(capDir, 20); removed != 5 {
		t.Fatalf("PruneAutoBlackBox removed %d, want 5", removed)
	}
	if _, err := os.Stat(manualPath); err != nil {
		t.Fatalf("manual capture was unexpectedly removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(capDir, "bb_shock_20261125_000000.imujson")); !errors.Is(err, os.ErrNotExist) {
		t.Error("oldest bb_ capture should have been pruned")
	}
	if _, err := os.Stat(filepath.Join(capDir, "bb_shock_20261125_000024.imujson")); err != nil {
		t.Errorf("newest bb_ capture missing: %v", err)
	}
}

func TestEDCProfilesSurfaceAndGestureCRUDAndCompat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "known_machines.json")

	// Backwards compatibility: v0.2 JSON without surfaces/gestures loads cleanly.
	legacyJSON := `{"machines":[{"name":"K1C","embedding":[1,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]}],"secret_knock":[1,2]}`
	if err := os.WriteFile(path, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	ms := NewMachineStore(path)
	if len(ms.Snapshot().Machines) != 1 || len(ms.Surfaces()) != 0 || len(ms.Gestures()) != 0 {
		t.Fatalf("legacy load mismatch: %+v", ms.Snapshot())
	}

	// SurfaceProfile validation, upsert, case-insensitive replace, reload, delete, clear.
	if err := ms.UpsertSurface(SurfaceProfile{Name: "   "}); err == nil {
		t.Fatal("expected error for blank surface name")
	}
	if err := ms.DeleteSurface(""); err == nil {
		t.Fatal("expected error for blank surface delete")
	}
	if err := ms.DeleteSurface("missing"); err == nil {
		t.Fatal("expected error deleting nonexistent surface")
	}
	var emb [16]float32
	emb[0], emb[1] = 0.8, 0.6
	if err := ms.UpsertSurface(SurfaceProfile{Name: "LivingRoom Wall", Material: "Drywall", Hollowness: 0.88, DecayMs: 240, Embedding: emb}); err != nil {
		t.Fatal(err)
	}
	if err := ms.UpsertSurface(SurfaceProfile{Name: "livingroom wall", Material: "Hollow_Drywall", Hollowness: 0.92, DecayMs: 255, Embedding: emb}); err != nil {
		t.Fatal(err)
	}
	if err := ms.UpsertSurface(SurfaceProfile{Name: "Oak Stud", Material: "Stud_Wood", Hollowness: 0.12, DecayMs: 45}); err != nil {
		t.Fatal(err)
	}

	// CustomGesture validation, upsert, case-insensitive replace, reload, delete, clear.
	if err := ms.UpsertGesture(CustomGesture{Name: ""}); err == nil {
		t.Fatal("expected error for blank gesture name")
	}
	if err := ms.DeleteGesture(" "); err == nil {
		t.Fatal("expected error for blank gesture delete")
	}
	if err := ms.DeleteGesture("missing"); err == nil {
		t.Fatal("expected error deleting nonexistent gesture")
	}
	if err := ms.UpsertGesture(CustomGesture{Name: "Lamp Toggle", ActionHint: "toggle_light", Embedding: emb}); err != nil {
		t.Fatal(err)
	}
	if err := ms.UpsertGesture(CustomGesture{Name: "lamp toggle", ActionHint: "bridge_rule_1", Embedding: emb}); err != nil {
		t.Fatal(err)
	}
	if err := ms.UpsertGesture(CustomGesture{Name: "Mute Audio", ActionHint: "mute"}); err != nil {
		t.Fatal(err)
	}

	// Reload from disk and verify persistence + 0600 permissions + defensive copy isolation.
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("known_machines.json perm = %o, err=%v, want 0600", info.Mode().Perm(), err)
	}
	ms2 := NewMachineStore(path)
	surfs := ms2.Surfaces()
	gests := ms2.Gestures()
	if len(surfs) != 2 || surfs[0].Material != "Hollow_Drywall" || surfs[0].LearnedAt == "" {
		t.Fatalf("reloaded Surfaces = %+v", surfs)
	}
	if len(gests) != 2 || gests[0].ActionHint != "bridge_rule_1" || gests[0].LearnedAt == "" {
		t.Fatalf("reloaded Gestures = %+v", gests)
	}
	surfs[0].Name = "mutated"
	gests[0].Name = "mutated"
	if ms2.Surfaces()[0].Name == "mutated" || ms2.Gestures()[0].Name == "mutated" {
		t.Fatal("Surfaces/Gestures did not return defensive copies")
	}

	// Delete single items and ClearSurfaces/ClearGestures preserve Machines + SecretKnock!
	if err := ms2.DeleteSurface("OAK STUD"); err != nil || len(ms2.Surfaces()) != 1 {
		t.Fatalf("DeleteSurface err=%v remaining=%d", err, len(ms2.Surfaces()))
	}
	if err := ms2.DeleteGesture("MUTE AUDIO"); err != nil || len(ms2.Gestures()) != 1 {
		t.Fatalf("DeleteGesture err=%v remaining=%d", err, len(ms2.Gestures()))
	}
	if err := ms2.ClearSurfaces(); err != nil || len(ms2.Surfaces()) != 0 || len(ms2.Gestures()) != 1 {
		t.Fatalf("ClearSurfaces failed: err=%v surfs=%d gests=%d", err, len(ms2.Surfaces()), len(ms2.Gestures()))
	}
	if err := ms2.ClearGestures(); err != nil || len(ms2.Gestures()) != 0 {
		t.Fatalf("ClearGestures failed: err=%v gests=%d", err, len(ms2.Gestures()))
	}
	snap := ms2.Snapshot()
	if len(snap.Machines) != 1 || len(snap.SecretKnock) != 2 {
		t.Fatalf("ClearSurfaces/ClearGestures corrupted Machines/SecretKnock: %+v", snap)
	}

	// Concurrent reads/writes under -race.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_ = ms2.Surfaces()
			_ = ms2.Gestures()
			_ = ms2.UpsertSurface(SurfaceProfile{Name: fmt.Sprintf("Wall_%d", id%2)})
			_ = ms2.UpsertGesture(CustomGesture{Name: fmt.Sprintf("Gest_%d", id%2)})
		}(i)
	}
	wg.Wait()
}
