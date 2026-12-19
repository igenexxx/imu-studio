package imuml

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

//go:embed models
var embeddedModels embed.FS

const (
	// Canonical .czml v1 domain IDs for the 6 imu-studio neural models.
	DomainIMUVibNet     uint16 = 17
	DomainIMUTamperNet  uint16 = 18
	DomainIMUMagAE      uint16 = 19
	DomainIMUTapNet     uint16 = 20
	DomainIMUBioNet     uint16 = 21
	DomainIMUGestureNet uint16 = 22
)

var (
	domainNames = map[uint16]string{
		DomainIMUVibNet:     "IMUVibNet-1D",
		DomainIMUTamperNet:  "IMUTamperNet-1D",
		DomainIMUMagAE:      "IMUMagAnomalyAE",
		DomainIMUTapNet:     "IMUTapNet-1D",
		DomainIMUBioNet:     "IMUBioNet-1D",
		DomainIMUGestureNet: "IMUGestureNet-1D",
	}
	domainValidators = map[uint16]func(*CZMLModel) error{
		DomainIMUVibNet:     ValidateIMUVibNet,
		DomainIMUTamperNet:  ValidateIMUTamperNet,
		DomainIMUMagAE:      ValidateIMUMagAE,
		DomainIMUTapNet:     ValidateIMUTapNet,
		DomainIMUBioNet:     ValidateIMUBioNet,
		DomainIMUGestureNet: ValidateIMUGestureNet,
	}
)

// Suite holds all 6 imu-studio INT8 .czml neural models (Domains 17–22).
type Suite struct {
	VibNet     *CZMLModel
	TamperNet  *CZMLModel
	MagAE      *CZMLModel
	TapNet     *CZMLModel
	BioNet     *CZMLModel
	GestureNet *CZMLModel
}

// LoadSuite loads available imu-studio neural models from overrideDir or embedded storage.
// Missing optional models remain nil without error; present but corrupt models return an error.
func LoadSuite(overrideDir string) (*Suite, error) {
	s := &Suite{}
	specs := [6]struct {
		file string
		dom  uint16
		dst  **CZMLModel
	}{
		{"imu_vib_v1.czml", DomainIMUVibNet, &s.VibNet},
		{"imu_tamper_v1.czml", DomainIMUTamperNet, &s.TamperNet},
		{"imu_mag_ae_v1.czml", DomainIMUMagAE, &s.MagAE},
		{"imu_tap_v1.czml", DomainIMUTapNet, &s.TapNet},
		{"imu_bio_v1.czml", DomainIMUBioNet, &s.BioNet},
		{"imu_gesture_v1.czml", DomainIMUGestureNet, &s.GestureNet},
	}
	for _, spec := range specs {
		m, err := loadModelFile(overrideDir, spec.dom, spec.file)
		if err != nil {
			return nil, err
		}
		*spec.dst = m
	}
	return s, nil
}

// Infos returns ModelInfo summaries for every loaded model in the suite (up to 6).
func (s *Suite) Infos() []ModelInfo {
	if s == nil {
		return nil
	}
	out := make([]ModelInfo, 0, 6)
	for _, m := range []*CZMLModel{s.VibNet, s.TamperNet, s.MagAE, s.TapNet, s.BioNet, s.GestureNet} {
		if m != nil {
			out = append(out, m.Info())
		}
	}
	return out
}

// Info returns metadata summary for UI, --probe, and MCP status endpoints.
func (m *CZMLModel) Info() ModelInfo {
	if m == nil {
		return ModelInfo{}
	}
	name, ok := domainNames[m.Domain]
	if !ok {
		name = fmt.Sprintf("CZML-%d", m.Domain)
	}
	return ModelInfo{
		Name:     name,
		Domain:   m.Domain,
		Version:  m.Version,
		SHA256:   m.SHA256Hex,
		Source:   m.Source,
		Classes:  slices.Clone(m.Labels),
		ByteSize: m.ByteSize,
	}
}

func loadModelFile(overrideDir string, domain uint16, name string) (*CZMLModel, error) {
	if overrideDir != "" {
		p := filepath.Join(overrideDir, name)
		if m, ok, err := tryReadModel("override:"+p, p, domain, os.ReadFile); err != nil || ok {
			return m, err
		}
	}
	m, _, err := tryReadModel("embedded", "models/"+name, domain, embeddedModels.ReadFile)
	return m, err
}

func tryReadModel(
	src, path string,
	domain uint16,
	read func(string) ([]byte, error),
) (*CZMLModel, bool, error) {
	raw, err := read(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", src, err)
	}
	m, err := LoadCZMLBytes(raw, domain)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", src, err)
	}
	m.Source = src
	return m, true, nil
}

type layerSpec struct {
	op         uint8
	ic, oc     uint16
	k, s, d, p uint8
	checkConv  bool
}

func validateLayerSpecs(m *CZMLModel, name string, wantLabels int, want []layerSpec) error {
	if m == nil || len(m.Layers) != len(want) || len(m.Labels) != wantLabels {
		return fmt.Errorf("%w: expected %d %s layers and %d labels", ErrInvalidCZML, len(want), name, wantLabels)
	}
	for i, w := range want {
		ly := m.Layers[i]
		if ly.OpType != w.op || ly.InChannels != w.ic || ly.OutChannels != w.oc {
			return fmt.Errorf("%w: unexpected %s layer %d dims", ErrInvalidCZML, name, i)
		}
		if w.checkConv && (ly.KernelSize != w.k || ly.Stride != w.s || ly.Dilation != w.d || ly.Pad != w.p) {
			return fmt.Errorf("%w: unexpected %s layer %d conv params", ErrInvalidCZML, name, i)
		}
	}
	return nil
}
