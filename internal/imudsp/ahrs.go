package imudsp

import (
	"math"

	"imu-studio/internal/config"
)

const (
	// DefaultMadgwickBeta is the standard gradient-descent fusion gain.
	DefaultMadgwickBeta = float32(0.08)
	radToDeg            = 180.0 / math.Pi
	degToRad            = math.Pi / 180.0
)

// Quaternion represents a unit orientation quaternion (W + Xi + Yj + Zk).
type Quaternion struct {
	W, X, Y, Z float32
}

// EulerAngles holds aerospace ZYX Roll, Pitch, and Yaw in degrees.
type EulerAngles struct {
	RollDeg  float32
	PitchDeg float32
	YawDeg   float32
}

// MadgwickAHRS performs zero-allocation 6-DoF and 9-DoF sensor fusion.
type MadgwickAHRS struct {
	Q           Quaternion
	Beta        float32
	TareRoll    float32
	TarePitch   float32
	initialized bool
}

// NewMadgwickAHRS constructs a Madgwick filter that snap-aligns to gravity on
// its first valid accelerometer sample, preventing startup dynamic-accel spikes.
func NewMadgwickAHRS(beta float32) *MadgwickAHRS {
	if beta <= 0 || math.IsNaN(float64(beta)) || math.IsInf(float64(beta), 0) {
		beta = DefaultMadgwickBeta
	}
	return &MadgwickAHRS{
		Q:    Quaternion{W: 1},
		Beta: beta,
	}
}

// Reset restores identity orientation and re-arms first-sample gravity snap-alignment.
func (m *MadgwickAHRS) Reset() {
	m.Q = Quaternion{W: 1}
	m.initialized = false
}

// initFromAccel snaps the orientation quaternion to align GravityVectorG() with
// the measured stationary acceleration vector on the very first valid sample.
func (m *MadgwickAHRS) initFromAccel(ax, ay, az float32) bool {
	if m.initialized {
		return false
	}
	invNorm, ok := invSqrt3(ax, ay, az)
	if !ok {
		return false
	}
	m.Q = alignGravityQuaternion(ax*invNorm, ay*invNorm, az*invNorm)
	m.initialized = true
	return true
}

func alignGravityQuaternion(ux, uy, uz float32) Quaternion {
	if uz <= -0.999999 {
		return Quaternion{X: 1}
	}
	q0 := float32(math.Sqrt(float64(1.0+uz) * 0.5))
	inv2q0 := float32(0.5) / q0
	return Quaternion{
		W: q0,
		X: uy * inv2q0,
		Y: -ux * inv2q0,
		Z: 0,
	}
}

// Update6DoF fuses gyroscope (rad/s) and accelerometer (any unit, normalized) over dt seconds.
// Strictly 0 B/op, 0 allocs/op.
func (m *MadgwickAHRS) Update6DoF(gx, gy, gz, ax, ay, az, dt float32) {
	if dt <= 0 {
		return
	}
	if m.initFromAccel(ax, ay, az) {
		return
	}
	q0, q1, q2, q3 := m.Q.W, m.Q.X, m.Q.Y, m.Q.Z
	qDot1 := 0.5 * (-q1*gx - q2*gy - q3*gz)
	qDot2 := 0.5 * (q0*gx + q2*gz - q3*gy)
	qDot3 := 0.5 * (q0*gy - q1*gz + q3*gx)
	qDot4 := 0.5 * (q0*gz + q1*gy - q2*gx)

	if invNorm, ok := invSqrt3(ax, ay, az); ok {
		ax *= invNorm
		ay *= invNorm
		az *= invNorm

		s0, s1, s2, s3 := gradAccel6DoF(q0, q1, q2, q3, ax, ay, az)
		if sInv, sok := invSqrt4(s0, s1, s2, s3); sok {
			beta := m.Beta
			qDot1 -= beta * s0 * sInv
			qDot2 -= beta * s1 * sInv
			qDot3 -= beta * s2 * sInv
			qDot4 -= beta * s3 * sInv
		}
	}
	m.integrateAndNormalize(qDot1, qDot2, qDot3, qDot4, dt)
}

func gradAccel6DoF(q0, q1, q2, q3, ax, ay, az float32) (s0, s1, s2, s3 float32) {
	_2q0, _2q1, _2q2, _2q3 := 2*q0, 2*q1, 2*q2, 2*q3
	_4q0, _4q1, _4q2 := 4*q0, 4*q1, 4*q2
	_8q1, _8q2 := 8*q1, 8*q2
	q0q0, q1q1, q2q2, q3q3 := q0*q0, q1*q1, q2*q2, q3*q3

	s0 = _4q0*q2q2 + _2q2*ax + _4q0*q1q1 - _2q1*ay
	s1 = _4q1*q3q3 - _2q3*ax + 4*q0q0*q1 - _2q0*ay - _4q1 + _8q1*q1q1 + _8q1*q2q2 + _4q1*az
	s2 = 4*q0q0*q2 + _2q0*ax + _4q2*q3q3 - _2q3*ay - _4q2 + _8q2*q1q1 + _8q2*q2q2 + _4q2*az
	s3 = 4*q1q1*q3 - _2q1*ax + 4*q2q2*q3 - _2q2*ay
	return s0, s1, s2, s3
}

// Update9DoF fuses gyro (rad/s), accel, and magnetometer vectors over dt seconds.
// Falls back to Update6DoF if the magnetic vector is degenerate. Strictly 0 allocs/op.
func (m *MadgwickAHRS) Update9DoF(gx, gy, gz, ax, ay, az, mx, my, mz, dt float32) {
	if dt <= 0 {
		return
	}
	if m.initFromAccel(ax, ay, az) {
		return
	}
	mInv, mok := invSqrt3(mx, my, mz)
	if !mok {
		m.Update6DoF(gx, gy, gz, ax, ay, az, dt)
		return
	}
	q0, q1, q2, q3 := m.Q.W, m.Q.X, m.Q.Y, m.Q.Z
	qDot1 := 0.5 * (-q1*gx - q2*gy - q3*gz)
	qDot2 := 0.5 * (q0*gx + q2*gz - q3*gy)
	qDot3 := 0.5 * (q0*gy - q1*gz + q3*gx)
	qDot4 := 0.5 * (q0*gz + q1*gy - q2*gx)

	if aInv, aok := invSqrt3(ax, ay, az); aok {
		ax, ay, az = ax*aInv, ay*aInv, az*aInv
		mx, my, mz = mx*mInv, my*mInv, mz*mInv
		s0, s1, s2, s3 := gradMARG9DoF(q0, q1, q2, q3, ax, ay, az, mx, my, mz)
		if sInv, sok := invSqrt4(s0, s1, s2, s3); sok {
			beta := m.Beta
			qDot1 -= beta * s0 * sInv
			qDot2 -= beta * s1 * sInv
			qDot3 -= beta * s2 * sInv
			qDot4 -= beta * s3 * sInv
		}
	}
	m.integrateAndNormalize(qDot1, qDot2, qDot3, qDot4, dt)
}

func gradMARG9DoF(q0, q1, q2, q3, ax, ay, az, mx, my, mz float32) (s0, s1, s2, s3 float32) {
	_2q0mx, _2q0my, _2q0mz := 2*q0*mx, 2*q0*my, 2*q0*mz
	_2q1mx := 2 * q1 * mx
	_2q0, _2q1, _2q2, _2q3 := 2*q0, 2*q1, 2*q2, 2*q3
	_2q0q2, _2q2q3 := 2*q0*q2, 2*q2*q3
	q0q0, q0q1, q0q2, q0q3 := q0*q0, q0*q1, q0*q2, q0*q3
	q1q1, q1q2, q1q3 := q1*q1, q1*q2, q1*q3
	q2q2, q2q3, q3q3 := q2*q2, q2*q3, q3*q3

	hx := mx*q0q0 - _2q0my*q3 + _2q0mz*q2 + mx*q1q1 + _2q1*my*q2 + _2q1*mz*q3 - mx*q2q2 - mx*q3q3
	hy := _2q0mx*q3 + my*q0q0 - _2q0mz*q1 + _2q1mx*q2 - my*q1q1 + my*q2q2 + _2q2*mz*q3 - my*q3q3
	_2bx := float32(math.Sqrt(float64(hx*hx + hy*hy)))
	_2bz := -_2q0mx*q2 + _2q0my*q1 + mz*q0q0 + _2q1mx*q3 - mz*q1q1 + _2q2*my*q3 - mz*q2q2 + mz*q3q3
	_4bx, _4bz := 2*_2bx, 2*_2bz

	s0 = -_2q2*(2*q1q3-_2q0q2-ax) + _2q1*(2*q0q1+_2q2q3-ay) - _2bz*q2*(_2bx*(0.5-q2q2-q3q3)+_2bz*(q1q3-q0q2)-mx) + (-_2bx*q3+_2bz*q1)*(_2bx*(q1q2-q0q3)+_2bz*(q0q1+q2q3)-my) + _2bx*q2*(_2bx*(q0q2+q1q3)+_2bz*(0.5-q1q1-q2q2)-mz)
	s1 = _2q3*(2*q1q3-_2q0q2-ax) + _2q0*(2*q0q1+_2q2q3-ay) - 4*q1*(1-2*q1q1-2*q2q2-az) + _2bz*q3*(_2bx*(0.5-q2q2-q3q3)+_2bz*(q1q3-q0q2)-mx) + (_2bx*q2+_2bz*q0)*(_2bx*(q1q2-q0q3)+_2bz*(q0q1+q2q3)-my) + (_2bx*q3-_4bz*q1)*(_2bx*(q0q2+q1q3)+_2bz*(0.5-q1q1-q2q2)-mz)
	s2 = -_2q0*(2*q1q3-_2q0q2-ax) + _2q3*(2*q0q1+_2q2q3-ay) - 4*q2*(1-2*q1q1-2*q2q2-az) + (-_4bx*q2-_2bz*q0)*(_2bx*(0.5-q2q2-q3q3)+_2bz*(q1q3-q0q2)-mx) + (_2bx*q1+_2bz*q3)*(_2bx*(q1q2-q0q3)+_2bz*(q0q1+q2q3)-my) + (_2bx*q0-_4bz*q2)*(_2bx*(q0q2+q1q3)+_2bz*(0.5-q1q1-q2q2)-mz)
	s3 = _2q1*(2*q1q3-_2q0q2-ax) + _2q2*(2*q0q1+_2q2q3-ay) + (-_4bx*q3+_2bz*q1)*(_2bx*(0.5-q2q2-q3q3)+_2bz*(q1q3-q0q2)-mx) + (-_2bx*q0+_2bz*q2)*(_2bx*(q1q2-q0q3)+_2bz*(q0q1+q2q3)-my) + _2bx*q1*(_2bx*(q0q2+q1q3)+_2bz*(0.5-q1q1-q2q2)-mz)
	return s0, s1, s2, s3
}

func (m *MadgwickAHRS) integrateAndNormalize(d0, d1, d2, d3, dt float32) {
	q0 := m.Q.W + d0*dt
	q1 := m.Q.X + d1*dt
	q2 := m.Q.Y + d2*dt
	q3 := m.Q.Z + d3*dt
	if inv, ok := invSqrt4(q0, q1, q2, q3); ok {
		m.Q = Quaternion{W: q0 * inv, X: q1 * inv, Y: q2 * inv, Z: q3 * inv}
	} else {
		m.Q = Quaternion{W: 1}
	}
}

func (m *MadgwickAHRS) rawEuler() (roll, pitch, yaw float32) {
	w, x, y, z := float64(m.Q.W), float64(m.Q.X), float64(m.Q.Y), float64(m.Q.Z)
	roll = float32(math.Atan2(2*(w*x+y*z), 1-2*(x*x+y*y)) * radToDeg)
	sinp := max(-1.0, min(1.0, 2*(w*y-z*x)))
	pitch = float32(math.Asin(sinp) * radToDeg)
	yaw = float32(math.Atan2(2*(w*z+x*y), 1-2*(y*y+z*z)) * radToDeg)
	return roll, pitch, yaw
}

// Euler returns roll, pitch, and yaw in degrees with TareRoll and TarePitch subtracted.
func (m *MadgwickAHRS) Euler() EulerAngles {
	r, p, y := m.rawEuler()
	return EulerAngles{
		RollDeg:  r - m.TareRoll,
		PitchDeg: p - m.TarePitch,
		YawDeg:   y,
	}
}

// TareCurrent zeroes Roll and Pitch at the current attitude.
func (m *MadgwickAHRS) TareCurrent() {
	r, p, _ := m.rawEuler()
	m.TareRoll = r
	m.TarePitch = p
}

// ClearTare removes any active Roll/Pitch tare offset.
func (m *MadgwickAHRS) ClearTare() {
	m.TareRoll = 0
	m.TarePitch = 0
}

// GravityVectorG returns the expected +1 g unit gravity vector in the body frame
// for clean linear dynamic-acceleration subtraction: dynG = accelG - GravityVectorG().
func (m *MadgwickAHRS) GravityVectorG() [3]float32 {
	q0, q1, q2, q3 := m.Q.W, m.Q.X, m.Q.Y, m.Q.Z
	return [3]float32{
		2 * (q1*q3 - q0*q2),
		2 * (q0*q1 + q2*q3),
		1 - 2*(q1*q1+q2*q2),
	}
}

// RemapMountAxes applies a right-handed SO(3) rotation from CardputerZero raw BMI270/BMM150
// coordinates into intuitive user body axes where stationary upright reads (0, 0, +1 g).
func RemapMountAxes(v [3]float32, preset string) [3]float32 {
	switch preset {
	case config.MountLandscape:
		// CardputerZero held in normal landscape has raw -X pointing down -> map -X to +Z.
		return [3]float32{v[2], v[1], -v[0]}
	case config.MountPortrait:
		// Held vertically in portrait has raw -Y pointing down -> map -Y to +Z.
		return [3]float32{v[0], v[2], -v[1]}
	default:
		// MountFlat: lying flat on desk with raw +Z pointing up.
		return v
	}
}

// TiltCompensatedHeading computes magnetic heading [0, 360), true heading [0, 360),
// and magnetic inclination dip angle (degrees, positive downward) from 3D mag and Euler tilt.
func TiltCompensatedHeading(mx, my, mz, rollDeg, pitchDeg, declinationDeg float32) (magDeg, trueDeg, dipDeg float32) {
	r := float64(rollDeg) * degToRad
	p := float64(pitchDeg) * degToRad
	sr, cr := math.Sin(r), math.Cos(r)
	sp, cp := math.Sin(p), math.Cos(p)
	fx, fy, fz := float64(mx), float64(my), float64(mz)

	xh := fx*cp + fy*sr*sp + fz*cr*sp
	yh := fy*cr - fz*sr
	zh := -fx*sp + fy*sr*cp + fz*cr*cp

	mag := normalizeDeg360(math.Atan2(-yh, xh) * radToDeg)
	trueH := normalizeDeg360(mag + float64(declinationDeg))
	horiz := math.Hypot(xh, yh)
	dip := math.Atan2(-zh, horiz) * radToDeg
	return float32(mag), float32(trueH), float32(dip)
}

func normalizeDeg360(deg float64) float64 {
	d := math.Mod(deg, 360.0)
	if d < 0 {
		d += 360.0
	}
	if d >= 360.0 {
		d = 0
	}
	return d
}

func invSqrt3(x, y, z float32) (float32, bool) {
	n := float64(x)*float64(x) + float64(y)*float64(y) + float64(z)*float64(z)
	if n < 1e-12 || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return float32(1.0 / math.Sqrt(n)), true
}

func invSqrt4(w, x, y, z float32) (float32, bool) {
	n := float64(w)*float64(w) + float64(x)*float64(x) + float64(y)*float64(y) + float64(z)*float64(z)
	if n < 1e-12 || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return float32(1.0 / math.Sqrt(n)), true
}
