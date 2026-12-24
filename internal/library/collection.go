package library

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"path"
	"regexp"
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
	svgStyleSheet        = "xml-stylesheet"
	svgStyle             = "style"
	svgResourceAttribute = `^(?:fill|stroke|clip-path|cursor|filter|color-profile|marker(?:-start|-mid|-end)?|mask(?:-image)?|background(?:-image)?|shape-inside|shape-outside|offset-path)$`
	svgAnimate           = "animate"
	svgAnimateMotion     = "animateMotion"
	svgAnimateTransform  = "animateTransform"
	svgAnimateColor      = "animateColor"
	svgSet               = "set"
	svgDiscard           = "discard"
	svgAnimationPattern  = `|@(?:-[a-z]+-)?keyframes\b|\b(?:animation|transition)(?:-[a-z-]+)?\s*:`
	// A paint URL may start with # directly or immediately after its CSS quote.
	svgExternalPattern = "(?i)url\\s*\\(\\s*(?:[^#'\"\\s]|['\"][^#])|@import|\\\\"
	iconRawPrefix      = httpsScheme + "://" + rawHost + slash
	iconWebPrefix      = "https://github.com/"
	iconBlob           = "blob/"
	iconRaw            = "raw/"
	maxIconAddress     = 1024
	iconSegmentPattern = "^[A-Za-z0-9_.-]+$"
)

var (
	iconSegment       = regexp.MustCompile(iconSegmentPattern)
	unsafeSVG         = regexp.MustCompile(svgExternalPattern + svgAnimationPattern)
	resourceAttribute = regexp.MustCompile(svgResourceAttribute)
)

// IconSource is a repository file. Never use an author's URL directly as a request.
type IconSource struct {
	Repository, Ref, Path string
}

func ParseIconURL(address string) (IconSource, error) {
	raw, direct := strings.CutPrefix(address, iconRawPrefix)
	if !direct {
		var ok bool
		if raw, ok = strings.CutPrefix(address, iconWebPrefix); !ok {
			return IconSource{}, ErrInvalidIcon
		}
	}
	if len(address) > maxIconAddress || !validIconPath(raw) || path.Clean(raw) != raw {
		return IconSource{}, ErrInvalidIcon
	}
	for part := range strings.SplitSeq(raw, slash) {
		if part == dot || !iconSegment.MatchString(part) {
			return IconSource{}, ErrInvalidIcon
		}
	}
	owner, rest, _ := strings.Cut(raw, slash)
	repo, rest, _ := strings.Cut(rest, slash)
	if !direct {
		var ok bool
		if rest, ok = strings.CutPrefix(rest, iconBlob); !ok {
			if rest, ok = strings.CutPrefix(rest, iconRaw); !ok {
				return IconSource{}, ErrInvalidIcon
			}
		}
	}
	ref, name, _ := strings.Cut(rest, slash)
	source := IconSource{owner + slash + repo, ref, name}
	if !iconRepo.MatchString(source.Repository) || ref == emptyString || name == emptyString || iconPath(source.Repository, ref, name) == emptyString {
		return IconSource{}, ErrInvalidIcon
	}
	return source, nil
}

func (src IconSource) Collect(ctx context.Context, transport iconTransport) ([]byte, bool, error) {
	return (&Icons{net: transport}).collectImage(ctx, src.Repository, src.Ref, src.Path)
}

// ValidateIconSVG limits both collected and locally rendered artwork to static SVG.
func ValidateIconSVG(data []byte) error {
	if len(data) > MaxArtworkBytes {
		return ErrInvalidIcon
	}
	var root, inStyle bool
	var css bytes.Buffer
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
		case xml.ProcInst:
			if strings.EqualFold(el.Target, svgStyleSheet) {
				return ErrInvalidIcon
			}
		case xml.CharData:
			if inStyle {
				css.Write(el)
			}
		case xml.EndElement:
			if inStyle {
				// XML comments and CDATA can split one CSS expression into several tokens.
				if unsafeSVG.Match(css.Bytes()) {
					return ErrInvalidIcon
				}
				css.Reset()
				inStyle = false
			}
		case xml.StartElement:
			if inStyle {
				return ErrInvalidIcon
			}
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
			case svgStyle:
				inStyle = true
			case scriptElement, imageElement, svgForeignObject, iframeElement,
				svgAnimate, svgAnimateMotion, svgAnimateTransform, svgAnimateColor, svgSet, svgDiscard:
				return ErrInvalidIcon
			}
			for _, a := range el.Attr {
				if strings.HasPrefix(a.Name.Local, eventAttributePrefix) ||
					(a.Name.Local == svgStyle || resourceAttribute.MatchString(a.Name.Local)) && unsafeSVG.MatchString(a.Value) ||
					a.Name.Local == hrefAttribute && !strings.HasPrefix(strings.TrimSpace(a.Value), hashSign) {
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
func CollectIcon(ctx context.Context, transport iconTransport, repo, name, language string) (data []byte, svg bool, err error) {
	i := Icons{net: transport}
	if name != emptyString && !validIconPath(name) {
		return nil, false, ErrInvalidIcon
	}
	rec := iconRecord{Repo: repo, Ref: collectionRef}
	seen := make(map[string]bool)
	for _, candidate := range append(desktopIconPaths(name, language), pathSiteFavicon) {
		if candidate == tauriConfig || candidate == electronConfig {
			rec.Path = candidate
			raw, _, e := i.fetch(ctx, &rec, candidate, &iconValidators{}, maxReadmeBytes)
			if e != nil {
				return nil, false, e
			}
			candidate = rec.configuredIcon(raw)
		}
		candidate = iconPath(repo, collectionRef, candidate)
		if candidate == emptyString || seen[candidate] {
			continue
		}
		seen[candidate] = true
		data, svg, err = i.collectImage(ctx, repo, collectionRef, candidate)
		if err != nil || len(data) != emptyCount {
			return data, svg, err
		}
	}
	readme, _, err := i.fetch(ctx, &rec, readmeFilename, &rec.Readme, maxReadmeBytes)
	if err != nil {
		return nil, false, err
	}
	candidate := discoverIcon(repo, collectionRef, readme)
	if candidate == emptyString || seen[candidate] {
		return nil, false, nil
	}
	return i.collectImage(ctx, repo, collectionRef, candidate)
}

func (i *Icons) collectImage(ctx context.Context, repo, ref, name string) ([]byte, bool, error) {
	rec := iconRecord{Repo: repo, Ref: ref, Path: name}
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
