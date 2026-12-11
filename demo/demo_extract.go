package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	serpapi "github.com/serpapi/serpapi-golang"
)

/***
 * Demonstrate the Extract API (engine: extract).
 *
 * The Extract API returns the main content of any public web page as markdown,
 * along with page information, meta tags, structured data and inline links.
 * The same endpoint exposes three modes:
 *  - scrape (default): extract a single page
 *  - map: list the website's URLs from page links and sitemaps
 *  - crawl: follow links on the same website up to max_pages / max_depth
 *    and extract every visited page (one search credit per extracted page)
 *
 * To extract a page found in the results (e.g. in inline_links), pass its URL
 * to Extract again.
 *
 * go run demo/demo_extract.go
 *
 * The SERPAPI_KEY environment variable must be set to your secret SerpApi API key.
 * doc: https://serpapi.com/extract-api
 */
func main() {
	api_key := os.Getenv("SERPAPI_KEY")
	if len(api_key) == 0 {
		println("you must obtain an api_key from serpapi\n and set the environment variable SERPAPI_KEY\n $ export SERPAPI_KEY='secret api key'")
		return
	}
	// the engine is set by the Extract methods
	setting := serpapi.NewSerpApiClientSetting(api_key)
	// map and crawl fetch several pages, so allow more time than a search
	setting.Timeout = 120 * time.Second
	client := serpapi.NewClient(setting)

	// 1. scrape a single page (default mode)
	fmt.Println("--- scrape: https://example.com/")
	results, err := client.Extract(map[string]string{"url": "https://example.com/"})
	var httpErr *serpapi.HTTPError
	if errors.As(err, &httpErr) {
		// a page that can't be extracted returns the reason in the error body
		fmt.Println("nothing extracted:", httpErr.StatusCode, httpErr.Body)
		return
	}
	if err != nil {
		panic(err)
	}
	fmt.Println(results["page_information"])
	fmt.Println(results["markdown"])

	// 2. get only the page's markdown as a string
	fmt.Println("--- markdown output: https://example.com/")
	markdown, err := client.ExtractMd(map[string]string{"url": "https://example.com/"})
	if err != nil {
		panic(err)
	}
	fmt.Println(*markdown)

	// 3. map: list the URLs of a website
	fmt.Println("--- map: https://books.toscrape.com/")
	results, err = client.Extract(map[string]string{"url": "https://books.toscrape.com/", "mode": "map"})
	if err != nil {
		panic(err)
	}
	urls, _ := results["urls"].([]interface{})
	fmt.Printf("discovered %d urls\n", len(urls))
	for i, entry := range urls {
		if i == 5 {
			break
		}
		entry, _ := entry.(map[string]interface{})
		fmt.Println(" -", entry["url"])
	}

	// 4. crawl: extract every visited page up to max_pages / max_depth
	fmt.Println("--- crawl: https://books.toscrape.com/")
	results, err = client.Extract(map[string]string{
		"url":       "https://books.toscrape.com/",
		"mode":      "crawl",
		"max_pages": "3",
		"max_depth": "1",
	})
	if err != nil {
		panic(err)
	}
	pages, _ := results["pages"].([]interface{})
	crawled := map[string]bool{}
	for _, page := range pages {
		page, _ := page.(map[string]interface{})
		information, _ := page["page_information"].(map[string]interface{})
		fmt.Printf(" - %v - %v\n", information["title"], page["url"])
		if url, ok := page["url"].(string); ok {
			crawled[url] = true
		}
	}

	// 5. follow a link: extract the first link of the starting page that the
	// crawl did not extract. Each page lists its links in inline_links.
	fmt.Println("--- follow: the first link of https://books.toscrape.com/ not crawled yet")
	link := ""
	if len(pages) > 0 {
		start, _ := pages[0].(map[string]interface{})
		links, _ := start["inline_links"].([]interface{})
		for _, entry := range links {
			entry, _ := entry.(map[string]interface{})
			if url, _ := entry["link"].(string); url != "" && !crawled[url] {
				link = url
				break
			}
		}
	}
	if link == "" {
		fmt.Println("no link found to follow")
	} else {
		linkedPage, err := client.Extract(map[string]string{"url": link})
		if err != nil {
			panic(err)
		}
		fmt.Println(link, linkedPage["page_information"])
	}
	fmt.Println("done")
}
