package memory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// NewRevisionedHTTPEmbedder uses a managed local /embed endpoint that supports
// asymmetric query/document embedding and optional revision fencing. It never
// downloads models, reads chat credentials, or follows redirects with note text.
func NewRevisionedHTTPEmbedder(endpoint, model, revision string) (Embedder, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, fmt.Errorf("memory: embedding endpoint must be an HTTP(S) URL without credentials, query or fragment")
	}
	model = strings.TrimSpace(model)
	if model == "" || len(model) > 200 || Secret(model) || strings.ContainsAny(model, "\r\n\t ") {
		return nil, fmt.Errorf("memory: an explicit embedding model name is required")
	}
	return &httpEmbedder{
		endpoint: u.String(),
		model:    model,
		revision: revision,
		client: &http.Client{
			Timeout:       rerankTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type httpEmbedder struct {
	endpoint, model, revision string
	client                    *http.Client
}

// Model incorporates endpoint, model, and helper revision so cached vectors
// never collide with Ollama embeddings or prior helper prompt/model revisions.
func (e *httpEmbedder) Model() string {
	return fmt.Sprintf("http-embed:%x", sha256.Sum256([]byte(e.endpoint+"\n"+e.model+"\n"+e.revision)))
}

func (e *httpEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return e.embed(ctx, texts, "document")
}

func (e *httpEmbedder) EmbedQuery(ctx context.Context, query string) ([]float32, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("memory: empty embedding query")
	}
	vecs, err := e.embed(ctx, []string{query}, "query")
	if err != nil {
		return nil, err
	}
	if len(vecs) != 1 {
		return nil, fmt.Errorf("memory: invalid embedding response")
	}
	return vecs[0], nil
}

func (e *httpEmbedder) embed(ctx context.Context, texts []string, kind string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	for _, text := range texts {
		if Secret(text) {
			return nil, fmt.Errorf("memory: refusing to embed what looks like a secret")
		}
	}
	body, err := json.Marshal(struct {
		Texts []string `json:"texts"`
		Kind  string   `json:"kind"`
	}{texts, kind})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("memory: invalid embedding request")
	}
	req.Header.Set("Content-Type", "application/json")
	if e.revision != "" {
		req.Header.Set("X-KH-Revision", e.revision)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("memory: embedding request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("memory: embedding service returned HTTP %d", resp.StatusCode)
	}
	const capBytes = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, capBytes+1))
	if err != nil || len(data) > capBytes {
		return nil, fmt.Errorf("memory: embedding response unreadable or too large")
	}
	var result struct {
		Revision   string      `json:"revision"`
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.Unmarshal(data, &result); err != nil || len(result.Embeddings) != len(texts) {
		return nil, fmt.Errorf("memory: invalid embedding response")
	}
	if e.revision != "" && result.Revision != e.revision {
		return nil, fmt.Errorf("memory: embedding helper revision changed; retry /memory hybrid on")
	}
	dim := 0
	for _, v := range result.Embeddings {
		if !validVector(v, dim) {
			return nil, fmt.Errorf("memory: invalid embedding vector")
		}
		dim = len(v)
	}
	return result.Embeddings, nil
}
