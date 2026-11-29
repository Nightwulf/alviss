// Package importer converts the collections of other tools into elements of
// a workspace: Insomnia v4 JSON, Bruno OpenCollection YAML and OpenAPI 3.0
// and 3.1 (XCH-008 to XCH-020).
package importer

import "nightwulf.org/alviss/model"

// Problem names an element of the imported file that could not be converted
// and why (XCH-008).
type Problem struct {
	Element string
	Reason  string
}

// Result is the outcome of an import: the name proposed for a new workspace,
// the APIs to add to the workspace, with new identifiers and saved values,
// the values of variables that became secrets and the elements that could
// not be converted.
type Result struct {
	// Name is the name of the Insomnia workspace or the title of the OpenAPI
	// document (XCH-026), empty for other formats.
	Name         string
	APIs         []*model.API
	SecretValues []SecretValue
	Problems     []Problem
}
