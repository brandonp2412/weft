package media

import (
	"bytes"
	"encoding/binary"
)

type Orientation uint16

// JPEGOrientation reads the orientation in the JPEG's primary EXIF directory.
func JPEGOrientation(data []byte) Orientation {
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		return 1
	}
	data = data[2:]
	for len(data) > 0 && data[0] == 0xff {
		for len(data) > 0 && data[0] == 0xff {
			data = data[1:]
		}
		if len(data) == 0 || data[0] == 0xda || data[0] == 0xd9 {
			break
		}
		marker := data[0]
		data = data[1:]
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		if len(data) < 2 {
			break
		}
		size := int(binary.BigEndian.Uint16(data))
		if size < 2 || size > len(data) {
			break
		}
		if marker == 0xe1 && bytes.HasPrefix(data[2:size], []byte("Exif\x00\x00")) {
			if orientation := exifOrientation(data[8:size]); orientation != 0 {
				return orientation
			}
		}
		data = data[size:]
	}
	return 1
}

func exifOrientation(tiff []byte) Orientation {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	offset := order.Uint32(tiff[4:])
	if order.Uint16(tiff[2:]) != 42 || offset < 8 || offset > uint32(len(tiff)-2) {
		return 0
	}
	directory := tiff[offset:]
	count := int(order.Uint16(directory))
	entries := directory[2:]
	if count > len(entries)/12 {
		return 0
	}
	for i := range count {
		entry := entries[i*12:][:12]
		if order.Uint16(entry) == 0x0112 && order.Uint16(entry[2:]) == 3 && order.Uint32(entry[4:]) == 1 {
			value := order.Uint16(entry[8:])
			if value >= 1 && value <= 8 {
				return Orientation(value)
			}
		}
	}
	return 0
}

func (o Orientation) Size(width, height int) (int, int) {
	if o >= 5 && o <= 8 {
		return height, width
	}
	return width, height
}
