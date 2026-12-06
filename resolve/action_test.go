package resolve

import (
	"net/http"
	"strings"
	"testing"

	"nightwulf.org/alviss/auth"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

func TestApplyActions(t *testing.T) {
	const from, to, other model.ULID = "01JDX3K7Q4N9V8R2T6W5Y1Z0A1", "01JDX3K7Q4N9V8R2T6W5Y1Z0A2", "01JDX3K7Q4N9V8R2T6W5Y1Z0A3"
	sources := map[model.ULID]ActionSource{from: {
		Status:  201,
		Headers: http.Header{"X-Region": {"R-17", "R-18"}},
		Body:    []byte(`{"regions": [{"id": "R-17", "size": 3, "tags": ["a", "b"]}], "hotels": [{"code": "Hä1"}]}`),
	}}
	prepare := func() *Outgoing {
		body := []byte("{\n  \"regionId\": null,\n  \"size\": \"x\",\n  \"keep\": [1, 2]\n}")
		return &Outgoing{
			Request: transport.Request{Method: "POST", URL: "https://example.org/hotels?page=1&code=old&code=second",
				Headers: []transport.Header{{Name: "Accept", Value: "application/json"}, {Name: "x-region", Value: "old"}}},
			Body: func() ([]byte, error) { return body, nil },
		}
	}
	action := func(source, sourceExpression, target, targetExpression, template string) model.Action {
		return model.Action{From: from, To: to, Source: source, SourceExpression: sourceExpression, Target: target,
			TargetExpression: targetExpression, Template: template}
	}

	t.Run("CHN-005/CHN-006/values are put into the JSON body keeping their type and the rest of the body", func(t *testing.T) {
		prepared := prepare()
		err := ApplyActions(prepared, []model.Action{
			action(model.SourceBody, "$.regions[0].id", model.TargetBody, "$.regionId", ""),
			action(model.SourceBody, "$.regions[0].size", model.TargetBody, "$.size", ""),
			action(model.SourceBody, "$.regions[0].tags", model.TargetBody, "$.keep[1]", ""),
		}, to, model.BodyJSON, sources)
		body, _ := prepared.Body()
		want := "{\n  \"regionId\": \"R-17\",\n  \"size\": 3,\n  \"keep\": [1, [\"a\",\"b\"]]\n}"
		if err != nil || string(body) != want {
			t.Errorf("body = %s, error = %v", body, err)
		}
	})

	t.Run("CHN-003/a value template wraps the value, which becomes a JSON string", func(t *testing.T) {
		prepared := prepare()
		err := ApplyActions(prepared, []model.Action{action(model.SourceStatus, "", model.TargetBody, "$.size", "status {{value}}!")}, to, model.BodyJSON, sources)
		if body, _ := prepared.Body(); err != nil || !strings.Contains(string(body), `"size": "status 201!"`) {
			t.Errorf("body = %s, error = %v", body, err)
		}
	})

	t.Run("CHN-003/EXT-003/EXT-004/values are put into query parameters and headers", func(t *testing.T) {
		prepared := prepare()
		err := ApplyActions(prepared, []model.Action{
			action(model.SourceBody, "$.hotels[0].code", model.TargetQuery, "code", ""),
			action(model.SourceStatus, "", model.TargetQuery, "status code", ""),
			action(model.SourceHeader, "x-REGION", model.TargetHeader, "X-Region", ""),
			action(model.SourceBody, "$.regions[0]", model.TargetHeader, "X-Region-Object", ""),
			{From: other, To: other, Source: model.SourceStatus, Target: model.TargetQuery, TargetExpression: "ignored"},
		}, to, model.BodyNone, sources)
		if err != nil {
			t.Fatal(err)
		}
		if want := "https://example.org/hotels?page=1&code=H%C3%A41&code=second&status+code=201"; prepared.Request.URL != want {
			t.Errorf("URL = %s", prepared.Request.URL)
		}
		headers := prepared.Request.Headers
		if len(headers) != 3 || headers[1].Value != "R-17" || headers[2].Name != "X-Region-Object" ||
			headers[2].Value != `{"id":"R-17","size":3,"tags":["a","b"]}` {
			t.Errorf("headers = %+v", headers)
		}
	})

	t.Run("CHN-003/a query parameter is appended to a URL without query", func(t *testing.T) {
		prepared := prepare()
		prepared.Request.URL = "https://example.org/hotels"
		ApplyActions(prepared, []model.Action{action(model.SourceStatus, "", model.TargetQuery, "status", "")}, to, model.BodyNone, sources)
		if prepared.Request.URL != "https://example.org/hotels?status=201" {
			t.Errorf("URL = %s", prepared.Request.URL)
		}
	})

	t.Run("CHN-007/an action that cannot be applied names the reason", func(t *testing.T) {
		cases := map[string]model.Action{
			"The source request has no response in this run.":                 {From: other, To: to, Source: model.SourceStatus, Target: model.TargetQuery, TargetExpression: "x"},
			"The response has no header X-Missing.":                           action(model.SourceHeader, "X-Missing", model.TargetQuery, "x", ""),
			"The path $.missing selects no value in the response.":            action(model.SourceBody, "$.missing", model.TargetQuery, "x", ""),
			"The path regions is no valid JSONPath.":                          action(model.SourceBody, "regions", model.TargetQuery, "x", ""),
			"The path $.hotels[*] must select exactly one value.":             action(model.SourceBody, "$.hotels[*]", model.TargetQuery, "x", ""),
			"The path $.missing selects no value in the body of the request.": action(model.SourceStatus, "", model.TargetBody, "$.missing", ""),
		}
		for want, failing := range cases {
			if err := ApplyActions(prepare(), []model.Action{failing}, to, model.BodyJSON, sources); err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
		}
		if err := ApplyActions(prepare(), []model.Action{action(model.SourceStatus, "", model.TargetBody, "$.x", "")}, to, model.BodyText, sources); err == nil ||
			err.Error() != "The request has no JSON body." {
			t.Errorf("error for a text body = %v", err)
		}
		broken := prepare()
		broken.Body = func() ([]byte, error) { return []byte(`{"a": {{env.x}}}`), nil }
		if err := ApplyActions(broken, []model.Action{action(model.SourceStatus, "", model.TargetBody, "$.a", "")}, to, model.BodyJSON, sources); err == nil ||
			err.Error() != "The body of the request is no valid JSON." {
			t.Errorf("error for an invalid body = %v", err)
		}
		text := map[model.ULID]ActionSource{from: {Status: 200, Body: []byte("plain text")}}
		if err := ApplyActions(prepare(), []model.Action{action(model.SourceBody, "$.a", model.TargetQuery, "x", "")}, to, model.BodyJSON, text); err == nil ||
			err.Error() != "The response is no JSON document." {
			t.Errorf("error for a text response = %v", err)
		}
	})
}

func TestAuthorizationActions(t *testing.T) {
	const from, to model.ULID = "01JDX3K7Q4N9V8R2T6W5Y1Z0A1", "01JDX3K7Q4N9V8R2T6W5Y1Z0A2"
	sources := map[model.ULID]ActionSource{from: {Status: 200, Body: []byte(`{"access_token": "T0K3N"}`)}}
	token := func(header, template string) model.Action {
		return model.Action{From: from, To: to, Source: model.SourceBody, SourceExpression: "$.access_token",
			Target: model.TargetHeader, TargetExpression: header, Template: template}
	}
	apply := func(t *testing.T, prepared *Outgoing, action model.Action) []transport.Header {
		t.Helper()
		if err := ApplyActions(prepared, []model.Action{action}, to, model.BodyNone, sources); err != nil {
			t.Fatal(err)
		}
		return prepared.Request.Headers
	}

	t.Run("CHN-020/only the credentials after the scheme of the authentication are replaced", func(t *testing.T) {
		cases := map[string]model.Action{
			"Bearer T0K3N": token("authorization", ""),
			"bearer T0K3N": token("Authorization", "bearer {{value}}"),
		}
		for want, action := range cases {
			prepared := &Outgoing{Request: transport.Request{Headers: []transport.Header{{Name: "Authorization", Value: "Bearer old"}}}}
			if headers := apply(t, prepared, action); len(headers) != 1 || headers[0].Value != want {
				t.Errorf("headers = %+v, want %q", headers, want)
			}
		}
		prepared := &Outgoing{Request: transport.Request{Headers: []transport.Header{{Name: "Proxy-Authorization", Value: "Basic b2xk"}}}}
		if headers := apply(t, prepared, token("Proxy-Authorization", "")); headers[0].Value != "Basic T0K3N" {
			t.Errorf("headers = %+v", headers)
		}
	})

	t.Run("CHN-019/an access token is replaced by the action and not obtained", func(t *testing.T) {
		prepared := &Outgoing{OAuth: &auth.ClientCredentials{}}
		if headers := apply(t, prepared, token("Authorization", "")); len(headers) != 1 || headers[0].Value != "Bearer T0K3N" || prepared.OAuth != nil {
			t.Errorf("headers = %+v, OAuth = %v", headers, prepared.OAuth)
		}
		prepared = &Outgoing{OAuth: &auth.ClientCredentials{}}
		if apply(t, prepared, token("Proxy-Authorization", "")); prepared.OAuth == nil {
			t.Error("the access token was dropped for another header")
		}
	})

	t.Run("CHN-020/without authentication the value is set as it is", func(t *testing.T) {
		prepared := &Outgoing{Request: transport.Request{Headers: []transport.Header{{Name: "Authorization", Value: "token-without-scheme"}}}}
		if headers := apply(t, prepared, token("Authorization", "")); headers[0].Value != "T0K3N" {
			t.Errorf("headers = %+v", headers)
		}
		prepared = &Outgoing{}
		if headers := apply(t, prepared, token("Authorization", "Token {{value}}")); headers[0].Value != "Token T0K3N" {
			t.Errorf("headers = %+v", headers)
		}
	})
}

func TestApplyChainToken(t *testing.T) {
	t.Run("AUTH-015/the value of a chain is applied as bearer token, header or query parameter and masked", func(t *testing.T) {
		cases := map[string]func(prepared *Outgoing) bool{
			model.ApplyBearer: func(prepared *Outgoing) bool {
				return len(prepared.Request.Headers) == 1 && prepared.Request.Headers[0] == transport.Header{Name: "Authorization", Value: "Bearer T0K3N"}
			},
			model.ApplyHeader: func(prepared *Outgoing) bool {
				return prepared.Request.Headers[0] == transport.Header{Name: "X-Token", Value: "T0K3N"}
			},
			model.ApplyQuery: func(prepared *Outgoing) bool {
				return prepared.Request.URL == "https://example.org/?X-Token=T0K3N"
			},
		}
		for apply, check := range cases {
			prepared := &Outgoing{Request: transport.Request{URL: "https://example.org/"}, Chain: &auth.ChainAuth{Apply: apply, Name: "X-Token"}}
			ApplyChainToken(prepared, "T0K3N")
			if !check(prepared) || len(prepared.Sensitive) != 1 || prepared.Sensitive[0] != "T0K3N" {
				t.Errorf("%s: prepared = %+v", apply, prepared)
			}
		}
		prepared := &Outgoing{}
		if ApplyChainToken(prepared, "T0K3N"); len(prepared.Request.Headers) != 0 || len(prepared.Sensitive) != 0 {
			t.Errorf("without chain authentication: %+v", prepared)
		}
	})
}
