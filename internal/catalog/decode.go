// Package catalog implements the v1 portable registry protocol.
package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

const (
	MaxBytes      = 8 << 20
	MaxPackages   = 1000
	MaxCategories = 64
	MaxProfiles   = 16
	MaxTags       = 16
	maxDepth      = 16
	maxEntries    = 100000
	wireTag       = "json"
	optional      = "omitempty"
	separator     = ","
	localOnly     = "expected"
	iconField     = "icon_url"
	object        = json.Delim('{')
	array         = json.Delim('[')
	fieldError    = "%s: %w"
	elementError  = "[%d]: %w"
	invalidField  = "unknown, repeated or forbidden field %q"
	missingField  = "missing field %q"
	errBudget     = "input exceeds %d bytes"
)

func limited(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+one))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf(errBudget, limit)
	}
	return b, nil
}

// encoding/json alone accepts case aliases, duplicate keys, null scalars and
// missing required fields. Check the exact wire shape before typed decoding.
type shapeReader struct {
	*json.Decoder
	fields map[reflect.Type]map[string]reflect.StructField
}

func (d *shapeReader) schema(t reflect.Type) map[string]reflect.StructField {
	if fields, ok := d.fields[t]; ok {
		return fields
	}
	fields := make(map[string]reflect.StructField)
	for _, f := range reflect.VisibleFields(t) {
		name, _, _ := strings.Cut(f.Tag.Get(wireTag), separator)
		if name != empty && name != localOnly {
			fields[name] = f
		}
	}
	d.fields[t] = fields
	return fields
}
func (d *shapeReader) check(t reflect.Type, depth int) error {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token == nil {
		return ErrInvalid
	}
	delim, container := token.(json.Delim)
	if !container {
		if t.Kind() == reflect.Struct || t.Kind() == reflect.Slice {
			return ErrInvalid
		}
		return nil
	}
	if depth > maxDepth {
		return ErrInvalid
	}
	switch {
	case delim == object && t.Kind() == reflect.Struct:
		fields := d.schema(t)
		seen := make(map[string]bool, len(fields))
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key, ok := k.(string)
			f, exists := fields[key]
			if !ok || !exists || seen[key] {
				return fmt.Errorf(invalidField, key)
			}
			seen[key] = true
			// Reject an explicitly empty URL before unmarshalling loses its presence.
			if key == iconField {
				value, err := d.Token()
				if err != nil {
					return err
				}
				if address, ok := value.(string); !ok || address == empty {
					return fmt.Errorf(invalidField, key)
				}
				continue
			}
			if err := d.check(f.Type, depth+one); err != nil {
				return fmt.Errorf(fieldError, key, err)
			}
		}
		for key, f := range fields {
			if !seen[key] && !strings.HasSuffix(f.Tag.Get(wireTag), separator+optional) {
				return fmt.Errorf(missingField, key)
			}
		}
	case delim == array && t.Kind() == reflect.Slice:
		for i := zero; d.More(); i++ {
			if i >= maxEntries {
				return ErrInvalid
			}
			if err := d.check(t.Elem(), depth+one); err != nil {
				return fmt.Errorf(elementError, i, err)
			}
		}
	default:
		return ErrInvalid
	}
	_, err = d.Token()
	return err
}
func decode(b []byte, out any) error {
	if !utf8.Valid(b) {
		return ErrInvalid
	}
	switch out.(type) {
	case *Catalog, *Source:
		if err := checkVersion(b); err != nil {
			return err
		}
	}
	d := shapeReader{json.NewDecoder(bytes.NewReader(b)), make(map[reflect.Type]map[string]reflect.StructField)}
	d.UseNumber()
	if err := d.check(reflect.TypeOf(out).Elem(), one); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrInvalid
	}
	return json.Unmarshal(b, out)
}
