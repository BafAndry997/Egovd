package models

type ProgressStage int

const (
	StageDownload ProgressStage = iota
	StageConvert
	StageUpload
)

// percent value for stages that can't tell how far they are
const ProgressUnknown = -1

// tells whoever is waiting how the download is going.
// does nothing when nobody is listening (e.g. inline mode)
func (e *ExtractorContext) ReportProgress(stage ProgressStage, percent int) {
	if e.Progress != nil {
		e.Progress(stage, percent)
	}
}
