package apiclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

const (
	maxRetries     = 3
	baseRetryDelay = 1 * time.Second
	maxRetryDelay  = 30 * time.Second
	requestTimeout = 60 * time.Second
)

// Every request carries ManagedByHeader so MCS knows it comes from the Terraform provider: a
// Kubernetes cluster Terraform manages refuses changes from anywhere else (ADR-0044).
const (
	ManagedByHeader    = "X-MCS-Managed-By"
	ManagedByTerraform = "terraform"
	userAgentPrefix    = "terraform-provider-mcs/"
)

type Client struct {
	baseURL    string
	token      string
	userAgent  string
	httpClient *http.Client
}

func NewClient(baseURL, token string, insecure bool) *Client {
	baseURL = strings.TrimRight(baseURL, "/")

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: insecure, //nolint:gosec // user-configurable for self-signed certs
		},
		MaxIdleConns:        20,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
	}

	return &Client{
		baseURL:   baseURL,
		token:     token,
		userAgent: userAgentPrefix + "dev",
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   requestTimeout,
		},
	}
}

// SetVersion sets the provider version sent in the User-Agent header
// (terraform-provider-mcs/<version>).
func (c *Client) SetVersion(version string) {
	if version == "" {
		version = "dev"
	}
	c.userAgent = userAgentPrefix + version
}

func (c *Client) Get(ctx context.Context, path string, result interface{}) error {
	return c.doRequest(ctx, http.MethodGet, path, nil, result, true)
}

func (c *Client) Post(ctx context.Context, path string, body, result interface{}) error {
	return c.doRequest(ctx, http.MethodPost, path, body, result, true)
}

// PostOnce sends a POST exactly once, without retrying on network errors, 429 or 5xx. Use it
// for non-idempotent calls where a retry could queue a second job (e.g. a network deploy).
func (c *Client) PostOnce(ctx context.Context, path string, body, result interface{}) error {
	return c.doRequest(ctx, http.MethodPost, path, body, result, false)
}

func (c *Client) Put(ctx context.Context, path string, body, result interface{}) error {
	return c.doRequest(ctx, http.MethodPut, path, body, result, true)
}

func (c *Client) Patch(ctx context.Context, path string, body, result interface{}) error {
	return c.doRequest(ctx, http.MethodPatch, path, body, result, true)
}

func (c *Client) Delete(ctx context.Context, path string) error {
	return c.doRequest(ctx, http.MethodDelete, path, nil, nil, true)
}

// DeleteWithResult sends a DELETE and decodes the response body, for endpoints that answer
// with a body (e.g. a 202 carrying a teardown job).
func (c *Client) DeleteWithResult(ctx context.Context, path string, result interface{}) error {
	return c.doRequest(ctx, http.MethodDelete, path, nil, result, true)
}

func (c *Client) DeleteWithBody(ctx context.Context, path string, body interface{}) error {
	return c.doRequest(ctx, http.MethodDelete, path, body, nil, true)
}

// PaginatedResponse represents the envelope returned by paginated list endpoints.
type PaginatedResponse struct {
	Count    int             `json:"count"`
	Next     *string         `json:"next"`
	Previous *string         `json:"previous"`
	Results  json.RawMessage `json:"results"`
}

// ListAll fetches every page of a paginated endpoint and collects the raw JSON arrays.
func (c *Client) ListAll(ctx context.Context, path string) ([]json.RawMessage, error) {
	var all []json.RawMessage
	currentPath := path

	for {
		var page PaginatedResponse
		if err := c.Get(ctx, currentPath, &page); err != nil {
			return nil, err
		}

		var items []json.RawMessage
		if err := json.Unmarshal(page.Results, &items); err != nil {
			return nil, fmt.Errorf("parsing paginated results: %w", err)
		}
		all = append(all, items...)

		if page.Next == nil || *page.Next == "" {
			break
		}

		parsed, err := url.Parse(*page.Next)
		if err != nil {
			return nil, fmt.Errorf("parsing next page URL: %w", err)
		}
		currentPath = parsed.RequestURI()
		// The next link is absolute; strip any path prefix that is already part of baseURL
		// (e.g. https://host/mcs) so it is not doubled when doRequest prepends baseURL.
		if base, err := url.Parse(c.baseURL); err == nil && base.Path != "" && base.Path != "/" {
			currentPath = strings.TrimPrefix(currentPath, strings.TrimRight(base.Path, "/"))
		}
	}

	return all, nil
}

func (c *Client) doRequest(ctx context.Context, method, path string, body, result interface{}, retry bool) error {
	path = normalizePath(path)

	var payload []byte
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshaling request body: %w", err)
		}
		payload = jsonBody
	}
	return c.send(ctx, method, path, payload, "application/json", result, retry)
}

// PostMultipart sends a multipart/form-data POST. Each entry in files becomes a file part
// whose filename is the field name.
func (c *Client) PostMultipart(ctx context.Context, path string, fields map[string]string, files map[string][]byte, result interface{}) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, k := range sortedKeys(fields) {
		if err := w.WriteField(k, fields[k]); err != nil {
			return fmt.Errorf("writing form field %s: %w", k, err)
		}
	}
	for _, k := range sortedKeys(files) {
		part, err := w.CreateFormFile(k, k)
		if err != nil {
			return fmt.Errorf("creating form file %s: %w", k, err)
		}
		if _, err := part.Write(files[k]); err != nil {
			return fmt.Errorf("writing form file %s: %w", k, err)
		}
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("closing multipart body: %w", err)
	}
	return c.send(ctx, http.MethodPost, normalizePath(path), buf.Bytes(), w.FormDataContentType(), result, true)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// normalizePath ensures the path (before any query string) ends with a slash.
func normalizePath(path string) string {
	if idx := strings.IndexByte(path, '?'); idx != -1 {
		base := path[:idx]
		if !strings.HasSuffix(base, "/") {
			base += "/"
		}
		return base + path[idx:]
	}
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

func (c *Client) send(ctx context.Context, method, path string, payload []byte, contentType string, result interface{}, retry bool) error {
	fullURL := c.baseURL + path

	attempts := maxRetries
	if !retry {
		attempts = 0
	}

	var lastErr error
	for attempt := 0; attempt <= attempts; attempt++ {
		if attempt > 0 {
			delay := time.Duration(math.Pow(2, float64(attempt-1))) * baseRetryDelay
			if delay > maxRetryDelay {
				delay = maxRetryDelay
			}
			tflog.Debug(ctx, "retrying request", map[string]interface{}{
				"attempt": attempt,
				"delay":   delay.String(),
			})

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}

		var bodyReader io.Reader
		if payload != nil {
			bodyReader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
		if err != nil {
			return fmt.Errorf("creating request: %w", err)
		}

		req.Header.Set("Authorization", "Token "+c.token)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set(ManagedByHeader, ManagedByTerraform)

		tflog.Debug(ctx, "MCS API request", map[string]interface{}{
			"method": method,
			"url":    fullURL,
		})

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("executing request: %w", err)
			continue
		}

		respBody, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("reading response body: %w", err)
			continue
		}

		tflog.Debug(ctx, "MCS API response", map[string]interface{}{
			"status": resp.StatusCode,
			"method": method,
			"url":    fullURL,
		})

		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastErr = &APIError{
				StatusCode: resp.StatusCode,
				Body:       truncateBody(string(respBody)),
				Endpoint:   path,
				Method:     method,
			}
			continue
		}

		if resp.StatusCode >= 400 {
			return &APIError{
				StatusCode: resp.StatusCode,
				Body:       truncateBody(string(respBody)),
				Endpoint:   path,
				Method:     method,
			}
		}

		if result != nil && len(respBody) > 0 {
			if err := json.Unmarshal(respBody, result); err != nil {
				return fmt.Errorf("decoding response: %w", err)
			}
		}

		return nil
	}

	if !retry {
		return lastErr
	}
	return fmt.Errorf("request failed after %d retries: %w", maxRetries, lastErr)
}

func truncateBody(body string) string {
	const maxLen = 500
	if len(body) > maxLen {
		return body[:maxLen] + "...(truncated)"
	}
	return body
}
