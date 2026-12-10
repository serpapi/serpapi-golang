package serpapi

import (
	"context"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

func TestFormatUserAgent(t *testing.T) {
	for _, test := range []struct {
		goVersion, goos, goarch string
		want                    string
	}{
		{"go1.24.1", "linux", "amd64", "serpapi-golang/1.6.0 go/1.24.1 (linux; amd64)"},
		{"go1.17", "darwin", "arm64", "serpapi-golang/1.6.0 go/1.17 (darwin; arm64)"},
		{"go1.22.3", "windows", "386", "serpapi-golang/1.6.0 go/1.22.3 (windows; 386)"},
		{"go1.21.0 X:loopvar", "linux", "arm64", "serpapi-golang/1.6.0 go/1.21.0 (linux; arm64)"},
		{"devel go1.25-1a2b3c4 Mon Jun 2 10:00:00 2025 +0000", "linux", "riscv64", "serpapi-golang/1.6.0 go/devel (linux; riscv64)"},
		{"", "js", "wasm", "serpapi-golang/1.6.0 go/ (js; wasm)"},
	} {
		if got := formatUserAgent("1.6.0", test.goVersion, test.goos, test.goarch); got != test.want {
			t.Errorf("formatUserAgent(%q, %q, %q) = %q, want %q", test.goVersion, test.goos, test.goarch, got, test.want)
		}
	}
}

func TestUserAgent(t *testing.T) {
	// runtime.Version() can carry extra words ("go1.21.0 X:loopvar",
	// "devel go1.25-… <date>"); the header keeps only the first one.
	goVersion := strings.TrimPrefix(strings.Fields(runtime.Version())[0], "go")
	want := "serpapi-golang/" + VERSION + " go/" + goVersion + " (" + runtime.GOOS + "; " + runtime.GOARCH + ")"
	if got := UserAgent(); got != want {
		t.Errorf("UserAgent() = %q, want %q", got, want)
	}
}

func TestEveryRequestSendsUserAgentWithoutSource(t *testing.T) {
	for name, call := range map[string]func(*SerpApiClient) error{
		"Search": func(client *SerpApiClient) error {
			_, err := client.Search(map[string]string{"q": "coffee"})
			return err
		},
		"Html": func(client *SerpApiClient) error {
			_, err := client.Html(map[string]string{"q": "coffee"})
			return err
		},
		"Md": func(client *SerpApiClient) error {
			_, err := client.Md(map[string]string{"q": "coffee"})
			return err
		},
		"Extract": func(client *SerpApiClient) error {
			_, err := client.Extract(map[string]string{"url": "https://example.com/"})
			return err
		},
		"ExtractHtml": func(client *SerpApiClient) error {
			_, err := client.ExtractHtml(map[string]string{"url": "https://example.com/"})
			return err
		},
		"ExtractMd": func(client *SerpApiClient) error {
			_, err := client.ExtractMd(map[string]string{"url": "https://example.com/"})
			return err
		},
		"Location": func(client *SerpApiClient) error {
			_, err := client.Location("Austin", 1)
			return err
		},
		"Account": func(client *SerpApiClient) error {
			_, err := client.Account()
			return err
		},
		"SearchArchive": func(client *SerpApiClient) error {
			_, err := client.SearchArchive("search-id")
			return err
		},
		"SearchArchiveMd": func(client *SerpApiClient) error {
			_, err := client.SearchArchiveMdContext(context.Background(), "search-id")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			client := NewClient(NewSerpApiClientSetting("secret"))
			transport := &captureTransport{body: "[]"}
			if name != "Location" {
				transport.body = "{}"
			}
			client.HttpSearch = &http.Client{Transport: transport}

			if err := call(&client); err != nil {
				t.Fatal(err)
			}
			if got := transport.request.Header.Get("User-Agent"); got != UserAgent() {
				t.Errorf("User-Agent = %q, want %q", got, UserAgent())
			}
			if got, ok := transport.request.URL.Query()["source"]; ok {
				t.Errorf("source must not be sent: %q", got)
			}
		})
	}
}

func TestCallerSourceIsSentOnce(t *testing.T) {
	for name, test := range map[string]struct {
		setting   map[string]string
		parameter map[string]string
		want      string
	}{
		"call parameter":              {nil, map[string]string{"source": "my-app"}, "my-app"},
		"setting parameter":           {map[string]string{"source": "my-app"}, nil, "my-app"},
		"call parameter over setting": {map[string]string{"source": "my-app"}, map[string]string{"source": "my-tool"}, "my-tool"},
	} {
		t.Run(name, func(t *testing.T) {
			setting := NewSerpApiClientSetting("secret")
			setting.Parameter = test.setting
			client := NewClient(setting)
			transport := &captureTransport{}
			client.HttpSearch = &http.Client{Transport: transport}

			if _, err := client.Search(test.parameter); err != nil {
				t.Fatal(err)
			}
			if got := transport.request.URL.Query()["source"]; len(got) != 1 || got[0] != test.want {
				t.Errorf("source = %q, want [%s]", got, test.want)
			}
			if got := transport.request.Header.Get("User-Agent"); got != UserAgent() {
				t.Errorf("User-Agent = %q, want %q", got, UserAgent())
			}
		})
	}
}
