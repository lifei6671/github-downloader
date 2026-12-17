package catalog

import (
	"bytes"
	"encoding/json"
	"io"
)

const (
	schemaKey  = "schema_version"
	matchKey   = "match_version"
	minimumKey = "min_client_version"
	endObject  = json.Delim('}')
	endArray   = json.Delim(']')
)

// Validate framing independently of v1 so a future schema with new fields
// is distinguishable from a malformed snapshot.
func checkVersion(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var stack []map[string]bool
	var key string
	header := map[string]any{}
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		n := len(stack)
		if tok == endObject || tok == endArray {
			stack = stack[:n-one]
			if len(stack) == zero {
				if _, e = d.Token(); e != io.EOF {
					return ErrInvalid
				}
				break
			}
			continue
		}
		if n == zero && tok != object {
			return ErrInvalid
		}
		if n > zero && stack[n-one] != nil && key == empty {
			name, ok := tok.(string)
			if !ok || name == empty || stack[n-one][name] {
				return ErrInvalid
			}
			stack[n-one][name] = true
			key = name
			continue
		}
		if n == one {
			header[key] = tok
		}
		key = empty
		switch tok {
		case object:
			stack = append(stack, map[string]bool{})
		case array:
			stack = append(stack, nil)
		}
		if len(stack) > maxDepth {
			return ErrInvalid
		}
	}
	if len(stack) != zero {
		return ErrInvalid
	}
	for name, want := range map[string]int{schemaKey: SchemaVersion, matchKey: MatchVersion} {
		value, ok := header[name].(json.Number)
		if !ok {
			return ErrInvalid
		}
		n, e := value.Int64()
		if e != nil || n <= zero {
			return ErrInvalid
		}
		if n != int64(want) {
			return ErrVersion
		}
	}
	if token, ok := header[minimumKey]; ok {
		version, ok := token.(string)
		if !ok || !canonical(version) {
			return ErrInvalid
		}
		if !SupportsMinimum(version) {
			return ErrVersion
		}
	}
	return nil
}
