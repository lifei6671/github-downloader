package library

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"path"
	"strconv"
	"strings"
)

const (
	MaxArtworkBytes      = 128 << 10
	collectionRef        = "HEAD"
	svgElement           = "svg"
	svgWidth             = "width"
	svgHeight            = "height"
	svgPixels            = "px"
	svgPrecision         = 64
	hashSign             = "#"
	eventAttributePrefix = "on"
	hrefAttribute        = "href"
	iframeElement        = "iframe"
	imageElement         = "image"
	scriptElement        = "script"
	svgForeignObject     = "foreignObject"
)

// ValidateIconSVG limits both collected and locally rendered artwork to static SVG.
func ValidateIconSVG(data []byte) error {
	if len(data) > MaxArtworkBytes {
		return ErrInvalidIcon
	}
	var root bool
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ErrInvalidIcon
		}
		switch el := token.(type) {
		case xml.Directive:
			return ErrInvalidIcon
		case xml.StartElement:
			if !root {
				if el.Name.Local != svgElement {
					return ErrInvalidIcon
				}
				// Reject wide README headers before they reach the published pack.
				var width, height float64
				for _, attr := range el.Attr {
					switch attr.Name.Local {
					case svgWidth:
						width, _ = strconv.ParseFloat(strings.TrimSuffix(attr.Value, svgPixels), svgPrecision)
					case svgHeight:
						height, _ = strconv.ParseFloat(strings.TrimSuffix(attr.Value, svgPixels), svgPrecision)
					}
				}
				if width > imageOrigin && height > imageOrigin && (max(width, height) > maxIconSize || min(width, height)*aspectDenominator < max(width, height)*aspectNumerator) {
					return ErrInvalidIcon
				}
				root = true
			}
			switch el.Name.Local {
			case scriptElement, imageElement, svgForeignObject, iframeElement:
				return ErrInvalidIcon
			}
			for _, a := range el.Attr {
				if strings.HasPrefix(a.Name.Local, eventAttributePrefix) || a.Name.Local == hrefAttribute && !strings.HasPrefix(strings.TrimSpace(a.Value), hashSign) {
					return ErrInvalidIcon
				}
			}
		}
	}
	if !root {
		return ErrInvalidIcon
	}
	return nil
}

// CollectIcon runs in the registry tool. Paths never select a different host or ref.
// Raster images are reduced to PNG here. SVG is rendered locally without fetching assets.
func CollectIcon(ctx context.Context, transport iconTransport, repo, name string) (data []byte, svg bool, err error) {
	i := Icons{net: transport}
	if name != emptyString {
		if !validIconPath(name) {
			return nil, false, ErrInvalidIcon
		}
		name = iconPath(repo, collectionRef, name)
		if name != emptyString {
			data, svg, err = i.collectImage(ctx, repo, name)
			if err != nil || len(data) != emptyCount {
				return data, svg, err
			}
		}
	}
	rec := iconRecord{Repo: repo, Ref: collectionRef}
	readme, _, err := i.fetch(ctx, &rec, readmeFilename, &rec.Readme, maxReadmeBytes)
	if err != nil {
		return nil, false, err
	}
	candidate := discoverIcon(repo, collectionRef, readme)
	if candidate == emptyString || candidate == name {
		return nil, false, nil
	}
	return i.collectImage(ctx, repo, candidate)
}

func (i *Icons) collectImage(ctx context.Context, repo, name string) ([]byte, bool, error) {
	rec := iconRecord{Repo: repo, Ref: collectionRef, Path: name}
	if strings.EqualFold(path.Ext(name), extSvg) {
		raw, _, err := i.fetch(ctx, &rec, name, &rec.Image, MaxArtworkBytes)
		if err != nil || len(raw) == emptyCount {
			return nil, false, err
		}
		if err = ValidateIconSVG(raw); err != nil {
			return nil, false, nil
		}
		return raw, true, nil
	}
	data, err := i.fetchImage(ctx, &rec, nil, nil)
	return data, false, err
}
