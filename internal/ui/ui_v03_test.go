package ui

import (
	"context"
	"testing"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/input"
)

func TestV03RenderTabsAndHomeMenuEntries(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneTapHollowWall)
	ctx := context.Background()

	// Simple mode item #1 must advertise 8 wizards.
	simple := h.app.homeItems()
	if len(simple) != 7 || simple[0].Title != "1. Quick Missions (8 Wizards)" {
		t.Fatalf("unexpected Simple Mode item 0: %+v", simple[0])
	}

	// Expert mode must expose 16 items with v0.3.0 tabs at indices 13..15.
	h.app.Set.Settings.ExpertMode = true
	expert := h.app.homeItems()
	if len(expert) != 16 {
		t.Fatalf("len(expert homeItems) = %d, want 16", len(expert))
	}
	wantTabs := []Tab{TabTapInspect, TabBioSense, TabGesture}
	for i, want := range wantTabs {
		if expert[13+i].Tab != want {
			t.Fatalf("expert[%d].Tab = %v, want %v", 13+i, expert[13+i].Tab, want)
		}
		if want.Title() == "" || want.Title() == "IMU STUDIO" {
			t.Fatalf("invalid Title for tab %v: %q", want, want.Title())
		}
		h.app.SetTab(want)
		h.app.Render(h.canvas)
		if px := countNonBgPixels(h.canvas); px < 1500 {
			t.Fatalf("tab %v rendered too few pixels: %d", want, px)
		}
		h.app.HandleKey(ctx, input.KeySoft8)
		if h.app.Chrome.Tab != TabHome {
			t.Fatalf("tab %v Soft8 did not return to TabHome", want)
		}
	}
}

func TestV03TapInspectFlowAndHelpers(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneTapHollowWall)
	ctx := context.Background()

	// Waiting state before any tap (reset first).
	h.eng.ResetTap()
	h.app.SetTab(TabTapInspect)
	h.app.Render(h.canvas)
	// Enrolling before a tap should not panic and should warn via toast.
	h.app.HandleKey(ctx, input.KeySoft4)
	if h.app.Chrome.ToastText == "" {
		t.Fatal("expected warning toast enrolling before tap")
	}

	// Pump until hollow wall tap + BMM150 stud trigger.
	for range 200 {
		_ = h.eng.StepOnce(ctx)
	}
	h.app.RefreshSnapshot()
	if !h.app.snap.Tap.HasTap {
		t.Fatal("expected Tap.HasTap=true after SceneTapHollowWall")
	}
	h.app.Render(h.canvas)

	// Enroll 16D surface reference via Soft4, pump next tap, render matched ref.
	h.app.HandleKey(ctx, input.KeySoft4)
	for range 140 {
		_ = h.eng.StepOnce(ctx)
	}
	h.app.RefreshSnapshot()
	h.app.Render(h.canvas)

	// Cover high-field red stud badge (>30uT) and capturing state.
	h.app.snap.Tap.StudDetected = true
	h.app.snap.Tap.MagDeltaUT = 38.0
	h.app.snap.Tap.Metrics.ReboundCount = 2
	h.app.snap.Tap.Capturing = true
	h.app.Render(h.canvas)

	// Soft7 save, Soft5 reset, Soft6 jump Magnet.
	h.app.HandleKey(ctx, input.KeySoft7)
	h.app.HandleKey(ctx, input.KeySoft5)
	if h.app.snap.Tap.HasTap {
		t.Fatal("expected ResetTap via Soft5")
	}
	h.app.HandleKey(ctx, input.KeySoft6)
	if h.app.Chrome.Tab != TabMagnet {
		t.Fatalf("Tap Soft6 tab = %v, want TabMagnet", h.app.Chrome.Tab)
	}

	// Table-driven material labels & hollowness color helper coverage.
	labels := []string{
		"Hollow_Drywall_Panel", "Hollow_Drywall", "Solid_Concrete_Stone", "Concrete_Brick",
		"Wood_Stud_Beam", "Solid_Wood", "Metal_Sheet_Ring", "Metal_Hollow",
		"Empty_Container_Drum", "Full_Liquid_Damped", "Loose_Rattle_Joint",
		"Soft_Foam_Fabric", "", "Custom_Ceramic_Tile",
	}
	for _, raw := range labels {
		if got := tapMaterialLabel(raw); got == "" {
			t.Fatalf("tapMaterialLabel(%q) returned empty", raw)
		}
	}
	for _, pct := range []float32{-5, 10, 45, 85, 120} {
		if col := hollownessCol(pct); col == 0 {
			t.Fatalf("hollownessCol(%v) == 0", pct)
		}
	}
}

func TestV03BioSenseAll3SubViewsAndMotionArtifact(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneBioChestPulse)
	ctx := context.Background()

	// Render settling state first.
	h.eng.ResetBio()
	h.app.SetTab(TabBioSense)
	h.app.Render(h.canvas)

	// Pump full 6.5 s bio window for live 68 BPM BCG + 14 BR/m breathing.
	for range 650 {
		_ = h.eng.StepOnce(ctx)
	}
	h.app.RefreshSnapshot()
	if !h.app.snap.Bio.Ready {
		t.Fatal("expected Bio.Ready=true after 650 ticks")
	}

	// Cycle all 3 sub-views forward & backward.
	for _, v := range []BioView{BioViewBCG, BioViewTremor, BioViewKeystroke} {
		if v.Label() == "" {
			t.Fatalf("empty BioView label for %d", v)
		}
		h.app.Bio.View = v
		h.app.Render(h.canvas)
		if px := countNonBgPixels(h.canvas); px < 1500 {
			t.Fatalf("BioView %v rendered too few pixels: %d", v, px)
		}
	}

	// Explicit MOTION ARTIFACT guard on !MotionValid and ClassIdx==5 across BCG & Tremor.
	artifactCases := []struct {
		name  string
		valid bool
		cls   int
		label string
		want  bool
	}{
		{"valid_resting", true, 0, "Resting_Calm_BCG", false},
		{"motion_invalid", false, 0, "Resting_Calm_BCG", true},
		{"class_idx_5", true, 5, "Motion_Artifact_Invalid", true},
		{"label_artifact", true, 4, "Motion_Artifact", true},
	}
	for _, tc := range artifactCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := bioIsMotionArtifact(tc.valid, tc.cls, tc.label); got != tc.want {
				t.Fatalf("bioIsMotionArtifact(%v,%d,%q) = %v, want %v", tc.valid, tc.cls, tc.label, got, tc.want)
			}
			lbl, col := bioStatePill(true, gotBool(tc.want), tc.label)
			if lbl == "" || col == 0 {
				t.Fatalf("bioStatePill invalid: %q %d", lbl, col)
			}
			if tc.want && (lbl != "MOTION ARTIFACT" || col != fb.ColAmber) {
				t.Fatalf("artifact pill = (%q,%d), want (MOTION ARTIFACT, ColAmber)", lbl, col)
			}
		})
	}
	for _, raw := range []string{
		"Resting_Calm_BCG", "Elevated_HR_Cardio", "Deep_Slow_Breathing",
		"Steady_Precision_Hand", "Caffeine_Fatigue_Tremor", "Custom_Bio", "",
	} {
		if lbl, col := bioStatePill(true, false, raw); lbl == "" || col == 0 {
			t.Fatalf("bioStatePill(%q) invalid", raw)
		}
	}

	// Render Tremor high-RMS + artifact + Keystroke active burst states.
	h.app.Bio.View = BioViewTremor
	h.app.snap.Bio.Metrics.TremorRMSMg = 62.0
	h.app.snap.Bio.Metrics.SteadinessScore = 35
	h.app.snap.Bio.Metrics.SteadinessGrade = "F"
	h.app.Render(h.canvas)
	h.app.snap.Bio.Metrics.MotionValid = false
	h.app.Render(h.canvas)

	h.app.Bio.View = BioViewKeystroke
	h.app.snap.Bio.Keystroke = imudsp.KeystrokeStats{
		KeyCount: 42, EstWPM: 76, EntropyBits: 2.45, MeanGapMs: 158, BurstActive: true,
	}
	h.app.Render(h.canvas)

	// Keys: Soft4 cycles mode, Left cycles back, Soft5 resets Keystroke or Bio, Soft7 saves, Soft6 jumps Seismo.
	h.app.HandleKey(ctx, input.KeySoft5) // reset keystroke
	h.app.HandleKey(ctx, input.KeyLeft)  // -> Tremor
	h.app.HandleKey(ctx, input.KeySoft5) // reset bio
	h.app.HandleKey(ctx, input.KeySoft4) // -> Keystroke
	h.app.HandleKey(ctx, input.KeySoft4) // -> BCG
	h.app.HandleKey(ctx, input.KeySoft7) // save snapshot
	h.app.HandleKey(ctx, input.KeySoft6) // -> Seismo
	if h.app.Chrome.Tab != TabSeismo {
		t.Fatalf("Bio Soft6 tab = %v, want TabSeismo", h.app.Chrome.Tab)
	}
}

func TestV03GestureMagicWandFlow(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneGestureCircle)
	ctx := context.Background()

	h.app.SetTab(TabGesture)
	h.app.Render(h.canvas) // empty ready state

	// Enrolling before casting must warn via toast.
	h.app.HandleKey(ctx, input.KeySoft5)
	if h.app.Chrome.ToastText == "" {
		t.Fatal("expected toast when enrolling custom gesture before cast")
	}

	// Short cast (<10 ticks) finishes cleanly with warning.
	h.app.HandleKey(ctx, input.KeySoft4) // start
	if !h.app.snap.Gesture.Recording {
		t.Fatal("expected Recording=true after Soft4")
	}
	h.app.Render(h.canvas) // [CASTING...] red border
	h.app.HandleKey(ctx, input.KeySoft4) // stop too early
	if h.app.snap.Gesture.Recording {
		t.Fatal("expected Recording=false after second Soft4")
	}

	// Full Circle_CW cast -> render glowing ribbon -> enroll custom spell -> re-cast match -> clear -> jump Knock.
	h.app.HandleKey(ctx, input.KeySoft4) // start
	for range 115 {
		_ = h.eng.StepOnce(ctx)
	}
	h.app.HandleKey(ctx, input.KeySoft4) // stop
	if !h.app.snap.Gesture.HasGesture || h.app.snap.Gesture.CastCount < 1 {
		t.Fatalf("expected valid cast, got %+v", h.app.snap.Gesture)
	}
	h.app.Render(h.canvas)

	h.app.HandleKey(ctx, input.KeySoft5) // enroll 16D spell
	h.app.HandleKey(ctx, input.KeySoft4) // start second cast
	for range 115 {
		_ = h.eng.StepOnce(ctx)
	}
	h.app.HandleKey(ctx, input.KeySoft4) // finish -> matches custom spell
	h.app.Render(h.canvas)

	// Long command label branch (> 12 chars) and empty label helper.
	h.app.snap.Gesture.ML = imuml.GestureResult{Label: "Custom_Very_Long_Command_Name", Confidence: 0.91, Valid: true}
	h.app.Render(h.canvas)
	if gestureCommandLabel("") != "READY" {
		t.Fatal("expected READY for empty gesture label")
	}

	// Back while recording must finalize cleanly and return Home.
	h.app.HandleKey(ctx, input.KeySoft4) // start recording
	h.app.HandleKey(ctx, input.KeyBack)
	if h.app.Chrome.Tab != TabHome || h.eng.Snapshot().Gesture.Recording {
		t.Fatalf("Back in TabGesture should stop recording and go Home, tab=%v rec=%v", h.app.Chrome.Tab, h.eng.Snapshot().Gesture.Recording)
	}

	h.app.SetTab(TabGesture)
	h.app.HandleKey(ctx, input.KeySoft6) // clear custom gestures
	h.app.HandleKey(ctx, input.KeySoft7) // -> TabKnock
	if h.app.Chrome.Tab != TabKnock {
		t.Fatalf("Gesture Soft7 tab = %v, want TabKnock", h.app.Chrome.Tab)
	}
}

func TestV03QuickMissionsTapXRayAndMagicWand(t *testing.T) {
	ctx := context.Background()

	// Mission #7: Wall / Tank Tap X-Ray (auto-advance on HasTap + 4 LAB + 5 NOW shortcut).
	hTap := newTestHarness(t, imudrv.SceneTapHollowWall)
	hTap.app.SetTab(TabMissions)
	hTap.app.Missions.mu.Lock()
	hTap.app.Missions.Cursor = int(MissionTapXRay)
	hTap.app.Missions.mu.Unlock()
	hTap.app.Render(hTap.canvas)

	hTap.app.HandleKey(ctx, input.KeyEnter) // StageReady
	if hTap.app.missionStage() != StageReady {
		t.Fatalf("MissionTapXRay stage = %v, want StageReady", hTap.app.missionStage())
	}
	hTap.app.Render(hTap.canvas)

	hTap.app.HandleKey(ctx, input.KeySoft4) // StageRunning (ResetTap)
	if hTap.app.missionStage() != StageRunning {
		t.Fatalf("MissionTapXRay stage = %v, want StageRunning", hTap.app.missionStage())
	}
	hTap.app.Render(hTap.canvas)

	// Pump until tap arrives -> RefreshSnapshot auto-advances to StageDone.
	for range 200 {
		_ = hTap.eng.StepOnce(ctx)
	}
	hTap.app.RefreshSnapshot()
	if hTap.app.missionStage() != StageDone {
		t.Fatalf("expected MissionTapXRay auto-advance to StageDone on tap, got %v", hTap.app.missionStage())
	}
	hTap.app.Render(hTap.canvas)

	// 5 AGAIN restarts, then 5 NOW jumps directly to TabTapInspect.
	hTap.app.HandleKey(ctx, input.KeySoft5)
	if hTap.app.missionStage() != StageRunning {
		t.Fatalf("expected 5 AGAIN to restart MissionTapXRay")
	}
	hTap.app.HandleKey(ctx, input.KeySoft5) // NOW -> TabTapInspect
	if hTap.app.Chrome.Tab != TabTapInspect {
		t.Fatalf("expected 5 NOW to jump to TabTapInspect, got %v", hTap.app.Chrome.Tab)
	}

	// Done -> 4 LAB jumps to TabTapInspect.
	hTap.app.SetTab(TabMissions)
	hTap.app.Missions.mu.Lock()
	hTap.app.Missions.Active = MissionTapXRay
	hTap.app.Missions.Stage = StageDone
	hTap.app.Missions.mu.Unlock()
	hTap.app.HandleKey(ctx, input.KeySoft4)
	if hTap.app.Chrome.Tab != TabTapInspect {
		t.Fatalf("expected 4 LAB to jump to TabTapInspect, got %v", hTap.app.Chrome.Tab)
	}

	// Mission #8: 3D Air Magic Wand (Ready -> CAST -> Running -> STOP -> Done -> 4 WAND).
	hWand := newTestHarness(t, imudrv.SceneGestureCircle)
	hWand.app.SetTab(TabMissions)
	hWand.app.Missions.mu.Lock()
	hWand.app.Missions.Cursor = int(MissionMagicWand)
	hWand.app.Missions.mu.Unlock()

	hWand.app.HandleKey(ctx, input.KeyEnter) // StageReady
	hWand.app.Render(hWand.canvas)
	hWand.app.HandleKey(ctx, input.KeySoft4) // StageRunning (StartGestureCapture)
	hWand.app.Render(hWand.canvas)
	for range 110 {
		_ = hWand.eng.StepOnce(ctx)
	}
	hWand.app.HandleKey(ctx, input.KeySoft4) // STOP -> FinishGestureCapture -> StageDone
	if hWand.app.missionStage() != StageDone || !hWand.app.snap.Gesture.HasGesture {
		t.Fatalf("expected MissionMagicWand StageDone with HasGesture, stage=%v has=%v", hWand.app.missionStage(), hWand.app.snap.Gesture.HasGesture)
	}
	hWand.app.Render(hWand.canvas)

	// 5 CAST restarts, Back unwinds and stops recording.
	hWand.app.HandleKey(ctx, input.KeySoft5)
	if hWand.app.missionStage() != StageRunning {
		t.Fatal("expected 5 CAST to restart MissionMagicWand")
	}
	hWand.app.HandleKey(ctx, input.KeySoft8)
	if hWand.app.missionStage() != StageMenu {
		t.Fatal("expected Soft8 to cancel MagicWand to StageMenu")
	}

	// Auto-finalize at GestureMaxRaw (180 ticks) transitions to StageDone via RefreshSnapshot.
	hWand.app.startMission(ctx, MissionMagicWand)
	for range imudsp.GestureMaxRaw + 5 {
		_ = hWand.eng.StepOnce(ctx)
	}
	hWand.app.RefreshSnapshot()
	if hWand.app.missionStage() != StageDone {
		t.Fatalf("expected auto-finalize StageDone, got %v", hWand.app.missionStage())
	}
	hWand.app.HandleKey(ctx, input.KeySoft4) // 4 WAND -> TabGesture
	if hWand.app.Chrome.Tab != TabGesture {
		t.Fatalf("expected 4 WAND to open TabGesture, got %v", hWand.app.Chrome.Tab)
	}

	// Nil engine safety across v0.3.0 screens and missions.
	nilApp := NewApp(nil, nil, nil, config.DefaultSettings(), "")
	nilApp.finishMagicWandMission()
	nilApp.enrollTapSurface()
	nilApp.toggleGestureCast()
	nilApp.enrollCustomGesture()
}

func gotBool(b bool) bool { return b }
