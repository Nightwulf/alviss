package ui

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

func TestTemplateAssistanceEdges(t *testing.T) {
	t.Run("TPL-014/a syntax error at a multi-byte character spans the whole character", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		var spans []span
		json.Unmarshal([]byte(presenter.TemplateSpans("{{ä}}")), &spans)
		if len(spans) != 1 || spans[0].Kind != spanError || spans[0].Start != 0 || spans[0].Length != 3 {
			t.Errorf("spans = %+v", spans)
		}
	})

	t.Run("TPL-015/pointing at a syntax error explains it", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		if hover := presenter.TemplateHover("{{ä}}", 1); !strings.HasPrefix(hover, "Syntax error: ") {
			t.Errorf("hover = %q", hover)
		}
	})

	t.Run("TPL-015/pointing at an undefined reference explains why it cannot be resolved", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		if hover := presenter.TemplateHover("{{env.nope}}", 3); !strings.Contains(hover, "nope") {
			t.Errorf("hover = %q", hover)
		}
	})

	t.Run("TPL-015/TPL-016/without a selected API nothing is resolved or offered", func(t *testing.T) {
		withoutWorkspace, _ := newTestPresenter(t)
		withoutSelection, _, _ := newOpenPresenter(t)
		for _, presenter := range []*Presenter{withoutWorkspace, withoutSelection} {
			if hover := presenter.TemplateHover("{{env.x}}", 3); hover != "" {
				t.Errorf("hover = %q", hover)
			}
			var result completions
			json.Unmarshal([]byte(presenter.TemplateCompletions("{{", 2)), &result)
			if len(result.Items) != 0 {
				t.Errorf("completions = %+v", result)
			}
		}
	})

	t.Run("TPL-016/invalid names offer no completions", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		for _, text := range []string{"{{env.a b", "{{ä"} {
			var result completions
			json.Unmarshal([]byte(presenter.TemplateCompletions(text, len([]rune(text)))), &result)
			if len(result.Items) != 0 {
				t.Errorf("completions for %q = %+v", text, result)
			}
		}
	})
}

func TestTemplateTexts(t *testing.T) {
	t.Run("TPL-001/all templates of a request are collected", func(t *testing.T) {
		values := model.RequestValues{
			URL:     "url",
			Query:   []model.Header{{Name: "q", Value: "query"}},
			Headers: []model.Header{{Name: "h", Value: "header"}},
			Auth: &model.Auth{Username: "user", Password: "password", Token: "token", Name: "name", Value: "value",
				TokenURL: "token url", ClientID: "id", ClientSecret: "secret", Scope: "scope",
				ExtraParams: []model.Header{{Name: "e", Value: "extra"}}},
			Body: model.Body{Lines: []string{"line"}, Fields: []model.Header{{Name: "f", Value: "field"}},
				Parts: []model.Part{{Name: "p", Value: "part"}}},
		}
		want := []string{"url", "query", "header", "user", "password", "token", "name", "value", "token url", "id",
			"secret", "scope", "extra", "line", "field", "part"}
		if got := requestTexts(values); !reflect.DeepEqual(got, want) {
			t.Errorf("requestTexts() = %v", got)
		}
	})
}
