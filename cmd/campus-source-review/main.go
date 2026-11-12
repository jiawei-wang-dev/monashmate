package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/sourceinfo"
)

func main() {
	dir := flag.String("dir", "testdata/monash-preview-en", "directory of Markdown references")
	checkLinks := flag.Bool("check-links", false, "check official URLs over HTTPS")
	maxAge := flag.Int("max-age-days", 90, "days between content reviews")
	active := flag.Bool("active-mysql", false, "report metadata from active MySQL policy versions instead of local files")
	flag.Parse()
	var err error
	if *active {
		if *checkLinks {
			err = fmt.Errorf("active MySQL review is read-only and offline; run link checks on reviewed source files")
		} else {
			err = reviewActive(*maxAge)
		}
	} else {
		err = review(*dir, *checkLinks, *maxAge)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func review(dir string, checkLinks bool, maxAge int) error {
	if maxAge < 1 {
		return fmt.Errorf("max-age-days must be positive")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || sourceinfo.MonashURL(req.URL.String()) == "" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	checked := make(map[string]string)
	now := time.Now().UTC()
	for _, file := range files {
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".md" || file.Name() == "README.md" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			return err
		}
		info := sourceinfo.Read(string(body))
		status := info.ReviewStatus(now, maxAge)
		link := "unchecked"
		if checkLinks && info.URL != "" {
			link = checked[info.URL]
			if link == "" {
				if len(checked) > 0 {
					time.Sleep(time.Second)
				}
				link = check(client, info.URL)
				checked[info.URL] = link
			}
		}
		fmt.Printf("%s\t%s\t%s\t%s\n", file.Name(), status, link, info.URL)
	}
	return nil
}

func check(client *http.Client, address string) string {
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return "invalid_url"
	}
	req.Header.Set("User-Agent", "MonashMate-SourceReview/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "unreachable"
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return "reachable"
	case resp.StatusCode == 403 || resp.StatusCode == 429:
		return "automated_check_blocked"
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		return "missing"
	default:
		return fmt.Sprintf("http_%d", resp.StatusCode)
	}
}
