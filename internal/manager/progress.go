// Package manager orchestrates install, uninstall, scan and launch flows on
// top of the appimage, desktop, registry and config packages. It never
// touches UI code; progress is reported through callbacks.
package manager

// Stage identifies a step of the install pipeline.
type Stage int

const (
	StageValidate Stage = iota
	StageExtract
	StageMove
	StageIcons
	StageEntry
	StageDone
)

func (s Stage) String() string {
	switch s {
	case StageValidate:
		return "validate"
	case StageExtract:
		return "extract"
	case StageMove:
		return "move"
	case StageIcons:
		return "icons"
	case StageEntry:
		return "entry"
	case StageDone:
		return "done"
	default:
		return "unknown"
	}
}

// Progress reports where the install pipeline is.
type Progress struct {
	Stage  Stage
	Detail string
	// BytesDone and BytesTotal are filled during cross-device copies.
	BytesDone  int64
	BytesTotal int64
}

// ProgressFunc receives install progress; may be nil.
type ProgressFunc func(Progress)
