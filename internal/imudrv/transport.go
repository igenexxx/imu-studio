package imudrv

import (
	"context"
	"time"
)

const (
	// GravityMS2 is standard gravitational acceleration in m/s^2.
	GravityMS2 = float32(9.80665)
	// GaussToMicroTesla converts Linux IIO BMM150 Gauss units to microtesla (µT).
	GaussToMicroTesla = float32(100.0)
)

// SensorInfo describes detected or simulated CardputerZero IMU hardware nodes and scales.
type SensorInfo struct {
	AccelDev   string  `json:"accel_dev"`
	MagDev     string  `json:"mag_dev"`
	AuxDev     string  `json:"aux_dev,omitempty"`
	AccelHz    float32 `json:"accel_hz"`
	GyroHz     float32 `json:"gyro_hz"`
	MagHz      float32 `json:"mag_hz"`
	AccelScale float32 `json:"accel_scale"`
	GyroScale  float32 `json:"gyro_scale"`
	MagScaleUT float32 `json:"mag_scale_ut"`
	IsSim      bool    `json:"is_sim"`
}

// RawSample holds one physical-unit sample read from BMI270 + BMM150 + M5IOE1.
type RawSample struct {
	Timestamp  time.Time  `json:"timestamp"`
	AccelMS2   [3]float32 `json:"accel_ms2"`
	GyroRadS   [3]float32 `json:"gyro_rads"`
	MagUT      [3]float32 `json:"mag_ut"`
	IMUTempC   float32    `json:"imu_temp_c"`
	BoardTempC float32    `json:"board_temp_c"`
	RailMV     float32    `json:"rail_mv"`
	MagFresh   bool       `json:"mag_fresh"`
}

// Transport abstracts CardputerZero Linux IIO hardware vs. deterministic SIM waveforms.
type Transport interface {
	SensorInfo(ctx context.Context) (SensorInfo, error)
	ReadSample(ctx context.Context) (RawSample, error)
	Close() error
	IsSim() bool
}
