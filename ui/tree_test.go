package ui

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/transport"
)

const sampleJSON = `{
  "offers": [
    {"id": 1, "room type": "double", "price": 99.5, "tags": [], "extra": {}},
    {"id": 2, "room type": "single", "price": null, "available": true}
  ],
  "größe": "XL",
  "note": "line one\nline two"
}`

func TestResponseTree(test *testing.T) {
	test.Run("RSP-001/a JSON response gets a response tree", func(test *testing.T) {
		response := &transport.Response{
			StatusCode: 200,
			Headers:    http.Header{"Content-Type": {"application/json"}},
			Body:       []byte(sampleJSON),
			Decoded:    true,
		}
		if view := buildView(response, nil, failingDecoder); view.Tree == nil {
			test.Error("buildView() created no tree for a JSON body")
		}
	})

	test.Run("RSP-001/invalid JSON gets no response tree", func(test *testing.T) {
		if _, ok := newResponseTree([]byte(`{"a":`)); ok {
			test.Error("newResponseTree() accepted invalid JSON")
		}
	})

	test.Run("RSP-011/nodes are created only when their parent is expanded", func(test *testing.T) {
		tree := mustTree(test, sampleJSON)
		if len(tree.nodes) != 4 {
			test.Fatalf("tree holds %d nodes after opening, want the root and its 3 children", len(tree.nodes))
		}
		offers := findChild(test, tree, topLevel, "offers")
		tree.Children(offers.ID, 0, 10)
		if len(tree.nodes) != 6 {
			test.Errorf("tree holds %d nodes after expanding offers, want 6", len(tree.nodes))
		}
	})

	test.Run("the top level lists the members of the root in their order", func(test *testing.T) {
		tree := mustTree(test, sampleJSON)
		var labels []string
		for _, node := range tree.Children(topLevel, 0, 10) {
			labels = append(labels, node.Label)
		}
		if want := []string{"offers", "größe", "note"}; !reflect.DeepEqual(labels, want) {
			test.Errorf("top-level labels = %v, want %v", labels, want)
		}
		if count := tree.ChildCount(topLevel); count != 3 {
			test.Errorf("ChildCount(top level) = %d, want 3", count)
		}
	})

	test.Run("nodes describe their kind and value", func(test *testing.T) {
		tree := mustTree(test, sampleJSON)
		offers := findChild(test, tree, topLevel, "offers")
		first := findChild(test, tree, offers.ID, "0")
		got := map[string]bridge.TreeNode{}
		for _, node := range tree.Children(first.ID, 0, 10) {
			node.ID = 0
			got[node.Label] = node
		}
		want := map[string]bridge.TreeNode{
			"id":        {Label: "id", Value: "1", Kind: bridge.KindNumber},
			"room type": {Label: "room type", Value: `"double"`, Kind: bridge.KindString},
			"price":     {Label: "price", Value: "99.5", Kind: bridge.KindNumber},
			"tags":      {Label: "tags", Kind: bridge.KindArray, Empty: true},
			"extra":     {Label: "extra", Kind: bridge.KindObject, Empty: true},
		}
		if !reflect.DeepEqual(got, want) {
			test.Errorf("children = %+v, want %+v", got, want)
		}
		second := findChild(test, tree, offers.ID, "1")
		for _, node := range tree.Children(second.ID, 0, 10) {
			if node.Label == "price" && (node.Kind != bridge.KindNull || node.Value != "null") {
				test.Errorf("price = %+v, want null", node)
			}
			if node.Label == "available" && (node.Kind != bridge.KindBoolean || node.Value != "true") {
				test.Errorf("available = %+v, want true", node)
			}
		}
	})

	test.Run("string values are decoded and shown on one line", func(test *testing.T) {
		tree := mustTree(test, sampleJSON)
		if note := findChild(test, tree, topLevel, "note"); note.Value != `"line one line two"` {
			test.Errorf("note = %q", note.Value)
		}
	})

	test.Run("long string values are truncated", func(test *testing.T) {
		long := strings.Repeat(`ab\"`, 400)
		tree := mustTree(test, `{"long":"`+long+`"}`)
		value := findChild(test, tree, topLevel, "long").Value
		if !strings.HasSuffix(value, "…") || len(value) > previewLength+10 || strings.Contains(value, `\`) {
			test.Errorf("preview = %q", value)
		}
	})

	test.Run("a scalar root is shown as single top-level node", func(test *testing.T) {
		tree := mustTree(test, ` 42 `)
		nodes := tree.Children(topLevel, 0, 10)
		if len(nodes) != 1 || nodes[0].Label != "$" || nodes[0].Value != "42" {
			test.Errorf("top level = %+v", nodes)
		}
		if path := tree.Path(nodes[0].ID); path != "$" {
			test.Errorf("path = %q, want $", path)
		}
	})

	test.Run("children are returned in batches", func(test *testing.T) {
		var elements []string
		for idx := range 25 {
			elements = append(elements, fmt.Sprint(idx))
		}
		tree := mustTree(test, "["+strings.Join(elements, ",")+"]")
		batch := tree.Children(topLevel, 20, 10)
		if len(batch) != 5 || batch[0].Label != "20" || batch[4].Value != "24" {
			test.Errorf("batch = %+v", batch)
		}
		if beyond := tree.Children(topLevel, 30, 10); len(beyond) != 0 {
			test.Errorf("batch beyond the end = %+v", beyond)
		}
	})

	test.Run("RSP-012/the path of a node follows Appendix D.2", func(test *testing.T) {
		tree := mustTree(test, sampleJSON)
		offers := findChild(test, tree, topLevel, "offers")
		first := findChild(test, tree, offers.ID, "0")
		cases := map[string]int64{
			"$.offers":                 findChild(test, tree, topLevel, "offers").ID,
			"$['größe']":               findChild(test, tree, topLevel, "größe").ID,
			"$.offers[0]":              first.ID,
			"$.offers[0]['room type']": findChild(test, tree, first.ID, "room type").ID,
			"$.offers[0].price":        findChild(test, tree, first.ID, "price").ID,
		}
		for want, id := range cases {
			if got := tree.Path(id); got != want {
				test.Errorf("Path(%d) = %q, want %q", id, got, want)
			}
		}
	})

	test.Run("escaped member names are decoded", func(test *testing.T) {
		tree := mustTree(test, `{"a\"bä": 1}`)
		node := tree.Children(topLevel, 0, 1)[0]
		if node.Label != `a"bä` || tree.Path(node.ID) != `$['a"bä']` {
			test.Errorf("label = %q, path = %q", node.Label, tree.Path(node.ID))
		}
	})
}

func TestLargeResponseTree(test *testing.T) {
	if testing.Short() {
		test.Skip("skipped in short mode")
	}
	const uiThreadLimit = 50 * time.Millisecond
	element := `{"id":123456,"name":"element name","tags":["alpha","beta"],"price":12.5},`
	count := (50 << 20) / len(element)
	body := []byte("[" + strings.Repeat(element, count-1) + strings.TrimSuffix(element, ",") + "]")

	started := time.Now()
	tree := mustTree(test, string(body))
	prepared := time.Since(started)

	started = time.Now()
	batch := tree.Children(topLevel, 0, 1000)
	firstBatch := time.Since(started)

	started = time.Now()
	middle := tree.Children(topLevel, int64(count/2), 1)[0]
	tree.Children(middle.ID, 0, 1000)
	expanded := time.Since(started)

	test.Logf("%d MiB: prepared off the UI thread in %v, first batch in %v, expanding a node in %v",
		len(body)>>20, prepared, firstBatch, expanded)
	if len(batch) != 1000 || tree.ChildCount(topLevel) != int64(count) {
		test.Fatalf("got %d of %d top-level nodes", len(batch), tree.ChildCount(topLevel))
	}
	if firstBatch > uiThreadLimit || expanded > uiThreadLimit {
		test.Errorf("UI thread work took %v and %v, want at most %v", firstBatch, expanded, uiThreadLimit)
	}
}

func mustTree(test *testing.T, text string) *responseTree {
	test.Helper()
	tree, ok := newResponseTree([]byte(text))
	if !ok {
		test.Fatalf("newResponseTree(%q) rejected the input", text)
	}
	return tree
}

func findChild(test *testing.T, tree *responseTree, parent int64, label string) bridge.TreeNode {
	test.Helper()
	for _, node := range tree.Children(parent, 0, tree.ChildCount(parent)) {
		if node.Label == label {
			return node
		}
	}
	test.Fatalf("node %d has no child %q", parent, label)
	return bridge.TreeNode{}
}
