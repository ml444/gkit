package httpx

import (
	"fmt"
	"github.com/ml444/gkit/errorx"
	"github.com/ml444/gkit/transport/httpx/coder"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// NegotiationMode controls representation selection. Legacy remains the default.
type NegotiationMode uint8

const (
	NegotiationLegacy NegotiationMode = iota
	NegotiationCompatible
	NegotiationStrict
)

type mediaBinding struct {
	media  string
	params map[string]string
	name   string
	codec  coder.ICoder
}

func defaultMediaBindings() []mediaBinding {
	var out []mediaBinding
	for _, name := range []string{"json", "xml", "proto", "x-www-form-urlencoded", "octet-stream"} {
		out = append(out, mediaBinding{media: "application/" + name, name: name})
	}
	return out
}
func (p *codecProfile) mediaCodec(media string, params map[string]string) (coder.ICoder, bool) {
	codec, _, ok := p.mediaRepresentation(media, params)
	return codec, ok
}
func (p *codecProfile) lookupMedia(value string) (coder.ICoder, string, bool) {
	media, params, err := mime.ParseMediaType(value)
	if err != nil {
		return nil, "", false
	}
	return p.mediaRepresentation(media, params)
}
func (p *codecProfile) mediaRepresentation(media string, params map[string]string) (coder.ICoder, string, bool) {
	if p == nil {
		return nil, "", false
	}
	var found *mediaBinding
	score := -1
	for i := range p.media {
		binding := &p.media[i]
		if binding.media != media {
			continue
		}
		ok := true
		for k, v := range binding.params {
			if params[k] != v {
				ok = false
				break
			}
		}
		if ok && len(binding.params) > score {
			found = binding
			score = len(binding.params)
		}
	}
	if found == nil {
		return nil, "", false
	}
	representation := mime.FormatMediaType(found.media, found.params)
	if found.codec != nil {
		return found.codec, representation, true
	}
	codec, ok := p.codecs[found.name]
	return codec, representation, ok
}
func registerMedia(p *codecProfile, value string, codec coder.ICoder) error {
	media, params, err := mime.ParseMediaType(value)
	if err != nil || !strings.Contains(media, "/") || strings.Contains(media, "*") {
		return fmt.Errorf("httpx: invalid media type %q", value)
	}
	if isNilCoderOptionValue(codec) {
		return fmt.Errorf("httpx: nil media codec")
	}
	binding := mediaBinding{media: media, params: params, codec: codec}
	canonical := mime.FormatMediaType(media, params)
	for i, b := range p.media {
		if mime.FormatMediaType(b.media, b.params) == canonical {
			p.media[i] = binding
			return nil
		}
	}
	p.media = append(p.media, binding)
	return nil
}
func WithMediaType(media string, codec coder.ICoder) RouterCoderOption {
	return func(c *routerCoder) error { return registerMedia(c.profile, media, codec) }
}
func WithNegotiation(mode NegotiationMode) RouterCoderOption {
	return func(c *routerCoder) error {
		if mode > NegotiationStrict {
			return fmt.Errorf("httpx: invalid negotiation mode")
		}
		c.negotiation = mode
		return nil
	}
}
func WithStrictContentType(enabled bool) RouterCoderOption {
	return func(c *routerCoder) error { c.strictContentType = enabled; return nil }
}
func (c *routerCoder) requestCodec(r *http.Request) (coder.ICoder, error) {
	if !c.strictContentType {
		if codec, _, ok := c.profile.lookupMedia(r.Header.Get("Content-Type")); ok {
			return codec, nil
		}
		codec, _ := getCoderForRequestWithLookup(r, "Content-Type", c.profile.get)
		return codec, nil
	}
	values := r.Header.Values("Content-Type")
	if len(values) == 0 || len(values) == 1 && values[0] == "" {
		return c.profile.get("json"), nil
	}
	if len(values) != 1 {
		return nil, errorx.BadRequest("multiple Content-Type headers")
	}
	media, params, err := mime.ParseMediaType(values[0])
	if err != nil {
		return nil, errorx.BadRequest("invalid Content-Type")
	}
	if codec, ok := c.profile.mediaCodec(media, params); ok {
		return codec, nil
	}
	return nil, errorx.CreateError(415, errorx.ErrCodeInvalidReqSys, "unsupported Content-Type")
}

type acceptRange struct {
	media  string
	params map[string]string
	q      int
	order  int
}

var qualityPattern = regexp.MustCompile(`^(0(\.[0-9]{0,3})?|1(\.0{0,3})?)$`)

// Split HTTP lists without treating a quoted comma as a separator.
func splitMediaList(line string) ([]string, error) {
	var parts []string
	start := 0
	quoted, escaped := false, false
	for i, r := range line {
		if escaped {
			escaped = false
			continue
		}
		if quoted && r == '\\' {
			escaped = true
			continue
		}
		if r == '"' {
			quoted = !quoted
		}
		if r == ',' && !quoted {
			parts = append(parts, line[start:i])
			start = i + 1
		}
	}
	if quoted || escaped {
		return nil, fmt.Errorf("unterminated quoted parameter")
	}
	return append(parts, line[start:]), nil
}
func parseAccept(lines []string, strict bool) ([]acceptRange, error) {
	var out []acceptRange
	order := 0
	for _, line := range lines {
		parts, err := splitMediaList(line)
		if err != nil {
			if strict {
				return nil, err
			}
			continue
		}
		for _, part := range parts {
			order++
			if strings.TrimSpace(part) == "" {
				continue
			}
			media, params, err := mime.ParseMediaType(strings.TrimSpace(part))
			pieces := strings.Split(media, "/")
			valid := err == nil && len(pieces) == 2 && !(pieces[0] == "*" && pieces[1] != "*")
			if len(pieces) == 2 {
				valid = valid && (!strings.Contains(pieces[0], "*") || pieces[0] == "*") && (!strings.Contains(pieces[1], "*") || pieces[1] == "*")
			}
			q := 1000
			if raw, ok := params["q"]; ok {
				if !qualityPattern.MatchString(raw) {
					valid = false
				} else {
					x, _ := strconv.ParseFloat(raw, 64)
					q = int(x*1000 + 0.5)
				}
				delete(params, "q")
			}
			if !valid {
				if strict {
					return nil, fmt.Errorf("invalid Accept range %q", part)
				}
				continue
			}
			out = append(out, acceptRange{media, params, q, order})
		}
	}
	return out, nil
}
func rangeSpecificity(r acceptRange, b mediaBinding) int {
	score := 0
	switch {
	case r.media == b.media:
		score = 2
	case r.media == "*/*":
	case strings.HasSuffix(r.media, "/*") && strings.HasPrefix(b.media, strings.TrimSuffix(r.media, "*")):
		score = 1
	default:
		return -1
	}
	for key, value := range r.params {
		if b.params[key] != value {
			return -1
		}
	}
	return score
}
func addVary(h http.Header, name string) {
	for _, line := range h.Values("Vary") {
		for _, v := range strings.Split(line, ",") {
			if strings.TrimSpace(v) == "*" || strings.EqualFold(strings.TrimSpace(v), name) {
				return
			}
		}
	}
	h.Add("Vary", name)
}
func (c *routerCoder) responseCodec(r *http.Request, h http.Header) (coder.ICoder, string, error) {
	if c.negotiation == NegotiationLegacy {
		if codec, media, ok := c.profile.lookupMedia(r.Header.Get("Accept")); ok {
			return codec, media, nil
		}
		codec, _ := getCoderForRequestWithLookup(r, "Accept", c.profile.get)
		return codec, joinContentType(codec.Name()), nil
	}
	addVary(h, "Accept")
	if len(r.Header.Values("Accept")) == 0 {
		return c.profile.get("json"), "application/json", nil
	}
	ranges, err := parseAccept(r.Header.Values("Accept"), c.negotiation == NegotiationStrict)
	if err != nil {
		return nil, "", errorx.BadRequest(err.Error())
	}
	parameterBase := 1
	for _, r := range ranges {
		parameterBase = max(parameterBase, len(r.params)+1)
	}
	bestIndex, bestQ, bestSpec, bestOrder := -1, -1, -1, int(^uint(0)>>1)
	for i, binding := range c.profile.media {
		specificity, q, order := -1, 0, 0
		for _, r := range ranges {
			score := rangeSpecificity(r, binding)
			if score >= 0 {
				score = score*parameterBase + len(r.params)
			}
			if score > specificity {
				specificity, q, order = score, r.q, r.order
			}
		}
		if specificity < 0 || q == 0 {
			continue
		}
		if q > bestQ || q == bestQ && (specificity > bestSpec || specificity == bestSpec && order < bestOrder) {
			bestIndex, bestQ, bestSpec, bestOrder = i, q, specificity, order
		}
	}
	if bestIndex < 0 {
		if c.negotiation == NegotiationCompatible {
			return c.profile.get("json"), "application/json", nil
		}
		return nil, "", errorx.CreateError(406, errorx.ErrCodeInvalidReqSys, "no acceptable representation")
	}
	binding := c.profile.media[bestIndex]
	codec := binding.codec
	if codec == nil {
		codec = c.profile.get(binding.name)
	}
	return codec, mime.FormatMediaType(binding.media, binding.params), nil
}
