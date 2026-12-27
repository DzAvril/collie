package collie

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	localPluginMaxIconSVGBytes    = 4096
	localPluginMaxIconSVGElements = 32
	localPluginMaxIconSVGDepth    = 4
)

var (
	localPluginSVGPathDataRe = regexp.MustCompile(`^[MmZzLlHhVvCcSsQqTtAa0-9.,+\-\s]+$`)
	localPluginSVGPointsRe   = regexp.MustCompile(`^[0-9.,+\-\s]+$`)
	localPluginSVGPaintVals  = map[string]string{
		"none":         "none",
		"currentcolor": "currentColor",
	}
	localPluginSVGLineCapVals = map[string]bool{
		"round": true, "butt": true, "square": true,
	}
	localPluginSVGLineJoinVals = map[string]bool{
		"round": true, "miter": true, "bevel": true,
	}
	localPluginSVGFillRuleVals = map[string]bool{
		"nonzero": true, "evenodd": true,
	}
	localPluginSVGShapeTags = map[string]bool{
		"path": true, "circle": true, "ellipse": true,
		"rect": true, "line": true, "polyline": true, "polygon": true,
	}
)

func parsePluginSVGNum(raw string, minVal, maxVal float64) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 24 {
		return "", fmt.Errorf("invalid numeric value %q", raw)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < minVal || v > maxVal {
		return "", fmt.Errorf("numeric value out of range %q", raw)
	}
	return strconv.FormatFloat(v, 'f', -1, 64), nil
}

func parsePluginSVGViewBox(raw string) (string, error) {
	fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(raw), ",", " "))
	if len(fields) != 4 {
		return "", errors.New("viewBox must contain 4 numbers")
	}
	out := make([]string, 4)
	for i, f := range fields {
		minV, maxV := -512.0, 512.0
		if i >= 2 {
			minV = 1.0
		}
		n, err := parsePluginSVGNum(f, minV, maxV)
		if err != nil {
			return "", fmt.Errorf("invalid viewBox: %w", err)
		}
		out[i] = n
	}
	return strings.Join(out, " "), nil
}

// sanitizePluginIconSVG validates and canonicalizes a monochrome inline SVG icon.
// Only strict geometric SVG primitives and currentColor/none presentation
// attributes are accepted; all scripts, links, styles, event handlers, comments,
// DOCTYPEs, and arbitrary attributes are rejected.
func sanitizePluginIconSVG(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > localPluginMaxIconSVGBytes {
		return "", fmt.Errorf("icon_svg exceeds %d bytes", localPluginMaxIconSVGBytes)
	}
	if strings.Contains(trimmed, "<!") || strings.Contains(trimmed, "<?") {
		return "", errors.New("icon_svg must not contain XML declarations, DOCTYPE, comments, or CDATA")
	}

	dec := xml.NewDecoder(strings.NewReader(trimmed))
	dec.Strict = true
	dec.Entity = map[string]string{}

	var (
		b          strings.Builder
		stack      []string
		seenRoot   bool
		rootClosed bool
		childCount int
		shapeCount int
	)

	writeAttr := func(name, val string) {
		b.WriteByte(' ')
		b.WriteString(name)
		b.WriteString(`="`)
		_ = xml.EscapeText(&b, []byte(val))
		b.WriteByte('"')
	}

	validatePresentationAttr := func(name, val string) (string, bool, error) {
		switch name {
		case "fill", "stroke":
			norm, ok := localPluginSVGPaintVals[strings.ToLower(strings.TrimSpace(val))]
			if !ok {
				return "", true, fmt.Errorf("%s must be none or currentColor", name)
			}
			return norm, true, nil
		case "stroke-width":
			n, err := parsePluginSVGNum(val, 0.25, 4)
			return n, true, err
		case "stroke-linecap":
			v := strings.ToLower(strings.TrimSpace(val))
			if !localPluginSVGLineCapVals[v] {
				return "", true, fmt.Errorf("invalid stroke-linecap %q", val)
			}
			return v, true, nil
		case "stroke-linejoin":
			v := strings.ToLower(strings.TrimSpace(val))
			if !localPluginSVGLineJoinVals[v] {
				return "", true, fmt.Errorf("invalid stroke-linejoin %q", val)
			}
			return v, true, nil
		case "fill-rule", "clip-rule":
			v := strings.ToLower(strings.TrimSpace(val))
			if !localPluginSVGFillRuleVals[v] {
				return "", true, fmt.Errorf("invalid %s %q", name, val)
			}
			return v, true, nil
		case "opacity", "fill-opacity", "stroke-opacity":
			n, err := parsePluginSVGNum(val, 0, 1)
			return n, true, err
		default:
			return "", false, nil
		}
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("malformed SVG XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if rootClosed {
				return "", errors.New("icon_svg must contain a single root <svg> element")
			}
			if t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg" {
				return "", fmt.Errorf("unsupported XML namespace %q", t.Name.Space)
			}
			tag := strings.ToLower(t.Name.Local)
			if !seenRoot {
				if tag != "svg" {
					return "", errors.New("icon_svg root element must be <svg>")
				}
				seenRoot = true
				stack = append(stack, "svg")
				viewBox := "0 0 24 24"
				type kv struct{ k, v string }
				var extras []kv
				seenAttr := map[string]bool{}
				for _, a := range t.Attr {
					if a.Name.Space == "xmlns" || (a.Name.Space == "" && strings.EqualFold(a.Name.Local, "xmlns")) {
						if a.Name.Local == "xmlns" && strings.TrimSpace(a.Value) == "http://www.w3.org/2000/svg" {
							continue
						}
						return "", errors.New("icon_svg only allows default SVG xmlns")
					}
					if a.Name.Space != "" {
						return "", fmt.Errorf("disallowed namespaced attribute %s:%s", a.Name.Space, a.Name.Local)
					}
					k := strings.ToLower(a.Name.Local)
					if seenAttr[k] {
						return "", fmt.Errorf("duplicate attribute %q", k)
					}
					seenAttr[k] = true
					switch k {
					case "viewbox":
						vb, err := parsePluginSVGViewBox(a.Value)
						if err != nil {
							return "", err
						}
						viewBox = vb
					case "width", "height", "aria-hidden", "focusable":
						// Collie owns icon sizing and accessibility attributes.
					default:
						v, ok, err := validatePresentationAttr(k, a.Value)
						if !ok {
							return "", fmt.Errorf("disallowed <svg> attribute %q", a.Name.Local)
						}
						if err != nil {
							return "", err
						}
						extras = append(extras, kv{k, v})
					}
				}
				b.WriteString("<svg")
				writeAttr("viewBox", viewBox)
				for _, kv := range extras {
					writeAttr(kv.k, kv.v)
				}
				writeAttr("aria-hidden", "true")
				b.WriteByte('>')
				continue
			}

			if tag != "g" && !localPluginSVGShapeTags[tag] {
				return "", fmt.Errorf("disallowed SVG element <%s>", t.Name.Local)
			}
			childCount++
			if childCount > localPluginMaxIconSVGElements {
				return "", fmt.Errorf("icon_svg exceeds max %d child elements", localPluginMaxIconSVGElements)
			}
			if len(stack) >= localPluginMaxIconSVGDepth {
				return "", fmt.Errorf("icon_svg exceeds max nesting depth %d", localPluginMaxIconSVGDepth)
			}
			if localPluginSVGShapeTags[tag] {
				shapeCount++
			}
			stack = append(stack, tag)
			b.WriteByte('<')
			b.WriteString(tag)
			seenAttr := map[string]bool{}
			for _, a := range t.Attr {
				if a.Name.Space != "" {
					return "", fmt.Errorf("disallowed namespaced attribute %s:%s", a.Name.Space, a.Name.Local)
				}
				k := strings.ToLower(a.Name.Local)
				if seenAttr[k] {
					return "", fmt.Errorf("duplicate attribute %q", k)
				}
				seenAttr[k] = true
				if v, ok, err := validatePresentationAttr(k, a.Value); ok {
					if err != nil {
						return "", err
					}
					writeAttr(k, v)
					continue
				}
				switch tag {
				case "path":
					if k == "d" {
						d := strings.TrimSpace(a.Value)
						if len(d) == 0 || len(d) > 2048 || !localPluginSVGPathDataRe.MatchString(d) {
							return "", errors.New("invalid path d attribute")
						}
						writeAttr("d", d)
						continue
					}
				case "circle":
					if k == "cx" || k == "cy" || k == "r" {
						minV := -512.0
						if k == "r" {
							minV = 0
						}
						n, err := parsePluginSVGNum(a.Value, minV, 512)
						if err != nil {
							return "", err
						}
						writeAttr(k, n)
						continue
					}
				case "ellipse":
					if k == "cx" || k == "cy" || k == "rx" || k == "ry" {
						minV := -512.0
						if k == "rx" || k == "ry" {
							minV = 0
						}
						n, err := parsePluginSVGNum(a.Value, minV, 512)
						if err != nil {
							return "", err
						}
						writeAttr(k, n)
						continue
					}
				case "rect":
					if k == "x" || k == "y" || k == "width" || k == "height" || k == "rx" || k == "ry" {
						minV := -512.0
						if k != "x" && k != "y" {
							minV = 0
						}
						n, err := parsePluginSVGNum(a.Value, minV, 512)
						if err != nil {
							return "", err
						}
						writeAttr(k, n)
						continue
					}
				case "line":
					if k == "x1" || k == "y1" || k == "x2" || k == "y2" {
						n, err := parsePluginSVGNum(a.Value, -512, 512)
						if err != nil {
							return "", err
						}
						writeAttr(k, n)
						continue
					}
				case "polyline", "polygon":
					if k == "points" {
						pts := strings.TrimSpace(a.Value)
						if len(pts) == 0 || len(pts) > 1024 || !localPluginSVGPointsRe.MatchString(pts) {
							return "", errors.New("invalid points attribute")
						}
						writeAttr("points", pts)
						continue
					}
				}
				return "", fmt.Errorf("disallowed <%s> attribute %q", tag, a.Name.Local)
			}
			b.WriteByte('>')
		case xml.EndElement:
			if len(stack) == 0 {
				return "", errors.New("unbalanced SVG closing tag")
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			b.WriteString("</")
			b.WriteString(top)
			b.WriteByte('>')
			if len(stack) == 0 {
				rootClosed = true
			}
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return "", errors.New("icon_svg must not contain text content")
			}
		case xml.Comment, xml.ProcInst, xml.Directive:
			return "", errors.New("icon_svg must not contain comments, directives, or processing instructions")
		}
	}

	if !seenRoot || !rootClosed || len(stack) != 0 {
		return "", errors.New("incomplete SVG document")
	}
	if shapeCount == 0 {
		return "", errors.New("icon_svg must contain at least one geometric shape")
	}
	return b.String(), nil
}
