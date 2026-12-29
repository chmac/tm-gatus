package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// parsePlist decodes an XML property list into map[string]any, []any, string,
// int64, float64, bool, time.Time. <data> is kept as its base64 string. The
// standard library has no plist support and plutil can't emit JSON for plists
// containing dates or data, so this small decoder reads `plutil -convert xml1`.
func parsePlist(r io.Reader) (any, error) {
	d := xml.NewDecoder(r)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil, errors.New("plist: no <plist> element")
		}
		if err != nil {
			return nil, fmt.Errorf("plist: %w", err)
		}
		if s, ok := tok.(xml.StartElement); ok && s.Name.Local == "plist" {
			break
		}
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("plist: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return parseValue(d, t)
		case xml.EndElement:
			return nil, errors.New("plist: empty <plist>")
		}
	}
}

func parseValue(d *xml.Decoder, start xml.StartElement) (any, error) {
	name := start.Name.Local
	switch name {
	case "dict":
		return parseDict(d)
	case "array":
		return parseArray(d)
	case "string", "data", "integer", "real", "date":
		var s string
		if err := d.DecodeElement(&s, &start); err != nil {
			return nil, fmt.Errorf("plist: %w", err)
		}
		s = strings.TrimSpace(s)
		switch name {
		case "integer":
			return strconv.ParseInt(s, 10, 64)
		case "real":
			return strconv.ParseFloat(s, 64)
		case "date":
			return time.Parse(time.RFC3339, s)
		}
		return s, nil
	case "true", "false":
		return name == "true", d.Skip()
	}
	return nil, d.Skip()
}

func parseDict(d *xml.Decoder) (map[string]any, error) {
	m := map[string]any{}
	var key string
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("plist: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "key" {
				if err := d.DecodeElement(&key, &t); err != nil {
					return nil, fmt.Errorf("plist: %w", err)
				}
				continue
			}
			v, err := parseValue(d, t)
			if err != nil {
				return nil, err
			}
			if key == "" {
				return nil, errors.New("plist: dict value without key")
			}
			m[key], key = v, ""
		case xml.EndElement:
			return m, nil
		}
	}
}

func parseArray(d *xml.Decoder) ([]any, error) {
	var a []any
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("plist: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			v, err := parseValue(d, t)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		case xml.EndElement:
			return a, nil
		}
	}
}
