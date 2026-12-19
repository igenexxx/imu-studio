package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const csvExt = ".csv"

func (s *Server) registerStoreTools() {
	s.handlers["imu_calibration_status"] = s.toolCalibrationStatus
	s.handlers["imu_calibration_gyro_bias"] = s.toolCalibrationGyroBias
	s.handlers["imu_calibration_reset"] = s.toolCalibrationReset
	s.handlers["imu_export_csv"] = s.toolExportCSV
	s.handlers["imu_captures_list"] = s.toolCapturesList
	s.handlers["imu_captures_delete"] = s.toolCapturesDelete
}

func (s *Server) toolCalibrationStatus(_ context.Context, _ json.RawMessage) (any, error) {
	snap := s.engine.Snapshot()
	cal := snap.Calibration
	return map[string]any{
		"gyro_bias_rads": cal.GyroBias,
		"mag":            cal.Mag,
		"tare_roll_deg":  cal.TareRoll,
		"tare_pitch_deg": cal.TarePitch,
		"updated_at":     cal.UpdatedAt,
		"mag_cal_active": snap.Magnetic.CalActive,
	}, nil
}

func (s *Server) toolCalibrationGyroBias(ctx context.Context, _ json.RawMessage) (any, error) {
	bias, err := s.engine.CalibrateGyroBias(ctx)
	if err != nil {
		return nil, err
	}
	snap := s.engine.Snapshot()
	return map[string]any{
		"gyro_bias_rads": bias,
		"sample_count":   40,
		"updated_at":     snap.Calibration.UpdatedAt,
	}, nil
}

func (s *Server) toolCalibrationReset(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Confirm bool `json:"confirm"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	if !args.Confirm {
		return nil, fmt.Errorf("confirm=true is required to reset calibration data")
	}
	if err := s.engine.ResetCalibration(); err != nil {
		return nil, err
	}
	return map[string]any{
		"reset":       true,
		"calibration": s.engine.Snapshot().Calibration,
	}, nil
}

func (s *Server) toolExportCSV(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	if _, err := s.ensureTelemetry(ctx); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		name = fmt.Sprintf("imu_%s.csv", time.Now().UTC().Format("20060102_150405"))
	} else {
		var err error
		name, err = validateSandboxFilename(name)
		if err != nil {
			return nil, err
		}
	}
	path, count, err := s.engine.ExportCSV(name)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"path":         path,
		"filename":     filepath.Base(path),
		"sample_count": count,
		"format":       "csv_9dof",
	}, nil
}

type exportFileInfo struct {
	Name       string `json:"name"`
	SizeBytes  int64  `json:"size_bytes"`
	ModifiedAt string `json:"modified_at"`
	Kind       string `json:"kind"`
}

func (s *Server) toolCapturesList(_ context.Context, _ json.RawMessage) (any, error) {
	captures, err := s.engine.ListCaptures()
	if err != nil {
		return nil, err
	}
	exports, err := listCSVExports(s.exportsDir)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"capture_count": len(captures),
		"captures":      captures,
		"export_count":  len(exports),
		"exports":       exports,
		"total_count":   len(captures) + len(exports),
	}, nil
}

func listCSVExports(dir string) ([]exportFileInfo, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]exportFileInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), csvExt) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, exportFileInfo{
			Name:       e.Name(),
			SizeBytes:  info.Size(),
			ModifiedAt: info.ModTime().UTC().Format(time.RFC3339),
			Kind:       "csv",
		})
	}
	slices.SortFunc(out, func(a, b exportFileInfo) int {
		if c := cmp.Compare(b.ModifiedAt, a.ModifiedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (s *Server) toolCapturesDelete(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name    string `json:"name"`
		Confirm bool   `json:"confirm"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	if !args.Confirm {
		return nil, fmt.Errorf("confirm=true is required to delete a capture or export file")
	}
	clean, err := validateSandboxFilename(args.Name)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(clean), csvExt) {
		if strings.TrimSpace(s.exportsDir) == "" {
			return nil, fmt.Errorf("exports directory unavailable")
		}
		baseDir := filepath.Clean(s.exportsDir)
		fullPath := filepath.Join(baseDir, clean)
		if filepath.Dir(fullPath) != baseDir {
			return nil, fmt.Errorf("invalid filename %q: escapes sandbox", args.Name)
		}
		if err := os.Remove(fullPath); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": clean, "kind": "csv"}, nil
	}
	if err := s.engine.DeleteCapture(clean); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": clean, "kind": "imujson"}, nil
}

func validateSandboxFilename(name string) (string, error) {
	clean := strings.TrimSpace(name)
	if clean == "" || clean == "." || clean == ".." ||
		strings.Contains(clean, "..") ||
		strings.ContainsAny(clean, `/\`) ||
		strings.ContainsRune(clean, '\x00') {
		return "", fmt.Errorf("invalid filename %q: path traversal rejected", name)
	}
	return clean, nil
}
