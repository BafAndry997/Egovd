package models

type SendFormatsOptions struct {
	Caption   string
	IsSpoiler bool
	IsStored  bool
	Delete    bool

	// adds resolution, size and format of the photos to the caption
	PhotoInfo bool
}
