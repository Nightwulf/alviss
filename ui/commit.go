package ui

import (
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/template"
)

// commitValid makes the working state of every modified element its saved
// state, unless the element holds a template that is not valid in storage
// form (TPL-013). It returns the names of the elements left out.
func commitValid(workspace *model.Workspace) []string {
	var skipped []string
	commit := func(name string, modified bool, texts []string, commit func()) {
		if !modified {
			return
		}
		if !validTemplates(texts) {
			skipped = append(skipped, name)
			return
		}
		commit()
	}
	for _, api := range workspace.APIs {
		values := api.Values.Working()
		commit(api.Name, api.Values.Modified(), append(headerTexts(values.Headers), authTexts(values.Auth)...), api.Values.Commit)
		for _, environment := range api.AllEnvironments() {
			name := i18n.Tr(textEnvironmentOfAPI, resolve.EnvironmentLabel(api, environment), api.Name)
			values := environment.Values.Working()
			commit(name, environment.Values.Modified(), append([]string{values.BaseURL}, headerTexts(values.Headers)...), environment.Values.Commit)
		}
		walkItems(api.Items, func(item model.Item) {
			switch typed := item.(type) {
			case *model.Group:
				values := typed.Values.Working()
				commit(typed.Name, typed.Modified(), append(headerTexts(values.Headers), authTexts(values.Auth)...), typed.Values.Commit)
			case *model.Request:
				commit(typed.Name, typed.Modified(), requestTexts(typed.Values.Working()), typed.Values.Commit)
			}
		})
	}
	return skipped
}

func validTemplates(texts []string) bool {
	for _, text := range texts {
		if _, err := template.Parse(text, template.Storage); err != nil {
			return false
		}
	}
	return true
}

// requestTexts returns all templates of a request (SPECS Appendix A.7).
func requestTexts(values model.RequestValues) []string {
	texts := append([]string{values.URL}, headerTexts(values.Query)...)
	texts = append(texts, headerTexts(values.Headers)...)
	texts = append(texts, authTexts(values.Auth)...)
	texts = append(texts, values.Body.Lines...)
	texts = append(texts, headerTexts(values.Body.Fields)...)
	for _, part := range values.Body.Parts {
		texts = append(texts, part.Value)
	}
	return texts
}

func headerTexts(headers []model.Header) []string {
	texts := make([]string, 0, len(headers))
	for _, header := range headers {
		texts = append(texts, header.Value)
	}
	return texts
}

// authTexts returns the templates of an authentication (SPECS Appendix A.8).
func authTexts(auth *model.Auth) []string {
	if auth == nil {
		return nil
	}
	texts := []string{auth.Username, auth.Password, auth.Token, auth.Name, auth.Value, auth.TokenURL, auth.ClientID, auth.ClientSecret, auth.Scope}
	return append(texts, headerTexts(auth.ExtraParams)...)
}

func walkItems(items []model.Item, visit func(model.Item)) {
	for _, item := range items {
		visit(item)
		if group, ok := item.(*model.Group); ok {
			walkItems(group.Items, visit)
		}
	}
}
