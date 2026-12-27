package api

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func httpMethodIdentToString(expr ast.Expr) (string, bool) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok || pkgIdent.Name != "http" {
		return "", false
	}
	switch sel.Sel.Name {
	case "MethodGet":
		return http.MethodGet, true
	case "MethodPost":
		return http.MethodPost, true
	case "MethodPut":
		return http.MethodPut, true
	case "MethodPatch":
		return http.MethodPatch, true
	case "MethodDelete":
		return http.MethodDelete, true
	default:
		return "", false
	}
}

func extractExternalRoutesFromAST(t *testing.T) map[string][]string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "handlers_external_api.go", nil, 0)
	if err != nil {
		t.Fatalf("parse handlers_external_api.go: %v", err)
	}

	var targetFunc *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == "buildExternalAPIMux" {
			targetFunc = fn
			break
		}
	}
	if targetFunc == nil || targetFunc.Body == nil {
		t.Fatal("buildExternalAPIMux not found in handlers_external_api.go")
	}

	routes := make(map[string][]string)
	for _, stmt := range targetFunc.Body.List {
		exprStmt, ok := stmt.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := exprStmt.X.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "HandleFunc" || len(call.Args) != 2 {
			continue
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			continue
		}
		routePath, err := strconv.Unquote(lit.Value)
		if err != nil || !strings.HasPrefix(routePath, "/api/ext/v1/") {
			continue
		}

		var methods []string
		// Case 1: allowExtMethod(http.MethodX, ...)
		if allowCall, ok := call.Args[1].(*ast.CallExpr); ok {
			if id, ok := allowCall.Fun.(*ast.Ident); ok && id.Name == "allowExtMethod" && len(allowCall.Args) == 2 {
				if m, ok := httpMethodIdentToString(allowCall.Args[0]); ok {
					methods = append(methods, m)
				}
			}
		}
		// Case 2: func(...) { ... switch r.Method { case http.MethodY: ... } }
		if len(methods) == 0 {
			ast.Inspect(call.Args[1], func(n ast.Node) bool {
				cc, ok := n.(*ast.CaseClause)
				if !ok {
					return true
				}
				for _, expr := range cc.List {
					if m, ok := httpMethodIdentToString(expr); ok {
						methods = append(methods, m)
					}
				}
				return true
			})
		}

		sort.Strings(methods)
		routes[routePath] = methods
	}
	return routes
}

func TestExternalAPIOpenAPIMatchesRouterAST(t *testing.T) {
	astRoutes := extractExternalRoutesFromAST(t)
	if len(astRoutes) == 0 {
		t.Fatal("extracted zero /api/ext/v1/* routes from AST")
	}

	spec := ExternalAPIOpenAPISpec()
	rawPaths, ok := spec["paths"].(map[string]any)
	if !ok {
		t.Fatal("OpenAPI spec missing paths object")
	}

	specRoutes := make(map[string][]string, len(rawPaths))
	for p, rawOps := range rawPaths {
		opsMap, ok := rawOps.(map[string]any)
		if !ok {
			t.Fatalf("path %s is not a map", p)
		}
		var methods []string
		for m := range opsMap {
			methods = append(methods, strings.ToUpper(m))
		}
		sort.Strings(methods)
		specRoutes[p] = methods
	}

	if !reflect.DeepEqual(astRoutes, specRoutes) {
		t.Fatalf("OpenAPI paths/methods drift from buildExternalAPIMux AST:\nAST:  %+v\nSpec: %+v", astRoutes, specRoutes)
	}
}

func TestExternalAPIOpenAPIRefsAndCheckedInFileParity(t *testing.T) {
	spec := ExternalAPIOpenAPISpec()
	components, _ := spec["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	responses, _ := components["responses"].(map[string]any)
	if len(schemas) == 0 || len(responses) == 0 {
		t.Fatal("expected OpenAPI components.schemas and components.responses to be non-empty")
	}

	// Verify every $ref resolves inside components.schemas or components.responses.
	var checkRefs func(v any)
	checkRefs = func(v any) {
		switch typed := v.(type) {
		case map[string]any:
			if ref, ok := typed["$ref"].(string); ok {
				switch {
				case strings.HasPrefix(ref, "#/components/schemas/"):
					name := strings.TrimPrefix(ref, "#/components/schemas/")
					if schemas[name] == nil {
						t.Fatalf("dangling OpenAPI schema $ref: %s", ref)
					}
				case strings.HasPrefix(ref, "#/components/responses/"):
					name := strings.TrimPrefix(ref, "#/components/responses/")
					if responses[name] == nil {
						t.Fatalf("dangling OpenAPI response $ref: %s", ref)
					}
				default:
					t.Fatalf("unsupported OpenAPI $ref target: %s", ref)
				}
			}
			for _, child := range typed {
				checkRefs(child)
			}
		case []any:
			for _, child := range typed {
				checkRefs(child)
			}
		}
	}
	checkRefs(spec)

	generated, err := ExternalAPIOpenAPIJSON()
	if err != nil {
		t.Fatalf("ExternalAPIOpenAPIJSON: %v", err)
	}

	checkedInPath := filepath.Join("..", "..", "docs", "api", "external-openapi.json")
	checkedIn, err := os.ReadFile(checkedInPath)
	if err != nil {
		t.Fatalf("read %s: %v (run `go run ./scripts/gen-external-openapi.go`)", checkedInPath, err)
	}
	if string(checkedIn) != string(generated) {
		t.Fatalf("%s is out of sync with ExternalAPIOpenAPIJSON(); run `go run ./scripts/gen-external-openapi.go`", checkedInPath)
	}
}

func TestExternalAPIOpenAPIEndpointAuthAndPayload(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "ext_openapi.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	dataRepo := repo.NewDataRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	settingsRepo := repo.NewSettingsRepo(database)
	if err := settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []any{
				map[string]any{"id": "tok_doc", "name": "OpenAPI Reader", "token": "ext-openapi-tok"},
			},
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}

	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo:     settingsRepo,
		CacheRepo:        cacheRepo,
		AuthMode:         "dual",
		DesktopToken:     "desktop-tok",
		EnvAdminPassword: "admin-password",
	})
	rt := NewRouter(RouterOptions{
		Auth:     authSvc,
		Settings: settingsRepo,
		Cache:    cacheRepo,
		Data:     dataRepo,
	})
	srv := httptest.NewServer(rt)
	defer func() {
		srv.Close()
		rt.Shutdown(context.Background())
	}()

	// 1. Unauthenticated request must return 401.
	unauthResp, err := http.Get(srv.URL + "/api/ext/v1/openapi.json")
	if err != nil {
		t.Fatalf("GET unauth openapi.json: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", unauthResp.StatusCode)
	}

	// 2. Authenticated request returns OpenAPI 3.1.0 document containing all paths.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/ext/v1/openapi.json", nil)
	req.Header.Set("Authorization", "Bearer ext-openapi-tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET auth openapi.json: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with bearer token, got %d", resp.StatusCode)
	}

	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode openapi.json: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("expected openapi=3.1.0, got %v", doc["openapi"])
	}
	paths, _ := doc["paths"].(map[string]any)
	requiredPaths := []string{
		"/api/ext/v1/openapi.json",
		"/api/ext/v1/subscriptions",
		"/api/ext/v1/manual-nodes",
		"/api/ext/v1/profiles",
	}
	for _, rp := range requiredPaths {
		if !slices.Contains(mapKeys(paths), rp) {
			t.Fatalf("expected path %s in OpenAPI document", rp)
		}
	}
}

func mapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
