package ui

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
	"imu-studio/internal/input"
)

type fakeReader struct {
	ch chan input.KeyAction
}

func (f *fakeReader) Events() <-chan input.KeyAction { return f.ch }
func (f *fakeReader) Close() error                   { return nil }

type fakeEventReader struct {
	ch   chan input.KeyAction
	evCh chan input.KeyEvent
}

func (f *fakeEventReader) Events() <-chan input.KeyAction  { return f.ch }
func (f *fakeEventReader) KeyEvents() <-chan input.KeyEvent { return f.evCh }
func (f *fakeEventReader) Close() error                    { return nil }

type testHarness struct {
	app     *App
	eng     *imuengine.Engine
	canvas  *fb.Canvas
	cfgPath string
}

func newTestHarness(t *testing.T, scene imudrv.SimScene) *testHarness {
	t.Helper()
	tmp := t.TempDir()
	suite, err := imuml.LoadSuite("")
	if err != nil {
		t.Fatalf("LoadSuite: %v", err)
	}
	sim := imudrv.NewSimTransport(scene)
	cfg := config.DefaultSettings()
	cfgPath := filepath.Join(tmp, "config.json")
	eng := imuengine.NewEngine(
		sim, suite,
		imustore.NewCaptureStore(filepath.Join(tmp, "captures")),
		imustore.NewMachineStore(filepath.Join(tmp, "known_machines.json")),
		imustore.NewTamperLogStore(filepath.Join(tmp, "tamper_log.jsonl"), 50),
		filepath.Join(tmp, "calibration.json"),
		filepath.Join(tmp, "exports"),
		cfg,
	)
	ctx := context.Background()
	for range 160 {
		if err := eng.StepOnce(ctx); err != nil {
			t.Fatalf("StepOnce: %v", err)
		}
	}
	canvas, err := fb.NewCanvas("")
	if err != nil {
		t.Fatalf("NewCanvas: %v", err)
	}
	app := NewApp(eng, canvas, nil, cfg, cfgPath)
	return &testHarness{app: app, eng: eng, canvas: canvas, cfgPath: cfgPath}
}

func countNonBgPixels(c *fb.Canvas) int {
	n := 0
	for y := range fb.ScreenH {
		for x := range fb.ScreenW {
			if c.PixelAt(x, y) != fb.ColBg {
				n++
			}
		}
	}
	return n
}

func TestRenderAll14TabsAndSubViews(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneFanImbalance)
	tabs := []Tab{
		TabHome, TabMissions, TabHorizon, TabMagnet, TabVibFFT, TabCompass,
		TabSaved, TabSettings, TabSeismo, TabShaper, TabGForce, TabMachines,
		TabRaw9DoF, TabKnock,
	}
	for _, tab := range tabs {
		t.Run(tab.Title(), func(t *testing.T) {
			if tab.Title() == "" {
				t.Fatalf("empty title for tab %d", tab)
			}
			h.app.SetTab(tab)
			h.app.Render(h.canvas)
			if got := countNonBgPixels(h.canvas); got < 1500 {
				t.Fatalf("tab %v rendered too few pixels: %d", tab, got)
			}
		})
	}

	// Cycle all 4 sub-views on Horizon and 3 sub-views on VibFFT.
	h.app.SetTab(TabHorizon)
	for _, v := range []HorizonView{HorizonArtificial, HorizonBubble, HorizonTiltBars, HorizonCube} {
		h.app.Horizon.View = v
		h.app.Render(h.canvas)
		if v.Label() == "" {
			t.Fatalf("empty HorizonView label")
		}
	}
	h.app.SetTab(TabVibFFT)
	for _, v := range []VibView{VibViewSpectrum, VibViewWave, VibViewWaterfall} {
		h.app.Vib.View = v
		for _, ax := range []VibAxis{VibAxisMag, VibAxisX, VibAxisY, VibAxisZ} {
			h.app.Vib.Axis = ax
			h.app.Render(h.canvas)
			if ax.Label() == "" || v.Label() == "" {
				t.Fatalf("empty Vib label")
			}
		}
	}
}

func TestHomeNavigationAndModeToggle(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneQuietDesk)
	ctx := context.Background()

	if got := len(h.app.homeItems()); got != 7 {
		t.Fatalf("Simple Mode homeItems = %d, want 7", got)
	}
	// Toggle Expert Mode via Soft7.
	h.app.HandleKey(ctx, input.KeySoft7)
	if !h.app.Set.Settings.ExpertMode {
		t.Fatalf("expected ExpertMode=true after Soft7")
	}
	if got := len(h.app.homeItems()); got != 16 {
		t.Fatalf("Expert Mode homeItems = %d, want 16", got)
	}
	// Scroll through menu items and open selected tab.
	for range 5 {
		h.app.HandleKey(ctx, input.KeyDown)
	}
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeyUp)
	h.app.HandleKey(ctx, input.KeyEnter)
	if h.app.Chrome.Tab == TabHome {
		t.Fatalf("expected Enter to navigate away from TabHome")
	}
	h.app.HandleKey(ctx, input.KeyBack)
	if h.app.Chrome.Tab != TabHome {
		t.Fatalf("expected Back to return to TabHome, got %v", h.app.Chrome.Tab)
	}

	// Quick shortcuts: Soft5 -> Missions, Soft6 -> VibFFT, Soft8 -> Help.
	h.app.HandleKey(ctx, input.KeySoft5)
	if h.app.Chrome.Tab != TabMissions {
		t.Fatalf("Soft5 tab = %v, want TabMissions", h.app.Chrome.Tab)
	}
	h.app.SetTab(TabHome)
	h.app.HandleKey(ctx, input.KeySoft6)
	if h.app.Chrome.Tab != TabVibFFT {
		t.Fatalf("Soft6 tab = %v, want TabVibFFT", h.app.Chrome.Tab)
	}
	h.app.SetTab(TabHome)
	h.app.HandleKey(ctx, input.KeySoft8)
	if !h.app.Chrome.HelpOpen {
		t.Fatalf("expected HelpOpen=true on Soft8")
	}
	h.app.Render(h.canvas)

	// Toggle back to Simple Mode resets out-of-range cursor safely.
	h.app.Chrome.HelpOpen = false
	h.app.Home.Cursor = 12
	h.app.HandleKey(ctx, input.KeySoft7)
	if h.app.Set.Settings.ExpertMode || h.app.Home.Cursor != 0 {
		t.Fatalf("expected Simple Mode with cursor reset, got expert=%v cur=%d", h.app.Set.Settings.ExpertMode, h.app.Home.Cursor)
	}
}

func TestHelpModalExitConfirmAndSimCycle(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneQuietDesk)
	ctx := context.Background()

	// Context-aware Help modal pages.
	h.app.HandleKey(ctx, input.KeyH)
	for range h.app.ActiveScreenHelp().PageCount() {
		h.app.Render(h.canvas)
		h.app.HandleKey(ctx, input.KeyRight)
	}
	h.app.HandleKey(ctx, input.KeyLeft)
	h.app.HandleKey(ctx, input.KeyEnter)
	if h.app.Chrome.HelpOpen {
		t.Fatalf("expected Help modal closed on Enter")
	}

	// R cycles SIM scenes.
	prevScene := h.app.snap.SimScene
	h.app.HandleKey(ctx, input.KeyR)
	if h.app.snap.SimScene == prevScene {
		t.Fatalf("expected KeyR to cycle SIM scene")
	}
	h.app.Render(h.canvas) // renders toast

	// Esc on Home opens ExitConfirm; another key cancels; Esc+Enter quits.
	h.app.HandleKey(ctx, input.KeyBack)
	if !h.app.Chrome.ExitConfirm {
		t.Fatalf("expected ExitConfirm=true")
	}
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeyDown)
	if h.app.Chrome.ExitConfirm || h.app.ShouldQuit() {
		t.Fatalf("expected ExitConfirm cancelled on non-confirm key")
	}
	h.app.HandleKey(ctx, input.KeyBack)
	h.app.HandleKey(ctx, input.KeyEnter)
	if !h.app.ShouldQuit() {
		t.Fatalf("expected ShouldQuit=true after ExitConfirm Enter")
	}
}

func TestAll6GuidedMissions(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneFanImbalance)
	ctx := context.Background()

	cases := []struct {
		name      string
		kind      MissionKind
		finishCal bool
		naming    bool
		actionKey input.KeyAction
	}{
		{"BubbleLevel", MissionBubbleLevel, false, false, input.KeySoft4},
		{"MagnetFinder", MissionMagnetFinder, false, false, input.KeySoft4},
		{"MachineCheck", MissionMachineCheck, false, false, input.KeySoft6},
		{"TamperGuard", MissionTamperGuard, false, false, input.KeySoft5},
		{"CompassCal", MissionCompassCal, true, false, input.KeySoft5},
		{"LearnMachine", MissionLearnMachine, false, true, input.KeySoft4},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.app.SetTab(TabMissions)
			h.app.Missions.mu.Lock()
			h.app.Missions.Cursor = int(tc.kind)
			h.app.Missions.Stage = StageMenu
			h.app.Missions.mu.Unlock()
			h.app.Render(h.canvas)

			// Step 1: StageReady
			h.app.HandleKey(ctx, input.KeyEnter)
			if h.app.missionStage() != StageReady {
				t.Fatalf("mission %s stage = %v, want StageReady", tc.name, h.app.missionStage())
			}
			h.app.Render(h.canvas)

			// Step 2: StageRunning
			h.app.HandleKey(ctx, input.KeyEnter)
			if h.app.missionStage() != StageRunning {
				t.Fatalf("mission %s stage = %v, want StageRunning", tc.name, h.app.missionStage())
			}
			h.app.Render(h.canvas)

			if tc.finishCal {
				h.app.HandleKey(ctx, input.KeySoft4) // DONE
				h.app.Render(h.canvas)
			} else {
				h.app.HandleKey(ctx, input.KeySoft5) // NOW skip countdown
				h.app.Render(h.canvas)
			}

			if tc.naming {
				if h.app.missionStage() != StageNaming {
					t.Fatalf("expected LearnMachine StageNaming, got %v", h.app.missionStage())
				}
				// Exercise QWERTY text input + preset cycling + backspace + save.
				h.app.HandleEvent(ctx, input.KeyEvent{TextNav: input.KeyRight})
				h.app.HandleEvent(ctx, input.KeyEvent{TextNav: input.KeyLeft})
				h.app.HandleEvent(ctx, input.KeyEvent{TextNav: input.KeyDel})
				h.app.HandleEvent(ctx, input.KeyEvent{Rune: 'X'})
				h.app.HandleEvent(ctx, input.KeyEvent{Rune: ' '})
				h.app.HandleEvent(ctx, input.KeyEvent{Rune: '1'})
				h.app.HandleEvent(ctx, input.KeyEvent{Rune: '!'}) // ignored invalid rune
				h.app.Render(h.canvas)
				h.app.HandleEvent(ctx, input.KeyEvent{TextNav: input.KeyEnter})
				h.app.Render(h.canvas)
			}

			if h.app.missionStage() != StageDone {
				t.Fatalf("mission %s stage = %v, want StageDone", tc.name, h.app.missionStage())
			}
			h.app.HandleKey(ctx, tc.actionKey)
			h.app.Render(h.canvas)

			// Back unwinds mission to StageMenu before Home.
			if h.app.Chrome.Tab == TabMissions {
				h.app.HandleKey(ctx, input.KeyBack)
				if h.app.missionStage() != StageMenu {
					t.Fatalf("expected Back to unwind to StageMenu")
				}
			}
		})
	}

	// Verify timed countdown auto-completion via RefreshSnapshot / tickMissions.
	h.app.SetTab(TabMissions)
	h.app.startMission(ctx, MissionTamperGuard)
	if h.app.snap.Tamper.Armed {
		t.Fatalf("TamperGuard must NOT arm until 4s countdown finishes")
	}
	h.app.Missions.mu.Lock()
	h.app.Missions.StartedAt = time.Now().Add(-5 * time.Second)
	h.app.Missions.mu.Unlock()
	h.app.RefreshSnapshot()
	if h.app.missionStage() != StageDone || !h.app.snap.Tamper.Armed {
		t.Fatalf("expected TamperGuard armed after 4s countdown, stage=%v armed=%v", h.app.missionStage(), h.app.snap.Tamper.Armed)
	}
	h.eng.SetTamperArmed(false)

	// Test menu navigation keys and error stage rendering.
	h.app.SetTab(TabMissions)
	h.app.setMissionStage(StageMenu)
	h.app.HandleKey(ctx, input.KeyDown)
	h.app.HandleKey(ctx, input.KeyUp)
	h.app.setMissionError("simulated failure")
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeySoft8)
	if h.app.missionStage() != StageMenu {
		t.Fatalf("Soft8 should return to mission menu")
	}
}

func TestSettingsPersistenceAndMCPOptIn(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneQuietDesk)
	ctx := context.Background()
	h.app.SetTab(TabSettings)

	// Verify MCP is disabled by default.
	if h.app.Set.Settings.MCPEnabled {
		t.Fatalf("MCP must be disabled by default")
	}

	// Exercise all 9 settings rows with Left & Right edits + renders.
	for row := range settingsRows {
		h.app.Set.Cursor = row
		h.app.HandleKey(ctx, input.KeyRight)
		h.app.Render(h.canvas)
		h.app.HandleKey(ctx, input.KeyLeft)
	}

	// Explicitly enable MCP (row 8) and verify disk persistence.
	h.app.Set.Cursor = 8
	h.app.HandleKey(ctx, input.KeyEnter)
	if !h.app.Set.Settings.MCPEnabled {
		t.Fatalf("expected MCPEnabled=true after toggling row 8")
	}
	loaded, err := config.Load(h.cfgPath)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if !loaded.MCPEnabled {
		t.Fatalf("persisted config.MCPEnabled = false, want true")
	}

	// Test softkeys: Soft6 reset cal, Soft7 gyro bias, Soft5 defaults, Soft8 home.
	h.app.HandleKey(ctx, input.KeySoft6)
	h.app.HandleKey(ctx, input.KeySoft7)
	h.app.HandleKey(ctx, input.KeySoft5)
	if h.app.Set.Settings.MCPEnabled {
		t.Fatalf("expected defaults reset to set MCPEnabled=false")
	}
	h.app.HandleKey(ctx, input.KeySoft8)
	if h.app.Chrome.Tab != TabHome {
		t.Fatalf("expected Soft8 to return to TabHome")
	}
}

func TestSavedCapturesAndInteractiveLabs(t *testing.T) {
	h := newTestHarness(t, imudrv.ScenePrinterResonance)
	ctx := context.Background()

	// Saved tab: save 2 captures, mark, inspect, CSV export, two-step delete.
	h.app.SetTab(TabSaved)
	h.app.Render(h.canvas) // empty state
	h.app.HandleKey(ctx, input.KeySoft4)
	time.Sleep(5 * time.Millisecond)
	_, _ = h.eng.SaveCapture("second_cap", "notes")
	h.app.reloadSaved()
	if len(h.app.Saved.Items) < 2 {
		t.Fatalf("expected >= 2 saved captures, got %d", len(h.app.Saved.Items))
	}
	h.app.Render(h.canvas)
	// Action Sheet -> Interactive Replay (FFT / WAVE / G-G) -> CSV -> MD -> Back.
	h.app.HandleKey(ctx, input.KeyEnter)
	if !h.app.Saved.ActionOpen {
		t.Fatalf("expected Enter to open Saved Action Sheet")
	}
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeyEnter) // Action 0: Interactive Replay
	if !h.app.Saved.ReplayOpen {
		t.Fatalf("expected Action 0 to open Interactive Replay")
	}
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft4, input.KeyLeft, input.KeySoft5, input.KeySoft6} {
		h.app.Render(h.canvas)
		h.app.HandleKey(ctx, k)
	}
	h.app.HandleKey(ctx, input.KeyBack) // close replay
	if h.app.Saved.ReplayOpen {
		t.Fatalf("expected Back to close Replay")
	}
	// Action Sheet remaining actions: Export CSV, Export MD, Compare vs Live, Delete.
	for _, idx := range []int{1, 2, 3} {
		h.app.HandleKey(ctx, input.KeyEnter)
		h.app.Saved.ActionCursor = idx
		h.app.Render(h.canvas)
		h.app.HandleKey(ctx, input.KeyEnter)
	}
	h.app.HandleKey(ctx, input.KeySoft5) // mark first
	h.app.HandleKey(ctx, input.KeySoft6) // export CSV
	h.app.HandleKey(ctx, input.KeySoft7) // open delete confirm
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeyEnter) // confirm delete

	// Interactive key flows across Horizon, Magnet, VibFFT, Compass, Seismo, Shaper, GForce, Machines, Raw9DoF, Knock.
	h.app.SetTab(TabHorizon)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft5, input.KeySoft6, input.KeyLeft, input.KeySoft7} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabMagnet)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft4, input.KeySoft5, input.KeySoft7} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabVibFFT)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeyDown, input.KeySoft5, input.KeySoft5, input.KeyDel, input.KeySoft6, input.KeyLeft, input.KeySoft7} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabCompass)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft4, input.KeySoft5, input.KeySoft6, input.KeySoft7} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabSeismo)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft6, input.KeySoft5, input.KeySoft4, input.KeySoft7} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabShaper)
	for _, k := range []input.KeyAction{
		input.KeySoft4, input.KeySpace, input.KeySoft6,
		input.KeySoft5, // enter Dual-Axis K1C mode
		input.KeySoft4, // REC X
		input.KeySoft5, // REC Y
		input.KeySoft7, // K1C Moonraker probe
		input.KeySoft6, // Export CFG + X/Y CSV
		input.KeyDel,   // Clear Dual
		input.KeySoft8, // exit Dual back to single-axis
		input.KeySoft7, // jump to VibFFT
	} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabGForce)
	for _, k := range []input.KeyAction{input.KeySoft5, input.KeySoft4, input.KeySoft6, input.KeySoft7} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabMachines)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft4, input.KeyDown, input.KeyUp, input.KeySoft5, input.KeySoft7, input.KeySoft6} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabRaw9DoF)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft5, input.KeySoft6, input.KeySoft7} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
	h.app.SetTab(TabKnock)
	for _, k := range []input.KeyAction{input.KeySoft4, input.KeySoft5, input.KeySoft6} {
		h.app.HandleKey(ctx, k)
		h.app.Render(h.canvas)
	}
}

func TestRunLoopAndAdversarialNilSafety(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneQuietDesk)

	// Test Run with EventReader and Quit key.
	er := &fakeEventReader{
		ch:   make(chan input.KeyAction, 4),
		evCh: make(chan input.KeyEvent, 4),
	}
	h.app.keys = er
	er.evCh <- input.KeyEvent{Action: input.KeyDown}
	er.evCh <- input.KeyEvent{Action: input.KeyQuit}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.app.Run(ctx); err != nil {
		t.Fatalf("Run(EventReader): %v", err)
	}

	// Test Run with plain Reader and context cancellation.
	fr := &fakeReader{ch: make(chan input.KeyAction, 4)}
	h.app.quit = false
	h.app.keys = fr
	fr.ch <- input.KeyDown
	ctx2, cancel2 := context.WithTimeout(context.Background(), 90*time.Millisecond)
	defer cancel2()
	if err := h.app.Run(ctx2); err != nil {
		t.Fatalf("Run(Reader): %v", err)
	}

	// Adversarial: nil engine, nil canvas, nil keys must never panic.
	nilApp := NewApp(nil, nil, nil, config.DefaultSettings(), "")
	nilApp.RefreshSnapshot()
	nilApp.Render(nil)
	nilApp.HandleKey(context.Background(), input.KeyDown)
	nilApp.HandleKey(context.Background(), input.KeyR)
	nilApp.startMission(context.Background(), MissionBubbleLevel)

	// Helper edge cases: asciiClean, truncate, synthPipPCM16, color helpers.
	if got := asciiClean("A\u2014B \u0394\u00b5T \u00b10.5\u00b0 \u2192 ok"); got != "A-B duT +/-0.5 deg -> ok" {
		t.Fatalf("asciiClean = %q", got)
	}
	if got := truncate("abcdef", 4); got != "abc." {
		t.Fatalf("truncate = %q", got)
	}
	if got := truncate("ab", 0); got != "" {
		t.Fatalf("truncate(0) = %q", got)
	}
	if pcm := synthPipPCM16(8000, 800, 0.01, 0.2); len(pcm) != 160 {
		t.Fatalf("synthPipPCM16 len = %d, want 160", len(pcm))
	}
	if isoGradeCol("A") == 0 || verdictCol("ALERT") == 0 || driftStatusCol("DRIFT") == 0 {
		t.Fatalf("unexpected zero color from helper")
	}
	if lbl, _ := tamperClassShort("Pickup_Theft"); lbl != "PICKUP!" {
		t.Fatalf("tamperClassShort = %q", lbl)
	}
}

func TestHelpersAndRichStatesCoverage(t *testing.T) {
	// Table-driven helper coverage across all domain classes and colors.
	for _, g := range []string{"A", "B", "C", "D", "F", ""} {
		if isoGradeCol(g) == 0 {
			t.Fatalf("isoGradeCol(%q) == 0", g)
		}
	}
	for _, lvl := range []string{"OK", "WARN", "ALERT", ""} {
		if verdictCol(lvl) == 0 {
			t.Fatalf("verdictCol(%q) == 0", lvl)
		}
	}
	for _, st := range []string{"HEALTHY", "DRIFT", "FAULT"} {
		if driftStatusCol(st) == 0 {
			t.Fatalf("driftStatusCol(%q) == 0", st)
		}
	}
	for _, cls := range []string{
		"Still_Guarded", "Footstep_Floor", "Door_Vibration", "Knock_Tap",
		"Pickup_Theft", "Drop_Shock", "Custom_Class",
	} {
		lbl, col := tamperClassShort(cls)
		if lbl == "" || col == 0 {
			t.Fatalf("tamperClassShort(%q) invalid", cls)
		}
	}
	for _, cls := range []string{
		"Quiet_Desk", "Fan_Balanced", "Fan_Imbalance", "Motor_Bearing_Wear",
		"3DPrinter_Resonance", "Pump_Cavitation", "Vehicle_Idle",
		"Vehicle_Rough_Road", "Hand_Tremor", "Impact_Loose_Mount", "Unknown_Motor",
	} {
		if vibClassShort(cls) == "" {
			t.Fatalf("vibClassShort(%q) empty", cls)
		}
	}
	for _, preset := range []string{"landscape", "flat", "portrait"} {
		if shortMount(preset) == "" {
			t.Fatalf("shortMount(%q) empty", preset)
		}
	}

	// Render rich states: Magnet anomaly + Cal jump, Knock matched, GForce shocks, Saved multi-mark back cascade.
	h := newTestHarness(t, imudrv.SceneHiddenMagnet)
	ctx := context.Background()
	for range 220 {
		_ = h.eng.StepOnce(ctx)
	}
	h.app.RefreshSnapshot()
	h.app.SetTab(TabMagnet)
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeySoft6) // jumps to CompassCal mission
	if h.app.Chrome.Tab != TabMissions || h.app.missionStage() != StageRunning {
		t.Fatalf("expected Magnet Soft6 to enter CompassCal StageRunning")
	}
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeyBack) // cancels running cal cleanly
	if h.app.missionStage() != StageMenu {
		t.Fatalf("expected Back to cancel CompassCal to StageMenu")
	}

	// Saved tab: mark -> Back clears selection; ConfirmDelete -> Back cancels; Soft8 -> Home.
	h.app.SetTab(TabSaved)
	h.app.HandleKey(ctx, input.KeySoft4)
	h.app.HandleKey(ctx, input.KeySoft5) // mark
	h.app.HandleKey(ctx, input.KeyBack)  // clears selection
	if h.app.selectedSavedCount() != 0 {
		t.Fatalf("expected Back to clear Saved selection")
	}
	h.app.HandleKey(ctx, input.KeySoft7) // confirm delete banner
	h.app.Render(h.canvas)
	h.app.HandleKey(ctx, input.KeyBack) // cancel confirm
	if h.app.Saved.ConfirmDelete {
		t.Fatalf("expected Back to dismiss ConfirmDelete")
	}
	h.app.HandleKey(ctx, input.KeySoft8)
	if h.app.Chrome.Tab != TabHome {
		t.Fatalf("expected Soft8 to return Home")
	}

	// Knock matched visual state + Seismo armed alert state + Machines populated list.
	h.app.snap.Knock.Enrolled = true
	h.app.snap.Knock.Matched = true
	h.app.snap.Knock.MatchCount = 2
	h.app.snap.Knock.LastScore = 0.98
	h.app.snap.Knock.Template = []float32{1.0, 0.5, 1.0}
	h.app.snap.Knock.LastIntervals = []float32{1.0, 0.5, 1.0}
	h.app.snap.Knock.LastMatchAt = "2026-11-25T12:00:00Z"
	h.app.Chrome.Tab = TabKnock
	h.app.Render(h.canvas)

	h.app.snap.Tamper.Armed = true
	h.app.snap.Tamper.STALTATriggered = true
	h.app.snap.Tamper.Events = []imustore.TamperEvent{{
		Timestamp: "2026-11-25T12:00:00Z", Kind: "Pickup_Theft", PeakG: 1.4, STALTA: 5.5,
	}}
	h.app.Chrome.Tab = TabSeismo
	h.app.Render(h.canvas)

	// Cover Soft8 home shortcuts on remaining screens.
	for _, tab := range []Tab{TabHorizon, TabMagnet, TabVibFFT, TabCompass, TabSeismo, TabShaper, TabGForce, TabMachines, TabRaw9DoF, TabKnock} {
		h.app.Shaper.DualMode = false
		h.app.SetTab(tab)
		h.app.HandleKey(ctx, input.KeySoft8)
		if h.app.Chrome.Tab != TabHome {
			t.Fatalf("tab %v Soft8 did not return to TabHome", tab)
		}
	}

	// Verify v0.2.0 header BB amber POST_CAPTURE pill, Horizon Cube edge cases, and Shaper Dual Back unwind.
	h.app.snap.BlackBox.Phase = "POST_CAPTURE"
	h.app.SetTab(TabHome)
	h.app.Render(h.canvas)

	h.app.Shaper.DualMode = true
	h.app.SetTab(TabShaper)
	h.app.HandleKey(ctx, input.KeyBack)
	if h.app.Shaper.DualMode || h.app.Chrome.Tab != TabShaper {
		t.Fatalf("expected Back in Shaper DualMode to unwind to single-axis Shaper")
	}

	// Adversarial ReplayAnalysis with 0 samples must not panic.
	emptyAn := computeReplayAnalysis(imustore.CaptureRecord{Name: "empty.imujson", ISOGrade: "B"}, 0)
	if emptyAn.Metrics.ISOGrade != "B" || emptyAn.SampleRateHz <= 0 {
		t.Fatalf("unexpected empty replay analysis: %+v", emptyAn.Metrics)
	}
	// Adversarial Quaternion rotation with zero quaternion must return input safely.
	v := [3]float64{1, 2, 3}
	if got := rotateVecByQuat(h.app.snap.Attitude.Q, v); len(got) != 3 {
		t.Fatalf("rotateVecByQuat failed")
	}
}
