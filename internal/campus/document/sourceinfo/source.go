package sourceinfo

import (
	"net/url"
	"strings"
	"time"
)

type Info struct {
	URL         string
	ReviewedAt  string
	CampusScope string
	Authority   string
}

func MonashURL(value string) string {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "monash.edu" || strings.HasSuffix(host, ".monash.edu") {
		return u.String()
	}
	return ""
}

func Read(content string) Info {
	var info Info
	for _, line := range strings.Split(content, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(key) {
		case "source", "sources":
			if info.URL == "" {
				info.URL = MonashURL(value)
			}
		case "reviewed at":
			if _, err := time.Parse(time.DateOnly, value); err == nil {
				info.ReviewedAt = value
			}
		case "campus scope":
			info.CampusScope = value
		case "authority":
			info.Authority = value
		}
	}
	return info
}

// ReviewStatus is an editorial signal. It never changes Fact Plane validity.
func (i Info) ReviewStatus(asOf time.Time, maxAgeDays int) string {
	if MonashURL(i.URL) == "" {
		return "missing_source"
	}
	date, err := time.Parse(time.DateOnly, i.ReviewedAt)
	today := asOf.UTC().Truncate(24 * time.Hour)
	if err != nil || date.After(today) {
		return "needs_review"
	}
	if date.Before(today.AddDate(0, 0, -maxAgeDays)) {
		return "review_overdue"
	}
	return "current"
}
