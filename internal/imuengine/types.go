package imuengine

import (
	"time"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

// TelemetrySnapshot holds the latest physical-unit 9-DoF sensor and board readings.
type TelemetrySnapshot struct {
	Timestamp      time.Time  `json:"timestamp"`
	AchievedHz     float32    `json:"achieved_hz"`
	AccelG         [3]float32 `json:"accel_g"`
	DynAccelG      [3]float32 `json:"dyn_accel_g"`
	GyroDegS       [3]float32 `json:"gyro_degs"`
	GyroRadS       [3]float32 `json:"gyro_rads"`
	MagUT          [3]float32 `json:"mag_ut"`
	MagDeltaUT     [3]float32 `json:"mag_delta_ut"`
	MagNormUT      float32    `json:"mag_norm_ut"`
	MagDeltaNormUT float32    `json:"mag_delta_norm_ut"`
	EarthBaseUT    float32    `json:"earth_base_ut"`
	IMUTempC       float32    `json:"imu_temp_c"`
	BoardTempC     float32    `json:"board_temp_c"`
	RailMV         float32    `json:"rail_mv"`
}

// AttitudeSnapshot holds fused 3D orientation, tilt-compensated heading, and level lock state.
type AttitudeSnapshot struct {
	Q              imudsp.Quaternion  `json:"q"`
	Euler          imudsp.EulerAngles `json:"euler"`
	MagHeadingDeg  float32            `json:"mag_heading_deg"`
	TrueHeadingDeg float32            `json:"true_heading_deg"`
	DipDeg         float32            `json:"dip_deg"`
	FieldDistorted bool               `json:"field_distorted"`
	LevelLocked    bool               `json:"level_locked"`
}

// VibrationSnapshot holds 100 Hz vibration FFT spectra, ISO 10816-3 metrics, and ML output.
type VibrationSnapshot struct {
	SpectrumMag     [64]float32       `json:"spectrum_mag"`
	SpectrumX       [64]float32       `json:"spectrum_x"`
	SpectrumY       [64]float32       `json:"spectrum_y"`
	SpectrumZ       [64]float32       `json:"spectrum_z"`
	PeakHold        [64]float32       `json:"peak_hold"`
	Waterfall       [][64]float32     `json:"waterfall,omitempty"`
	WaveX           []float32         `json:"wave_x,omitempty"`
	WaveY           []float32         `json:"wave_y,omitempty"`
	WaveZ           []float32         `json:"wave_z,omitempty"`
	Metrics         imudsp.VibMetrics `json:"metrics"`
	MetricsX        imudsp.VibMetrics `json:"metrics_x"`
	MetricsY        imudsp.VibMetrics `json:"metrics_y"`
	MetricsZ        imudsp.VibMetrics `json:"metrics_z"`
	ML              imuml.VibResult   `json:"ml"`
	PeakHoldEnabled bool              `json:"peak_hold_enabled"`
}

// ShaperRecommendation provides Klipper-style 3D-printer Input Shaper tuning advice.
type ShaperRecommendation struct {
	Axis              string  `json:"axis"`
	DominantHz        float32 `json:"dominant_hz"`
	DampingRatio      float32 `json:"damping_ratio"`
	QFactor           float32 `json:"q_factor"`
	RecommendedShaper string  `json:"recommended_shaper"`
	ShaperFreqHz      float32 `json:"shaper_freq_hz"`
	MaxAccelMMs2      int     `json:"max_accel_mms2"`
	Summary           string  `json:"summary"`
}

// MagneticSnapshot holds 3-axis magnetometer calibration, history, and autoencoder anomaly status.
type MagneticSnapshot struct {
	NormUT         float32                `json:"norm_ut"`
	DeltaNormUT    float32                `json:"delta_norm_ut"`
	EarthBaseUT    float32                `json:"earth_base_ut"`
	Tared          bool                   `json:"tared"`
	Calibrated     bool                   `json:"calibrated"`
	CalQualityPct  int                    `json:"cal_quality_pct"`
	CalActive      bool                   `json:"cal_active"`
	OctantsMask    uint8                  `json:"octants_mask"`
	History        []float32              `json:"history,omitempty"`
	Anomaly        imuml.MagAnomalyResult `json:"anomaly"`
	FieldDistorted bool                   `json:"field_distorted"`
}

// TamperSnapshot holds seismograph STA/LTA state, neural tamper risk, and forensic alerts.
type TamperSnapshot struct {
	Armed           bool                   `json:"armed"`
	STALTA          float32                `json:"sta_lta"`
	STALTATriggered bool                   `json:"sta_lta_triggered"`
	PeakDynG        float32                `json:"peak_dyn_g"`
	ML              imuml.TamperResult     `json:"ml"`
	SeismoHistory   []float32              `json:"seismo_history,omitempty"`
	Events          []imustore.TamperEvent `json:"events,omitempty"`
}

// GForceSnapshot holds live traction-circle acceleration, peaks, trail, and shock events.
type GForceSnapshot struct {
	LatG      float32             `json:"lat_g"`
	LongG     float32             `json:"long_g"`
	TotalG    float32             `json:"total_g"`
	MaxLatG   float32             `json:"max_lat_g"`
	MaxAccG   float32             `json:"max_acc_g"`
	MaxBrkG   float32             `json:"max_brk_g"`
	MaxTotalG float32             `json:"max_total_g"`
	Trail     [][2]float32        `json:"trail,omitempty"`
	Shocks    []imudsp.ShockEvent `json:"shocks,omitempty"`
}

// MachineDrift compares live vibration against one saved MachineProfile baseline.
type MachineDrift struct {
	Name        string  `json:"name"`
	CosineSim   float32 `json:"cosine_sim"`
	RMSDeltaPct float32 `json:"rms_delta_pct"`
	BaseRMSMMs  float32 `json:"base_rms_mms"`
	LiveRMSMMs  float32 `json:"live_rms_mms"`
	PeakHzDelta float32 `json:"peak_hz_delta"`
	Status      string  `json:"status"`
}

// KnockSnapshot holds secret knock enrollment and live rhythm match state.
type KnockSnapshot struct {
	Enrolled      bool      `json:"enrolled"`
	Template      []float32 `json:"template,omitempty"`
	LastIntervals []float32 `json:"last_intervals,omitempty"`
	LastScore     float32   `json:"last_score"`
	Matched       bool      `json:"matched"`
	MatchCount    int       `json:"match_count"`
	Enrolling     bool      `json:"enrolling"`
	LastMatchAt   string    `json:"last_match_at,omitempty"`
}

// HomeVerdict synthesizes an at-a-glance Simple Mode status banner across all sensors.
type HomeVerdict struct {
	Level    string `json:"level"`
	Headline string `json:"headline"`
	Subline  string `json:"subline"`
	TempText string `json:"temp_text"`
	MagText  string `json:"mag_text"`
	VibText  string `json:"vib_text"`
}

// DiagnosisSnapshot provides plain-English actionable guidance per sensor domain.
type DiagnosisSnapshot struct {
	VibAdvice    string `json:"vib_advice"`
	MagAdvice    string `json:"mag_advice"`
	TamperAdvice string `json:"tamper_advice"`
	NextAction   string `json:"next_action"`
}

// BlackBoxSnapshot reports the pre/post-trigger flight-recorder ring state.
type BlackBoxSnapshot struct {
	AutoEnabled   bool   `json:"auto_enabled"`
	Phase         string `json:"phase"`
	Reason        string `json:"reason,omitempty"`
	ProgressPct   int    `json:"progress_pct"`
	AutoSaveCount int    `json:"auto_save_count"`
	LastSavedName string `json:"last_saved_name,omitempty"`
}

// DualShaperSnapshot holds recorded X/Y Input Shaper sweeps and Klipper export status.
type DualShaperSnapshot struct {
	HasX          bool                      `json:"has_x"`
	HasY          bool                      `json:"has_y"`
	AxisX         imustore.ShaperAxisResult `json:"axis_x"`
	AxisY         imustore.ShaperAxisResult `json:"axis_y"`
	MaxAccelMMs2  int                       `json:"max_accel_mms2"`
	ConfigSnippet string                    `json:"config_snippet,omitempty"`
	PrinterOnline bool                      `json:"printer_online"`
	PrinterInfo   string                    `json:"printer_info,omitempty"`
}

// PedometerSnapshot holds step count, walking cadence, and gait symmetry.
type PedometerSnapshot struct {
	Steps       uint32  `json:"steps"`
	CadenceSPM  float32 `json:"cadence_spm"`
	SymmetryPct int     `json:"symmetry_pct"`
}

// StudioEvent is one debounced structured alert emitted on the engine event bus.
type StudioEvent struct {
	ID        uint64  `json:"id"`
	Timestamp string  `json:"timestamp"`
	Kind      string  `json:"kind"`
	Severity  string  `json:"severity"`
	Machine   string  `json:"machine,omitempty"`
	Gesture   string  `json:"gesture,omitempty"`
	Value     float32 `json:"value,omitzero"`
	Detail    string  `json:"detail"`
}

// MoonrakerStatus reports the result of a read-only Moonraker /printer/info probe.
type MoonrakerStatus struct {
	URL             string `json:"url"`
	Online          bool   `json:"online"`
	Hostname        string `json:"hostname,omitempty"`
	State           string `json:"state,omitempty"`
	SoftwareVersion string `json:"software_version,omitempty"`
	Error           string `json:"error,omitempty"`
}

// EngineSnapshot is a race-free, self-contained copy of all imu-studio engine state.
type EngineSnapshot struct {
	Sensor       imudrv.SensorInfo         `json:"sensor"`
	Telemetry    TelemetrySnapshot         `json:"telemetry"`
	Attitude     AttitudeSnapshot          `json:"attitude"`
	Vibration    VibrationSnapshot         `json:"vibration"`
	Shaper       ShaperRecommendation      `json:"shaper"`
	Magnetic     MagneticSnapshot          `json:"magnetic"`
	Tamper       TamperSnapshot            `json:"tamper"`
	GForce       GForceSnapshot            `json:"gforce"`
	Machines     []imustore.MachineProfile `json:"machines,omitempty"`
	Drifts       []MachineDrift            `json:"drifts,omitempty"`
	Knock        KnockSnapshot             `json:"knock"`
	Verdict      HomeVerdict               `json:"verdict"`
	Calibration  imustore.CalibrationFile  `json:"calibration"`
	SimScene     imudrv.SimScene           `json:"sim_scene"`
	AutoBaseDone bool                      `json:"auto_base_done"`
	Diagnosis    DiagnosisSnapshot         `json:"diagnosis"`
	BlackBox     BlackBoxSnapshot          `json:"blackbox"`
	DualShaper   DualShaperSnapshot        `json:"dual_shaper"`
	Pedometer    PedometerSnapshot         `json:"pedometer"`
	Tap          TapSnapshot               `json:"tap"`
	Bio          BioSnapshot               `json:"bio"`
	Gesture      GestureSnapshot           `json:"gesture"`
}
