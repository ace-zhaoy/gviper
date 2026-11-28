package notifications

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFeishuBotHook_Notify(t *testing.T) {
	for _, tt := range []struct {
		name    string
		builder func(string, error) io.Reader
		want    string
	}{
		{"default", nil, `{"msg_type":"text","content":{"text":"Config test\"config reload failed: first line\nC:\\app"}}`},
		{"custom", func(string, error) io.Reader { return strings.NewReader(`{"custom":true}`) }, `{"custom":true}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var method, contentType string
			var body []byte
			var err error
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, contentType = r.Method, r.Header.Get("Content-Type")
				body, err = io.ReadAll(r.Body)
				io.WriteString(w, `{"code":0,"msg":"ok"}`)
			}))
			hook := NewFeishuBotHook(ts.URL)
			hook.SetPayloadBuilder(tt.builder)
			hook.Notify(`test"config`, errors.New("first line\nC:\\app"))
			ts.Close() // Wait for the request handler before inspecting its results.
			require.NoError(t, err)
			require.Equal(t, http.MethodPost, method)
			require.Equal(t, "application/json", contentType)
			require.JSONEq(t, tt.want, string(body))
		})
	}
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	out := log.Writer()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(out) })
	return &buf
}

func TestFeishuBotHook_ResponseErrors(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"http", http.StatusInternalServerError, "", "500"},
		{"api", http.StatusOK, `{"code":1,"msg":"rejected"}`, "1 rejected"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			buf := captureLog(t)
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer ts.Close()
			NewFeishuBotHook(ts.URL).Notify("server", errors.New("reload"))
			require.Contains(t, buf.String(), tt.want)
			require.Equal(t, 1, strings.Count(buf.String(), "feishu bot notify failed"))
		})
	}
}

func TestFeishuBotHook_TransportError(t *testing.T) {
	buf := captureLog(t)
	ts := httptest.NewServer(http.NotFoundHandler())
	ts.Close()
	NewFeishuBotHook(ts.URL+"/secret-token").Notify("server", errors.New("reload"))
	require.Contains(t, buf.String(), "feishu bot notify failed")
	require.NotContains(t, buf.String(), "secret-token")
}
