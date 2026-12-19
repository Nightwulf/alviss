package template

import (
	"strings"

	"nightwulf.org/alviss/model"
)

// Lookup resolves names in display form to identifiers, or reports false.
type Lookup func(namespace string, names []string) ([]model.ULID, bool)

// NameOf returns the current name of the element id, or false.
type NameOf func(id model.ULID) (string, bool)

// rewrite replaces the targets of every expression by the texts of replace,
// unless it returns nil, and keeps everything else unchanged.
func (parsed *Template) rewrite(replace func(expression *Expression) []string) string {
	var output strings.Builder
	position := 0
	for _, expression := range parsed.Expressions() {
		targets := replace(expression)
		if targets == nil {
			continue
		}
		for idx, target := range expression.Targets {
			output.WriteString(parsed.Source[position:target.Start])
			output.WriteString(targets[idx])
			position = target.End
		}
	}
	output.WriteString(parsed.Source[position:])
	return output.String()
}

func (parsed *Template) rewriteTargets(replace func(target Target) (string, bool)) string {
	var output strings.Builder
	position := 0
	for _, expression := range parsed.Expressions() {
		for _, target := range expression.Targets {
			if text, ok := replace(target); ok {
				output.WriteString(parsed.Source[position:target.Start])
				output.WriteString(text)
				position = target.End
			}
		}
	}
	output.WriteString(parsed.Source[position:])
	return output.String()
}

// ToDisplay returns text in display form. Targets of missing elements keep
// their stored name.
func ToDisplay(text string, nameOf NameOf) string {
	parsed, _ := Scan(text)
	return parsed.rewriteTargets(func(target Target) (string, bool) {
		if target.ID == "" {
			return "", false
		}
		if current, ok := nameOf(target.ID); ok {
			return FormatName(current), true
		}
		return FormatName(target.Name), true
	})
}

// ToStorage returns text in storage form. Unresolvable and invalid
// expressions stay unchanged.
func ToStorage(text string, lookup Lookup) string {
	parsed, _ := Scan(text)
	return parsed.rewrite(func(expression *Expression) []string {
		names := make([]string, len(expression.Targets))
		for idx, target := range expression.Targets {
			if target.ID != "" {
				return nil
			}
			names[idx] = target.Name
		}
		ids, ok := lookup(expression.Namespace, names)
		if !ok || len(ids) != len(names) {
			return nil
		}
		targets := make([]string, len(names))
		for idx, name := range names {
			targets[idx] = FormatName(name) + "@" + string(ids[idx])
		}
		return targets
	})
}

// Rename updates the stored names in text to the current names of the
// referenced elements (TPL-012).
func Rename(text string, nameOf NameOf) string {
	parsed, _ := Scan(text)
	return parsed.rewriteTargets(func(target Target) (string, bool) {
		if target.ID == "" {
			return "", false
		}
		current, ok := nameOf(target.ID)
		if !ok || current == target.Name {
			return "", false
		}
		return FormatName(current) + "@" + string(target.ID), true
	})
}
