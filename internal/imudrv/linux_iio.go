package imudrv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultIIORoot is the standard Linux kernel IIO sysfs bus directory.
	DefaultIIORoot = "/sys/bus/iio/devices"

	defaultBMI270AccelScale = float32(0.00059855) // ±2g (9.80665 / 16384)
	defaultBMI270GyroScale  = float32(0.00106526) // ±2000 dps in rad/s
	defaultBMM150MagScaleUT = float32(0.0625)     // 0.000625 Gauss * 100 µT/Gauss
	defaultTempScale        = float32(0.001953125)
	defaultTempOffset       = float32(11776.0)
	defaultRailScale        = float32(1.0)

	magDecimationTicks = 10 // 100 Hz / 10 = 10 Hz
	auxDecimationTicks = 50 // 100 Hz / 50 = 2 Hz
)

// LinuxIIOTransport reads CardputerZero BMI270, BMM150, and M5IOE1 directly from
// unprivileged Linux IIO sysfs using pre-opened file descriptors (zero open/tick).
type LinuxIIOTransport struct {
	mu     sync.Mutex
	closed bool
	info   SensorInfo
	tick   uint64

	accelFD     [3]*os.File
	gyroFD      [3]*os.File
	magFD       [3]*os.File
	imuTempFD   *os.File
	boardTempFD *os.File
	railFD      *os.File

	imuTempScale   float32
	imuTempOffset  float32
	boardTempScale float32
	boardTempOff   float32
	railScale      float32

	lastMagUT      [3]float32
	lastIMUTempC   float32
	lastBoardTempC float32
	lastRailMV     float32
}

// NewLinuxIIOTransport discovers BMI270/BMM150/M5IOE1 under /sys/bus/iio/devices.
func NewLinuxIIOTransport() (*LinuxIIOTransport, error) {
	return NewLinuxIIOTransportWithRoot(DefaultIIORoot)
}

// NewLinuxIIOTransportWithRoot discovers IIO devices under root (injectable for tests).
func NewLinuxIIOTransportWithRoot(root string) (*LinuxIIOTransport, error) {
	accelDir, magDir, auxDir, err := discoverIIODevices(root)
	if err != nil {
		return nil, err
	}
	t := &LinuxIIOTransport{
		info: SensorInfo{
			AccelDev:   filepath.Base(accelDir),
			AccelHz:    readFloatFile(filepath.Join(accelDir, "in_accel_sampling_frequency"), 100.0),
			GyroHz:     readFloatFile(filepath.Join(accelDir, "in_anglvel_sampling_frequency"), 100.0),
			AccelScale: readFloatFile(filepath.Join(accelDir, "in_accel_scale"), defaultBMI270AccelScale),
			GyroScale:  readFloatFile(filepath.Join(accelDir, "in_anglvel_scale"), defaultBMI270GyroScale),
			IsSim:      false,
		},
		imuTempScale:   readFloatFile(filepath.Join(accelDir, "in_temp_scale"), defaultTempScale),
		imuTempOffset:  readFloatFile(filepath.Join(accelDir, "in_temp_offset"), defaultTempOffset),
		boardTempScale: defaultTempScale,
		railScale:      defaultRailScale,
	}

	if err := openAxisFDs(accelDir, "in_accel", &t.accelFD); err != nil {
		_ = t.Close()
		return nil, err
	}
	if err := openAxisFDs(accelDir, "in_anglvel", &t.gyroFD); err != nil {
		_ = t.Close()
		return nil, err
	}
	t.imuTempFD, _ = os.Open(filepath.Join(accelDir, "in_temp_raw"))

	if magDir != "" {
		t.info.MagDev = filepath.Base(magDir)
		t.info.MagHz = readFloatFile(filepath.Join(magDir, "in_magn_sampling_frequency"), 10.0)
		t.info.MagScaleUT = readFloatFile(filepath.Join(magDir, "in_magn_scale"), defaultBMM150MagScaleUT/GaussToMicroTesla) * GaussToMicroTesla
		_ = openAxisFDs(magDir, "in_magn", &t.magFD)
	}
	if auxDir != "" {
		t.info.AuxDev = filepath.Base(auxDir)
		t.openAuxFDs(auxDir)
	}
	return t, nil
}

func (t *LinuxIIOTransport) openAuxFDs(auxDir string) {
	if f, err := os.Open(filepath.Join(auxDir, "in_temp_raw")); err == nil {
		t.boardTempFD = f
		t.boardTempScale = readFloatFile(filepath.Join(auxDir, "in_temp_scale"), 0.001)
		t.boardTempOff = readFloatFile(filepath.Join(auxDir, "in_temp_offset"), 0)
	} else if f, err := os.Open(filepath.Join(auxDir, "in_temp4_raw")); err == nil {
		t.boardTempFD = f
		t.boardTempScale = readFloatFile(filepath.Join(auxDir, "in_temp4_scale"), 1.0)
	}
	v0Scale := readFloatFile(filepath.Join(auxDir, "in_voltage0_scale"), 0)
	if v0Scale > 0 {
		t.railScale = v0Scale
		t.railFD, _ = os.Open(filepath.Join(auxDir, "in_voltage0_raw"))
	} else if f, err := os.Open(filepath.Join(auxDir, "in_voltage5_raw")); err == nil {
		t.railFD = f
		t.railScale = readFloatFile(filepath.Join(auxDir, "in_voltage5_scale"), 1.0)
	}
}

func discoverIIODevices(root string) (accelDir, magDir, auxDir string, err error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", "", "", fmt.Errorf("imudrv: scan %s: %w", root, err)
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "iio:device") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		nameBytes, rerr := os.ReadFile(filepath.Join(dir, "name"))
		if rerr != nil {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(string(nameBytes)))
		switch {
		case strings.Contains(name, "bmi270"):
			accelDir = dir
		case strings.Contains(name, "bmm150"):
			magDir = dir
		case strings.Contains(name, "m5ioe1"):
			auxDir = dir
		}
	}
	if accelDir == "" {
		return "", "", "", fmt.Errorf("imudrv: bmi270 not found under %s", root)
	}
	return accelDir, magDir, auxDir, nil
}

func openAxisFDs(dir, prefix string, out *[3]*os.File) error {
	axes := [3]string{"x", "y", "z"}
	for i, axis := range axes {
		p := filepath.Join(dir, fmt.Sprintf("%s_%s_raw", prefix, axis))
		f, err := os.Open(p)
		if err != nil {
			return fmt.Errorf("imudrv: open %s: %w", p, err)
		}
		out[i] = f
	}
	return nil
}

// IsSim reports false for hardware IIO transport.
func (t *LinuxIIOTransport) IsSim() bool { return false }

// SensorInfo returns discovered IIO device metadata and physical scales.
func (t *LinuxIIOTransport) SensorInfo(ctx context.Context) (SensorInfo, error) {
	if err := ctx.Err(); err != nil {
		return SensorInfo{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info, nil
}

// ReadSample reads accel+gyro on every tick, mag every 10th tick (10 Hz),
// and temp/rail every 50th tick (2 Hz) without opening any files.
func (t *LinuxIIOTransport) ReadSample(ctx context.Context) (RawSample, error) {
	if err := ctx.Err(); err != nil {
		return RawSample{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return RawSample{}, errors.New("imudrv: transport closed")
	}

	var buf [32]byte
	s := RawSample{Timestamp: time.Now()}
	for i := range 3 {
		v, err := readRawInt(t.accelFD[i], &buf)
		if err != nil {
			return RawSample{}, err
		}
		s.AccelMS2[i] = float32(v) * t.info.AccelScale
		g, err := readRawInt(t.gyroFD[i], &buf)
		if err != nil {
			return RawSample{}, err
		}
		s.GyroRadS[i] = float32(g) * t.info.GyroScale
	}

	if t.tick%magDecimationTicks == 0 && t.magFD[0] != nil {
		if t.readMagLocked(&buf) {
			s.MagFresh = true
		}
	}
	s.MagUT = t.lastMagUT

	if t.tick%auxDecimationTicks == 0 {
		t.readAuxLocked(&buf)
	}
	s.IMUTempC = t.lastIMUTempC
	s.BoardTempC = t.lastBoardTempC
	s.RailMV = t.lastRailMV
	t.tick++
	return s, nil
}

func (t *LinuxIIOTransport) readMagLocked(buf *[32]byte) bool {
	for i := range 3 {
		if t.magFD[i] == nil {
			return false
		}
		v, err := readRawInt(t.magFD[i], buf)
		if err != nil {
			return false
		}
		t.lastMagUT[i] = float32(v) * t.info.MagScaleUT
	}
	return true
}

func (t *LinuxIIOTransport) readAuxLocked(buf *[32]byte) {
	if t.imuTempFD != nil {
		if v, err := readRawInt(t.imuTempFD, buf); err == nil {
			tempC := (float32(v) + t.imuTempOffset) * t.imuTempScale
			if tempC > 200 || tempC < -100 {
				tempC /= 1000.0 // Linux IIO ABI reports in_temp in milli-degrees C.
			}
			t.lastIMUTempC = tempC
		}
	}
	if t.boardTempFD != nil {
		if v, err := readRawInt(t.boardTempFD, buf); err == nil {
			tempC := (float32(v) + t.boardTempOff) * t.boardTempScale
			if tempC > 200 || tempC < -100 {
				tempC /= 1000.0
			}
			t.lastBoardTempC = tempC
		}
	}
	if t.railFD != nil {
		if v, err := readRawInt(t.railFD, buf); err == nil && v > 0 {
			t.lastRailMV = float32(v) * t.railScale
		}
	}
}

// Close releases all pre-opened IIO sysfs file descriptors idempotently.
func (t *LinuxIIOTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	for i := range 3 {
		closeIfOpen(&t.accelFD[i])
		closeIfOpen(&t.gyroFD[i])
		closeIfOpen(&t.magFD[i])
	}
	closeIfOpen(&t.imuTempFD)
	closeIfOpen(&t.boardTempFD)
	closeIfOpen(&t.railFD)
	return nil
}

func closeIfOpen(fp **os.File) {
	if *fp != nil {
		_ = (*fp).Close()
		*fp = nil
	}
}

func readRawInt(f *os.File, buf *[32]byte) (int64, error) {
	if f == nil {
		return 0, errors.New("imudrv: nil iio fd")
	}
	n, err := f.ReadAt(buf[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, fmt.Errorf("imudrv: read %s: %w", f.Name(), err)
	}
	val, ok := parseIntBytes(buf[:n])
	if !ok {
		return 0, fmt.Errorf("imudrv: invalid integer in %s", f.Name())
	}
	return val, nil
}

// parseIntBytes parses a signed ASCII integer from a sysfs buffer with 0 allocations.
func parseIntBytes(b []byte) (int64, bool) {
	i := 0
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\r' || b[i] == '\n') {
		i++
	}
	if i >= len(b) {
		return 0, false
	}
	neg := false
	if b[i] == '-' {
		neg = true
		i++
	} else if b[i] == '+' {
		i++
	}
	var val int64
	digits := 0
	for i < len(b) && b[i] >= '0' && b[i] <= '9' {
		val = val*10 + int64(b[i]-'0')
		digits++
		i++
	}
	if digits == 0 {
		return 0, false
	}
	if neg {
		val = -val
	}
	return val, true
}

func readFloatFile(path string, fallback float32) float32 {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fallback
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 32)
	if err != nil {
		return fallback
	}
	return float32(v)
}
