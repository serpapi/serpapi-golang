package serpapi

import (
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/serpapi/serpapi-golang"
)

// sentRequest is a request recorded on its way to serpapi.com.
type sentRequest struct {
	header http.Header
	query  map[string][]string
	form   map[string][]string // multipart fields, for uploads
}

// recordingTransport records each request, then sends it with the real transport.
type recordingTransport struct {
	t        *testing.T
	next     http.RoundTripper
	requests []sentRequest
}

func (transport *recordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	sent := sentRequest{header: request.Header.Clone(), query: request.URL.Query()}
	if request.GetBody != nil {
		body, err := request.GetBody()
		if err != nil {
			transport.t.Fatal(err)
		}
		sent.form = multipartFields(transport.t, request.Header.Get("Content-Type"), body)
	}
	transport.requests = append(transport.requests, sent)
	return transport.next.RoundTrip(request)
}

// multipartFields returns the non-file fields of a multipart/form-data body.
func multipartFields(t *testing.T, contentType string, body io.ReadCloser) map[string][]string {
	t.Helper()
	defer body.Close()
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	form, err := multipart.NewReader(body, params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	return form.Value
}

// liveRecorder returns a live client whose requests are recorded.
func liveRecorder(t *testing.T) (serpapi.SerpApiClient, *recordingTransport) {
	t.Helper()
	if shoulSkip() {
		t.Skip("SERPAPI_KEY not set")
	}
	client := serpapi.NewClient(serpapi.NewSerpApiClientSetting(getApiKey()))
	transport := &recordingTransport{t: t, next: client.HttpSearch.Transport}
	client.HttpSearch.Transport = transport
	return client, transport
}

// wantUserAgent is the User-Agent this test binary must send.
// runtime.Version() can carry extra words ("go1.21.0 X:loopvar",
// "devel go1.25-… <date>"); the header keeps only the first one.
func wantUserAgent() string {
	goVersion := strings.TrimPrefix(strings.Fields(runtime.Version())[0], "go")
	return fmt.Sprintf("serpapi-golang/%s go/%s (%s; %s)",
		serpapi.VERSION, goVersion, runtime.GOOS, runtime.GOARCH)
}

func assertUserAgent(t *testing.T, transport *recordingTransport) {
	t.Helper()
	if len(transport.requests) != 1 {
		t.Fatalf("sent %d requests, want 1", len(transport.requests))
	}
	if got, want := transport.requests[0].header.Get("User-Agent"), wantUserAgent(); got != want {
		t.Errorf("User-Agent = %q, want %q", got, want)
	}
}

func TestUserAgentSearchLive(t *testing.T) {
	client, transport := liveRecorder(t)

	// a source set by the caller is theirs: it is sent once, as given
	results, err := client.Search(map[string]string{"q": "Coffee", "source": "serpapi-golang-test"})
	if err != nil {
		t.Fatal(err)
	}
	metadata, _ := results["search_metadata"].(map[string]interface{})
	t.Logf("search_metadata.id = %v", metadata["id"])

	assertUserAgent(t, transport)
	if got := transport.requests[0].query["source"]; len(got) != 1 || got[0] != "serpapi-golang-test" {
		t.Errorf("source = %q, want [serpapi-golang-test]", got)
	}
}

func TestUserAgentAccountLive(t *testing.T) {
	client, transport := liveRecorder(t)

	account, err := client.Account()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := account["account_id"]; !ok {
		t.Error("account response has no account_id")
	}

	assertUserAgent(t, transport)
	if got, ok := transport.requests[0].query["source"]; ok {
		t.Errorf("source must not be sent: %q", got)
	}
}

func TestUserAgentUploadImageLive(t *testing.T) {
	client, transport := liveRecorder(t)

	result, err := client.UploadImage(imageFixture)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("image_id = %v", result["image_id"])

	assertUserAgent(t, transport)
	if got, ok := transport.requests[0].form["source"]; ok {
		t.Errorf("source must not be sent: %q", got)
	}
}
