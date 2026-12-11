package serpapi

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/serpapi/serpapi-golang"
)

// Extract API
// doc: https://serpapi.com/extract-api

func extractClient() serpapi.SerpApiClient {
	setting := serpapi.NewSerpApiClientSetting(getApiKey())
	// map and crawl modes fetch several pages
	setting.Timeout = 120 * time.Second
	return serpapi.NewClient(setting)
}

// logSearchID logs the search_metadata.id of result, the live evidence of the call.
func logSearchID(t *testing.T, result map[string]interface{}) {
	metadata, _ := result["search_metadata"].(map[string]interface{})
	t.Logf("search_metadata.id = %v, credits_consumed = %v", metadata["id"], metadata["credits_consumed"])
}

func TestExtract(t *testing.T) {
	if shoulSkip() {
		t.Skip("SERPAPI_KEY required")
	}
	client := extractClient()

	// the client engine is replaced by extract
	client.Setting.Engine = "bing"
	result, err := client.Extract(map[string]string{"url": "https://example.com/"})
	if err != nil {
		t.Fatalf("Extract returned an error: %v", err)
	}
	logSearchID(t, result)
	if result["page_information"] == nil {
		t.Errorf("page_information is missing: %v", keys(result))
	}
	markdown, _ := result["markdown"].(string)
	if !strings.Contains(markdown, "Example Domain") {
		t.Errorf("markdown = %q, want Example Domain", markdown)
	}
}

func TestExtractMd(t *testing.T) {
	if shoulSkip() {
		t.Skip("SERPAPI_KEY required")
	}
	client := extractClient()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	markdown, err := client.ExtractMdContext(ctx, map[string]string{"url": "https://example.com/"})
	if err != nil {
		t.Fatalf("ExtractMdContext returned an error: %v", err)
	}
	if !strings.Contains(*markdown, "Example Domain") {
		t.Errorf("markdown = %q, want Example Domain", *markdown)
	}
}

func TestExtractHtml(t *testing.T) {
	if shoulSkip() {
		t.Skip("SERPAPI_KEY required")
	}
	client := extractClient()

	html, err := client.ExtractHtml(map[string]string{"url": "https://example.com/"})
	if err != nil {
		t.Fatalf("ExtractHtml returned an error: %v", err)
	}
	if !strings.Contains(strings.ToLower(*html), "<html") || !strings.Contains(*html, "Example Domain") {
		t.Errorf("html = %.200q, want the page HTML", *html)
	}
}

func TestExtractMap(t *testing.T) {
	if shoulSkip() {
		t.Skip("SERPAPI_KEY required")
	}
	client := extractClient()

	result, err := client.Extract(map[string]string{"url": "https://books.toscrape.com/", "mode": "map"})
	if err != nil {
		t.Fatalf("Extract returned an error: %v", err)
	}
	logSearchID(t, result)
	urls, _ := result["urls"].([]interface{})
	if len(urls) == 0 {
		t.Errorf("urls is missing or empty: %v", keys(result))
	}
}

func TestExtractCrawl(t *testing.T) {
	if shoulSkip() {
		t.Skip("SERPAPI_KEY required")
	}
	client := extractClient()

	// crawl mode consumes one credit per extracted page: at most 2 here
	result, err := client.Extract(map[string]string{
		"url":       "https://books.toscrape.com/",
		"mode":      "crawl",
		"max_pages": "2",
		"max_depth": "1",
	})
	if err != nil {
		t.Fatalf("Extract returned an error: %v", err)
	}
	logSearchID(t, result)
	pages, _ := result["pages"].([]interface{})
	if len(pages) == 0 || len(pages) > 2 {
		t.Errorf("got %d pages, want 1 to 2: %v", len(pages), keys(result))
	}
}

func TestExtractNonHTMLPage(t *testing.T) {
	if shoulSkip() {
		t.Skip("SERPAPI_KEY required")
	}
	client := extractClient()

	// a page that can't be extracted is not charged
	_, err := client.Extract(map[string]string{
		"url": "https://raw.githubusercontent.com/serpapi/serpapi-golang/master/test/testdata/serpapi-logo.png",
	})
	var httpErr *serpapi.HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("expected *serpapi.HTTPError, got %v", err)
	}
	t.Logf("status = %s", httpErr.Status)
	if !strings.Contains(httpErr.Body, `"error"`) || !strings.Contains(httpErr.Body, "HTML") {
		t.Errorf("Body = %q, want the API error message", httpErr.Body)
	}
	if strings.Contains(httpErr.URL, getApiKey()) || strings.Contains(err.Error(), getApiKey()) {
		t.Error("error leaks the API key")
	}
}

func TestExtractRequiresURL(t *testing.T) {
	client := serpapi.NewClient(serpapi.NewSerpApiClientSetting(""))

	_, err := client.Extract(map[string]string{"mode": "map"})
	if err == nil || err.Error() != "url parameter is required by the extract API" {
		t.Errorf("error = %v", err)
	}
}

// keys lists the keys of result for failure messages.
func keys(result map[string]interface{}) []string {
	names := make([]string, 0, len(result))
	for name := range result {
		names = append(names, name)
	}
	return names
}
