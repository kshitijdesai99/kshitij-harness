package test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"kh/internal/memory"
)

func TestRevisionedHTTPEmbedderValidationAndModelIdentity(t *testing.T) {
	for _, bad := range []struct {
		endpoint, model string
	}{
		{"ftp://127.0.0.1:11435/embed", "harrier"},
		{"http://user:pass@127.0.0.1:11435/embed", "harrier"},
		{"http://127.0.0.1:11435/embed?q=1", "harrier"},
		{"http://127.0.0.1:11435/embed#frag", "harrier"},
		{"http://127.0.0.1:11435/embed", ""},
		{"http://127.0.0.1:11435/embed", "bad model"},
		{"http://127.0.0.1:11435/embed", "password=secretvalue"},
	} {
		if _, err := memory.NewRevisionedHTTPEmbedder(bad.endpoint, bad.model, "rev1"); err == nil {
			t.Fatalf("accepted invalid config: %+v", bad)
		}
	}

	base, err := memory.NewRevisionedHTTPEmbedder("http://127.0.0.1:11435/embed", "harrier", "rev1")
	if err != nil {
		t.Fatal(err)
	}
	same, err := memory.NewRevisionedHTTPEmbedder("http://127.0.0.1:11435/embed", "harrier", "rev1")
	if err != nil {
		t.Fatal(err)
	}
	diffEndpoint, err := memory.NewRevisionedHTTPEmbedder("http://127.0.0.1:11436/embed", "harrier", "rev1")
	if err != nil {
		t.Fatal(err)
	}
	diffModel, err := memory.NewRevisionedHTTPEmbedder("http://127.0.0.1:11435/embed", "other", "rev1")
	if err != nil {
		t.Fatal(err)
	}
	diffRev, err := memory.NewRevisionedHTTPEmbedder("http://127.0.0.1:11435/embed", "harrier", "rev2")
	if err != nil {
		t.Fatal(err)
	}
	ollama, err := memory.NewOllamaEmbedder("http://127.0.0.1:11435/embed", "harrier")
	if err != nil {
		t.Fatal(err)
	}

	if base.Model() != same.Model() {
		t.Fatalf("identical configs produced different identities: %q vs %q", base.Model(), same.Model())
	}
	for name, other := range map[string]memory.Embedder{
		"endpoint": diffEndpoint,
		"model":    diffModel,
		"revision": diffRev,
		"ollama":   ollama,
	} {
		if base.Model() == other.Model() {
			t.Fatalf("%s identity collided: %q", name, base.Model())
		}
	}
}

func TestRevisionedHTTPEmbedderEmbedAndEmbedQuery(t *testing.T) {
	type reqBody struct {
		Texts []string `json:"texts"`
		Kind  string   `json:"kind"`
	}
	var got []reqBody
	var gotHeaders []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = append(gotHeaders, r.Header.Get("X-KH-Revision"))
		var body reqBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		got = append(got, body)
		vecs := make([][]float32, len(body.Texts))
		for i := range vecs {
			if body.Kind == "query" {
				vecs[i] = []float32{1, 0}
			} else {
				vecs[i] = []float32{0, 1}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{
			"revision":   "rev-expected",
			"embeddings": vecs,
		})
	}))
	defer server.Close()

	e, err := memory.NewRevisionedHTTPEmbedder(server.URL, "harrier", "rev-expected")
	if err != nil {
		t.Fatal(err)
	}
	qe, ok := e.(memory.QueryEmbedder)
	if !ok {
		t.Fatal("NewRevisionedHTTPEmbedder must implement QueryEmbedder")
	}

	docs, err := e.Embed(context.Background(), []string{"note one", "note two"})
	if err != nil || !reflect.DeepEqual(docs, [][]float32{{0, 1}, {0, 1}}) {
		t.Fatalf("Embed = %v, %v", docs, err)
	}
	qvec, err := qe.EmbedQuery(context.Background(), "search query")
	if err != nil || !reflect.DeepEqual(qvec, []float32{1, 0}) {
		t.Fatalf("EmbedQuery = %v, %v", qvec, err)
	}
	if _, err := qe.EmbedQuery(context.Background(), "   "); err == nil {
		t.Fatal("EmbedQuery accepted blank query")
	}
	if len(got) != 2 || got[0].Kind != "document" || !reflect.DeepEqual(got[0].Texts, []string{"note one", "note two"}) || got[1].Kind != "query" || !reflect.DeepEqual(got[1].Texts, []string{"search query"}) {
		t.Fatalf("requests = %+v", got)
	}
	if !reflect.DeepEqual(gotHeaders, []string{"rev-expected", "rev-expected"}) {
		t.Fatalf("headers = %v", gotHeaders)
	}
}

func TestRevisionedHTTPEmbedderPinsRevision(t *testing.T) {
	for _, respRev := range []string{"", "other", "expected"} {
		t.Run(respRev, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-KH-Revision") != "expected" {
					t.Errorf("X-KH-Revision = %q", r.Header.Get("X-KH-Revision"))
				}
				json.NewEncoder(w).Encode(map[string]any{
					"revision":   respRev,
					"embeddings": [][]float32{{1, 0}},
				})
			}))
			defer server.Close()
			e, err := memory.NewRevisionedHTTPEmbedder(server.URL, "harrier", "expected")
			if err != nil {
				t.Fatal(err)
			}
			_, err = e.Embed(context.Background(), []string{"safe"})
			if (err == nil) != (respRev == "expected") {
				t.Fatalf("respRev=%q err=%v", respRev, err)
			}
		})
	}
}

func TestRevisionedHTTPEmbedderSecretGuard(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"revision":"r","embeddings":[[1,0]]}`)
	}))
	defer server.Close()

	e, err := memory.NewRevisionedHTTPEmbedder(server.URL, "harrier", "r")
	if err != nil {
		t.Fatal(err)
	}
	qe := e.(memory.QueryEmbedder)
	if _, err := e.Embed(context.Background(), []string{"password: privatevalue"}); err == nil {
		t.Fatal("Embed accepted secret")
	}
	if _, err := qe.EmbedQuery(context.Background(), "token=privatevalue"); err == nil {
		t.Fatal("EmbedQuery accepted secret")
	}
	if calls.Load() != 0 {
		t.Fatalf("secret reached HTTP server: %d calls", calls.Load())
	}
}

func TestRevisionedHTTPEmbedderRejectsInvalidOrMismatchedDimensions(t *testing.T) {
	for name, body := range map[string]string{
		"wrong-count":  `{"revision":"r","embeddings":[[1,0]]}`,
		"empty-vector": `{"revision":"r","embeddings":[[],[1,0]]}`,
		"zero-vector":  `{"revision":"r","embeddings":[[0,0],[1,0]]}`,
		"mismatched":   `{"revision":"r","embeddings":[[1,0],[1,0,0]]}`,
		"invalid-json": `{not-json`,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, body)
			}))
			defer server.Close()
			e, err := memory.NewRevisionedHTTPEmbedder(server.URL, "harrier", "r")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.Embed(context.Background(), []string{"a", "b"}); err == nil {
				t.Fatalf("accepted %s: %s", name, body)
			}
		})
	}
}
