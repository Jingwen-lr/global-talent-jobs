package seed

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Jingwen-lr/global-talent-jobs/internal/connectors"
	"github.com/Jingwen-lr/global-talent-jobs/internal/httpx"
	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

type fake struct {
	ok  map[string]bool
	err error
}

func (f fake) Fetch(_ context.Context, b model.Board) (model.Result, error) {
	if f.err != nil {
		return model.Result{}, f.err
	}
	if f.ok[b.Token] {
		return model.Result{Complete: true}, nil
	}
	return model.Result{}, &httpx.StatusError{Code: 404}
}

func TestProbeFirstHitInOrder(t *testing.T) {
	p := Prober{
		Conns: map[model.ATS]connectors.Connector{
			model.Greenhouse: fake{ok: map[string]bool{"stripe": true}},
			model.Ashby:      fake{ok: map[string]bool{"openai": true, "stripe": true}},
			model.Lever:      fake{ok: map[string]bool{"palantir": true}},
		},
		Order: []model.ATS{model.Greenhouse, model.Ashby, model.Lever},
	}
	cases := map[string]model.ATS{"stripe": model.Greenhouse, "openai": model.Ashby, "palantir": model.Lever}
	for slug, want := range cases {
		got, ok, err := p.Probe(context.Background(), slug)
		if err != nil || !ok || got != want {
			t.Errorf("Probe(%s) = %s,%v,%v want %s", slug, got, ok, err, want)
		}
	}
	if _, ok, err := p.Probe(context.Background(), "nobody"); ok || err != nil {
		t.Errorf("unknown slug: ok=%v err=%v", ok, err)
	}
}

func TestProbeSurfacesNon404Errors(t *testing.T) {
	p := Prober{Conns: map[model.ATS]connectors.Connector{model.Greenhouse: fake{err: errors.New("timeout")}},
		Order: []model.ATS{model.Greenhouse}}
	if _, _, err := p.Probe(context.Background(), "x"); err == nil {
		t.Fatal("non-404 errors must not be treated as 'not on this ATS'")
	}
}

func TestReadSlugsAndDisplayName(t *testing.T) {
	slugs, err := ReadSlugs(strings.NewReader("# comment\nanthropic\n\n  scale-ai  \nanthropic\n"))
	if err != nil || strings.Join(slugs, ",") != "anthropic,scale-ai" {
		t.Fatalf("slugs = %v err=%v", slugs, err)
	}
	if DisplayName("scale-ai") != "Scale Ai" {
		t.Fatalf("display = %q", DisplayName("scale-ai"))
	}
}
