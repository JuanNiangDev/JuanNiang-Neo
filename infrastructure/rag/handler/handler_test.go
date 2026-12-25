package caller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestDeleteNamespaceIsIdempotent(t *testing.T) {
	tag := uuid.New()
	namespace := "chat_area:" + uuid.NewString()
	for _, status := range []int{http.StatusOK, http.StatusNoContent, http.StatusNotFound, http.StatusBadRequest, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || r.URL.Path != "/scoops/memory/tags/"+tag.String() || r.URL.Query().Get("namespace") != namespace {
					t.Errorf("unexpected delete target: %s %s", r.Method, r.URL)
				}
				w.WriteHeader(status)
			}))
			defer srv.Close()
			c := &Client{Config: Config{BaseURL: srv.URL}, HttpClient: srv.Client()}
			for range 2 {
				err := c.DeleteNamespace(context.Background(), "memory", namespace, tag)
				wantErr := status >= 300 && status != http.StatusNotFound
				if (err != nil) != wantErr {
					t.Fatalf("delete status %d: %v", status, err)
				}
			}
		})
	}
}

func TestReadStillRejectsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := &Client{Config: Config{BaseURL: srv.URL}, HttpClient: srv.Client()}
	if _, err := c.SearchNamespace(context.Background(), "memory", "chat_area:test", "query", 5, nil); err == nil {
		t.Fatal("read failures must not be treated as successful empty results")
	}
}
