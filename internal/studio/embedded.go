package studio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"

	rawdecode "github.com/archeopternix/go-rawdecode"
)

var errNoEmbedded = errors.New("no embedded Panasonic JPEG")

// EmbeddedPreview reads the Panasonic IFD0 JPEG without opening the sensor mosaic.
func (p Photo) EmbeddedPreview(ctx context.Context) (Base, error) {
	switch p.Info.Detection.Format {
	case rawdecode.RW2, rawdecode.PanasonicRAW, rawdecode.RWL:
	default:
		return Base{}, errNoEmbedded
	}
	if err := ctx.Err(); err != nil {
		return Base{}, err
	}
	if err := p.checkSource(); err != nil {
		return Base{}, err
	}
	file, err := os.Open(p.Path)
	if err != nil {
		return Base{}, err
	}
	defer file.Close()
	jpegStream, err := panasonicJPEG(ctx, io.NewSectionReader(file, 0, p.Identity.Size))
	if err != nil {
		return Base{}, err
	}
	config, err := jpeg.DecodeConfig(contextReader{ctx, jpegStream})
	if err != nil {
		return Base{}, fmt.Errorf("read embedded JPEG dimensions: %w", err)
	}
	if !validDimensions(config.Width, config.Height) {
		return Base{}, errors.New("embedded JPEG exceeds the pixel limit")
	}
	if _, err := jpegStream.Seek(0, io.SeekStart); err != nil {
		return Base{}, err
	}
	img, err := jpeg.Decode(contextReader{ctx, jpegStream})
	if err != nil {
		return Base{}, fmt.Errorf("decode embedded JPEG: %w", err)
	}
	if err := p.checkSource(); err != nil {
		return Base{}, err
	}
	return Base{Image: DisplayImage(img), Size: img.Bounds().Size(), Embedded: true}, ctx.Err()
}

func panasonicJPEG(ctx context.Context, file *io.SectionReader) (*io.SectionReader, error) {
	// Panasonic RAW IFD0 uses TIFF entries after its alternate 0x55 header.
	// JpgFromRaw (0x002e) stores an external byte range of type UNDEFINED.
	const (
		jpgFromRaw = 0x002e
		maxPreview = 64 << 20
		entrySize  = 12
	)
	var header [8]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return nil, err
	}
	if string(header[:4]) != "IIU\x00" {
		return nil, errNoEmbedded
	}
	order := binary.LittleEndian
	ifd := int64(order.Uint32(header[4:]))
	var countBytes [2]byte
	if ifd < int64(len(header)) {
		return nil, errors.New("invalid Panasonic IFD0 offset")
	}
	if _, err := file.ReadAt(countBytes[:], ifd); err != nil {
		return nil, fmt.Errorf("read Panasonic IFD0 size: %w", err)
	}
	count := int64(order.Uint16(countBytes[:]))
	var entry [entrySize]byte
	var offset, length int64
	for i := int64(0); i < count; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := file.ReadAt(entry[:], ifd+2+i*entrySize); err != nil {
			return nil, fmt.Errorf("read Panasonic IFD0 entry: %w", err)
		}
		typ, units := order.Uint16(entry[2:]), order.Uint32(entry[4:])
		if order.Uint16(entry[:]) == jpgFromRaw {
			if typ != 7 || units <= 4 || length != 0 {
				return nil, errors.New("invalid Panasonic JPEG entry")
			}
			offset, length = int64(order.Uint32(entry[8:])), int64(units)
		}
	}
	if length == 0 {
		return nil, errNoEmbedded
	}
	dirEnd := ifd + 2 + count*entrySize + 4
	if offset < 8 || length > maxPreview || offset+length > file.Size() ||
		(offset < dirEnd && offset+length > ifd) {
		return nil, errors.New("embedded Panasonic JPEG range is invalid or too large")
	}
	var end [2]byte
	if _, err := file.ReadAt(end[:], offset+length-int64(len(end))); err != nil {
		return nil, err
	}
	if end != [2]byte{0xff, 0xd9} {
		return nil, errors.New("embedded Panasonic JPEG is missing its end marker")
	}
	return io.NewSectionReader(file, offset, length), nil
}
