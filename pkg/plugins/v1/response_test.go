package mcpdpluginsv1

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// roundTrip returns resp as the host receives it, so a presence assertion covers the wire and not
// only the in-memory struct.
func roundTrip(t *testing.T, resp *HTTPResponse) *HTTPResponse {
	t.Helper()

	raw, err := proto.Marshal(resp)
	require.NoError(t, err)

	var got HTTPResponse
	require.NoError(t, proto.Unmarshal(raw, &got))

	return &got
}

func TestPassThroughSetsOnlyContinue(t *testing.T) {
	t.Parallel()

	resp := PassThrough()

	require.True(t, resp.Continue)
	require.Zero(t, resp.StatusCode)
	require.Nil(t, resp.Headers)
	require.Nil(t, resp.HeaderValues)
	require.Nil(t, resp.Body)
	require.Nil(t, resp.RequestChange)
	require.Nil(t, resp.ResponseChange)
	require.Nil(t, resp.ModifiedRequest)
}

func TestEditRequestCarriesTheChangeAndNoResponseFields(t *testing.T) {
	t.Parallel()

	resp, err := EditRequest(RequestEdit{
		SetHeaders:    map[string][]string{"authorization": {"Bearer t"}, "X-Trace": {"a", "b"}},
		RemoveHeaders: []string{"cookie"},
		Body:          []byte("payload"),
	})
	require.NoError(t, err)

	require.True(t, resp.Continue)
	require.NotNil(t, resp.RequestChange)

	// The host reads only the change field on the request flow.
	require.Zero(t, resp.StatusCode)
	require.Nil(t, resp.Headers)
	require.Nil(t, resp.HeaderValues)
	require.Nil(t, resp.Body)
	require.Nil(t, resp.ResponseChange)
	require.Nil(t, resp.ModifiedRequest)

	require.Equal(t, []string{"Bearer t"}, resp.RequestChange.SetHeaders["Authorization"].GetValues())
	require.Equal(t, []string{"a", "b"}, resp.RequestChange.SetHeaders["X-Trace"].GetValues())
	require.Equal(t, []string{"Cookie"}, resp.RequestChange.RemoveHeaders)
	require.Equal(t, []byte("payload"), resp.RequestChange.Body)
}

func TestEditRequestCopiesItsInput(t *testing.T) {
	t.Parallel()

	values := []string{"Bearer t"}
	headers := map[string][]string{"Authorization": values}
	remove := []string{"Cookie"}
	body := []byte("payload")

	resp, err := EditRequest(RequestEdit{SetHeaders: headers, RemoveHeaders: remove, Body: body})
	require.NoError(t, err)

	headers["X-Added"] = []string{"late"}
	values[0] = "mutated"
	remove[0] = "mutated"
	body[0] = 'X'

	require.NotContains(t, resp.RequestChange.SetHeaders, "X-Added")
	require.Equal(t, []string{"Bearer t"}, resp.RequestChange.SetHeaders["Authorization"].GetValues())
	require.Equal(t, []string{"Cookie"}, resp.RequestChange.RemoveHeaders)
	require.Equal(t, []byte("payload"), resp.RequestChange.Body)
}

func TestEditRequestBodyPresenceSurvivesTheWire(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    []byte
		present bool
	}{
		{name: "nil body leaves the body unchanged", body: nil, present: false},
		{name: "empty body clears the body", body: []byte{}, present: true},
		{name: "set body replaces the body", body: []byte("new"), present: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			resp, err := EditRequest(RequestEdit{Body: tc.body})
			require.NoError(t, err)

			got := roundTrip(t, resp)
			require.Equal(t, tc.present, got.RequestChange.Body != nil)
		})
	}
}

func TestEditRequestRejectsUnusableHeaders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		headers map[string][]string
		remove  []string
	}{
		{name: "empty set name", headers: map[string][]string{"": {"v"}}},
		{name: "empty remove name", remove: []string{""}},
		{
			name:    "two spellings of one name",
			headers: map[string][]string{"Authorization": {"a"}, "authorization": {"b"}},
		},
		{name: "set name holding a space", headers: map[string][]string{"x foo": {"a"}}},
		{name: "set name holding a line break", headers: map[string][]string{"X-A\r\nInjected: 1": {"v"}}},
		{name: "remove name holding a line break", remove: []string{"X-A\r\nInjected: 1"}},
		{name: "value holding a line break", headers: map[string][]string{"X-A": {"v\r\nAlso: 2"}}},
		{name: "value holding a null byte", headers: map[string][]string{"X-A": {"v\x00x"}}},
		{name: "value holding an invalid encoding", headers: map[string][]string{"X-A": {"v\xff\xfe"}}},
		{name: "nil value list", headers: map[string][]string{"X-A": nil}},
		{name: "empty value list", headers: map[string][]string{"X-A": {}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := EditRequest(RequestEdit{SetHeaders: tc.headers, RemoveHeaders: tc.remove})
			require.Error(t, err)
		})
	}
}

func TestEditResponseCarriesTheChangeAndNoResponseFields(t *testing.T) {
	t.Parallel()

	resp, err := EditResponse(ResponseEdit{
		StatusCode:    503,
		SetHeaders:    map[string][]string{"retry-after": {"30"}},
		RemoveHeaders: []string{"set-cookie"},
		Body:          []byte("busy"),
	})
	require.NoError(t, err)

	require.True(t, resp.Continue)
	require.NotNil(t, resp.ResponseChange)

	require.Zero(t, resp.StatusCode)
	require.Nil(t, resp.Headers)
	require.Nil(t, resp.HeaderValues)
	require.Nil(t, resp.Body)
	require.Nil(t, resp.RequestChange)
	require.Nil(t, resp.ModifiedRequest)

	require.Equal(t, int32(503), resp.ResponseChange.GetStatusCode())
	require.Equal(t, []string{"30"}, resp.ResponseChange.SetHeaders["Retry-After"].GetValues())
	require.Equal(t, []string{"Set-Cookie"}, resp.ResponseChange.RemoveHeaders)
	require.Equal(t, []byte("busy"), resp.ResponseChange.Body)
}

func TestEditResponseStatusCodePresence(t *testing.T) {
	t.Parallel()

	unchanged, err := EditResponse(ResponseEdit{})
	require.NoError(t, err)
	require.Nil(t, roundTrip(t, unchanged).ResponseChange.StatusCode)

	replaced, err := EditResponse(ResponseEdit{StatusCode: 200})
	require.NoError(t, err)
	require.NotNil(t, roundTrip(t, replaced).ResponseChange.StatusCode)
}

func TestEditResponseRejectsAStatusCodeTheHostWouldDiscard(t *testing.T) {
	t.Parallel()

	for _, code := range []int{-1, 1, 199, 600, 1000} {
		_, err := EditResponse(ResponseEdit{StatusCode: code})
		require.Error(t, err, "status code %d", code)
	}
}

func TestShortCircuitSendsTheReply(t *testing.T) {
	t.Parallel()

	resp, err := ShortCircuit(Reply{
		StatusCode: 429,
		Headers:    map[string][]string{"retry-after": {"30"}, "X-Trace": {"a", "b"}},
		Body:       []byte("slow down"),
	})
	require.NoError(t, err)

	require.False(t, resp.Continue)
	require.Equal(t, int32(429), resp.StatusCode)
	require.Equal(t, []byte("slow down"), resp.Body)
	require.Nil(t, resp.RequestChange)
	require.Nil(t, resp.ResponseChange)
	require.Nil(t, resp.ModifiedRequest)

	// The contract asks a sender to set both header fields, so a reader that knows only headers works.
	require.Equal(t, map[string]string{"Retry-After": "30", "X-Trace": "a"}, resp.Headers)
	require.Equal(t, []string{"30"}, resp.HeaderValues["Retry-After"].GetValues())
	require.Equal(t, []string{"a", "b"}, resp.HeaderValues["X-Trace"].GetValues())
}

func TestShortCircuitCopiesItsInput(t *testing.T) {
	t.Parallel()

	values := []string{"30"}
	headers := map[string][]string{"Retry-After": values}
	body := []byte("slow down")

	resp, err := ShortCircuit(Reply{StatusCode: 429, Headers: headers, Body: body})
	require.NoError(t, err)

	headers["X-Added"] = []string{"late"}
	values[0] = "mutated"
	body[0] = 'X'

	require.NotContains(t, resp.HeaderValues, "X-Added")
	require.NotContains(t, resp.Headers, "X-Added")
	require.Equal(t, []string{"30"}, resp.HeaderValues["Retry-After"].GetValues())
	require.Equal(t, "30", resp.Headers["Retry-After"])
	require.Equal(t, []byte("slow down"), resp.Body)
}

func TestShortCircuitRejectsAStatusCodeTheHostWouldTurnIntoAnError(t *testing.T) {
	t.Parallel()

	for _, code := range []int{0, -1, 199, 600} {
		_, err := ShortCircuit(Reply{StatusCode: code})
		require.Error(t, err, "status code %d", code)
	}
}

// The constructors are the only place the SDK checks header data, so each one has to refuse the
// same input.
func TestEveryConstructorRejectsAnUnusableHeader(t *testing.T) {
	t.Parallel()

	bad := map[string][]string{"X-A\r\nInjected: 1": {"v"}}

	tests := []struct {
		name      string
		construct func() (*HTTPResponse, error)
	}{
		{
			name:      "EditRequest",
			construct: func() (*HTTPResponse, error) { return EditRequest(RequestEdit{SetHeaders: bad}) },
		},
		{
			name:      "EditResponse",
			construct: func() (*HTTPResponse, error) { return EditResponse(ResponseEdit{SetHeaders: bad}) },
		},
		{
			name:      "ShortCircuit",
			construct: func() (*HTTPResponse, error) { return ShortCircuit(Reply{StatusCode: 200, Headers: bad}) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := tc.construct()
			require.Error(t, err)
		})
	}
}

// A header value can be a credential, so a rejection must not put it where a plugin may log it.
func TestAnUnusableHeaderValueStaysOutOfTheError(t *testing.T) {
	t.Parallel()

	_, err := EditRequest(RequestEdit{
		SetHeaders: map[string][]string{"Authorization": {"Bearer topsecret\r\n"}},
	})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "topsecret")
	require.Contains(t, err.Error(), "Authorization")
}

func TestShortCircuitRejectsAHeaderThatWouldNotReachTheClient(t *testing.T) {
	t.Parallel()

	// firstValues has no first value to take, so the header would vanish from the single-value field.
	_, err := ShortCircuit(Reply{StatusCode: 200, Headers: map[string][]string{"X-A": nil}})
	require.Error(t, err)
	require.ErrorContains(t, err, "X-A")
	require.NotContains(t, err.Error(), "RemoveHeaders", "Reply carries no such field")
}

// A rejected name can hold a line break, so the error must not carry one into a log line.
func TestARejectedHeaderNameIsEscapedInTheError(t *testing.T) {
	t.Parallel()

	_, err := EditRequest(RequestEdit{SetHeaders: map[string][]string{"X-A\r\nInjected: 1": {"v"}}})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "\r")
	require.NotContains(t, err.Error(), "\n")
}

// The expectations restate the HTTP rules the other way round, as a visible character that is not
// a delimiter and as the set of rejected control characters, so a typo in one is not repeated in
// the other.
func TestTheHeaderRulesHoldForEveryByte(t *testing.T) {
	t.Parallel()

	for b := range 256 {
		c := byte(b)
		one := string([]byte{c})

		wantName := c >= 0x21 && c <= 0x7e && !strings.ContainsRune(`"(),/:;<=>?@[\]{}`, rune(c))
		require.Equal(t, wantName, validHeaderName(one), "name %q", one)

		wantValue := (c == 0x09 || (c >= 0x20 && c != 0x7f)) && c < 0x80
		require.Equal(t, wantValue, validHeaderValue(one), "value %q", one)
	}

	require.False(t, validHeaderName(""), "an empty name is not a header field name")
	require.True(t, validHeaderValue(""), "an empty value is a header field value")
	require.True(t, validHeaderValue("h\u00e9llo"), "a multi-byte character is a header field value")
	require.False(t, validHeaderValue("\xff\xfe"), "an invalid encoding is not a header field value")
}

// A value the constructors accept has to reach the host, so validation must not accept one the
// wire rejects.
func TestAnAcceptedHeaderValueAlwaysMarshals(t *testing.T) {
	t.Parallel()

	accepted := 0

	for b := range 256 {
		value := string([]byte{byte(b)})

		resp, err := EditRequest(RequestEdit{SetHeaders: map[string][]string{"X-A": {value}}})
		if err != nil {
			continue
		}

		accepted++

		_, err = proto.Marshal(resp)
		require.NoError(t, err, "value %q passed validation but does not marshal", value)
	}

	require.Positive(t, accepted, "no value was accepted, so the loop proved nothing")
}
