// Package seed discovers which ATS a company slug lives on and registers it.
package seed

import (
	"bufio"
	"context"
	"io"
	"strings"
	"unicode"

	"github.com/Jingwen-lr/global-talent-jobs/internal/connectors"
	"github.com/Jingwen-lr/global-talent-jobs/internal/httpx"
	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

type Prober struct {
	Conns map[model.ATS]connectors.Connector
	Order []model.ATS
}

// Probe returns the first ATS in Order that has a board for slug. A 404 means
// "not on this ATS"; any other error is returned so callers can retry later.
func (p Prober) Probe(ctx context.Context, slug string) (model.ATS, bool, error) {
	for _, ats := range p.Order {
		_, err := p.Conns[ats].Fetch(ctx, model.Board{ATS: ats, Token: slug})
		switch {
		case err == nil:
			return ats, true, nil
		case httpx.IsNotFound(err):
			continue
		default:
			return "", false, err
		}
	}
	return "", false, nil
}

// ReadSlugs reads one slug per line, skipping blanks, '#' comments and duplicates.
func ReadSlugs(r io.Reader) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, sc.Err()
}

// DisplayName prettifies a slug ("scale-ai" -> "Scale Ai") until plan 2
// replaces it with the legal name from government records.
func DisplayName(slug string) string {
	words := strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		rs := []rune(w)
		rs[0] = unicode.ToUpper(rs[0])
		words[i] = string(rs)
	}
	return strings.Join(words, " ")
}
