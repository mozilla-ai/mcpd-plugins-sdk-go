package mcpdpluginsv1

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A pass-through that carries no headers cannot share a map with its input, so asserting the
// absence of the field covers both the dead fields and the aliasing.
func TestBasePluginHandleRequestOnlyContinues(t *testing.T) {
	t.Parallel()

	req := &HTTPRequest{
		Method:  "GET",
		Headers: map[string]string{"Authorization": "Bearer t"},
		Body:    []byte("payload"),
	}

	resp, err := (&BasePlugin{}).HandleRequest(t.Context(), req)
	require.NoError(t, err)

	require.True(t, resp.Continue)
	require.Zero(t, resp.StatusCode)
	require.Nil(t, resp.Headers)
	require.Nil(t, resp.HeaderValues)
	require.Nil(t, resp.Body)
	require.Nil(t, resp.RequestChange)
	require.Nil(t, resp.ResponseChange)
	require.Nil(t, resp.ModifiedRequest)

	require.Equal(t, map[string]string{"Authorization": "Bearer t"}, req.Headers)
	require.Equal(t, []byte("payload"), req.Body)
}

func TestBasePluginHandleResponseOnlyContinues(t *testing.T) {
	t.Parallel()

	in := &HTTPResponse{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       []byte("payload"),
		Continue:   true,
	}

	resp, err := (&BasePlugin{}).HandleResponse(t.Context(), in)
	require.NoError(t, err)

	require.True(t, resp.Continue)
	require.Zero(t, resp.StatusCode)
	require.Nil(t, resp.Headers)
	require.Nil(t, resp.HeaderValues)
	require.Nil(t, resp.Body)
	require.Nil(t, resp.RequestChange)
	require.Nil(t, resp.ResponseChange)
	require.Nil(t, resp.ModifiedRequest)

	require.Equal(t, map[string]string{"Content-Type": "application/json"}, in.Headers)
	require.Equal(t, []byte("payload"), in.Body)
}
