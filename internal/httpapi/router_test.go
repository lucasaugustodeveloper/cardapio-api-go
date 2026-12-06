package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRootReturnsReferenceResponse(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()

	NewRouter().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want %q", got, "application/json")
	}
	if got := response.Body.String(); got != `{"message":"Enjoy the silence...","version":"0.1.0"}` {
		t.Fatalf("body = %q, want the documented JSON response", got)
	}
}

func TestWeatherforecastIsNotRegistered(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/weatherforecast", nil)
	response := httptest.NewRecorder()

	NewRouter().ServeHTTP(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
	}
	if !strings.Contains(response.Body.String(), `"statusCode":404`) {
		t.Fatalf("body = %q, want documented error envelope", response.Body.String())
	}
}

func TestOpenAPIDocumentDescribesRootCamelCaseAndErrorResponses(t *testing.T) {
	response := httptest.NewRecorder()
	NewRouterWithConfig([]string{"http://localhost:5173"}, "development").ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/docs-json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /docs-json status = %d, want %d", response.Code, http.StatusOK)
	}
	var document struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatalf("/docs-json is invalid JSON: %v", err)
	}
	if document.OpenAPI == "" || document.Paths["/"]["get"].Responses == nil {
		t.Fatalf("OpenAPI document omits version or GET /: %+v", document)
	}
	for _, route := range []struct {
		path   string
		method string
	}{
		{path: "/auth/login", method: "post"},
		{path: "/auth/refresh", method: "post"},
		{path: "/auth/logout", method: "post"},
		{path: "/team-members", method: "get"},
		{path: "/team-members", method: "post"},
	} {
		if document.Paths[route.path][route.method].Responses == nil {
			t.Errorf("OpenAPI omits %s %s", strings.ToUpper(route.method), route.path)
		}
	}
	rootProperties := document.Components.Schemas["RootResponse"].Properties
	if _, ok := rootProperties["message"]; !ok {
		t.Errorf("RootResponse properties = %#v, want camelCase message", rootProperties)
	}
	if _, ok := rootProperties["version"]; !ok {
		t.Errorf("RootResponse properties = %#v, want version", rootProperties)
	}
	for _, schema := range []string{"LoginResponse", "TeamMember", "CreateTeamMember"} {
		if _, ok := document.Components.Schemas[schema]; !ok {
			t.Errorf("OpenAPI omits %s schema", schema)
		}
	}
	for _, status := range []string{"400", "401", "403", "409", "422", "429"} {
		if _, ok := document.Paths["/"]["get"].Responses[status]; !ok {
			t.Errorf("GET / responses omit %s", status)
		}
	}
}

func TestSwaggerUIIsAvailableOnlyInDevelopment(t *testing.T) {
	for _, environment := range []string{"development", "production"} {
		t.Run(environment, func(t *testing.T) {
			response := httptest.NewRecorder()
			NewRouterWithConfig([]string{"https://menu.example.com"}, environment).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/docs", nil))
			if environment == "development" {
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "SwaggerUIBundle") {
					t.Fatalf("GET /docs response = %d %q, want Swagger UI", response.Code, response.Body.String())
				}
			} else if response.Code != http.StatusNotFound {
				t.Fatalf("GET /docs in production status = %d, want %d", response.Code, http.StatusNotFound)
			}
		})
	}
}
