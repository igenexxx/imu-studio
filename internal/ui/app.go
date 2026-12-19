package ui

import (
	"context"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/input"
)

const (
	frameInterval = 50 * time.Millisecond
	toastTicks    = 36
)

// App coordinates the 320x170 CardputerZero imu-studio UI state machine and render loop.
type App struct {
	engine *imuengine.Engine
	canvas *fb.Canvas
	keys   input.Reader
	beeper audioBeeper

	Chrome   ChromeState
	Home     HomeState
	Missions MissionState
	Horizon  HorizonState
	Magnet   MagnetState
	Vib      VibState
	Compass  CompassState
	Saved    SavedState
	Set      SettingsState
	Seismo   SeismoState
	Shaper   ShaperState
	GForce   GForceState
	Machines MachinesState
	Raw      RawState
	Knock    KnockState
	Tap      TapInspectState
	Bio      BioSenseState
	Gesture  GestureWandState

	snap imuengine.EngineSnapshot
	quit bool
}

// NewApp constructs an imu-studio UI coordinator with injected engine, canvas, input, and settings.
func NewApp(eng *imuengine.Engine, canvas *fb.Canvas, keys input.Reader, cfg config.Settings, cfgPath string) *App {
	cfg.Sanitize()
	a := &App{
		engine: eng,
		canvas: canvas,
		keys:   keys,
		Chrome: ChromeState{
			Tab: TabHome,
		},
		Set: SettingsState{
			Settings:   cfg,
			ConfigPath: cfgPath,
		},
	}
	a.RefreshSnapshot()
	a.reloadSaved()
	return a
}

// RefreshSnapshot pulls the latest concurrency-safe EngineSnapshot from the IMU engine.
func (a *App) RefreshSnapshot() {
	if a.engine == nil {
		return
	}
	snap := a.engine.Snapshot()
	a.snap = snap
	a.Chrome.SimMode = snap.Sensor.IsSim
	a.tickMissions()
}

// Run executes the non-blocking 50 ms UI event and render loop until context cancellation or quit.
func (a *App) Run(ctx context.Context) error {
	ticker := time.NewTicker(frameInterval)
	defer ticker.Stop()

	var keyCh <-chan input.KeyAction
	var evCh <-chan input.KeyEvent
	if er, ok := a.keys.(input.EventReader); ok {
		evCh = er.KeyEvents()
	} else if a.keys != nil {
		keyCh = a.keys.Events()
	}

	a.RefreshSnapshot()
	a.Render(a.canvas)
	if a.canvas != nil {
		_ = a.canvas.Flush()
	}

	for !a.quit {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-evCh:
			if ok {
				a.HandleEvent(ctx, ev)
				a.renderFrame()
			}
		case k, ok := <-keyCh:
			if ok {
				a.HandleKey(ctx, k)
				a.renderFrame()
			}
		case <-ticker.C:
			if a.Chrome.ToastTicks > 0 {
				a.Chrome.ToastTicks--
			}
			a.RefreshSnapshot()
			a.tickAudio()
			a.Render(a.canvas)
			if a.canvas != nil {
				_ = a.canvas.Flush()
			}
		}
	}
	return nil
}

func (a *App) renderFrame() {
	a.RefreshSnapshot()
	a.Render(a.canvas)
	if a.canvas != nil {
		_ = a.canvas.Flush()
	}
}

// SetTab switches screens while resetting transient overlays and initializing screen context.
func (a *App) SetTab(t Tab) {
	a.Chrome.ExitConfirm = false
	a.Saved.ConfirmDelete = false
	a.Saved.ActionOpen = false
	a.Saved.ReplayOpen = false
	a.Saved.ReplayCache = nil
	clear(a.Saved.Selected)
	a.Chrome.Tab = t
	a.onTabEntered(t)
}

// ShouldQuit reports whether the user requested application exit.
func (a *App) ShouldQuit() bool { return a.quit }

func (a *App) isTextInputActive() bool {
	return a.Chrome.Tab == TabMissions && a.missionStage() == StageNaming
}

// HandleEvent routes a KeyEvent to text input when active or to HandleKey otherwise.
func (a *App) HandleEvent(ctx context.Context, ev input.KeyEvent) {
	if a.isTextInputActive() && !a.Chrome.HelpOpen && !a.Chrome.ExitConfirm {
		a.handleMissionNamingEvent(ctx, ev)
		return
	}
	if ev.Action != input.KeyNone {
		a.HandleKey(ctx, ev.Action)
	}
}

// HandleKey routes one CardputerZero KeyAction.
func (a *App) HandleKey(ctx context.Context, k input.KeyAction) {
	if k == input.KeyQuit {
		a.quit = true
		return
	}
	if a.Chrome.HelpOpen {
		a.handleHelpKey(k)
		return
	}
	if k == input.KeyH {
		a.Chrome.HelpOpen = true
		a.Chrome.HelpPage = 0
		return
	}
	if k == input.KeyR && a.Chrome.SimMode {
		a.cycleSimScene()
		return
	}
	if a.Chrome.ExitConfirm {
		if k == input.KeyEnter || k == input.KeyBack {
			a.quit = true
		} else {
			a.Chrome.ExitConfirm = false
		}
		return
	}
	if k == input.KeyBack {
		a.handleBackKey()
		return
	}
	a.dispatchTabKey(ctx, k)
}

func (a *App) handleBackKey() {
	switch a.Chrome.Tab {
	case TabMissions:
		if a.missionStage() != StageMenu {
			if a.snap.Magnetic.CalActive && a.engine != nil {
				_, _ = a.engine.FinishMagCal()
			}
			if a.snap.Gesture.Recording && a.engine != nil {
				_ = a.engine.FinishGestureCapture()
			}
			a.setMissionStage(StageMenu)
			return
		}
	case TabGesture:
		if a.snap.Gesture.Recording && a.engine != nil {
			_ = a.engine.FinishGestureCapture()
		}
	case TabSaved:
		if a.handleSavedBack() {
			return
		}
	case TabShaper:
		if a.Shaper.DualMode {
			a.Shaper.DualMode = false
			return
		}
	case TabHome:
		a.Chrome.ExitConfirm = true
		return
	}
	a.SetTab(TabHome)
}

func (a *App) dispatchTabKey(ctx context.Context, k input.KeyAction) {
	switch a.Chrome.Tab {
	case TabHome:
		a.handleHomeKey(k)
	case TabMissions:
		a.handleMissionsKey(ctx, k)
	case TabHorizon:
		a.handleHorizonKey(k)
	case TabMagnet:
		a.handleMagnetKey(k)
	case TabVibFFT:
		a.handleVibKey(k)
	case TabCompass:
		a.handleCompassKey(k)
	case TabSaved:
		a.handleSavedKey(k)
	case TabSettings:
		a.handleSettingsKey(ctx, k)
	case TabSeismo:
		a.handleSeismoKey(k)
	case TabShaper:
		a.handleShaperKey(ctx, k)
	case TabGForce:
		a.handleGForceKey(k)
	case TabMachines:
		a.handleMachinesKey(k)
	case TabRaw9DoF:
		a.handleRaw9DoFKey(ctx, k)
	case TabKnock:
		a.handleKnockKey(k)
	case TabTapInspect:
		a.handleTapInspectKey(k)
	case TabBioSense:
		a.handleBioSenseKey(k)
	case TabGesture:
		a.handleGestureKey(k)
	}
}

// Render paints the active 320x170 screen onto canvas c.
func (a *App) Render(c *fb.Canvas) {
	if c == nil {
		return
	}
	c.Clear(fb.ColBg)
	a.drawHeader(c)
	a.drawActiveTab(c)
	if a.Chrome.ExitConfirm {
		drawConfirmBanner(c, "Exit IMU Studio? [Enter/Esc=YES]")
	}
	a.drawToast(c)
	if a.Chrome.HelpOpen {
		a.drawHelpModal(c)
	}
}

func (a *App) drawActiveTab(c *fb.Canvas) {
	switch a.Chrome.Tab {
	case TabHome:
		a.drawHome(c)
	case TabMissions:
		a.drawMissions(c)
	case TabHorizon:
		a.drawHorizon(c)
	case TabMagnet:
		a.drawMagnet(c)
	case TabVibFFT:
		a.drawVibFFT(c)
	case TabCompass:
		a.drawCompass(c)
	case TabSaved:
		a.drawSaved(c)
	case TabSettings:
		a.drawSettings(c)
	case TabSeismo:
		a.drawSeismo(c)
	case TabShaper:
		a.drawShaper(c)
	case TabGForce:
		a.drawGForce(c)
	case TabMachines:
		a.drawMachines(c)
	case TabRaw9DoF:
		a.drawRaw9DoF(c)
	case TabKnock:
		a.drawKnock(c)
	case TabTapInspect:
		a.drawTapInspect(c)
	case TabBioSense:
		a.drawBioSense(c)
	case TabGesture:
		a.drawGesture(c)
	}
}
