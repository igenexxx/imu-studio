package ui

import (
	"context"
	"fmt"
	"time"

	"imu-studio/internal/fb"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/input"
)

type missionMenuItem struct {
	Kind  MissionKind
	Title string
	Desc  string
	Col   uint16
}

var imuMissionItems = []missionMenuItem{
	{MissionBubbleLevel, "Digital Bubble Level", "1.5s settle tare + +/-0.5d 2D bubble lock", fb.ColEmerald},
	{MissionMagnetFinder, "Metal, Stud & Magnet Finder", "2s room tare + dUT & MagAnomalyAE Z-score", fb.ColAmber},
	{MissionMachineCheck, "Machine / Fan / 3DP Check", "3s multi-FFT -> ISO Grade + Next Action", fb.ColCyan},
	{MissionTamperGuard, "Anti-Theft / Tamper Guard", "4s hands-off settle -> stealth STA/LTA arm", fb.ColRed},
	{MissionCompassCal, "3D Compass Calibration", "Live 8-wedge Figure-8 hard/soft-iron fit", fb.ColCyan},
	{MissionLearnMachine, "Learn Healthy Machine", "3s capture + QWERTY name -> 16D baseline", fb.ColMagenta},
	{MissionTapXRay, "Wall / Tank Tap X-Ray", "Knuckle tap -> IMUTapNet + BMM150 stud", fb.ColAmber},
	{MissionMagicWand, "3D Air Magic Wand", "Air-draw symbol -> GESTURE_MATCH bridge", fb.ColMagenta},
}

type missionSnap struct {
	Cursor         int
	Active         MissionKind
	Stage          MissionStage
	StartedAt      time.Time
	ErrText        string
	LearnedName    string
	LearnedRMS     float32
	LearnedHz      float32
	CalSavedPct    int
	CalSuccess     bool
	NameBuf        string
	PresetIdx      int
	SampledMetrics imudsp.VibMetrics
	HasSampledVib  bool
}

func (a *App) missionSnapshot() missionSnap {
	a.Missions.mu.Lock()
	defer a.Missions.mu.Unlock()
	return missionSnap{
		Cursor:         a.Missions.Cursor,
		Active:         a.Missions.Active,
		Stage:          a.Missions.Stage,
		StartedAt:      a.Missions.StartedAt,
		ErrText:        a.Missions.ErrText,
		LearnedName:    a.Missions.LearnedName,
		LearnedRMS:     a.Missions.LearnedRMS,
		LearnedHz:      a.Missions.LearnedHz,
		CalSavedPct:    a.Missions.CalSavedPct,
		CalSuccess:     a.Missions.CalSuccess,
		NameBuf:        a.Missions.NameBuf,
		PresetIdx:      a.Missions.PresetIdx,
		SampledMetrics: a.Missions.SampledMetrics,
		HasSampledVib:  a.Missions.HasSampledVib,
	}
}

func (a *App) missionStage() MissionStage {
	a.Missions.mu.Lock()
	defer a.Missions.mu.Unlock()
	return a.Missions.Stage
}

func (a *App) setMissionStage(st MissionStage) {
	a.Missions.mu.Lock()
	a.Missions.Stage = st
	a.Missions.mu.Unlock()
}

func (a *App) handleMissionsKey(ctx context.Context, k input.KeyAction) {
	snap := a.missionSnapshot()
	if snap.Stage != StageMenu {
		a.handleActiveMissionKey(ctx, snap, k)
		return
	}
	n := len(imuMissionItems)
	switch k {
	case input.KeyUp:
		a.Missions.mu.Lock()
		a.Missions.Cursor = (a.Missions.Cursor + n - 1) % n
		a.Missions.mu.Unlock()
	case input.KeyDown:
		a.Missions.mu.Lock()
		a.Missions.Cursor = (a.Missions.Cursor + 1) % n
		a.Missions.mu.Unlock()
	case input.KeyEnter, input.KeySoft4:
		a.openMissionReady(imuMissionItems[snap.Cursor%n].Kind)
	case input.KeySoft5:
		a.SetTab(TabHorizon)
	case input.KeySoft6:
		a.SetTab(TabVibFFT)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawMissions(c *fb.Canvas) {
	snap := a.missionSnapshot()
	if snap.Stage == StageMenu {
		a.drawMissionsMenu(c, snap)
		return
	}
	a.drawActiveMission(c, snap)
}

func (a *App) drawMissionsMenu(c *fb.Canvas, snap missionSnap) {
	c.FillRect(6, 19, 308, 14, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 14, fb.ColBorder)
	grade := nonEmptyGrade(a.snap.Vibration.Metrics.ISOGrade)
	strip := fmt.Sprintf("8 WIZARDS | ISO:%s | CAL:%d%% | BASE:%d",
		grade, a.snap.Magnetic.CalQualityPct, len(a.snap.Machines))
	c.DrawText(10, 22, truncate(strip, 49), fb.ColEmerald, 1)

	const (
		vis   = 4
		rowH  = 25
		rowY0 = 37
	)
	n := len(imuMissionItems)
	cur := snap.Cursor % n
	start := 0
	if cur >= vis {
		start = cur - vis + 1
	}
	for i := range min(vis, n-start) {
		idx := start + i
		it := imuMissionItems[idx]
		y := rowY0 + i*rowH
		sel := idx == cur
		bg, border := fb.ColSurface, fb.ColBorder
		if sel {
			bg, border = fb.ColNavActive, it.Col
		}
		c.FillRect(6, y, 308, rowH-2, bg)
		c.DrawRect(6, y, 308, rowH-2, border)
		prefix := fmt.Sprintf("%d. ", idx+1)
		if sel {
			prefix = fmt.Sprintf(">%d ", idx+1)
		}
		c.DrawText(10, y+3, truncate(prefix+it.Title, 47), it.Col, 1)
		c.DrawText(22, y+13, truncate(it.Desc, 46), fb.ColMuted, 1)
	}
	a.drawNavBarStyled(c, [5]string{"START", "HORZ", "FFT", "", "HOME"}, [5]uint16{fb.ColEmerald, fb.ColCyan, fb.ColCyan, 0, 0})
}

func (a *App) drawActiveMission(c *fb.Canvas, snap missionSnap) {
	switch snap.Stage {
	case StageReady:
		a.drawMissionReady(c, snap)
		return
	case StageRunning:
		a.drawMissionRunning(c, snap)
		return
	case StageNaming:
		a.drawMissionNaming(c, snap)
		return
	}
	if snap.ErrText != "" {
		c.FillRect(10, 40, 300, 72, fb.ColSurface)
		c.DrawRect(10, 40, 300, 72, fb.ColRed)
		c.DrawTextCentered(160, 58, "MISSION FAILED", fb.ColRed, 1)
		c.DrawTextCentered(160, 78, truncate(asciiClean(snap.ErrText), 46), fb.ColMuted, 1)
		a.drawNavBar(c, [5]string{"RETRY", "", "", "", "BACK"})
		return
	}
	switch snap.Active {
	case MissionBubbleLevel:
		a.drawMissionLevelDone(c)
	case MissionMagnetFinder:
		a.drawMissionMagnetDone(c)
	case MissionMachineCheck:
		a.drawMissionMachineDone(c, snap)
	case MissionTamperGuard:
		a.drawMissionTamperDone(c)
	case MissionCompassCal:
		a.drawMissionCompassCalDone(c, snap)
	case MissionLearnMachine:
		a.drawMissionLearnDone(c, snap)
	case MissionTapXRay:
		a.drawMissionTapXRayDone(c)
	case MissionMagicWand:
		a.drawMissionMagicWandDone(c)
	}
}
