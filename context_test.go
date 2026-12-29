package serpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type contextTransport struct{}

func (contextTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	<-request.Context().Done()
	return nil, request.Context().Err()
}

func TestSearchContextCancellation(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting(""))
	client.HttpSearch = &http.Client{Transport: contextTransport{}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := client.SearchContext(ctx, map[string]string{"q": "coffee"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

// stallingTransport answers 200 with the start of a body, then stalls until the
// request ends.
type stallingTransport struct {
	body    string
	stalled func()
}

func (transport stallingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(io.MultiReader(strings.NewReader(transport.body), &stallingReader{request.Context(), transport.stalled})),
		Header:     make(http.Header),
	}, nil
}

type stallingReader struct {
	ctx     context.Context
	stalled func()
}

func (reader *stallingReader) Read([]byte) (int, error) {
	reader.stalled()
	<-reader.ctx.Done()
	return 0, reader.ctx.Err()
}

func TestCancellationWhileReadingBody(t *testing.T) {
	for name, test := range map[string]struct {
		body string
		call func(context.Context, *SerpApiClient) error
	}{
		"JSON object": {`{"organic_results":[`, func(ctx context.Context, client *SerpApiClient) error {
			_, err := client.SearchContext(ctx, map[string]string{"q": "coffee"})
			return err
		}},
		"JSON array": {`[{"id":`, func(ctx context.Context, client *SerpApiClient) error {
			_, err := client.LocationContext(ctx, "Austin", 1)
			return err
		}},
		"text": {`<html>`, func(ctx context.Context, client *SerpApiClient) error {
			_, err := client.HtmlContext(ctx, map[string]string{"q": "coffee"})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client := NewClient(NewSerpApiClientSetting(""))
			client.HttpSearch = &http.Client{Transport: stallingTransport{test.body, cancel}}

			if err := test.call(ctx, &client); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", err)
			}
		})
	}
}

func TestTimeoutWhileReadingBody(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting(""))
	client.HttpSearch = &http.Client{
		Timeout:   50 * time.Millisecond,
		Transport: stallingTransport{`{"organic_results":[`, func() {}},
	}

	_, err := client.Search(map[string]string{"q": "coffee"})
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected a timeout, got %v", err)
	}
}

type responseTransport struct{}

func (responseTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(&stringReader{value: `{"ok":true}`}),
		Header:     make(http.Header),
	}, nil
}

type stringReader struct {
	value string
	read  bool
}

func (reader *stringReader) Read(buffer []byte) (int, error) {
	if reader.read {
		return 0, io.EOF
	}
	reader.read = true
	return copy(buffer, reader.value), nil
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection refused")
}

func TestTransportErrorDoesNotLeakAPIKey(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting("secret_api_key"))
	client.HttpSearch = &http.Client{Transport: failingTransport{}}

	_, err := client.Search(map[string]string{"q": "coffee"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "secret_api_key") {
		t.Fatalf("error leaks the API key: %v", err)
	}
}

func TestSearchRemainsUsableWithoutContext(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting(""))
	client.HttpSearch = &http.Client{Transport: responseTransport{}}

	result, err := client.Search(map[string]string{"q": "coffee"})
	if err != nil {
		t.Fatalf("Search returned an error: %v", err)
	}
	if result["ok"] != true {
		t.Fatalf("expected ok response, got %#v", result)
	}
}

type errorTransport struct{}

func (errorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Status:     "429 Too Many Requests",
		Body:       io.NopCloser(&stringReader{value: `{"error":"rate limit exceeded"}`}),
		Header:     make(http.Header),
	}, nil
}

func TestSearchReturnsHTTPError(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting("secret_api_key"))
	client.HttpSearch = &http.Client{Transport: errorTransport{}}

	_, err := client.Search(map[string]string{"q": "coffee"})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("expected HTTPError, got %v", err)
	}
	if httpErr.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected status code %d, got %d", http.StatusTooManyRequests, httpErr.StatusCode)
	}
	if httpErr.Body != `{"error":"rate limit exceeded"}` {
		t.Fatalf("unexpected response body: %q", httpErr.Body)
	}
	if httpErr.URL == "" {
		t.Fatal("expected request URL in HTTPError")
	}
	if strings.Contains(httpErr.URL, "secret_api_key") {
		t.Fatalf("HTTPError URL leaks the API key: %s", httpErr.URL)
	}
	if got := httpErr.Error(); got != fmt.Sprintf("serpapi request failed: 429 Too Many Requests: %s", httpErr.Body) {
		t.Fatalf("unexpected error string: %q", got)
	}
}

// captureTransport records the request and answers 200 with body, or {} when body is empty.
type captureTransport struct {
	request *http.Request
	body    string
}

func (transport *captureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.request = request
	body := transport.body
	if body == "" {
		body = `{}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Body:       io.NopCloser(&stringReader{value: body}),
		Header:     make(http.Header),
	}, nil
}

func TestSearchContextBuildsExpectedQuery(t *testing.T) {
	setting := NewSerpApiClientSetting("secret")
	setting.Parameter = map[string]string{
		"hl": "en",
		"gl": "us",
	}
	client := NewClient(setting)
	transport := &captureTransport{}
	client.HttpSearch = &http.Client{Transport: transport}

	_, err := client.SearchContext(context.Background(), map[string]string{
		"q":  "coffee",
		"hl": "fr",
	})
	if err != nil {
		t.Fatalf("SearchContext returned an error: %v", err)
	}

	query := transport.request.URL.Query()
	expected := url.Values{
		"api_key": {"secret"},
		"engine":  {"google"},
		"gl":      {"us"},
		"hl":      {"fr"},
		"output":  {"json"},
		"q":       {"coffee"},
	}
	if query.Encode() != expected.Encode() {
		t.Fatalf("unexpected query: got %s, want %s", query.Encode(), expected.Encode())
	}
}

func TestSearchAPIKeyPrecedence(t *testing.T) {
	for name, test := range map[string]struct {
		setting   map[string]string
		parameter map[string]string
		want      string
	}{
		"client key":                  {nil, nil, "client-api-key"},
		"setting parameter over key":  {map[string]string{"api_key": "setting-api-key"}, nil, "setting-api-key"},
		"call parameter over setting": {map[string]string{"api_key": "setting-api-key"}, map[string]string{"api_key": "call-api-key"}, "call-api-key"},
	} {
		t.Run(name, func(t *testing.T) {
			setting := NewSerpApiClientSetting("client-api-key")
			setting.Parameter = test.setting
			client := NewClient(setting)
			transport := &captureTransport{}
			client.HttpSearch = &http.Client{Transport: transport}

			if _, err := client.Search(test.parameter); err != nil {
				t.Fatalf("Search returned an error: %v", err)
			}
			if got := transport.request.URL.Query()["api_key"]; len(got) != 1 || got[0] != test.want {
				t.Fatalf("api_key = %q, want [%s]", got, test.want)
			}
		})
	}
}

func TestSearchArchiveContextEscapesID(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting(""))
	transport := &captureTransport{}
	client.HttpSearch = &http.Client{Transport: transport}

	_, err := client.SearchArchiveContext(context.Background(), "search/id")
	if err != nil {
		t.Fatalf("SearchArchiveContext returned an error: %v", err)
	}
	if got, want := transport.request.URL.EscapedPath(), "/searches/search%2Fid.json"; got != want {
		t.Fatalf("unexpected archive path: got %q, want %q", got, want)
	}
}

func TestNewClientConfiguresTransport(t *testing.T) {
	setting := NewSerpApiClientSetting("")
	setting.Persistent = true
	setting.MaxIdleConnection = 12
	setting.KeepAlive = 45 * time.Second
	client := NewClient(setting)

	transport, ok := client.HttpSearch.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", client.HttpSearch.Transport)
	}
	if transport.DisableKeepAlives {
		t.Fatal("expected persistent client to keep connections alive")
	}
	if transport.MaxIdleConns != setting.MaxIdleConnection {
		t.Fatalf("expected MaxIdleConns %d, got %d", setting.MaxIdleConnection, transport.MaxIdleConns)
	}
	if transport.MaxIdleConnsPerHost != setting.MaxIdleConnection {
		t.Fatalf("expected MaxIdleConnsPerHost %d, got %d", setting.MaxIdleConnection, transport.MaxIdleConnsPerHost)
	}
	if transport.Proxy == nil {
		t.Fatal("expected default proxy support to be preserved")
	}
}
