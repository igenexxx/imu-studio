package imuengine

import (
	"context"
	"sync"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

const (
	sampleRingCap        = 256
	waterfallRowsCap     = 24
	waveDisplayCap       = 64
	magHistoryCap        = 60
	magStatWindowCap     = 16
	seismoHistoryCap     = 60
	gforceTrailCap       = 32
	gforceShocksCap      = 20
	fftStrideTicks       = 16
	tamperDecimateTicks  = 5
	tamperDebounceSec    = 3.0
	gyroCalSampleCount   = 40
	defaultEarthBaseUT   = float32(48.0)
	fieldDistortDeltaUT  = float32(15.0)
	fieldDistortMinUT    = float32(15.0)
	fieldDistortMaxUT    = float32(85.0)
	levelLockThresholdDg = float32(0.5)
	radToDegF32          = float32(180.0 / 3.14159265358979323846)
)

type engineDeps struct {
	tr         imudrv.Transport
	suite      *imuml.Suite
	captures   *imustore.CaptureStore
	machines   *imustore.MachineStore
	tamperLog  *imustore.JSONLLogStore[imustore.TamperEvent]
	calPath    string
	exportsDir string
}

type dspState struct {
	ahrs   *imudsp.MadgwickAHRS
	fft    *imudsp.FFTPlan
	magCal *imudsp.MagCalibrator
	stalta *imudsp.STALTADetector
	shock  *imudsp.ShockDetector
	knock  *imudsp.KnockMatcher
	pedo   *imudsp.StepCounter
}

type telemetryState struct {
	cfg          config.Settings
	cal          imustore.CalibrationFile
	sensor       imudrv.SensorInfo
	simScene     imudrv.SimScene
	latest       TelemetrySnapshot
	attitude     AttitudeSnapshot
	sampleRing   [sampleRingCap]imustore.SamplePoint
	sampleHead   int
	sampleCount  int
	tickCount    uint64
	simTimeSec   float64
	prevTickTime time.Time
	prevDynG     [3]float32
	hasPrevDyn   bool
	autoBaseDone bool
}

type vibState struct {
	axRing    [imudsp.FFTSize]float32
	ayRing    [imudsp.FFTSize]float32
	azRing    [imudsp.FFTSize]float32
	gNormRing [imudsp.FFTSize]float32
	ringIdx   int
	ringCount int
	ranOnce   bool
	snapshot  VibrationSnapshot
	shaper    ShaperRecommendation
	drifts    []MachineDrift
	waterfall [waterfallRowsCap][imudsp.FFTBins]float32
	wfHead    int
	wfCount   int
}

type magState struct {
	snapshot    MagneticSnapshot
	tareVec     [3]float32
	tared       bool
	calActive   bool
	prevMag     [3]float32
	hasPrevMag  bool
	normHist    [magStatWindowCap]float32
	normIdx     int
	normCount   int
	headHist    [magStatWindowCap]float32
	headIdx     int
	headCount   int
	deltaHist   [magHistoryCap]float32
	deltaIdx    int
	deltaCount  int
	peakDeltaUT float32
}

type tamperState struct {
	ring        imuml.TamperWindowRing
	snapshot    TamperSnapshot
	seismoHist  [seismoHistoryCap]float32
	seismoIdx   int
	seismoCount int
	lastLogSec  float64
	hasLogged   bool
	events      []imustore.TamperEvent
}

type gforceState struct {
	snapshot   GForceSnapshot
	trail      [gforceTrailCap][2]float32
	trailIdx   int
	trailCount int
	shocks     []imudsp.ShockEvent
}

type knockState struct {
	snapshot    KnockSnapshot
	knockTimeMs int64
}

type mlWorkspaces struct {
	vibWS      imuml.VibWorkspace
	tamperWS   imuml.TamperWorkspace
	magWS      imuml.MagWorkspace
	vibSpec    [imuml.VibChannels * imuml.VibBins]float32
	tamperIn   [imuml.TamperChannels * imuml.TamperSeqLen]float32
	magFeat    [imuml.MagFeatDim]float32
	fftScratch [imudsp.FFTSize]float32
	fftGyro    [imudsp.FFTBins]float32
}

type lifecycleState struct {
	mu        sync.RWMutex
	ioMu      sync.Mutex
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	running   bool
	verdict   HomeVerdict
	diagnosis DiagnosisSnapshot
}

// Engine orchestrates 100 Hz IMU acquisition, zero-alloc DSP, INT8 neural inference,
// calibration, baselines, tamper logging, and sandboxed storage.
type Engine struct {
	deps   engineDeps
	dsp    dspState
	tel    telemetryState
	vib    vibState
	mag    magState
	tamper tamperState
	gforce gforceState
	knock  knockState
	ml     mlWorkspaces
	base   autoBaselineState
	bb     blackBoxState
	events eventBusState
	shaper dualShaperState
	edc    edcLabsState
	life   lifecycleState
}

// NewEngine constructs an Engine with injected transport, ML suite, stores, and settings.
func NewEngine(
	tr imudrv.Transport,
	suite *imuml.Suite,
	captures *imustore.CaptureStore,
	machines *imustore.MachineStore,
	tamperLog *imustore.JSONLLogStore[imustore.TamperEvent],
	calPath, exportsDir string,
	cfg config.Settings,
) *Engine {
	cfg.Sanitize()
	cal, _ := imustore.LoadCalibration(calPath)
	if cal.Mag.EarthNormUT <= 0 {
		cal.Mag.EarthNormUT = defaultEarthBaseUT
	}

	ahrs := imudsp.NewMadgwickAHRS(imudsp.DefaultMadgwickBeta)
	ahrs.TareRoll = cal.TareRoll
	ahrs.TarePitch = cal.TarePitch

	e := &Engine{
		deps: engineDeps{
			tr: tr, suite: suite, captures: captures,
			machines: machines, tamperLog: tamperLog,
			calPath: calPath, exportsDir: exportsDir,
		},
		dsp: dspState{
			ahrs:   ahrs,
			fft:    imudsp.NewFFTPlan(),
			magCal: &imudsp.MagCalibrator{},
			stalta: imudsp.NewSTALTADetector(0),
			shock:  imudsp.NewShockDetector(0),
			knock:  imudsp.NewKnockMatcher(0),
			pedo:   imudsp.NewStepCounter(),
		},
		tel: telemetryState{
			cfg: cfg,
			cal: cal,
			latest: TelemetrySnapshot{
				EarthBaseUT: cal.Mag.EarthNormUT,
			},
			attitude: AttitudeSnapshot{
				Q:           ahrs.Q,
				LevelLocked: true,
			},
		},
		vib: vibState{
			snapshot: VibrationSnapshot{
				Metrics:         imudsp.ComputeVibMetrics(nil, float32(cfg.SampleRateHz)),
				PeakHoldEnabled: true,
			},
			shaper: RecommendInputShaper("X", imudsp.VibMetrics{}),
		},
		mag: magState{
			snapshot: MagneticSnapshot{
				EarthBaseUT:   cal.Mag.EarthNormUT,
				Calibrated:    cal.Mag.Calibrated,
				CalQualityPct: cal.Mag.QualityPct,
			},
		},
		bb: blackBoxState{
			ring: imudsp.NewPreTriggerRing(),
		},
		events: newEventBusState(),
		edc:    newEDCLabsState(),
		life: lifecycleState{
			verdict: HomeVerdict{
				Level:    "OK",
				Headline: "Sensors Ready",
				Subline:  "Waiting for first IMU samples",
			},
			diagnosis: DiagnoseSnapshot(VibrationSnapshot{}, MagneticSnapshot{}, TamperSnapshot{}, RecommendInputShaper("X", imudsp.VibMetrics{})),
		},
	}

	if machines != nil {
		if tpl := machines.SecretKnock(); len(tpl) > 0 {
			e.knock.snapshot.Enrolled = true
			e.knock.snapshot.Template = tpl
		}
	}
	if tamperLog != nil {
		e.tamper.events = tamperLog.List(imustore.MaxLogEntries)
	}
	if tr != nil {
		if info, err := tr.SensorInfo(context.Background()); err == nil {
			e.tel.sensor = info
		}
		if sc, ok := tr.(interface{ Scene() imudrv.SimScene }); ok {
			e.tel.simScene = sc.Scene()
		}
	}
	return e
}
