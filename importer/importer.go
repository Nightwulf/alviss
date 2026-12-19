// Package importer converts collections of other tools into workspace
// elements (XCH-008 to XCH-020).
package importer

import "nightwulf.org/alviss/model"

// Problem names an element that could not be converted and why (XCH-008).
type Problem struct {
	Element string
	Reason  string
}

// Result is the outcome of an import.
type Result struct {
	// Name is the proposed workspace name, if the format has one (XCH-026).
	Name         string
	APIs         []*model.API
	SecretValues []SecretValue
	Problems     []Problem
}
