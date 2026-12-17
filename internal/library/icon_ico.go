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
	if len(data) < icoHeaderSize || len(data) > maxIconBytes || le.Uint32(data) != icoMagic {
		return nil
	}
	stride := icoStride
	if resource != nil {
		stride = resourceStride
	}
	count := int(le.Uint16(data[icoCountOffset:]))
	if count > maxIconFrames || icoHeaderSize+count*stride > len(data) {
		return nil
	}
	var best []byte
	bestSize := noIconSize
	for n := range count {
		e := data[icoHeaderSize+n*stride:]
		size := int(e[firstIndex])
		if size == encodedFullSize {
			size = fullIconSize
		}
		if e[firstIndex] != e[secondIndex] || size < minIconSize || size <= bestSize {
			continue
		}
		var frame []byte
		if resource != nil {
			frame = resource(le.Uint16(e[icoResourceOffset:]))
		} else {
			start, length := int64(le.Uint32(e[icoDataOffset:])), int64(le.Uint32(e[icoLengthOffset:]))
			if start < int64(icoHeaderSize+count*stride) || start+length > int64(len(data)) {
				continue
			}
			frame = data[start : start+length]
		}
		if len(frame) < dibHeaderSize || len(frame) > maxIconBytes {
			continue
		}
		var png []byte
		var err error
		if bytes.HasPrefix(frame, []byte(pngSignature)) {
			if binary.BigEndian.Uint32(frame[pngWidthOffset:]) != uint32(size) || binary.BigEndian.Uint32(frame[pngHeightOffset:]) != uint32(size) {
				continue
			}
			png, err = Thumbnail(frame)
		} else if le.Uint32(frame) == dibHeaderSize && le.Uint32(frame[dibWidthOffset:]) == uint32(size) &&
			le.Uint32(frame[dibHeightOffset:]) == uint32(dibHeightFactor*size) && le.Uint16(frame[dibDepthOffset:]) == dibDepth &&
			le.Uint32(frame[dibCompressionOffset:]) == dibUncompressed && len(frame) >= dibHeaderSize+pixelBytes*size*size {
			// Uncompressed BGRA, bottom up. The height includes the AND mask.
			src := image.NewNRGBA(image.Rect(imageOrigin, imageOrigin, size, size))
			var alpha byte
			for y := range size {
				for x := range size {
					p := frame[dibHeaderSize+pixelBytes*((size-lastIndexOffset-y)*size+x):]
					dst := src.Pix[pixelBytes*(y*size+x):]
					dst[redIndex], dst[greenIndex], dst[blueIndex], dst[alphaIndex] = p[blueIndex], p[greenIndex], p[redIndex], p[alphaIndex]
					alpha |= p[alphaIndex]
				}
			}
			if alpha != transparentAlpha {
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

const (
	alphaIndex           = 3
	blueIndex            = 2
	dibCompressionOffset = 16
	dibDepth             = 32
	dibDepthOffset       = 14
	dibHeaderSize        = 40
	dibHeightFactor      = 2
	dibHeightOffset      = 8
	dibUncompressed      = 0
	dibWidthOffset       = 4
	encodedFullSize      = 0
	fullIconSize         = 256
	greenIndex           = 1
	icoCountOffset       = 4
	icoDataOffset        = 12
	icoHeaderSize        = 6
	icoLengthOffset      = 8
	icoMagic             = 0x10000
	icoResourceOffset    = 12
	icoStride            = 16
	maxIconFrames        = 128
	noIconSize           = 0
	pixelBytes           = 4
	pngHeightOffset      = 20
	pngWidthOffset       = 16
	redIndex             = 0
	resourceStride       = 14
	transparentAlpha     = 0
)
