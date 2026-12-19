package ui

import (
	"sync"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imustore"
)

// Tab identifies the active screen in imu-studio.
type Tab int

const (
	TabHome Tab = iota
	TabMissions
	TabHorizon
	TabMagnet
	TabVibFFT
	TabCompass
	TabSaved
	TabSettings
	TabSeismo
	TabShaper
	TabGForce
	TabMachines
	TabRaw9DoF
	TabKnock
	TabTapInspect
	TabBioSense
	TabGesture
)

// Title returns the header breadcrumb title for each screen.
func (t Tab) Title() string {
	switch t {
	case TabMissions:
		return "< QUICK MISSIONS"
	case TabHorizon:
		return "< 3D HORIZON"
	case TabMagnet:
		return "< MAGNET FINDER"
	case TabVibFFT:
		return "< VIBRATION FFT"
	case TabCompass:
		return "< 3D COMPASS"
	case TabSaved:
		return "< SAVED & CSV"
	case TabSettings:
		return "< SETTINGS"
	case TabSeismo:
		return "< SEISMOGRAPH"
	case TabShaper:
		return "< INPUT SHAPER"
	case TabGForce:
		return "< G-FORCE DYNO"
	case TabMachines:
		return "< MACHINE DRIFT"
	case TabRaw9DoF:
		return "< RAW 9-DOF"
	case TabKnock:
		return "< SECRET KNOCK"
	case TabTapInspect:
		return "< TAP X-RAY"
	case TabBioSense:
		return "< BIO & TREMOR"
	case TabGesture:
		return "< 3D MAGIC WAND"
	default:
		return "IMU STUDIO"
	}
}

// ChromeState holds header overlays, toast notifications, help modal, and exit confirm.
type ChromeState struct {
	Tab         Tab
	SimMode     bool
	ToastText   string
	ToastCol    uint16
	ToastTicks  int
	HelpOpen    bool
	HelpPage    int
	ExitConfirm bool
}

// HomeState tracks the Home menu cursor and scroll window.
type HomeState struct {
	Cursor int
	Scroll int
}

// HorizonView selects one of the 4 visualizations in TabHorizon.
type HorizonView int

const (
	HorizonArtificial HorizonView = iota
	HorizonBubble
	HorizonTiltBars
	HorizonCube
)

// Label returns the short badge label for HorizonView.
func (v HorizonView) Label() string {
	switch v {
	case HorizonBubble:
		return "BUBBLE"
	case HorizonTiltBars:
		return "TILT"
	case HorizonCube:
		return "CUBE"
	default:
		return "HORIZ"
	}
}

// HorizonState tracks active visualization mode on the 3D Horizon screen.
type HorizonState struct {
	View HorizonView
}

// MagnetState tracks Geiger audio cadence for the Metal & Magnet Finder screen.
type MagnetState struct {
	LastBeepAt time.Time
}

// VibView selects one of the 3 visualizations in TabVibFFT.
type VibView int

const (
	VibViewSpectrum VibView = iota
	VibViewWave
	VibViewWaterfall
)

// Label returns the short badge label for VibView.
func (v VibView) Label() string {
	switch v {
	case VibViewWave:
		return "WAVE"
	case VibViewWaterfall:
		return "FALL"
	default:
		return "FFT"
	}
}

// VibAxis selects which acceleration axis is plotted in Vibration FFT & Shaper views.
type VibAxis int

const (
	VibAxisMag VibAxis = iota
	VibAxisX
	VibAxisY
	VibAxisZ
)

// Label returns the short axis name.
func (a VibAxis) Label() string {
	switch a {
	case VibAxisX:
		return "X"
	case VibAxisY:
		return "Y"
	case VibAxisZ:
		return "Z"
	default:
		return "MAG"
	}
}

// VibState tracks selected FFT view mode and axis.
type VibState struct {
	View VibView
	Axis VibAxis
}

// CompassState tracks live calibration overlay flag on the 3D Compass screen.
type CompassState struct {
	CalBanner bool
}

// MissionKind identifies one of the 8 Guided Quick Missions.
type MissionKind int

const (
	MissionBubbleLevel MissionKind = iota
	MissionMagnetFinder
	MissionMachineCheck
	MissionTamperGuard
	MissionCompassCal
	MissionLearnMachine
	MissionTapXRay
	MissionMagicWand
)

// MissionStage tracks the 3-step guided wizard lifecycle.
type MissionStage int

const (
	StageMenu MissionStage = iota
	StageReady
	StageRunning
	StageNaming
	StageDone
)

// MissionState stores thread-safe state for the 6 Quick Missions wizards.
type MissionState struct {
	mu             sync.Mutex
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

// SavedReplayView selects one of the 3 visualizations in the Saved Capture Replay Viewer.
type SavedReplayView int

const (
	ReplayFFT SavedReplayView = iota
	ReplayWave
	ReplayGG
)

// Label returns the short softkey badge label for SavedReplayView.
func (v SavedReplayView) Label() string {
	switch v {
	case ReplayWave:
		return "WAVE"
	case ReplayGG:
		return "G-G"
	default:
		return "FFT"
	}
}

// ReplayAnalysis caches computed FFT, waveforms, and G-G points for one saved capture.
type ReplayAnalysis struct {
	Record       imustore.CaptureRecord
	Spectrum     [imudsp.FFTBins]float32
	Metrics      imudsp.VibMetrics
	WaveX        []float32
	WaveY        []float32
	WaveZ        []float32
	GGPoints     [][2]float32
	MaxG         float32
	SampleRateHz float32
}

// SavedState tracks saved .imujson captures, multi-select marks, action sheet, replay, and delete confirm.
type SavedState struct {
	Items         []imustore.CaptureRecord
	Cursor        int
	Selected      map[string]bool
	ActionOpen    bool
	ActionCursor  int
	ReplayOpen    bool
	ReplayView    SavedReplayView
	ReplayCache   *ReplayAnalysis
	ConfirmDelete bool
}

// SettingsState tracks Settings screen cursor and config persistence path.
type SettingsState struct {
	Settings   config.Settings
	ConfigPath string
	Cursor     int
}

// SeismoState tracks tamper alert audio debounce.
type SeismoState struct {
	LastAlertAt time.Time
}

// ShaperState tracks selected printer axis (X/Y/Z) and Dual-Axis K1C mode on TabShaper.
type ShaperState struct {
	AxisIdx  int // 0=X, 1=Y, 2=Z
	DualMode bool
}

// AxisLabel returns the single-letter axis name for ShaperState.
func (s ShaperState) AxisLabel() string {
	switch s.AxisIdx % 3 {
	case 1:
		return "Y"
	case 2:
		return "Z"
	default:
		return "X"
	}
}

// GForceState tracks G-G friction circle scale (1.0g vs 2.0g).
type GForceState struct {
	Scale2G bool
}

// MachinesState tracks cursor and confirm state on the Machine Baseline Drift screen.
type MachinesState struct {
	Cursor     int
	LearnCount int
}

// RawState tracks last gyro bias calibration status.
type RawState struct {
	Calibrating bool
}

// KnockState tracks UI feedback state for Secret Knock Rhythm Lab.
type KnockState struct {
	LastCount int
}
