package ui

// TapInspectState tracks surface enrollment sequence numbering for TabTapInspect.
type TapInspectState struct {
	EnrollCount int
}

// BioView selects one of the 3 non-medical lab sub-views in TabBioSense.
type BioView int

const (
	BioViewBCG BioView = iota
	BioViewTremor
	BioViewKeystroke
)

// Label returns the short sub-view badge text for BioView.
func (v BioView) Label() string {
	switch v {
	case BioViewTremor:
		return "TREMOR"
	case BioViewKeystroke:
		return "KEYS"
	default:
		return "BCG"
	}
}

// BioSenseState tracks the active sub-view on the BCG/Tremor/Keystroke screen.
type BioSenseState struct {
	View BioView
}

// GestureWandState tracks custom spell enrollment sequence numbering for TabGesture.
type GestureWandState struct {
	EnrollCount int
}
