package imudsp

import (
	"math"
	"math/bits"
)

const (
	magCalMinSamples  = 12
	magCalFullSamples = 80
	magCalMinSpanUT   = 5.0
	magCalTargetOcts  = 6
)

// MagCalibration stores hard-iron offsets and diagonal soft-iron scale factors.
type MagCalibration struct {
	HardIron    [3]float32 `json:"hard_iron"`
	SoftIron    [3]float32 `json:"soft_iron"`
	EarthNormUT float32    `json:"earth_norm_ut"`
	BaseDipDeg  float32    `json:"base_dip_deg"`
	Calibrated  bool       `json:"calibrated"`
	QualityPct  int        `json:"quality_pct"`
}

// DefaultMagCalibration returns an identity uncalibrated magnetic calibration.
func DefaultMagCalibration() MagCalibration {
	return MagCalibration{
		SoftIron:    [3]float32{1, 1, 1},
		EarthNormUT: 48.0,
	}
}

// MagCalibrator performs online min/max 6-octant sphere fitting during Figure-8 sweeps.
type MagCalibrator struct {
	active  bool
	minV    [3]float32
	maxV    [3]float32
	count   int
	octants uint8
}

// Start resets all accumulators and begins a new Figure-8 calibration session.
func (c *MagCalibrator) Start() {
	c.active = true
	c.minV = [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	c.maxV = [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	c.count = 0
	c.octants = 0
}

// Observe ingests one raw magnetometer sample in microtesla (µT).
func (c *MagCalibrator) Observe(mx, my, mz float32) {
	if !c.active {
		c.Start()
	}
	if !isFinite3(mx, my, mz) {
		return
	}
	v := [3]float32{mx, my, mz}
	for i := range 3 {
		if v[i] < c.minV[i] {
			c.minV[i] = v[i]
		}
		if v[i] > c.maxV[i] {
			c.maxV[i] = v[i]
		}
	}
	c.count++
	if c.count >= 6 {
		var oct uint8
		for i := range 3 {
			mid := 0.5 * (c.minV[i] + c.maxV[i])
			if v[i] >= mid {
				oct |= 1 << uint(i)
			}
		}
		c.octants |= 1 << oct
	}
}

// OctantsMask returns the 8-bit coverage bitmask of visited 3D magnetic octants.
func (c *MagCalibrator) OctantsMask() uint8 {
	return c.octants
}

// QualityPct returns a 0..100 calibration completeness score combining 3D octant coverage
// and sample density.
func (c *MagCalibrator) QualityPct() int {
	if c.count == 0 {
		return 0
	}
	minSpan := float32(math.MaxFloat32)
	for i := range 3 {
		span := c.maxV[i] - c.minV[i]
		if span < minSpan {
			minSpan = span
		}
	}
	octCount := bits.OnesCount8(c.octants)
	octScore := min(70, (octCount*70)/magCalTargetOcts)
	cntScore := min(30, (c.count*30)/magCalFullSamples)
	total := min(100, octScore+cntScore)
	if minSpan < magCalMinSpanUT {
		return min(total, 25)
	}
	return total
}

// Finish computes the hard-iron and soft-iron sphere fit parameters and stops recording.
func (c *MagCalibrator) Finish(dipDeg float32) MagCalibration {
	c.active = false
	cal := DefaultMagCalibration()
	if c.count < magCalMinSamples {
		cal.QualityPct = c.QualityPct()
		return cal
	}

	var hard [3]float32
	var radii [3]float32
	var avgR float32
	for i := range 3 {
		hard[i] = 0.5 * (c.maxV[i] + c.minV[i])
		radii[i] = 0.5 * (c.maxV[i] - c.minV[i])
		if radii[i] < 1.0 {
			cal.QualityPct = c.QualityPct()
			return cal
		}
		avgR += radii[i]
	}
	avgR /= 3.0
	if avgR < magCalMinSpanUT {
		cal.QualityPct = c.QualityPct()
		return cal
	}

	var soft [3]float32
	for i := range 3 {
		soft[i] = max(float32(0.5), min(float32(2.0), avgR/radii[i]))
	}
	return MagCalibration{
		HardIron:    hard,
		SoftIron:    soft,
		EarthNormUT: avgR,
		BaseDipDeg:  dipDeg,
		Calibrated:  true,
		QualityPct:  c.QualityPct(),
	}
}

// ApplyMagCalibration subtracts hard-iron offset and multiplies by diagonal soft-iron scale.
func ApplyMagCalibration(raw [3]float32, cal MagCalibration) [3]float32 {
	if !cal.Calibrated {
		return raw
	}
	var out [3]float32
	for i := range 3 {
		s := cal.SoftIron[i]
		if s == 0 {
			s = 1.0
		}
		out[i] = (raw[i] - cal.HardIron[i]) * s
	}
	return out
}

func isFinite3(a, b, c float32) bool {
	return !math.IsNaN(float64(a)) && !math.IsInf(float64(a), 0) &&
		!math.IsNaN(float64(b)) && !math.IsInf(float64(b), 0) &&
		!math.IsNaN(float64(c)) && !math.IsInf(float64(c), 0)
}
