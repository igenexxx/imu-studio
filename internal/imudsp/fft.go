package imudsp

import "math"

const (
	// FFTSize is the fixed Radix-2 vibration FFT window length (1.28 s at 100 Hz).
	FFTSize = 128
	// FFTBins is the single-sided spectrum bin count [0..63] covering [0..Nyquist).
	FFTBins = 64
	// NominalSampleRateHz is the default BMI270 sampling rate.
	NominalSampleRateHz = 100.0

	fftBits        = 7
	vibMinFreqHz   = 1.5
	gravityMMPerS2 = 9806.65
	hannENBW       = 1.5
	logFFTNormDiv  = 2.5
)

// FFTPlan holds pre-computed bit-reversal indices, twiddle factors, Hann window,
// and scratch buffers so ComputeMagnitude executes with 0 heap allocations.
type FFTPlan struct {
	bitRev  [FFTSize]int
	twRe    [FFTSize / 2]float32
	twIm    [FFTSize / 2]float32
	hann    [FFTSize]float32
	hannSum float32
	re      [FFTSize]float32
	im      [FFTSize]float32
}

// NewFFTPlan pre-computes tables for a zero-allocation 128-point Radix-2 FFT.
func NewFFTPlan() *FFTPlan {
	p := &FFTPlan{}
	for i := range FFTSize {
		p.bitRev[i] = reverseBits(i, fftBits)
		w := float32(0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(FFTSize-1))))
		p.hann[i] = w
		p.hannSum += w
	}
	for k := range FFTSize / 2 {
		angle := -2.0 * math.Pi * float64(k) / float64(FFTSize)
		p.twRe[k] = float32(math.Cos(angle))
		p.twIm[k] = float32(math.Sin(angle))
	}
	return p
}

func reverseBits(x, bits int) int {
	var r int
	for range bits {
		r = (r << 1) | (x & 1)
		x >>= 1
	}
	return r
}

// ComputeMagnitude removes DC mean, applies a Hann window, runs an in-place Radix-2
// Cooley-Tukey FFT, scales bins 0..63 by 2/hannSum, and writes magnitudes to out.
// Strictly 0 B/op, 0 allocs/op.
func (p *FFTPlan) ComputeMagnitude(samples *[FFTSize]float32, out *[FFTBins]float32) {
	if samples == nil || out == nil {
		return
	}
	var mean float32
	for i := range FFTSize {
		mean += samples[i]
	}
	mean /= float32(FFTSize)

	for i := range FFTSize {
		idx := p.bitRev[i]
		p.re[idx] = (samples[i] - mean) * p.hann[i]
		p.im[idx] = 0
	}
	p.runRadix2()

	scale := float32(2.0) / p.hannSum
	for k := range FFTBins {
		re, im := float64(p.re[k]), float64(p.im[k])
		out[k] = float32(math.Sqrt(re*re+im*im)) * scale
	}
}

func (p *FFTPlan) runRadix2() {
	for size := 2; size <= FFTSize; size <<= 1 {
		half := size >> 1
		step := FFTSize / size
		for start := 0; start < FFTSize; start += size {
			twIdx := 0
			for j := range half {
				uIdx := start + j
				vIdx := uIdx + half
				wr, wi := p.twRe[twIdx], p.twIm[twIdx]
				vr, vi := p.re[vIdx], p.im[vIdx]
				tr := wr*vr - wi*vi
				ti := wr*vi + wi*vr
				ur, ui := p.re[uIdx], p.im[uIdx]
				p.re[uIdx] = ur + tr
				p.im[uIdx] = ui + ti
				p.re[vIdx] = ur - tr
				p.im[vIdx] = ui - ti
				twIdx += step
			}
		}
	}
}

// VibMetrics summarizes mechanical vibration severity per ISO 10816-3.
type VibMetrics struct {
	PeakFreqHz float32 `json:"peak_freq_hz"`
	PeakRPM    float32 `json:"peak_rpm"`
	PeakMagG   float32 `json:"peak_mag_g"`
	RMSG       float32 `json:"rms_g"`
	RMSVelMMs  float32 `json:"rms_vel_mms"`
	QFactor    float32 `json:"q_factor"`
	ISOGrade   string  `json:"iso_grade"`
	ISOZone    string  `json:"iso_zone"`
	Summary    string  `json:"summary"`
}

// ComputeVibMetrics derives dominant frequency (>= 1.5 Hz), RPM, RMS acceleration,
// integrated RMS velocity (mm/s), -3 dB resonance Q-factor, and ISO 10816-3 grade.
func ComputeVibMetrics(mag *[FFTBins]float32, sampleRateHz float32) VibMetrics {
	if sampleRateHz <= 0 {
		sampleRateHz = NominalSampleRateHz
	}
	if mag == nil {
		return classifyISO10816(VibMetrics{})
	}
	df := sampleRateHz / float32(FFTSize)
	minBin := max(1, int(math.Ceil(vibMinFreqHz/float64(df))))

	peakBin := minBin
	var peakMag float32
	var accSumSq, velSumSq float64

	for k := minBin; k < FFTBins; k++ {
		a := mag[k]
		if a > peakMag {
			peakMag = a
			peakBin = k
		}
		a64 := float64(a)
		accSumSq += 0.5 * a64 * a64
		freq := float64(k) * float64(df)
		v := a64 * gravityMMPerS2 / (2.0 * math.Pi * freq)
		velSumSq += 0.5 * v * v
	}

	var m VibMetrics
	if peakMag > 0 {
		peakFreq := interpolatePeakFreq(mag, peakBin, minBin, df)
		m.PeakFreqHz = peakFreq
		m.PeakRPM = peakFreq * 60.0
		m.PeakMagG = peakMag
		m.QFactor = computeQFactor(mag, peakBin, minBin, df, peakFreq)
	}
	m.RMSG = float32(math.Sqrt(accSumSq / hannENBW))
	m.RMSVelMMs = float32(math.Sqrt(velSumSq / hannENBW))
	return classifyISO10816(m)
}

func interpolatePeakFreq(mag *[FFTBins]float32, k, minBin int, df float32) float32 {
	if k <= minBin || k >= FFTBins-1 {
		return float32(k) * df
	}
	a, b, c := float64(mag[k-1]), float64(mag[k]), float64(mag[k+1])
	denom := a - 2.0*b + c
	if math.Abs(denom) < 1e-12 {
		return float32(k) * df
	}
	delta := 0.5 * (a - c) / denom
	delta = max(-0.5, min(0.5, delta))
	return (float32(k) + float32(delta)) * df
}

func computeQFactor(mag *[FFTBins]float32, peakBin, minBin int, df, peakFreq float32) float32 {
	peak := mag[peakBin]
	if peak < 1e-4 || peakFreq <= 0 {
		return 0
	}
	halfPower := peak * float32(math.Sqrt2/2.0)

	leftFreq := float32(peakBin) * df
	for k := peakBin; k > minBin; k-- {
		if mag[k-1] <= halfPower {
			frac := interpCrossing(mag[k], mag[k-1], halfPower)
			leftFreq = (float32(k) - frac) * df
			break
		}
		leftFreq = float32(k-1) * df
	}

	rightFreq := float32(peakBin) * df
	for k := peakBin; k < FFTBins-1; k++ {
		if mag[k+1] <= halfPower {
			frac := interpCrossing(mag[k], mag[k+1], halfPower)
			rightFreq = (float32(k) + frac) * df
			break
		}
		rightFreq = float32(k+1) * df
	}

	bw := max(rightFreq-leftFreq, 0.5*df)
	return peakFreq / bw
}

func interpCrossing(hi, lo, thresh float32) float32 {
	diff := hi - lo
	if diff <= 1e-9 {
		return 1.0
	}
	return max(float32(0), min(float32(1), (hi-thresh)/diff))
}

func classifyISO10816(m VibMetrics) VibMetrics {
	switch {
	case m.RMSVelMMs < 0.71:
		m.ISOGrade = "A"
		m.ISOZone = "Zone A (New/Smooth)"
		m.Summary = "Smooth operation (ISO A)"
	case m.RMSVelMMs < 1.8:
		m.ISOGrade = "B"
		m.ISOZone = "Zone B (Satisfactory)"
		m.Summary = "Normal running (ISO B)"
	case m.RMSVelMMs < 4.5:
		m.ISOGrade = "C"
		m.ISOZone = "Zone C (Unsatisfactory)"
		m.Summary = "Elevated vibration (ISO C)"
	case m.RMSVelMMs < 7.1:
		m.ISOGrade = "D"
		m.ISOZone = "Zone D (Damage Risk)"
		m.Summary = "High vibration - inspect (ISO D)"
	default:
		m.ISOGrade = "F"
		m.ISOZone = "Zone F (Critical)"
		m.Summary = "Critical vibration fault (ISO F)"
	}
	return m
}

// NormalizeLogFFTBin maps a linear FFT magnitude bin into [0, 1] using
// clamp01(log10(1 + scale*mag) / 2.5), matching IMUVibNet-1D training SSOT.
func NormalizeLogFFTBin(mag, scale float32) float32 {
	if mag <= 0 || scale <= 0 || math.IsNaN(float64(mag)) || math.IsNaN(float64(scale)) {
		return 0
	}
	v := float32(math.Log10(1.0+float64(scale)*float64(mag)) / logFFTNormDiv)
	return max(float32(0), min(float32(1), v))
}
