package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func missionRunDuration(kind MissionKind) time.Duration {
	switch kind {
	case MissionBubbleLevel:
		return 1500 * time.Millisecond
	case MissionMagnetFinder:
		return 2000 * time.Millisecond
	case MissionMachineCheck, MissionLearnMachine:
		return 3000 * time.Millisecond
	case MissionTamperGuard:
		return 4000 * time.Millisecond
	default:
		return 0
	}
}

func (a *App) openMissionReady(kind MissionKind) {
	a.Missions.mu.Lock()
	a.Missions.Active = kind
	a.Missions.Stage = StageReady
	a.Missions.ErrText = ""
	a.Missions.CalSuccess = false
	a.Missions.HasSampledVib = false
	a.Missions.mu.Unlock()
}

func (a *App) startMission(_ context.Context, kind MissionKind) {
	a.Missions.mu.Lock()
	a.Missions.Active = kind
	a.Missions.Stage = StageRunning
	a.Missions.StartedAt = time.Now()
	a.Missions.ErrText = ""
	a.Missions.CalSuccess = false
	a.Missions.HasSampledVib = false
	a.Missions.mu.Unlock()

	if a.engine == nil {
		a.setMissionError("IMU engine unavailable")
		return
	}
	switch kind {
	case MissionCompassCal:
		a.engine.StartMagCal()
		a.RefreshSnapshot()
	case MissionTapXRay:
		a.engine.ResetTap()
		a.RefreshSnapshot()
	case MissionMagicWand:
		a.engine.StartGestureCapture()
		a.RefreshSnapshot()
	}
}

// tickMissions advances any running timed or trigger-driven mission once complete.
func (a *App) tickMissions() {
	snap := a.missionSnapshot()
	if snap.Stage != StageRunning || snap.Active == MissionCompassCal {
		return
	}
	if a.tickMissionV03(snap) {
		return
	}
	dur := missionRunDuration(snap.Active)
	if dur > 0 && time.Since(snap.StartedAt) >= dur {
		a.completeRunningMission(snap.Active)
	}
}

func (a *App) completeRunningMission(kind MissionKind) {
	if a.engine == nil {
		a.setMissionError("IMU engine unavailable")
		return
	}
	switch kind {
	case MissionBubbleLevel:
		_ = a.engine.TareAttitude()
		a.snap = a.engine.Snapshot()
		a.setMissionStage(StageDone)
	case MissionMagnetFinder:
		a.engine.TareMagnetic()
		a.snap = a.engine.Snapshot()
		a.setMissionStage(StageDone)
	case MissionMachineCheck:
		metrics, _ := a.engine.SampleAveragedVib()
		a.snap = a.engine.Snapshot()
		a.Missions.mu.Lock()
		a.Missions.SampledMetrics = metrics
		a.Missions.HasSampledVib = true
		a.Missions.Stage = StageDone
		a.Missions.mu.Unlock()
	case MissionTamperGuard:
		a.Set.Settings.TamperSound = false
		a.engine.UpdateSettings(a.Set.Settings)
		a.engine.SetTamperArmed(true)
		a.snap = a.engine.Snapshot()
		a.setMissionStage(StageDone)
	case MissionLearnMachine:
		metrics, _ := a.engine.SampleAveragedVib()
		a.snap = a.engine.Snapshot()
		a.Missions.mu.Lock()
		a.Missions.SampledMetrics = metrics
		a.Missions.HasSampledVib = true
		idx := a.Missions.PresetIdx % len(machineNamePresets)
		a.Missions.NameBuf = machineNamePresets[idx]
		a.Missions.Stage = StageNaming
		a.Missions.mu.Unlock()
	}
}

func (a *App) saveNamedMachine() {
	if a.engine == nil {
		a.setMissionError("IMU engine unavailable")
		return
	}
	a.Missions.mu.Lock()
	name := strings.TrimSpace(a.Missions.NameBuf)
	a.Missions.mu.Unlock()
	if name == "" {
		a.Machines.LearnCount++
		name = fmt.Sprintf("Machine_%d", max(a.Machines.LearnCount, len(a.snap.Machines)+1))
	}
	prof, metrics, err := a.engine.LearnMachineWithMetrics(name)
	if err != nil {
		a.setMissionError(err.Error())
		return
	}
	a.snap = a.engine.Snapshot()
	a.Missions.mu.Lock()
	a.Missions.LearnedName = prof.Name
	a.Missions.LearnedRMS = metrics.RMSVelMMs
	a.Missions.LearnedHz = metrics.PeakFreqHz
	a.Missions.Stage = StageDone
	a.Missions.mu.Unlock()
	a.showToast("Saved baseline "+truncate(prof.Name, 20), fb.ColEmerald)
}

func (a *App) learnMachineFromMission() {
	if a.engine == nil {
		a.setMissionError("IMU engine unavailable")
		return
	}
	a.Machines.LearnCount++
	name := fmt.Sprintf("Machine_%d", max(a.Machines.LearnCount, len(a.snap.Machines)+1))
	prof, metrics, err := a.engine.LearnMachineWithMetrics(name)
	if err != nil {
		a.setMissionError(err.Error())
		return
	}
	a.snap = a.engine.Snapshot()
	a.Missions.mu.Lock()
	a.Missions.LearnedName = prof.Name
	a.Missions.LearnedRMS = metrics.RMSVelMMs
	a.Missions.LearnedHz = metrics.PeakFreqHz
	a.Missions.Stage = StageDone
	a.Missions.mu.Unlock()
}

func (a *App) setMissionError(msg string) {
	a.Missions.mu.Lock()
	a.Missions.ErrText = msg
	a.Missions.Stage = StageDone
	a.Missions.mu.Unlock()
}

func (a *App) finishCompassCalMission() {
	if a.engine == nil {
		a.setMissionStage(StageMenu)
		return
	}
	res, err := a.engine.FinishMagCal()
	a.snap = a.engine.Snapshot()
	a.Missions.mu.Lock()
	a.Missions.CalSavedPct = res.QualityPct
	a.Missions.CalSuccess = res.Calibrated && err == nil
	if err != nil {
		a.Missions.ErrText = err.Error()
	}
	a.Missions.Stage = StageDone
	a.Missions.mu.Unlock()
}

func (a *App) handleActiveMissionKey(ctx context.Context, snap missionSnap, k input.KeyAction) {
	if snap.Stage == StageNaming {
		a.handleMissionNamingKey(ctx, k)
		return
	}
	if k == input.KeySoft8 {
		if snap.Active == MissionCompassCal && snap.Stage == StageRunning && a.engine != nil {
			_, _ = a.engine.FinishMagCal()
		}
		if snap.Active == MissionMagicWand && snap.Stage == StageRunning && a.engine != nil {
			_ = a.engine.FinishGestureCapture()
		}
		a.setMissionStage(StageMenu)
		return
	}
	if snap.Stage == StageReady {
		if k == input.KeyEnter || k == input.KeySoft4 {
			a.startMission(ctx, snap.Active)
		}
		return
	}
	if snap.Stage == StageRunning {
		if a.handleMissionV03RunningKey(snap, k) {
			return
		}
		if snap.Active == MissionCompassCal {
			if k == input.KeySoft4 || k == input.KeyEnter {
				a.finishCompassCalMission()
			}
		} else if k == input.KeySoft5 {
			a.completeRunningMission(snap.Active)
		}
		return
	}
	if snap.ErrText != "" {
		if k == input.KeySoft4 || k == input.KeyEnter {
			a.startMission(ctx, snap.Active)
		}
		return
	}

	switch snap.Active {
	case MissionBubbleLevel:
		a.handleMissionLevelKey(k)
	case MissionMagnetFinder:
		a.handleMissionMagnetKey(k)
	case MissionMachineCheck:
		a.handleMissionMachineKey(k)
	case MissionTamperGuard:
		a.handleMissionTamperKey(k)
	case MissionCompassCal:
		a.handleMissionCompassCalKey(ctx, k)
	case MissionLearnMachine:
		a.handleMissionLearnKey(ctx, k)
	case MissionTapXRay:
		a.handleMissionTapXRayKey(ctx, k)
	case MissionMagicWand:
		a.handleMissionMagicWandKey(ctx, k)
	}
}

func (a *App) handleMissionLevelKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			_ = a.engine.TareAttitude()
			a.RefreshSnapshot()
			a.showToast("Level tared to 0.0 deg", fb.ColEmerald)
		}
	case input.KeySoft5:
		a.Horizon.View = HorizonBubble
		a.SetTab(TabHorizon)
	case input.KeySoft6:
		a.cycleMountPreset()
	}
}

func (a *App) handleMissionMagnetKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4:
		if a.engine != nil {
			a.engine.TareMagnetic()
			a.RefreshSnapshot()
			a.showToast("Earth field zeroed", fb.ColCyan)
		}
	case input.KeySoft5, input.KeyEnter:
		a.SetTab(TabMagnet)
	}
}

func (a *App) handleMissionMachineKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		a.SetTab(TabVibFFT)
	case input.KeySoft5:
		a.SetTab(TabShaper)
	case input.KeySoft6:
		if a.engine != nil {
			a.learnMachineFromMission()
			a.showToast("Machine baseline learned", fb.ColEmerald)
		}
	}
}

func (a *App) handleMissionTamperKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		a.SetTab(TabSeismo)
	case input.KeySoft5:
		if a.engine != nil {
			a.engine.SetTamperArmed(false)
			a.RefreshSnapshot()
			a.showToast("Tamper Guard disarmed", fb.ColAmber)
		}
	}
}

func (a *App) handleMissionCompassCalKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		a.SetTab(TabCompass)
	case input.KeySoft5:
		a.startMission(ctx, MissionCompassCal)
	}
}

func (a *App) handleMissionLearnKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		a.SetTab(TabMachines)
	case input.KeySoft5:
		a.openMissionReady(MissionLearnMachine)
	}
}
