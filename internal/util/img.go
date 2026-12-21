package util

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"slices"

	"github.com/govdbot/govd/internal/logger"
	"github.com/govdbot/govd/internal/models"
	"golang.org/x/image/draw"

	_ "image/gif" // register GIF decoder
	_ "image/png" // register PNG decoder

	_ "golang.org/x/image/webp" // register WebP decoder
)

var (
	jpegHeader = []byte{0xFF, 0xD8, 0xFF}
	pngHeader  = []byte{0x89, 0x50, 0x4E, 0x47}
	gifHeader  = []byte{0x47, 0x49, 0x46}
	riffHeader = []byte{0x52, 0x49, 0x46, 0x46}
	webpHeader = []byte{0x57, 0x45, 0x42, 0x50}
)

type imageBounds struct {
	W int32
	H int32
}

func ImgToJPEG(
	file io.ReadSeeker,
	outputPath string,
	resize int,
) (*imageBounds, error) {
	outputFile, err := os.Create(outputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create output file: %w", err)
	}
	defer outputFile.Close()

	img, isJPEG, err := DecodeImage(file, resize)
	if err != nil {
		os.Remove(outputPath)
		return nil, err
	}
	bounds := &imageBounds{
		W: int32(img.Bounds().Dx()),
		H: int32(img.Bounds().Dy()),
	}
	logger.L.Debugf("image dimensions: %dx%d", bounds.W, bounds.H)
	if isJPEG {
		if _, err = io.Copy(outputFile, file); err != nil {
			os.Remove(outputPath)
			return nil, fmt.Errorf("failed to copy image: %w", err)
		}
		return bounds, nil
	}
	err = jpeg.Encode(outputFile, img, nil)
	if err != nil {
		os.Remove(outputPath)
		return nil, fmt.Errorf("failed to encode image: %w", err)
	}

	return bounds, nil
}

const (
	// telegram refuses photos over 10 MB, and
	// shrinks them to 2560 pixels in any case
	maxPhotoBytes = 10 << 20
	maxPhotoSide  = 2560
	photoQuality  = 95
)

// saves a photo ready to be sent, and returns its path: basePath plus the
// extension. jpeg, png and webp stay as they are, so that the only lossy
// conversion is telegram's own; anything else becomes jpeg
func SavePhoto(file *bytes.Reader, basePath string) (string, *imageBounds, error) {
	kind, err := DetectImageFormat(file)
	if err != nil {
		return "", nil, err
	}
	switch kind {
	case models.ImageFormatJPEG, models.ImageFormatPNG, models.ImageFormatWEBP:
		config, _, err := image.DecodeConfig(file)
		if err != nil {
			return "", nil, fmt.Errorf("failed to decode image: %w", err)
		}
		bounds := &imageBounds{W: int32(config.Width), H: int32(config.Height)}
		// what goes as a file has no such limit
		if file.Size() > maxPhotoBytes && models.FitsPhoto(bounds.W, bounds.H) {
			break
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return "", nil, err
		}
		path := basePath + "." + ImageExtension(kind)
		return path, bounds, SaveFile(file, path)
	}
	path := basePath + ".jpeg"
	bounds, err := PhotoToJPEG(file, path)
	return path, bounds, err
}

// converts a photo to jpeg, no bigger than telegram would make it,
// and returns the size it had before
func PhotoToJPEG(file io.ReadSeeker, outputPath string) (*imageBounds, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := DecodeImage(file, 0)
	if err != nil {
		return nil, err
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bounds := &imageBounds{W: int32(w), H: int32(h)}
	if models.FitsPhoto(bounds.W, bounds.H) {
		w, h = fitWithin(w, h, maxPhotoSide)
	}
	if err := writeJPEG(img, w, h, draw.CatmullRom, photoQuality, outputPath); err != nil {
		return nil, err
	}
	return bounds, nil
}

// the size that keeps the proportions with no side over the limit.
// rounds up, or a photo just within telegram's 20:1 would no longer be
func fitWithin(w int, h int, limit int) (int, int) {
	longest := max(w, h)
	if longest <= limit {
		return w, h
	}
	return (w*limit + longest - 1) / longest, (h*limit + longest - 1) / longest
}

func writeJPEG(
	img image.Image,
	w int, h int,
	scaler draw.Scaler,
	quality int,
	outputPath string,
) error {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// jpeg has no transparency: without this it would come out black
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	if img.Bounds().Dx() == w && img.Bounds().Dy() == h {
		draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Over)
	} else {
		scaler.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)
	}
	outputFile, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(outputFile, dst, &jpeg.Options{Quality: quality}); err != nil {
		outputFile.Close()
		return err
	}
	return outputFile.Close()
}

func ImageExtension(kind models.ImageFormat) string {
	switch kind {
	case models.ImageFormatJPEG:
		return "jpg"
	case models.ImageFormatHEIF:
		return "heic"
	}
	return string(kind)
}

func SaveFile(content io.Reader, path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, content); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// telegram wants previews within 320x320
const thumbnailSize = 320

// writes a small jpeg preview, and returns the size of the image itself
func ImgThumbnail(file io.ReadSeeker, outputPath string) (*imageBounds, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := DecodeImage(file, 0)
	if err != nil {
		return nil, err
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	thumbW, thumbH := fitWithin(w, h, thumbnailSize)
	err = writeJPEG(img, thumbW, thumbH, draw.ApproxBiLinear, jpeg.DefaultQuality, outputPath)
	if err != nil {
		return nil, err
	}
	return &imageBounds{W: int32(w), H: int32(h)}, nil
}

func DecodeImage(
	file io.ReadSeeker,
	resize int,
) (image.Image, bool, error) {
	defer file.Seek(0, io.SeekStart)

	format, err := DetectImageFormat(file)
	if err != nil {
		return nil, false, err
	}
	logger.L.Debugf("detected image format: %s", format)

	if format == "jpeg" {
		img, err := jpeg.Decode(file)
		if err != nil {
			return nil, false, fmt.Errorf("failed to decode image: %w", err)
		}
		if resize > 0 {
			dst := image.NewRGBA(image.Rect(0, 0, resize, resize))
			draw.NearestNeighbor.Scale(
				dst, dst.Bounds(),
				img, img.Bounds(),
				draw.Over, nil,
			)
			return dst, true, nil
		}
		return img, true, nil
	}
	img, _, err := image.Decode(file)
	if err != nil {
		return nil, false, fmt.Errorf("failed to decode image: %w", err)
	}
	return img, false, nil
}

func DetectImageFormat(file io.ReadSeeker) (models.ImageFormat, error) {
	// reset file position after detection
	defer file.Seek(0, io.SeekStart)

	header := make([]byte, 128)

	_, err := file.Read(header)
	if err != nil {
		return "", fmt.Errorf("failed to read file header: %w", err)
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("failed to reset file position: %w", err)
	}
	if len(header) < 12 {
		return "", fmt.Errorf("file header too short: %d bytes", len(header))
	}
	if bytes.HasPrefix(header, jpegHeader) {
		return models.ImageFormatJPEG, nil
	}
	if bytes.HasPrefix(header, pngHeader) {
		return models.ImageFormatPNG, nil
	}
	if bytes.HasPrefix(header, gifHeader) {
		return models.ImageFormatGIF, nil
	}
	if isHEIF(header) {
		return models.ImageFormatHEIF, nil
	}
	if bytes.HasPrefix(header, riffHeader) {
		if bytes.Equal(header[8:12], webpHeader) {
			return models.ImageFormatWEBP, nil
		}
		logger.L.Debugf("unknown image header: %x", header)
		return "", ErrUnsupportedImageFormat
	}

	logger.L.Debugf("unknown image header: %x", header)
	return "", ErrUnsupportedImageFormat
}

func isHEIF(header []byte) bool {
	isHeif := header[0] == 0x00 && header[1] == 0x00 &&
		header[2] == 0x00 && (header[3] == 0x18 || header[3] == 0x1C) &&
		bytes.Equal(header[4:8], []byte("ftyp"))
	if !isHeif {
		return false
	}
	heifBrands := []string{"heic", "heix", "mif1", "msf1"}
	brand := string(header[8:12])

	return slices.Contains(heifBrands, brand)
}
