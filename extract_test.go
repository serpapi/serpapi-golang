package serpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// extractCalls runs each Extract variant with parameter.
var extractCalls = map[string]func(*SerpApiClient, context.Context, map[string]string) error{
	"Extract": func(client *SerpApiClient, ctx context.Context, parameter map[string]string) error {
		_, err := client.ExtractContext(ctx, parameter)
		return err
	},
	"ExtractHtml": func(client *SerpApiClient, ctx context.Context, parameter map[string]string) error {
		_, err := client.ExtractHtmlContext(ctx, parameter)
		return err
	},
	"ExtractMd": func(client *SerpApiClient, ctx context.Context, parameter map[string]string) error {
		_, err := client.ExtractMdContext(ctx, parameter)
		return err
	},
}

func TestExtractBuildsExpectedQuery(t *testing.T) {
	setting := NewSerpApiClientSetting("secret")
	setting.Parameter = map[string]string{"device": "mobile", "mode": "map"}
	client := NewClient(setting)
	transport := &captureTransport{}
	client.HttpSearch = &http.Client{Transport: transport}
	parameter := map[string]string{
		"url":       "https://books.toscrape.com/",
		"mode":      "crawl",
		"max_pages": "2",
		"max_depth": "1",
		"timeout":   "60000",
	}

	if _, err := client.Extract(parameter); err != nil {
		t.Fatal(err)
	}

	if got, want := transport.request.URL.Path, "/search"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	expected := url.Values{
		"api_key":   {"secret"},
		"device":    {"mobile"},
		"engine":    {"extract"},
		"max_depth": {"1"},
		"max_pages": {"2"},
		"mode":      {"crawl"},
		"output":    {"json"},
		"timeout":   {"60000"},
		"url":       {"https://books.toscrape.com/"},
	}
	if got := transport.request.URL.Query(); got.Encode() != expected.Encode() {
		t.Errorf("query = %s, want %s", got.Encode(), expected.Encode())
	}
}

func TestExtractForcesExtractEngine(t *testing.T) {
	for name, test := range map[string]struct {
		engine    string
		setting   map[string]string
		parameter map[string]string
	}{
		"client engine":     {"google", nil, map[string]string{"url": "https://example.com/"}},
		"setting parameter": {"", map[string]string{"engine": "bing"}, map[string]string{"url": "https://example.com/"}},
		"call parameter":    {"google", map[string]string{"engine": "bing"}, map[string]string{"url": "https://example.com/", "engine": "yahoo"}},
	} {
		for method, call := range extractCalls {
			t.Run(name+"/"+method, func(t *testing.T) {
				setting := NewSerpApiClientSetting("secret")
				setting.Engine = test.engine
				setting.Parameter = test.setting
				client := NewClient(setting)
				transport := &captureTransport{}
				client.HttpSearch = &http.Client{Transport: transport}

				if err := call(&client, context.Background(), test.parameter); err != nil {
					t.Fatal(err)
				}
				if got := transport.request.URL.Query()["engine"]; !reflect.DeepEqual(got, []string{"extract"}) {
					t.Errorf("engine = %q, want [extract]", got)
				}
			})
		}
	}
}

func TestExtractDoesNotModifyParameterOrSetting(t *testing.T) {
	setting := NewSerpApiClientSetting("secret")
	setting.Parameter = map[string]string{"engine": "google", "hl": "en"}
	client := NewClient(setting)
	client.HttpSearch = &http.Client{Transport: &captureTransport{}}
	parameter := map[string]string{"url": "https://example.com/", "engine": "bing"}

	for method, call := range extractCalls {
		if err := call(&client, context.Background(), parameter); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}

	if want := map[string]string{"url": "https://example.com/", "engine": "bing"}; !reflect.DeepEqual(parameter, want) {
		t.Errorf("parameter = %v, want %v", parameter, want)
	}
	if want := map[string]string{"engine": "google", "hl": "en"}; !reflect.DeepEqual(client.Setting.Parameter, want) {
		t.Errorf("Setting.Parameter = %v, want %v", client.Setting.Parameter, want)
	}
	if client.Setting.Engine != "google" {
		t.Errorf("Setting.Engine = %q, want google", client.Setting.Engine)
	}
}

func TestExtractRequiresURL(t *testing.T) {
	setting := NewSerpApiClientSetting("secret")
	// a url in the client settings does not count
	setting.Parameter = map[string]string{"url": "https://example.com/"}
	client := NewClient(setting)
	transport := &captureTransport{}
	client.HttpSearch = &http.Client{Transport: transport}

	for name, parameter := range map[string]map[string]string{
		"nil":       nil,
		"empty map": {},
		"empty url": {"url": ""},
		"no url":    {"mode": "map"},
	} {
		for method, call := range extractCalls {
			err := call(&client, context.Background(), parameter)
			if err == nil || err.Error() != "url parameter is required by the extract API" {
				t.Errorf("%s/%s: error = %v", name, method, err)
			}
		}
	}
	if transport.request != nil {
		t.Errorf("request must not be sent: %s", transport.request.URL)
	}
}

func TestExtractTextOutputs(t *testing.T) {
	for output, call := range map[string]func(*SerpApiClient, map[string]string) (*string, error){
		"md":   (*SerpApiClient).ExtractMd,
		"html": (*SerpApiClient).ExtractHtml,
	} {
		t.Run(output, func(t *testing.T) {
			client := NewClient(NewSerpApiClientSetting("secret"))
			transport := &captureTransport{body: "# Example Domain\n"}
			client.HttpSearch = &http.Client{Transport: transport}

			// output is set by the method, whatever the caller passes
			text, err := call(&client, map[string]string{"url": "https://example.com/", "output": "json"})
			if err != nil {
				t.Fatal(err)
			}
			if *text != "# Example Domain\n" {
				t.Errorf("body = %q", *text)
			}
			query := transport.request.URL.Query()
			if got := query["output"]; !reflect.DeepEqual(got, []string{output}) {
				t.Errorf("output = %q, want [%s]", got, output)
			}
			if got := query.Get("engine"); got != "extract" {
				t.Errorf("engine = %q, want extract", got)
			}
		})
	}
}

// statusTransport answers every request with status and body.
type statusTransport struct {
	status int
	body   string
}

func (transport statusTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: transport.status,
		Status:     http.StatusText(transport.status),
		Body:       io.NopCloser(strings.NewReader(transport.body)),
		Header:     make(http.Header),
	}, nil
}

func TestExtractReturnsHTTPErrorWithoutAPIKey(t *testing.T) {
	// the Extract API answers 503 for a URL that doesn't return an HTML document
	const body = `{"error":"The requested URL returned a non-HTML response (Content-Type: image/png). The Extract API only processes HTML pages."}`
	for method, call := range extractCalls {
		t.Run(method, func(t *testing.T) {
			client := NewClient(NewSerpApiClientSetting("secret_api_key"))
			client.HttpSearch = &http.Client{Transport: statusTransport{http.StatusServiceUnavailable, body}}

			err := call(&client, context.Background(), map[string]string{"url": "https://example.com/logo.png"})

			var httpErr *HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("expected *HTTPError, got %v", err)
			}
			if httpErr.StatusCode != http.StatusServiceUnavailable || httpErr.Body != body {
				t.Errorf("HTTPError = %d %q", httpErr.StatusCode, httpErr.Body)
			}
			if !strings.Contains(httpErr.URL, "engine=extract") {
				t.Errorf("URL = %q, want the extract request", httpErr.URL)
			}
			if strings.Contains(httpErr.URL, "secret_api_key") || strings.Contains(err.Error(), "secret_api_key") {
				t.Errorf("error leaks the API key: %v (%s)", err, httpErr.URL)
			}
		})
	}
}

func TestExtractReturnsErrorKeyOfSuccessfulResponse(t *testing.T) {
	// Extract decodes JSON like Search: a 200 response with an "error" key is an error.
	client := NewClient(NewSerpApiClientSetting("secret"))
	client.HttpSearch = &http.Client{Transport: statusTransport{http.StatusOK, `{"error":"nothing extracted"}`}}

	result, err := client.Extract(map[string]string{"url": "https://example.com/"})
	if err == nil || err.Error() != "nothing extracted" || result != nil {
		t.Errorf("Extract = %v, %v; want nil, nothing extracted", result, err)
	}
}

func TestExtractTransportErrorDoesNotLeakAPIKey(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting("secret_api_key"))
	client.HttpSearch = &http.Client{Transport: failingTransport{}}

	_, err := client.Extract(map[string]string{"url": "https://example.com/"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "secret_api_key") {
		t.Fatalf("error leaks the API key: %v", err)
	}
}

func TestExtractContextCancellation(t *testing.T) {
	client := NewClient(NewSerpApiClientSetting(""))
	client.HttpSearch = &http.Client{Transport: contextTransport{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	for method, call := range extractCalls {
		if err := call(&client, ctx, map[string]string{"url": "https://example.com/"}); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: expected context.Canceled, got %v", method, err)
		}
	}
}
