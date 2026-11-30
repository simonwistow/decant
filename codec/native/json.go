// Package native implements decant's own lossless formats: JSON and CSV.
//
// Lossless means a cellar written and read back is the same cellar: every
// field, ID, removal and tasting survives. That makes these formats suitable
// for storage, unlike the app formats, which can only hold what each app
// knows about.
package native

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/simonwistow/decant/cellar"
	"github.com/simonwistow/decant/codec"
)

// FormatName identifies decant files. It is written into every JSON file.
const FormatName = "decant"

// JSONVersion is the version of the JSON layout this package writes. Readers
// accept this version and earlier ones.
const JSONVersion = 1

func init() {
	codec.Register(JSON{})
	codec.Register(CSV{})
}

// JSON is the native JSON codec. A file looks like
//
//	{"format": "decant", "version": 1, "cellar": {"producers": [...], "wines": [...], "bottles": [...]}}
type JSON struct{}

type envelope struct {
	Format  string          `json:"format"`
	Version int             `json:"version"`
	Cellar  json.RawMessage `json:"cellar"`
}

// Name implements [codec.Codec].
func (JSON) Name() string { return "json" }

// Detect implements [codec.Codec]. It claims files whose top-level "format"
// is "decant".
func (JSON) Detect(files []codec.File) []codec.Match {
	var out []codec.Match
	for _, f := range files {
		data := bytes.TrimPrefix(f.Data, utf8BOM)
		if len(bytes.TrimSpace(data)) == 0 || bytes.TrimSpace(data)[0] != '{' {
			continue
		}
		var e struct {
			Format string `json:"format"`
		}
		if json.Unmarshal(data, &e) == nil && e.Format == FormatName {
			out = append(out, codec.Match{File: f.Name, Codec: "json", Kind: "cellar", Confidence: codec.Certain})
		}
	}
	return out
}

// Decode implements [codec.Codec]. It expects exactly one file.
func (JSON) Decode(files []codec.File) (*cellar.Cellar, *codec.Report, error) {
	if len(files) != 1 {
		return nil, nil, fmt.Errorf("native json: want 1 file, got %d", len(files))
	}
	c, err := DecodeJSON(files[0].Data)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", files[0].Name, err)
	}
	return c, &codec.Report{}, nil
}

// Encode implements [codec.Codec]. The single file is named "cellar.json".
func (JSON) Encode(c *cellar.Cellar) ([]codec.File, *codec.Report, error) {
	data, err := EncodeJSON(c)
	if err != nil {
		return nil, nil, err
	}
	return []codec.File{{Name: "cellar.json", Data: data}}, &codec.Report{}, nil
}

// EncodeJSON returns c as an indented native JSON document.
func EncodeJSON(c *cellar.Cellar) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	inner, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(envelope{Format: FormatName, Version: JSONVersion, Cellar: inner}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DecodeJSON parses a native JSON document.
func DecodeJSON(data []byte) (*cellar.Cellar, error) {
	var e envelope
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, utf8BOM)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		return nil, fmt.Errorf("native json: %w", err)
	}
	if e.Format != FormatName {
		return nil, fmt.Errorf("native json: format is %q, not %q", e.Format, FormatName)
	}
	if e.Version < 1 || e.Version > JSONVersion {
		return nil, fmt.Errorf("native json: unsupported version %d (this build reads up to %d)", e.Version, JSONVersion)
	}
	c := cellar.New()
	if len(e.Cellar) > 0 {
		if err := c.UnmarshalJSON(e.Cellar); err != nil {
			return nil, fmt.Errorf("native json: %w", err)
		}
	}
	return c, nil
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}
