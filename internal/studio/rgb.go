package studio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"slices"
)

func (p Photo) readRGB(ctx context.Context) (image.Image, error) {
	f, err := os.Open(p.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	config, format, err := image.DecodeConfig(contextReader{ctx, f})
	if err != nil {
		return nil, fmt.Errorf("read image dimensions: %w", err)
	}
	if format != p.RGB || !validDimensions(config.Width, config.Height) {
		return nil, errors.New("source format changed or image exceeds the 25 megapixel limit")
	}
	if config.ColorModel == color.CMYKModel {
		return nil, errors.New("convert CMYK JPEG to sRGB before opening")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	r := bufio.NewReader(contextReader{ctx, f})
	if format == "png" {
		err = checkPNG(r)
	} else {
		err = checkJPEG(r)
	}
	if err != nil {
		return nil, fmt.Errorf("input color or orientation: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(contextReader{ctx, f})
	return img, err
}

func checkPNG(r *bufio.Reader) error {
	if _, err := r.Discard(8); err != nil {
		return err
	}
	for {
		var header [8]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return err
		}
		size := int64(binary.BigEndian.Uint32(header[:4]))
		if size > maxInput {
			return errors.New("PNG chunk exceeds the input limit")
		}
		switch string(header[4:]) {
		case "IDAT":
			return nil
		case "IEND":
			return errors.New("PNG image data is missing")
		case "iCCP", "cICP", "cLLI", "mDCV":
			return errors.New("convert this color-tagged PNG to standard sRGB before opening")
		case "gAMA", "cHRM":
			// Accept the canonical sRGB fallback values.
			standard := []uint32{45455}
			if string(header[4:]) == "cHRM" {
				standard = []uint32{31270, 32900, 64000, 33000, 30000, 60000, 15000, 6000}
			}
			if size != int64(4*len(standard)) {
				return errors.New("invalid PNG color chunk")
			}
			for _, expected := range standard {
				var value uint32
				if err := binary.Read(r, binary.BigEndian, &value); err != nil {
					return err
				}
				if value != expected {
					return errors.New("convert non-sRGB PNG to sRGB before opening")
				}
			}
			size = 0
		case "eXIf":
			if size > 1<<20 {
				return errors.New("PNG EXIF exceeds the metadata limit")
			}
			data := make([]byte, size)
			if _, err := io.ReadFull(r, data); err != nil {
				return err
			}
			if err := checkEXIF(data); err != nil {
				return err
			}
			size = 0
		}
		if _, err := io.CopyN(io.Discard, r, size+4); err != nil {
			return err
		}
	}
}

func checkJPEG(r *bufio.Reader) error {
	if _, err := r.Discard(2); err != nil {
		return err
	}
	for {
		prefix, err := r.ReadByte()
		if err != nil {
			return err
		}
		if prefix != 0xff {
			return errors.New("invalid JPEG marker")
		}
		marker := byte(0xff)
		for marker == 0xff {
			marker, err = r.ReadByte()
			if err != nil {
				return err
			}
		}
		if marker == 0xda {
			return nil
		}
		var size uint16
		if err := binary.Read(r, binary.BigEndian, &size); err != nil {
			return err
		}
		if size < 2 {
			return errors.New("invalid JPEG segment size")
		}
		data := make([]byte, int(size)-2)
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		if marker == 0xe2 && bytes.HasPrefix(data, []byte("ICC_PROFILE\x00")) {
			return errors.New("convert this ICC-tagged JPEG to untagged sRGB before opening")
		}
		if marker == 0xe1 && bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
			if err := checkEXIF(data[6:]); err != nil {
				return err
			}
		}
	}
}

func checkEXIF(data []byte) error {
	if len(data) < 8 {
		return errors.New("incomplete EXIF header")
	}
	var order binary.ByteOrder = binary.LittleEndian
	switch string(data[:2]) {
	case "MM":
		order = binary.BigEndian
	case "II":
	default:
		return errors.New("invalid EXIF byte order")
	}
	readIFD := func(offset uint32) ([]byte, error) {
		if offset < 8 || uint64(offset)+2 > uint64(len(data)) {
			return nil, errors.New("invalid EXIF offset")
		}
		dir := data[offset:]
		count := int(order.Uint16(dir[:2]))
		if count > (len(dir)-2)/12 {
			return nil, errors.New("incomplete EXIF directory")
		}
		return dir[2 : 2+12*count], nil
	}
	if order.Uint16(data[2:4]) != 42 {
		return errors.New("invalid EXIF header")
	}
	root, err := readIFD(order.Uint32(data[4:8]))
	if err != nil {
		return err
	}
	for entry := range slices.Chunk(root, 12) {
		switch order.Uint16(entry) {
		case 0x0112:
			if order.Uint16(entry[2:]) != 3 || order.Uint32(entry[4:]) != 1 || order.Uint16(entry[8:]) != 1 {
				return errors.New("apply the EXIF orientation to the RGB input before opening")
			}
		case 0x8769:
			exif, err := readIFD(order.Uint32(entry[8:]))
			if err != nil {
				return err
			}
			for field := range slices.Chunk(exif, 12) {
				if order.Uint16(field) == 0xa001 && order.Uint16(field[8:]) != 1 {
					return errors.New("convert this EXIF-tagged image to standard sRGB before opening")
				}
			}
		}
	}
	return nil
}
