package mcpdpluginsv1

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
)

// tokenPunctuation holds the characters other than a letter or a digit that HTTP allows in a
// header field name.
const tokenPunctuation = "!#$%&'*+-.^_`|~"

// Reply is the response a plugin sends when it ends the exchange.
//
// NOTE: StatusCode must be in the range 200 to 599, because a plugin that ends the exchange leaves
// the host no upstream status code to fall back to.
type Reply struct {
	// StatusCode is the status code to send.
	StatusCode int

	// Headers maps a header name to every value of that name, in the order a sender wrote them.
	// A name must hold at least one value.
	//
	// NOTE: A host owns message framing and its own protocol headers, so it drops a reserved header
	// a plugin sets here, such as Content-Length or Transfer-Encoding.
	// Each host defines its own reserved set, so this SDK does not reject those names.
	Headers map[string][]string

	// Body is the body to send.
	Body []byte
}

// RequestEdit describes a change to apply to a request.
// The zero value changes nothing.
type RequestEdit struct {
	// SetHeaders maps a header name to every value of that name, in the order a sender wrote them.
	// An entry replaces every value the request carries for that name.
	// A name must hold at least one value, so a removal goes in RemoveHeaders.
	//
	// NOTE: A host owns message framing, so it drops a reserved header a plugin sets, such as
	// Content-Length or Transfer-Encoding.
	SetHeaders map[string][]string

	// RemoveHeaders names the headers to drop.
	//
	// NOTE: The host removes these before it applies SetHeaders, so a name in both ends up set.
	// The host ignores a reserved name here, because removing one would strip message framing.
	RemoveHeaders []string

	// Body replaces the request body.
	//
	// NOTE: A nil value leaves the body unchanged, and an empty non-nil value clears it.
	// The host sets Content-Length after a body change, so a plugin must not set it.
	Body []byte
}

// ResponseEdit describes a change to apply to a response.
// The zero value changes nothing.
type ResponseEdit struct {
	// StatusCode replaces the status code and must be in the range 200 to 599.
	//
	// NOTE: A zero value leaves the status code unchanged.
	StatusCode int

	// SetHeaders maps a header name to every value of that name, in the order a sender wrote them.
	// An entry replaces every value the response carries for that name.
	// A name must hold at least one value, so a removal goes in RemoveHeaders.
	//
	// NOTE: A host owns message framing, so it drops a reserved header a plugin sets, such as
	// Content-Length or Transfer-Encoding.
	SetHeaders map[string][]string

	// RemoveHeaders names the headers to drop.
	//
	// NOTE: The host removes these before it applies SetHeaders, so a name in both ends up set.
	// The host ignores a reserved name here, because removing one would strip message framing.
	RemoveHeaders []string

	// Body replaces the response body.
	//
	// NOTE: A nil value leaves the body unchanged, and an empty non-nil value clears it.
	// The host sets Content-Length after a body change, so a plugin must not set it.
	Body []byte
}

// EditRequest returns a response that continues the pipeline and carries edit for the host to
// apply to the request.
// It copies edit, so a later change to edit does not alter the result.
// It returns an error for an unusable header name or value, and for a name that holds no
// values.
//
// NOTE: The host applies this edit on the request flow only, and discards it on the response flow.
// Nothing in the contract reports whether an edit applied, so a host may discard one.
func EditRequest(edit RequestEdit) (*HTTPResponse, error) {
	setHeaders, err := headerValues(edit.SetHeaders)
	if err != nil {
		return nil, fmt.Errorf("set headers: %w", err)
	}

	removeHeaders, err := canonicalNames(edit.RemoveHeaders)
	if err != nil {
		return nil, fmt.Errorf("remove headers: %w", err)
	}

	return &HTTPResponse{
		Continue: true,
		RequestChange: &RequestChange{
			SetHeaders:    setHeaders,
			RemoveHeaders: removeHeaders,
			Body:          bytes.Clone(edit.Body),
		},
	}, nil
}

// EditResponse returns a response that continues the pipeline and carries edit for the host to
// apply to the response.
// It copies edit, so a later change to edit does not alter the result.
// It returns an error for an unusable header name or value, for a name that holds no values, or
// for a status code outside the range 200 to 599.
//
// NOTE: The host applies this edit on the response flow only, and discards it on the request flow.
// Nothing in the contract reports whether an edit applied, so a host may discard one.
func EditResponse(edit ResponseEdit) (*HTTPResponse, error) {
	var statusCode *int32

	if edit.StatusCode != 0 {
		if err := checkStatusCode(edit.StatusCode); err != nil {
			return nil, err
		}

		// The int32 conversion is safe: checkStatusCode bounds the value to 200 to 599.
		statusCode = proto.Int32(int32(edit.StatusCode))
	}

	setHeaders, err := headerValues(edit.SetHeaders)
	if err != nil {
		return nil, fmt.Errorf("set headers: %w", err)
	}

	removeHeaders, err := canonicalNames(edit.RemoveHeaders)
	if err != nil {
		return nil, fmt.Errorf("remove headers: %w", err)
	}

	return &HTTPResponse{
		Continue: true,
		ResponseChange: &ResponseChange{
			StatusCode:    statusCode,
			SetHeaders:    setHeaders,
			RemoveHeaders: removeHeaders,
			Body:          bytes.Clone(edit.Body),
		},
	}, nil
}

// PassThrough returns a response that continues the pipeline and modifies nothing.
func PassThrough() *HTTPResponse {
	return &HTTPResponse{Continue: true}
}

// ShortCircuit returns a response that ends the exchange and sends reply in place of the
// handler's response.
// It copies reply, so a later change to reply does not alter the result.
// It returns an error for an unusable header name or value, for a name that holds no values, or
// for a status code outside the range 200 to 599.
//
// NOTE: The host stops the pipeline, so on the request flow the response flow does not run.
// A plugin that pairs setup on the request flow with teardown on the response flow must not rely
// on that teardown running.
func ShortCircuit(reply Reply) (*HTTPResponse, error) {
	if err := checkStatusCode(reply.StatusCode); err != nil {
		return nil, err
	}

	values, err := headerValues(reply.Headers)
	if err != nil {
		return nil, fmt.Errorf("headers: %w", err)
	}

	return &HTTPResponse{
		Continue: false,
		// The int32 conversion is safe: checkStatusCode bounds the value to 200 to 599.
		StatusCode:   int32(reply.StatusCode),
		Headers:      firstValues(values),
		HeaderValues: values,
		Body:         bytes.Clone(reply.Body),
	}, nil
}

// canonicalName returns name in canonical HTTP form.
// It returns an error when name is not a valid HTTP header field name.
func canonicalName(name string) (string, error) {
	if name == "" {
		return "", errors.New("header name is empty")
	}

	if !validHeaderName(name) {
		// %q escapes a control character, so a rejected name cannot break a log line.
		return "", fmt.Errorf("header name %q holds a character HTTP does not allow", name)
	}

	return http.CanonicalHeaderKey(name), nil
}

// canonicalNames returns every name in canonical HTTP form.
// It returns an error for a name canonicalName rejects.
func canonicalNames(names []string) ([]string, error) {
	if names == nil {
		return nil, nil
	}

	canonical := make([]string, 0, len(names))

	for _, name := range names {
		valid, err := canonicalName(name)
		if err != nil {
			return nil, err
		}

		canonical = append(canonical, valid)
	}

	return canonical, nil
}

// checkStatusCode returns an error when code is outside the range the contract accepts.
func checkStatusCode(code int) error {
	if code < 200 || code > 599 {
		return fmt.Errorf("status code %d is outside the range 200 to 599", code)
	}

	return nil
}

// firstValues returns the first value of each name, which is what a reader of the single-value
// header field sees.
func firstValues(values map[string]*HeaderValues) map[string]string {
	if values == nil {
		return nil
	}

	first := make(map[string]string, len(values))

	for name, header := range values {
		// GetValues()[0] is safe: headerValues rejects a name that holds no values.
		first[name] = header.GetValues()[0]
	}

	return first
}

// headerValues returns headers with every name in canonical HTTP form and every value list copied.
// It returns an error for a name canonicalName rejects, for one name under two spellings, for a
// name that holds no values, and for a value HTTP does not allow.
func headerValues(headers map[string][]string) (map[string]*HeaderValues, error) {
	if headers == nil {
		return nil, nil
	}

	values := make(map[string]*HeaderValues, len(headers))

	for name, list := range headers {
		canonical, err := canonicalName(name)
		if err != nil {
			return nil, err
		}

		if _, ok := values[canonical]; ok {
			return nil, fmt.Errorf("header %s appears under more than one spelling", canonical)
		}

		if len(list) == 0 {
			return nil, fmt.Errorf("header %s holds no values, which the host reads as no header at all", canonical)
		}

		for _, value := range list {
			if !validHeaderValue(value) {
				// A value can be a credential, so the error names the header and not the value.
				return nil, fmt.Errorf("header %s holds a value with a character HTTP does not allow", canonical)
			}
		}

		values[canonical] = &HeaderValues{Values: slices.Clone(list)}
	}

	return values, nil
}

// isToken reports whether c is a character HTTP allows in a header field name.
func isToken(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}

	return strings.IndexByte(tokenPunctuation, c) >= 0
}

// validHeaderName reports whether name is a header field name HTTP allows.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}

	for i := 0; i < len(name); i++ {
		if !isToken(name[i]) {
			return false
		}
	}

	return true
}

// validHeaderValue reports whether value is a header field value this SDK can carry.
// It accepts a horizontal tab and rejects every other control character.
func validHeaderValue(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\t' {
			continue
		}

		if c < ' ' || c == 0x7f {
			return false
		}
	}

	// A proto3 string holds valid UTF-8, so a value that does not would fail to marshal.
	return utf8.ValidString(value)
}
