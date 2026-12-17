package otlp

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// errMalformed marks a document that does not have the contract's form. It
// never leaves the package: such a document is counted, not reported.
var errMalformed = errors.New("otlp: malformed document")

// object is one JSON object with its members undecoded. Decoding into a map
// matches member names exactly, unlike decoding into a struct, which would
// accept "TraceId" for "traceId".
type object map[string]json.RawMessage

func isValidJSON(b []byte) bool { return json.Valid(b) }

func isJSONSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func trimJSONSpace(b []byte) []byte {
	for len(b) > 0 && isJSONSpace(b[0]) {
		b = b[1:]
	}
	for len(b) > 0 && isJSONSpace(b[len(b)-1]) {
		b = b[:len(b)-1]
	}
	return b
}

// jsonType reports the type of a JSON value by its first byte: one of
// '{', '[', '"', 'b' (boolean), 'n' (null), '0' (number), or 0 for nothing.
func jsonType(raw json.RawMessage) byte {
	raw = trimJSONSpace(raw)
	if len(raw) == 0 {
		return 0
	}
	switch c := raw[0]; c {
	case '{', '[', '"', 'n':
		return c
	case 't', 'f':
		return 'b'
	default:
		return '0'
	}
}

// field returns a member's value, or false when it is absent or null.
func (o object) field(name string) (json.RawMessage, bool) {
	raw, ok := o[name]
	if !ok || jsonType(raw) == 'n' {
		return nil, false
	}
	return raw, true
}

func asObject(raw json.RawMessage) (object, error) {
	if jsonType(raw) != '{' {
		return nil, errMalformed
	}
	var o object
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, errMalformed
	}
	return o, nil
}

// asObjects decodes a list of objects; any other element makes it malformed.
func asObjects(raw json.RawMessage) ([]object, error) {
	if jsonType(raw) != '[' {
		return nil, errMalformed
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil {
		return nil, errMalformed
	}
	out := make([]object, 0, len(elems))
	for _, e := range elems {
		o, err := asObject(e)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

func asString(raw json.RawMessage) (string, error) {
	if jsonType(raw) != '"' {
		return "", errMalformed
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", errMalformed
	}
	return s, nil
}

// optString returns a string member, "" when absent.
func (o object) optString(name string) (string, error) {
	raw, ok := o.field(name)
	if !ok {
		return "", nil
	}
	return asString(raw)
}

// optObjects returns a list-of-objects member, nil when absent.
func (o object) optObjects(name string) ([]object, error) {
	raw, ok := o.field(name)
	if !ok {
		return nil, nil
	}
	return asObjects(raw)
}

// optObject returns an object member, nil when absent.
func (o object) optObject(name string) (object, error) {
	raw, ok := o.field(name)
	if !ok {
		return nil, nil
	}
	return asObject(raw)
}

// isInteger reports whether s is a decimal integer with an optional leading '-'.
func isInteger(s string) bool {
	s = strings.TrimPrefix(s, "-")
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// hexID checks an id of n hex digits that are not all zero and lower-cases it.
func hexID(s string, n int) (string, bool) {
	if len(s) != n {
		return "", false
	}
	zero := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return "", false
		}
		if c != '0' {
			zero = false
		}
	}
	if zero {
		return "", false
	}
	return strings.ToLower(s), true
}

// requiredID reads a required trace or span id member of n hex digits.
func (o object) requiredID(name string, n int) (string, error) {
	raw, ok := o.field(name)
	if !ok {
		return "", errMalformed
	}
	s, err := asString(raw)
	if err != nil {
		return "", err
	}
	id, ok := hexID(s, n)
	if !ok {
		return "", errMalformed
	}
	return id, nil
}

// parseDocument returns the spans of one document, or false when the document
// is not parsed. A document yields all its spans or none.
func parseDocument(doc []byte) ([]Span, bool) {
	spans, err := parseRequest(doc)
	if err != nil {
		return nil, false
	}
	return spans, true
}

func parseRequest(doc []byte) ([]Span, error) {
	top, err := asObject(doc)
	if err != nil {
		return nil, err
	}
	resourceSpans, err := top.optObjects("resourceSpans")
	if err != nil {
		return nil, err
	}
	var spans []Span
	for _, rs := range resourceSpans {
		if spans, err = parseResourceSpans(rs, spans); err != nil {
			return nil, err
		}
	}
	return spans, nil
}

func parseResourceSpans(rs object, spans []Span) ([]Span, error) {
	var service, language string
	resource, err := rs.optObject("resource")
	if err != nil {
		return nil, err
	}
	if resource != nil {
		attrs, err := resource.keyValues("attributes")
		if err != nil {
			return nil, err
		}
		service, language = attrs["service.name"], attrs["telemetry.sdk.language"]
	}
	scopeSpans, err := rs.optObjects("scopeSpans")
	if err != nil {
		return nil, err
	}
	for _, ss := range scopeSpans {
		var scopeName string
		scope, err := ss.optObject("scope")
		if err != nil {
			return nil, err
		}
		if scope != nil {
			if scopeName, err = scope.optString("name"); err != nil {
				return nil, err
			}
		}
		list, err := ss.optObjects("spans")
		if err != nil {
			return nil, err
		}
		for _, so := range list {
			s, err := parseSpan(so)
			if err != nil {
				return nil, err
			}
			s.Service, s.SDKLanguage, s.Scope = service, language, scopeName
			spans = append(spans, s)
		}
	}
	return spans, nil
}

func parseSpan(o object) (Span, error) {
	var s Span
	var err error
	if s.TraceID, err = o.requiredID("traceId", 32); err != nil {
		return Span{}, err
	}
	if s.SpanID, err = o.requiredID("spanId", 16); err != nil {
		return Span{}, err
	}
	if s.ParentSpanID, err = o.parentID(); err != nil {
		return Span{}, err
	}
	if s.Name, err = o.optString("name"); err != nil {
		return Span{}, err
	}
	if s.Kind, err = o.kind(); err != nil {
		return Span{}, err
	}
	if s.StartUnixNano, err = o.startTime(); err != nil {
		return Span{}, err
	}
	if s.TraceState, err = o.optString("traceState"); err != nil {
		return Span{}, err
	}
	if s.Attributes, err = o.keyValues("attributes"); err != nil {
		return Span{}, err
	}
	if s.Links, err = o.links(); err != nil {
		return Span{}, err
	}
	return s, nil
}

// parentID returns the parent span id, "" when absent, empty or all zero.
func (o object) parentID() (string, error) {
	s, err := o.optString("parentSpanId")
	if err != nil || s == "" {
		return "", err
	}
	if s == strings.Repeat("0", 16) {
		return "", nil
	}
	id, ok := hexID(s, 16)
	if !ok {
		return "", errMalformed
	}
	return id, nil
}

// kindByName maps an enum value's name to its kind; any other name is KindUnspecified.
func kindByName(name string) Kind {
	switch name {
	case "SPAN_KIND_INTERNAL":
		return KindInternal
	case "SPAN_KIND_SERVER":
		return KindServer
	case "SPAN_KIND_CLIENT":
		return KindClient
	case "SPAN_KIND_PRODUCER":
		return KindProducer
	case "SPAN_KIND_CONSUMER":
		return KindConsumer
	default:
		return KindUnspecified
	}
}

// kind reads the span kind: an integer, or the enum value's name. Any other
// integer or name is KindUnspecified.
func (o object) kind() (Kind, error) {
	raw, ok := o.field("kind")
	if !ok {
		return KindUnspecified, nil
	}
	switch jsonType(raw) {
	case '"':
		name, err := asString(raw)
		if err != nil {
			return KindUnspecified, err
		}
		return kindByName(name), nil
	case '0':
		text := string(trimJSONSpace(raw))
		if !isInteger(text) {
			return KindUnspecified, errMalformed
		}
		// Compare as text: an integer too large for int is still an integer.
		if len(text) == 1 && text[0] >= '0' && text[0] <= '5' {
			return Kind(text[0] - '0'), nil
		}
		return KindUnspecified, nil
	default:
		return KindUnspecified, errMalformed
	}
}

// startTime reads startTimeUnixNano: a JSON integer or a string of decimal
// digits, within uint64; 0 when absent.
func (o object) startTime() (uint64, error) {
	raw, ok := o.field("startTimeUnixNano")
	if !ok {
		return 0, nil
	}
	var text string
	switch jsonType(raw) {
	case '"':
		s, err := asString(raw)
		if err != nil {
			return 0, err
		}
		text = s
	case '0':
		text = string(trimJSONSpace(raw))
	default:
		return 0, errMalformed
	}
	// ParseUint in base 10 accepts only digits: no sign, fraction or exponent.
	v, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, errMalformed
	}
	return v, nil
}

func (o object) links() ([]Link, error) {
	list, err := o.optObjects("links")
	if err != nil || len(list) == 0 {
		return nil, err
	}
	links := make([]Link, 0, len(list))
	for _, lo := range list {
		var l Link
		if l.TraceID, err = lo.requiredID("traceId", 32); err != nil {
			return nil, err
		}
		if l.SpanID, err = lo.requiredID("spanId", 16); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, nil
}

// keyValues reads a list of key-values into a map that is never nil. A key
// whose value has no text form is left out; a key seen twice keeps its last value.
func (o object) keyValues(name string) (map[string]string, error) {
	list, err := o.optObjects(name)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, kv := range list {
		keyRaw, ok := kv.field("key")
		if !ok {
			return nil, errMalformed
		}
		key, err := asString(keyRaw)
		if err != nil {
			return nil, err
		}
		value, err := kv.optObject("value")
		if err != nil {
			return nil, err
		}
		text, has, err := valueText(value)
		if err != nil {
			return nil, err
		}
		if has {
			out[key] = text
		} else {
			// A later value without text still replaces an earlier one.
			delete(out, key)
		}
	}
	return out, nil
}

// valueText renders an AnyValue as text. It reports false for a value with
// no text form: an array, a key-value list, bytes, or no member at all. Every
// scalar member present must have its form; the first in the order string,
// int, bool, double gives the text.
func valueText(v object) (string, bool, error) {
	if v == nil {
		return "", false, nil
	}
	var text string
	has := false
	set := func(s string) {
		if !has {
			text, has = s, true
		}
	}
	if raw, ok := v.field("stringValue"); ok {
		s, err := asString(raw)
		if err != nil {
			return "", false, err
		}
		set(s)
	}
	if raw, ok := v.field("intValue"); ok {
		var s string
		switch jsonType(raw) {
		case '"':
			var err error
			if s, err = asString(raw); err != nil {
				return "", false, err
			}
		case '0':
			s = string(trimJSONSpace(raw))
		default:
			return "", false, errMalformed
		}
		if !isInteger(s) {
			return "", false, errMalformed
		}
		set(s)
	}
	if raw, ok := v.field("boolValue"); ok {
		if jsonType(raw) != 'b' {
			return "", false, errMalformed
		}
		set(string(trimJSONSpace(raw)))
	}
	if raw, ok := v.field("doubleValue"); ok {
		if jsonType(raw) != '0' {
			return "", false, errMalformed
		}
		f, err := strconv.ParseFloat(string(trimJSONSpace(raw)), 64)
		if err != nil {
			return "", false, errMalformed
		}
		set(strconv.FormatFloat(f, 'g', -1, 64))
	}
	return text, has, nil
}
