package imuengine

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imustore"
)

type dualShaperState struct {
	snapshot DualShaperSnapshot
}

// RecordShaperAxis captures the live X or Y resonance spectrum into the dual-axis Klipper bundle.
func (e *Engine) RecordShaperAxis(axis string) DualShaperSnapshot {
	normAxis := "X"
	if strings.EqualFold(strings.TrimSpace(axis), "Y") {
		normAxis = "Y"
	}
	e.life.mu.Lock()
	defer e.life.mu.Unlock()

	metrics := e.vib.snapshot.MetricsX
	if normAxis == "Y" {
		metrics = e.vib.snapshot.MetricsY
	}
	if metrics.PeakMagG < shaperQuietMinMagG && e.vib.snapshot.Metrics.PeakMagG >= shaperQuietMinMagG {
		metrics = e.vib.snapshot.Metrics
	}
	rec := RecommendInputShaper(normAxis, metrics)
	res := imustore.ShaperAxisResult{
		Axis:         normAxis,
		ShaperType:   rec.RecommendedShaper,
		ShaperFreqHz: rec.ShaperFreqHz,
		QFactor:      rec.QFactor,
		DampingRatio: rec.DampingRatio,
		MaxAccelMMs2: rec.MaxAccelMMs2,
	}
	if normAxis == "Y" {
		e.shaper.snapshot.AxisY = res
		e.shaper.snapshot.HasY = true
	} else {
		e.shaper.snapshot.AxisX = res
		e.shaper.snapshot.HasX = true
	}
	e.refreshDualShaperBundleLocked()
	return e.shaper.snapshot
}

func (e *Engine) refreshDualShaperBundleLocked() {
	s := &e.shaper.snapshot
	switch {
	case s.HasX && s.HasY:
		s.MaxAccelMMs2 = min(s.AxisX.MaxAccelMMs2, s.AxisY.MaxAccelMMs2)
	case s.HasX:
		s.MaxAccelMMs2 = s.AxisX.MaxAccelMMs2
	case s.HasY:
		s.MaxAccelMMs2 = s.AxisY.MaxAccelMMs2
	default:
		s.MaxAccelMMs2 = 0
		s.ConfigSnippet = ""
		return
	}
	s.ConfigSnippet = imustore.FormatKlipperSnippet(imustore.DualShaperBundle{
		PrinterName:  nonEmpty(s.PrinterInfo, "CardputerZero Printer"),
		AxisX:        s.AxisX,
		AxisY:        s.AxisY,
		MaxAccelMMs2: s.MaxAccelMMs2,
	})
}

// DualShaperStatus returns the current dual-axis Klipper Input Shaper state.
func (e *Engine) DualShaperStatus() DualShaperSnapshot {
	e.life.mu.RLock()
	defer e.life.mu.RUnlock()
	return e.shaper.snapshot
}

// ClearDualShaper resets recorded X/Y Input Shaper sweeps while keeping printer probe status.
func (e *Engine) ClearDualShaper() {
	e.life.mu.Lock()
	online, info := e.shaper.snapshot.PrinterOnline, e.shaper.snapshot.PrinterInfo
	e.shaper.snapshot = DualShaperSnapshot{PrinterOnline: online, PrinterInfo: info}
	e.life.mu.Unlock()
}

// ExportKlipperBundle writes the current X/Y Input Shaper configuration to exportsDir/*.cfg.
func (e *Engine) ExportKlipperBundle(name string) (string, error) {
	if e.deps.exportsDir == "" {
		return "", errors.New("imuengine: exports directory unavailable")
	}
	e.life.mu.RLock()
	ds := e.shaper.snapshot
	e.life.mu.RUnlock()

	if !ds.HasX && !ds.HasY {
		return "", errors.New("imuengine: record at least one shaper axis before export")
	}
	return imustore.ExportKlipperConfig(e.deps.exportsDir, name, imustore.DualShaperBundle{
		PrinterName:   nonEmpty(ds.PrinterInfo, "CardputerZero Printer"),
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		AxisX:         ds.AxisX,
		AxisY:         ds.AxisY,
		MaxAccelMMs2:  ds.MaxAccelMMs2,
		ConfigSnippet: ds.ConfigSnippet,
	})
}

// ExportDiagnosticMarkdown writes a Markdown diagnostic report for a saved capture
// (or the current live snapshot when captureName is empty) into exportsDir/*.md.
func (e *Engine) ExportDiagnosticMarkdown(captureName string) (string, error) {
	if e.deps.exportsDir == "" {
		return "", errors.New("imuengine: exports directory unavailable")
	}
	var rec imustore.CaptureRecord
	var reportName string
	if strings.TrimSpace(captureName) != "" {
		if e.deps.captures == nil {
			return "", errors.New("imuengine: capture store unavailable")
		}
		loaded, err := e.deps.captures.Load(captureName)
		if err != nil {
			return "", err
		}
		rec = loaded
		reportName = strings.TrimSuffix(loaded.Name, ".imujson") + "_report"
	} else {
		e.life.mu.RLock()
		now := time.Now().UTC()
		reportName = "diag_" + now.Format("20060102_150405")
		rec = imustore.CaptureRecord{
			Name:       reportName,
			CreatedAt:  now.Format(time.RFC3339),
			Scene:      imudrv.SceneName(e.tel.simScene),
			Summary:    e.life.verdict.Headline,
			PeakFreqHz: e.vib.snapshot.Metrics.PeakFreqHz,
			RMSVelMMs:  e.vib.snapshot.Metrics.RMSVelMMs,
			ISOGrade:   e.vib.snapshot.Metrics.ISOGrade,
			VibClass:   e.vib.snapshot.ML.Label,
			MagNormUT:  e.mag.snapshot.NormUT,
			Samples:    e.copySampleRingLocked(),
		}
		e.life.mu.RUnlock()
	}
	e.life.mu.RLock()
	diag := e.life.diagnosis
	e.life.mu.RUnlock()
	advice := fmt.Sprintf("- **Vibration**: %s\n- **Magnetic**: %s\n- **Tamper**: %s\n- **Next Action**: %s",
		diag.VibAdvice, diag.MagAdvice, diag.TamperAdvice, diag.NextAction)
	return imustore.ExportDiagnosticMarkdown(e.deps.exportsDir, reportName, rec, advice)
}
