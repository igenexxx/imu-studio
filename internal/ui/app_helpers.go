package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
)

var mountPresets = []string{config.MountLandscape, config.MountFlat, config.MountPortrait}

func (a *App) onTabEntered(t Tab) {
	a.RefreshSnapshot()
	if t == TabSaved {
		a.reloadSaved()
	}
}

func (a *App) showToast(text string, col uint16) {
	a.Chrome.ToastText = text
	a.Chrome.ToastCol = col
	a.Chrome.ToastTicks = toastTicks
}

func (a *App) persistSettings() {
	if a.Set.ConfigPath != "" {
		_ = config.Save(a.Set.ConfigPath, a.Set.Settings)
	}
}

func (a *App) cycleMountPreset() {
	idx := 0
	for i, m := range mountPresets {
		if m == a.Set.Settings.MountPreset {
			idx = i
			break
		}
	}
	next := mountPresets[(idx+1)%len(mountPresets)]
	a.Set.Settings.MountPreset = next
	a.persistSettings()
	if a.engine != nil {
		a.engine.SetMountPreset(next)
		a.RefreshSnapshot()
	}
	a.showToast("Mount: "+strings.ToUpper(next), fb.ColCyan)
}

func (a *App) cycleSimScene() {
	if a.engine == nil {
		return
	}
	scenes := imudrv.AllSimScenes()
	next := scenes[(int(a.snap.SimScene)+1)%len(scenes)]
	a.engine.SetSimScene(next)
	a.RefreshSnapshot()
	a.showToast("SIM: "+imudrv.SceneName(next), fb.ColAmber)
}

func (a *App) reloadSaved() {
	if a.engine == nil {
		return
	}
	items, err := a.engine.ListCaptures()
	if err == nil {
		a.Saved.Items = items
	}
}

func (a *App) saveSnapshotToast(prefix, notes string) {
	if a.engine == nil {
		return
	}
	name := fmt.Sprintf("%s_%s", prefix, time.Now().Format("150405"))
	rec, err := a.engine.SaveCapture(name, notes)
	if err != nil {
		a.showToast("Save err: "+truncate(err.Error(), 24), fb.ColRed)
		return
	}
	a.reloadSaved()
	a.showToast("Saved "+truncate(rec.Name, 26), fb.ColEmerald)
}

func (a *App) exportCSVToast(name string) {
	if a.engine == nil {
		return
	}
	if name == "" {
		name = "imu_" + time.Now().Format("150405")
	}
	p, rows, err := a.engine.ExportCSV(name)
	if err != nil {
		a.showToast("CSV err: "+truncate(err.Error(), 24), fb.ColRed)
		return
	}
	a.showToast(fmt.Sprintf("CSV %d rows: %s", rows, truncate(filepath.Base(p), 18)), fb.ColEmerald)
}

func (a *App) tickAudio() {
	if a.Chrome.SimMode {
		return
	}
	if a.Chrome.Tab == TabMagnet && a.Set.Settings.GeigerAudio && a.snap.Magnetic.DeltaNormUT >= 8.0 {
		prox := min(100, int(a.snap.Magnetic.DeltaNormUT*1.2))
		ms := max(110, 900-prox*8)
		if time.Since(a.Magnet.LastBeepAt) >= time.Duration(ms)*time.Millisecond {
			a.Magnet.LastBeepAt = time.Now()
			a.beeper.ClickAsync(prox)
		}
	}
	if a.Set.Settings.TamperSound && a.snap.Tamper.Armed {
		if (a.snap.Tamper.STALTATriggered || a.snap.Tamper.ML.TamperRisk >= 0.65) &&
			time.Since(a.Seismo.LastAlertAt) >= 2*time.Second {
			a.Seismo.LastAlertAt = time.Now()
			a.beeper.ClickAsync(92)
		}
	}
}

type audioBeeper struct {
	busy atomic.Bool
}

func (b *audioBeeper) ClickAsync(proxPct int) {
	if !b.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer b.busy.Store(false)
		bin, err := exec.LookPath("pw-cat")
		if err != nil {
			return
		}
		freq := 600.0 + float64(max(0, min(100, proxPct)))*11.0
		pcm := synthPipPCM16(16000, freq, 0.035, 0.25)
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "--playback", "--raw", "--rate", "16000", "--channels", "1", "--format", "s16", "-")
		cmd.Stdin = bytes.NewReader(pcm)
		_ = cmd.Run()
	}()
}

func synthPipPCM16(sr int, freqHz, durSec, amp float64) []byte {
	n := int(float64(sr) * durSec)
	buf := make([]byte, n*2)
	for i := range n {
		env := math.Sin(math.Pi * float64(i) / float64(max(1, n-1)))
		v := math.Sin(2.0*math.Pi*freqHz*float64(i)/float64(sr)) * amp * env
		s := int16(max(-32767.0, min(32767.0, v*32767.0)))
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(s))
	}
	return buf
}

func (a *App) axisSpectrum(axis VibAxis) [64]float32 {
	switch axis {
	case VibAxisX:
		return a.snap.Vibration.SpectrumX
	case VibAxisY:
		return a.snap.Vibration.SpectrumY
	case VibAxisZ:
		return a.snap.Vibration.SpectrumZ
	default:
		return a.snap.Vibration.SpectrumMag
	}
}

func (a *App) axisMetrics(axis VibAxis) imudsp.VibMetrics {
	switch axis {
	case VibAxisX:
		return a.snap.Vibration.MetricsX
	case VibAxisY:
		return a.snap.Vibration.MetricsY
	case VibAxisZ:
		return a.snap.Vibration.MetricsZ
	default:
		return a.snap.Vibration.Metrics
	}
}

func isoGradeCol(g string) uint16 {
	switch g {
	case "A":
		return fb.ColEmerald
	case "B":
		return fb.ColCyan
	case "C":
		return fb.ColAmber
	default:
		return fb.ColRed
	}
}

func verdictCol(level string) uint16 {
	switch level {
	case "ALERT":
		return fb.ColRed
	case "WARN":
		return fb.ColAmber
	default:
		return fb.ColEmerald
	}
}

func driftStatusCol(st string) uint16 {
	switch st {
	case "HEALTHY":
		return fb.ColEmerald
	case "DRIFT":
		return fb.ColAmber
	default:
		return fb.ColRed
	}
}

func tamperClassShort(label string) (string, uint16) {
	switch label {
	case "Still_Guarded", "":
		return "STILL", fb.ColEmerald
	case "Footstep_Floor":
		return "FOOTSTEP", fb.ColCyan
	case "Door_Vibration":
		return "DOOR VIB", fb.ColAmber
	case "Knock_Tap":
		return "KNOCK", fb.ColAmber
	case "Pickup_Theft":
		return "PICKUP!", fb.ColRed
	case "Drop_Shock":
		return "DROP SHOCK!", fb.ColRed
	default:
		return truncate(strings.ToUpper(strings.ReplaceAll(label, "_", " ")), 11), fb.ColMagenta
	}
}

func vibClassShort(label string) string {
	switch label {
	case "Quiet_Desk", "":
		return "Quiet Desk"
	case "Fan_Balanced":
		return "Fan OK"
	case "Fan_Imbalance":
		return "Fan Imbal"
	case "Motor_Bearing_Wear":
		return "Bearing!"
	case "3DPrinter_Resonance":
		return "3DP Ring"
	case "Pump_Cavitation":
		return "Pump Cav"
	case "Vehicle_Idle":
		return "Veh Idle"
	case "Vehicle_Rough_Road":
		return "Rough Rd"
	case "Hand_Tremor":
		return "Hand Hold"
	case "Impact_Loose_Mount":
		return "Loose Mnt"
	default:
		return truncate(strings.ReplaceAll(label, "_", " "), 12)
	}
}

func drawDegMark(c *fb.Canvas, x, y int, col uint16, scale int) {
	if scale >= 2 {
		c.DrawRect(x, y, 4, 4, col)
		return
	}
	c.DrawRect(x, y, 3, 3, col)
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// asciiClean maps Unicode punctuation/symbols to 5x7-safe ASCII so no '?' glyphs appear.
func asciiClean(s string) string {
	if s == "" {
		return ""
	}
	repl := strings.NewReplacer(
		"\u2014", "-",
		"\u2013", "-",
		"\u2192", "->",
		"\u0394", "d",
		"\u00b5", "u",
		"\u03bc", "u",
		"\u00b0", " deg",
		"\u00b1", "+/-",
		"\u2022", "|",
		"\u2019", "'",
		"\u2018", "'",
		"\u201c", "\"",
		"\u201d", "\"",
	)
	s = repl.Replace(s)
	var sb strings.Builder
	sb.Grow(len(s))
	for i := range len(s) {
		b := s[i]
		if b >= 0x20 && b <= 0x7E {
			sb.WriteByte(b)
		}
	}
	return sb.String()
}
