package jsonpath

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// selection is a case of a valid query: the document and the selected values
// as a JSON array, in the order of selection.
type selection struct {
	query    string
	document string
	want     string
}

func TestSelect(test *testing.T) {
	cases := map[string][]selection{
		"root and name selectors": {
			{`$`, `["first","second"]`, `[["first","second"]]`},
			{`$.a`, `{"a":"A","b":"B"}`, `["A"]`},
			{`$.☺`, `{"☺":"A","b":"B"}`, `["A"]`},
			{`$._`, `{"_":"A","_foo":"B"}`, `["A"]`},
			{`$.true`, `{"true":"A"}`, `["A"]`},
			{`$.c`, `{"a":"A","b":"B"}`, `[]`},
			{`$.a`, `["first","second"]`, `[]`},
			{`$.a.b.c`, `{"a":{"b":{"c":"C"}}}`, `["C"]`},
			{`$["a"]["b"]["c"]`, `{"a":{"b":{"c":"C"}}}`, `["C"]`},
			{`$['a']`, `{"a":"A","b":"B"}`, `["A"]`},
			{`$["c"]`, `{"a":"A","b":"B"}`, `[]`},
			{`$[' ']`, `{" ":"A"}`, `["A"]`},
			{`$['']`, `{"a":"A","":"C"}`, `["C"]`},
			{`$["a'"]`, `{"a'":"A"}`, `["A"]`},
			{`$['\'']`, `{"'":"A"}`, `["A"]`},
			{`$["\""]`, `{"\"":"A"}`, `["A"]`},
			{`$['\\']`, `{"\\":"A"}`, `["A"]`},
			{`$['\/']`, `{"/":"A"}`, `["A"]`},
			{`$['\b\f\n\r\t']`, `{"\b\f\n\r\t":"A"}`, `["A"]`},
			{`$['☺']`, `{"☺":"A"}`, `["A"]`},
			{`$["☺"]`, `{"☺":"A"}`, `["A"]`},
			{`$['\u001f']`, `{"\u001f":"A"}`, `["A"]`},
			{`$['𝄞']`, `{"𝄞":"A"}`, `["A"]`},
			{`$["𝄞"]`, `{"𝄞":"A"}`, `["A"]`},
		},
		"wildcard selectors": {
			{`$.*`, `{"a":"A","b":"B"}`, `["A","B"]`},
			{`$.*`, `["first","second"]`, `["first","second"]`},
			{`$[*]`, `["first","second"]`, `["first","second"]`},
			{`$.*.a`, `{"x":{"a":"Ax","b":"Bx"},"y":{"a":"Ay","b":"By"}}`, `["Ax","Ay"]`},
			{`$.*`, `"scalar"`, `[]`},
		},
		"index selectors": {
			{`$[0]`, `["first","second"]`, `["first"]`},
			{`$[1]`, `["first","second"]`, `["second"]`},
			{`$[2]`, `["first","second"]`, `[]`},
			{`$[-1]`, `["first","second"]`, `["second"]`},
			{`$[-2]`, `["first","second"]`, `["first"]`},
			{`$[-3]`, `["first","second"]`, `[]`},
			{`$[9007199254740991]`, `["first","second"]`, `[]`},
			{`$[-9007199254740991]`, `["first","second"]`, `[]`},
			{`$[0]`, `{"foo":1}`, `[]`},
			{`$[1]`, `["first",null,"third"]`, `[null]`},
		},
		"array slice selectors": {
			{`$[1:3]`, `[0,1,2,3,4,5,6,7,8,9]`, `[1,2]`},
			{`$[1:6:2]`, `[0,1,2,3,4,5,6,7,8,9]`, `[1,3,5]`},
			{`$[:]`, `[0,1,2,3]`, `[0,1,2,3]`},
			{`$[::]`, `[0,1,2,3]`, `[0,1,2,3]`},
			{`$[:2]`, `[0,1,2,3,4,5,6,7,8,9]`, `[0,1]`},
			{`$[-2:]`, `[0,1,2,3,4,5,6,7,8,9]`, `[8,9]`},
			{`$[-5:7]`, `[0,1,2,3,4,5,6,7,8,9]`, `[5,6]`},
			{`$[1:-1]`, `[0,1,2,3,4]`, `[1,2,3]`},
			{`$[-1:-3]`, `[0,1,2,3,4,5,6,7,8,9]`, `[]`},
			{`$[::-1]`, `[0,1,2,3]`, `[3,2,1,0]`},
			{`$[:0:-1]`, `[0,1,2,3]`, `[3,2,1]`},
			{`$[2::-1]`, `[0,1,2,3]`, `[2,1,0]`},
			{`$[::-2]`, `[0,1,2,3]`, `[3,1]`},
			{`$[-1:-6:-2]`, `[0,1,2,3,4,5,6,7,8,9]`, `[9,7,5]`},
			{`$[7:-5:-1]`, `[0,1,2,3,4,5,6,7,8,9]`, `[7,6]`},
			{`$[1:2:0]`, `[0,1,2,3,4,5,6,7,8,9]`, `[]`},
			{`$[2:2]`, `[0,1,2,3,4,5,6,7,8,9]`, `[]`},
			{`$[::-1]`, `[]`, `[]`},
			{`$[2:113667776004]`, `[0,1,2,3,4,5]`, `[2,3,4,5]`},
			{`$[-113667776004:1]`, `[0,1,2,3,4,5]`, `[0]`},
			{`$[113667776004:0:-1]`, `[0,1,2,3]`, `[3,2,1]`},
			{`$[3:-113667776004:-1]`, `[0,1,2,3,4,5]`, `[3,2,1,0]`},
			{`$[1:10:113667776004]`, `[0,1,2,3,4,5]`, `[1]`},
			{`$[1:3][1:2]`, `[["a","b","c"],["d","e","f"],["g","h","i"]]`, `["e","h"]`},
			{`$[1:3]`, `{"a":1}`, `[]`},
		},
		"multiple selectors": {
			{`$[0,2]`, `[0,1,2,3,4,5]`, `[0,2]`},
			{`$['a',1]`, `[0,1,2]`, `[1]`},
			{`$['a',1]`, `{"a":1,"b":2}`, `[1]`},
			{`$[1,5:7]`, `[0,1,2,3,4,5,6,7,8,9]`, `[1,5,6]`},
			{`$[1,0:3]`, `[0,1,2,3,4,5]`, `[1,0,1,2]`},
			{`$[1,1]`, `[0,1,2]`, `[1,1]`},
			{`$[*,'a']`, `{"a":"A","b":"B"}`, `["A","B","A"]`},
			{`$[*,*]`, `[0,1,2]`, `[0,1,2,0,1,2]`},
		},
		"descendant segments": {
			{`$..[1]`, `{"o":[0,1,[2,3]]}`, `[1,3]`},
			{`$..a`, `{"o":[{"a":"b"},{"a":"c"}]}`, `["b","c"]`},
			{`$..*`, `[0,1]`, `[0,1]`},
			{`$..[*]`, `[[[1]],[2]]`, `[[[1]],[2],[1],1,2]`},
			{`$..*`, `{"o":[{"a":"b"}]}`, `[[{"a":"b"}],{"a":"b"},"b"]`},
			{`$..['a','d']`, `[{"a":"b","d":"e"},{"a":"c","d":"f"}]`, `["b","e","c","f"]`},
			{`$..id`, `{"id":1,"items":[{"id":2,"sub":{"id":3}}]}`, `[1,2,3]`},
		},
		"blank space": {
			{"$ .a", `{"a":"A"}`, `["A"]`},
			{"$\n\t[ 'a' ]", `{"a":"A"}`, `["A"]`},
			{"$[ 1 , 'b' ]", `[0,1]`, `[1]`},
			{"$[ 1 : 5 : 2 ]", `[0,1,2,3,4,5]`, `[1,3]`},
			{"$.a ..b", `{"a":{"b":"B"}}`, `["B"]`},
		},
	}
	for group, entries := range cases {
		test.Run("EXT-002/"+group, func(test *testing.T) {
			for _, entry := range entries {
				query, err := Parse(entry.query)
				if err != nil {
					test.Errorf("Parse(%q) = %v", entry.query, err)
					continue
				}
				document, err := Decode([]byte(entry.document))
				if err != nil {
					test.Fatalf("Decode(%s) = %v", entry.document, err)
				}
				if got := encode(test, query.Select(document)); got != entry.want {
					test.Errorf("%q on %s = %s, want %s", entry.query, entry.document, got, entry.want)
				}
			}
		})
	}
}

func TestSelectPaths(test *testing.T) {
	test.Run("EXT-002/every node carries its location", func(test *testing.T) {
		document, err := Decode([]byte(`{"items":[{"id":1},{"offer id":2}],"id":0}`))
		if err != nil {
			test.Fatal(err)
		}
		query, err := Parse(`$..*`)
		if err != nil {
			test.Fatal(err)
		}
		var paths []string
		for _, node := range query.Select(document) {
			paths = append(paths, DisplayPath(node.Path))
		}
		want := "$.items $.id $.items[0] $.items[1] $.items[0].id $.items[1]['offer id']"
		if got := strings.Join(paths, " "); got != want {
			test.Errorf("paths = %s, want %s", got, want)
		}
	})

	test.Run("EXT-002/negative indices are located by their normalized index", func(test *testing.T) {
		document, _ := Decode([]byte(`[0,1,2]`))
		query, _ := Parse(`$[-1]`)
		if nodes := query.Select(document); len(nodes) != 1 || DisplayPath(nodes[0].Path) != "$[2]" {
			test.Errorf("nodes = %+v", nodes)
		}
	})
}

func TestParseInvalid(test *testing.T) {
	cases := map[string][]string{
		"SRCH-004/filter selectors and function extensions are rejected": {
			`$[?@.a]`, `$[?(@.a == 1)]`, `$..[?@]`, `$[0, ?@.a]`, `$[?length(@) > 1]`,
		},
		"EXT-002/the root identifier is required": {
			``, `a`, `.a`, ` $`, `$$`, `@.a`,
		},
		"EXT-002/invalid name selectors": {
			`$.`, `$.1`, `$.-a`, `$. a`, `$.a.`, `$.'a'`, `$['a`, `$["a']`, `$['a"]`,
			`$['\a']`, `$["\'"]`, `$['\"']`, `$['\u12']`, `$['\uD834']`, `$['\uDD1E']`,
			`$['\uD834A']`, "$['\u0007']", "$[\"\n\"]", `$['a'`,
		},
		"EXT-002/invalid index and slice selectors": {
			`$[]`, `$[01]`, `$[-0]`, `$[- 1]`, `$[-]`, `$[1.0]`, `$[0x1]`, `$[+1]`,
			`$[9007199254740992]`, `$[-9007199254740992]`, `$[1:2:3:4]`, `$[:-0]`, `$[1a]`,
			`$[0,]`, `$[,0]`, `$[0 0]`,
		},
		"EXT-002/invalid segments": {
			`$...a`, `$.. a`, `$..`, `$a`, `$ `, "$.a\n", `$[0]]`, `$[[0]]`, `$*`,
		},
	}
	for name, queries := range cases {
		test.Run(name, func(test *testing.T) {
			for _, query := range queries {
				if _, err := Parse(query); err == nil {
					test.Errorf("Parse(%q) succeeded", query)
				}
			}
		})
	}
}

func TestSyntaxErrorPosition(test *testing.T) {
	test.Run("EXT-002/an invalid query reports the position of the error", func(test *testing.T) {
		cases := map[string]int{
			`a`:              0,
			`$.offers[?@.a]`: 9,
			`$.offers[01]`:   9,
			`$['a`:           4,
			`$.a b`:          4,
			`$ `:             1,
		}
		for query, want := range cases {
			_, err := Parse(query)
			var syntax *SyntaxError
			if !errors.As(err, &syntax) || syntax.Offset != want {
				test.Errorf("Parse(%q) = %v, want offset %d", query, err, want)
			}
		}
	})

	test.Run("EXT-002/the message counts positions from 1", func(test *testing.T) {
		_, err := Parse(`$.offers[?@.a]`)
		if err == nil || !strings.HasPrefix(err.Error(), "position 10: ") {
			test.Errorf("Parse() = %v", err)
		}
	})
}

func TestDecode(test *testing.T) {
	test.Run("EXT-002/objects keep the order of their members", func(test *testing.T) {
		document, err := Decode([]byte(`{"z":1,"a":2,"m":3}`))
		if err != nil {
			test.Fatal(err)
		}
		if got := encode(test, []Node{{Value: document}}); got != `[{"z":1,"a":2,"m":3}]` {
			test.Errorf("Decode() = %s", got)
		}
	})

	test.Run("EXT-002/the last of duplicate members wins", func(test *testing.T) {
		document, _ := Decode([]byte(`{"a":1,"b":2,"a":3}`))
		if got := encode(test, []Node{{Value: document}}); got != `[{"a":3,"b":2}]` {
			test.Errorf("Decode() = %s", got)
		}
	})

	test.Run("EXT-002/numbers keep their text", func(test *testing.T) {
		document, _ := Decode([]byte(`[12345678901234567890, 1.50, 1e3]`))
		if got := encode(test, []Node{{Value: document}}); got != `[[12345678901234567890,1.50,1e3]]` {
			test.Errorf("Decode() = %s", got)
		}
	})

	test.Run("EXT-002/invalid JSON is rejected", func(test *testing.T) {
		for _, text := range []string{``, `{`, `[1,]`, `{"a":1} 2`, `nul`} {
			if _, err := Decode([]byte(text)); err == nil {
				test.Errorf("Decode(%q) succeeded", text)
			}
		}
	})
}

// encode returns the values of nodes as a JSON array, objects with their
// members in order.
func encode(test *testing.T, nodes []Node) string {
	var text strings.Builder
	text.WriteByte('[')
	for idx, node := range nodes {
		if idx > 0 {
			text.WriteByte(',')
		}
		writeValue(test, &text, node.Value)
	}
	text.WriteByte(']')
	return text.String()
}

func writeValue(test *testing.T, text *strings.Builder, value any) {
	switch typed := value.(type) {
	case *Object:
		text.WriteByte('{')
		for idx, member := range typed.Members {
			if idx > 0 {
				text.WriteByte(',')
			}
			writeValue(test, text, member.Name)
			text.WriteByte(':')
			writeValue(test, text, member.Value)
		}
		text.WriteByte('}')
	case []any:
		text.WriteByte('[')
		for idx, element := range typed {
			if idx > 0 {
				text.WriteByte(',')
			}
			writeValue(test, text, element)
		}
		text.WriteByte(']')
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			test.Fatal(err)
		}
		text.Write(encoded)
	}
}
