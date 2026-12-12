package library

import (
	"bytes"
	"encoding/binary"
	"image"
)

// ICO files and Windows group resources share a directory layout. A group
// ends each entry with a resource ID instead of an offset in the file.
func iconFrames(data []byte, resource func(uint16) []byte) []byte {
	le := binary.LittleEndian
	if len(data) < 6 || len(data) > maxIconBytes || le.Uint32(data) != 0x10000 {
		return nil
	}
	stride := 16
	if resource != nil {
		stride = 14
	}
	count := int(le.Uint16(data[4:]))
	if count > 128 || 6+count*stride > len(data) {
		return nil
	}
	var best []byte
	bestSize := 0
	for n := range count {
		e := data[6+n*stride:]
		size := int(e[0])
		if size == 0 {
			size = 256
		}
		if e[0] != e[1] || size < 32 || size <= bestSize {
			continue
		}
		var frame []byte
		if resource != nil {
			frame = resource(le.Uint16(e[12:]))
		} else {
			start, length := int64(le.Uint32(e[12:])), int64(le.Uint32(e[8:]))
			if start < int64(6+count*stride) || start+length > int64(len(data)) {
				continue
			}
			frame = data[start : start+length]
		}
		if len(frame) < 40 || len(frame) > maxIconBytes {
			continue
		}
		var png []byte
		var err error
		if bytes.HasPrefix(frame, []byte(pngSignature)) {
			if binary.BigEndian.Uint32(frame[16:]) != uint32(size) || binary.BigEndian.Uint32(frame[20:]) != uint32(size) {
				continue
			}
			png, err = thumbnail(frame)
		} else if le.Uint32(frame) == 40 && le.Uint32(frame[4:]) == uint32(size) &&
			le.Uint32(frame[8:]) == uint32(2*size) && le.Uint16(frame[14:]) == 32 &&
			le.Uint32(frame[16:]) == 0 && len(frame) >= 40+4*size*size {
			// Uncompressed BGRA, bottom up. The height includes the AND mask.
			src := image.NewNRGBA(image.Rect(0, 0, size, size))
			var alpha byte
			for y := range size {
				for x := range size {
					p := frame[40+4*((size-1-y)*size+x):]
					dst := src.Pix[4*(y*size+x):]
					dst[0], dst[1], dst[2], dst[3] = p[2], p[1], p[0], p[3]
					alpha |= p[3]
				}
			}
			if alpha != 0 {
				png, err = scaleIcon(src)
			}
		}
		if err != nil {
			continue
		}
		if png != nil {
			bestSize, best = size, png
		}
	}
	return best
}
