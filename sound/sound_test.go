package sound

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(Path, Handler())

	srcs := append(Preload(), Ambient())
	for _, src := range Gestures() {
		srcs = append(srcs, src)
	}
	for _, src := range srcs {
		if !strings.HasPrefix(src, Path) {
			t.Errorf("%.40q is not under %s", src, Path)
			continue
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, src, nil))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "RIFF") {
			t.Errorf("%s: status %d, %d bytes, want a WAV file", src, rec.Code, rec.Body.Len())
		}
	}
}
