package ui

import (
	"encoding/json"
	"strconv"
	"strings"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/jsonpath"
)

const (
	// topLevel is the parent identifier of the top-level rows of the tree.
	topLevel = -1
	// previewLength limits the number of bytes of a string value that are
	// decoded for display.
	previewLength = 512
)

// responseTree provides the nodes of a JSON body to the response tree. Nodes
// are created when their parent is expanded for the first time. After it has
// been handed to the bridge, a responseTree is used on the UI thread only.
type responseTree struct {
	data  []byte
	nodes []treeNode
}

type treeNode struct {
	// start and end delimit the value in data.
	start    int
	end      int
	parent   int
	name     string
	index    int
	isIndex  bool
	scanned  bool
	children []int
}

// newResponseTree returns the tree of data, or false if data is not valid
// JSON. It already creates the children of the root, so that the tree opens
// without work on the UI thread.
func newResponseTree(data []byte) (*responseTree, bool) {
	if !json.Valid(data) {
		return nil, false
	}
	start := skipSpace(data, 0)
	tree := &responseTree{data: data, nodes: []treeNode{{start: start, end: skipValue(data, start), parent: topLevel}}}
	tree.scan(0)
	return tree, true
}

// ChildCount implements bridge.TreeSource.
func (tree *responseTree) ChildCount(parent int64) int64 {
	return int64(len(tree.childIDs(parent)))
}

// Children implements bridge.TreeSource.
func (tree *responseTree) Children(parent, first, count int64) []bridge.TreeNode {
	ids := tree.childIDs(parent)
	first = min(max(first, 0), int64(len(ids)))
	last := min(first+max(count, 0), int64(len(ids)))
	result := make([]bridge.TreeNode, 0, last-first)
	for _, id := range ids[first:last] {
		result = append(result, tree.describe(id))
	}
	return result
}

// Path implements bridge.TreeSource.
func (tree *responseTree) Path(node int64) string {
	if node < 0 || node >= int64(len(tree.nodes)) {
		return ""
	}
	var segments []jsonpath.Segment
	for id := int(node); tree.nodes[id].parent != topLevel; id = tree.nodes[id].parent {
		current := tree.nodes[id]
		if current.isIndex {
			segments = append(segments, jsonpath.IndexSegment(current.index))
		} else {
			segments = append(segments, jsonpath.NameSegment(current.name))
		}
	}
	for left, right := 0, len(segments)-1; left < right; left, right = left+1, right-1 {
		segments[left], segments[right] = segments[right], segments[left]
	}
	return jsonpath.DisplayPath(segments)
}

// childIDs returns the identifiers of the children of parent. The top level
// holds the children of the root, or the root itself if it is no container.
func (tree *responseTree) childIDs(parent int64) []int {
	if parent == topLevel {
		if isContainer(tree.data[tree.nodes[0].start]) {
			return tree.nodes[0].children
		}
		return []int{0}
	}
	if parent < 0 || parent >= int64(len(tree.nodes)) {
		return nil
	}
	tree.scan(int(parent))
	return tree.nodes[parent].children
}

func (tree *responseTree) describe(id int) bridge.TreeNode {
	current := tree.nodes[id]
	value := tree.data[current.start:current.end]
	result := bridge.TreeNode{ID: int64(id)}
	switch {
	case current.parent == topLevel:
		result.Label = "$"
	case current.isIndex:
		result.Label = strconv.Itoa(current.index)
	default:
		result.Label = current.name
	}
	switch value[0] {
	case '{', '[':
		result.Kind = bridge.KindObject
		if value[0] == '[' {
			result.Kind = bridge.KindArray
		}
		result.Empty = value[skipSpace(value, 1)] == '}' || value[skipSpace(value, 1)] == ']'
	case '"':
		result.Kind = bridge.KindString
		result.Value = previewString(value)
	case 't', 'f':
		result.Kind = bridge.KindBoolean
		result.Value = string(value)
	case 'n':
		result.Kind = bridge.KindNull
		result.Value = string(value)
	default:
		result.Kind = bridge.KindNumber
		result.Value = string(value)
	}
	return result
}

// scan creates the children of the container node id, once.
func (tree *responseTree) scan(id int) {
	if tree.nodes[id].scanned {
		return
	}
	tree.nodes[id].scanned = true
	data := tree.data
	open := data[tree.nodes[id].start]
	if !isContainer(open) {
		return
	}
	end := tree.nodes[id].end
	var children []int
	pos := skipSpace(data, tree.nodes[id].start+1)
	for idx := 0; pos < end && data[pos] != '}' && data[pos] != ']'; idx++ {
		child := treeNode{parent: id, index: idx, isIndex: open == '['}
		if open == '{' {
			keyEnd := skipString(data, pos)
			child.name = decodeString(data[pos:keyEnd])
			pos = skipSpace(data, skipSpace(data, keyEnd)+1)
		}
		child.start = pos
		child.end = skipValue(data, pos)
		children = append(children, len(tree.nodes))
		tree.nodes = append(tree.nodes, child)
		pos = skipSpace(data, child.end)
		if pos < end && data[pos] == ',' {
			pos = skipSpace(data, pos+1)
		}
	}
	tree.nodes[id].children = children
}

func isContainer(char byte) bool {
	return char == '{' || char == '['
}

// The following functions scan valid JSON only.

func skipSpace(data []byte, pos int) int {
	for pos < len(data) {
		switch data[pos] {
		case ' ', '\t', '\n', '\r':
			pos++
		default:
			return pos
		}
	}
	return pos
}

func skipValue(data []byte, pos int) int {
	switch data[pos] {
	case '"':
		return skipString(data, pos)
	case '{', '[':
		return skipContainer(data, pos)
	}
	for pos < len(data) {
		switch data[pos] {
		case ',', '}', ']', ' ', '\t', '\n', '\r':
			return pos
		}
		pos++
	}
	return pos
}

// skipString returns the position after the string starting at pos.
func skipString(data []byte, pos int) int {
	for idx := pos + 1; idx < len(data); idx++ {
		switch data[idx] {
		case '\\':
			idx++
		case '"':
			return idx + 1
		}
	}
	return len(data)
}

func skipContainer(data []byte, pos int) int {
	depth := 0
	for idx := pos; idx < len(data); idx++ {
		switch data[idx] {
		case '"':
			idx = skipString(data, idx) - 1
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return idx + 1
			}
		}
	}
	return len(data)
}

func decodeString(raw []byte) string {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return string(raw)
	}
	return text
}

// previewString returns the quoted content of the string raw for display. It
// decodes at most previewLength bytes and shows line breaks as spaces.
func previewString(raw []byte) string {
	truncated := false
	if len(raw) > previewLength {
		cut := 1
		for cut < previewLength {
			switch {
			case raw[cut] == '\\' && raw[cut+1] == 'u':
				cut += 6
			case raw[cut] == '\\':
				cut += 2
			default:
				cut++
			}
		}
		raw = append(raw[:cut:cut], '"')
		truncated = true
	}
	text := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(decodeString(raw))
	if truncated {
		return `"` + text + `…`
	}
	return `"` + text + `"`
}
