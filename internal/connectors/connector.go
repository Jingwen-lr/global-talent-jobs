// Package connectors fetches job boards from public ATS APIs.
package connectors

import (
	"context"
	"html"
	"regexp"
	"strings"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

// Connector fetches one board. It must set Result.Complete=false whenever the
// ATS may have truncated the list.
type Connector interface {
	Fetch(ctx context.Context, b model.Board) (model.Result, error)
}

// Getter is the HTTP dependency (satisfied by *httpx.Client).
type Getter interface {
	GetJSON(ctx context.Context, url string, v any) error
}

// NewRegistry returns one connector per supported ATS.
func NewRegistry(h Getter) map[model.ATS]Connector {
	return map[model.ATS]Connector{
		model.Greenhouse: &Greenhouse{HTTP: h},
		model.Lever:      &Lever{HTTP: h},
		model.Ashby:      &Ashby{HTTP: h},
	}
}

var (
	blockTagRE = regexp.MustCompile(`(?i)</?(p|div|br|li|ul|ol|h[1-6]|tr|section)\b[^>]*>`)
	tagRE      = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRE    = regexp.MustCompile(`[ \t\r\f\v\x{00a0}]+`)
)

// HTMLToText converts (possibly entity-escaped) HTML to plain text with one
// line per block element.
func HTMLToText(s string) string {
	s = html.UnescapeString(s) // Greenhouse escapes the HTML once
	s = blockTagRE.ReplaceAllString(s, "\n")
	s = tagRE.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(spaceRE.ReplaceAllString(line, " "))
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
