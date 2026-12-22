package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// ---------- OpenAPI 解析辅助 ----------

type specDoc struct {
	OpenAPI    string                    `yaml:"openapi"`
	Servers    []specServer              `yaml:"servers"`
	Security   []map[string][]string     `yaml:"security"`
	Paths      map[string]map[string]any `yaml:"paths"`
	Components specComponents            `yaml:"components"`
	ErrorTable map[string]int            `yaml:"x-error-code-status"`
	Tags       []map[string]any          `yaml:"tags"`
}

type specServer struct {
	URL string `yaml:"url"`
}

type specComponents struct {
	Schemas         map[string]map[string]any `yaml:"schemas"`
	Responses       map[string]map[string]any `yaml:"responses"`
	SecuritySchemes map[string]map[string]any `yaml:"securitySchemes"`
}

type specOperation struct {
	OperationID string
	Method      string
	Path        string
	Raw         map[string]any
}

var httpMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

func loadSpec(t *testing.T) *specDoc {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "openapi", "openapi.yaml"))
	if err != nil {
		t.Fatalf("读取 openapi.yaml 失败: %v", err)
	}
	var doc specDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析 openapi.yaml 失败: %v", err)
	}
	return &doc
}

func (d *specDoc) operations(t *testing.T) []specOperation {
	t.Helper()
	var ops []specOperation
	for path, item := range d.Paths {
		for _, method := range httpMethods {
			rawOp, ok := item[strings.ToLower(method)]
			if !ok {
				continue
			}
			op, ok := rawOp.(map[string]any)
			if !ok {
				t.Fatalf("%s %s: 非对象操作定义", method, path)
			}
			id, _ := op["operationId"].(string)
			ops = append(ops, specOperation{OperationID: id, Method: method, Path: path, Raw: op})
		}
	}
	return ops
}

// toGinPath 将 OpenAPI 路径模板 /v1/ideas/{id} 转为 gin 路由路径 /v1/ideas/:id。
func toGinPath(p string) string {
	segments := strings.Split(p, "/")
	for i, seg := range segments {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			segments[i] = ":" + strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
		}
	}
	return strings.Join(segments, "/")
}

func isPublicOp(op specOperation) bool {
	sec, ok := op.Raw["security"].([]any)
	return ok && len(sec) == 0
}

func mapKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func schemaRefName(ref string) string {
	const prefix = "#/components/schemas/"
	if strings.HasPrefix(ref, prefix) {
		return strings.TrimPrefix(ref, prefix)
	}
	return ""
}

// ---------- 契约一致性：错误码 / 操作集合 / 路由 ----------

func TestContractErrorCodesMatchAppErr(t *testing.T) {
	doc := loadSpec(t)

	// x-error-code-status 与 apperr.Codes() 完全一致（含顺序无关的集合与映射值）。
	want := map[string]int{}
	for _, code := range apperr.Codes() {
		status, ok := apperr.StatusFor(code)
		if !ok {
			t.Fatalf("apperr.StatusFor(%s) 未定义", code)
		}
		want[code] = status
	}
	if len(doc.ErrorTable) != len(want) {
		t.Errorf("x-error-code-status 数量 = %d, want %d", len(doc.ErrorTable), len(want))
	}
	for code, status := range want {
		got, ok := doc.ErrorTable[code]
		if !ok {
			t.Errorf("x-error-code-status 缺少错误码 %s", code)
			continue
		}
		if got != status {
			t.Errorf("x-error-code-status[%s] = %d, apperr = %d", code, got, status)
		}
	}
	for code := range doc.ErrorTable {
		if _, ok := want[code]; !ok {
			t.Errorf("x-error-code-status 含 apperr 未定义错误码 %s", code)
		}
	}

	// Error.code 枚举与 apperr.Codes() 一致。
	errorSchema := doc.Components.Schemas["Error"]
	if errorSchema == nil {
		t.Fatal("缺少 components.schemas.Error")
	}
	props, _ := errorSchema["properties"].(map[string]any)
	codeProp, _ := props["code"].(map[string]any)
	enumRaw, _ := codeProp["enum"].([]any)
	var enum []string
	for _, v := range enumRaw {
		s, _ := v.(string)
		enum = append(enum, s)
	}
	if len(enum) != len(apperr.Codes()) {
		t.Errorf("Error.code 枚举数量 = %d, want %d", len(enum), len(apperr.Codes()))
	}
	if got, wantCodes := sortedStrings(enum), sortedStrings(apperr.Codes()); !reflect.DeepEqual(got, wantCodes) {
		t.Errorf("Error.code 枚举 = %v, apperr.Codes() = %v", got, wantCodes)
	}

	// Error 必填字段。
	reqRaw, _ := errorSchema["required"].([]any)
	var req []string
	for _, v := range reqRaw {
		s, _ := v.(string)
		req = append(req, s)
	}
	for _, f := range []string{"code", "message", "request_id"} {
		if !containsString(req, f) {
			t.Errorf("Error.required 缺少 %s", f)
		}
	}
	// ErrorResponse 必填 error。
	respSchema := doc.Components.Schemas["ErrorResponse"]
	respProps, _ := respSchema["properties"].(map[string]any)
	errProp, _ := respProps["error"].(map[string]any)
	if errProp["$ref"] != "#/components/schemas/Error" {
		t.Errorf("ErrorResponse.error = %v, want $ref Error", errProp["$ref"])
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestContractAllErrorResponsesUseErrorResponse(t *testing.T) {
	doc := loadSpec(t)
	for _, op := range doc.operations(t) {
		responses, _ := op.Raw["responses"].(map[string]any)
		if len(responses) == 0 {
			t.Errorf("%s %s 缺少 responses", op.Method, op.Path)
			continue
		}
		for code, rawResp := range responses {
			if code[0] != '4' && code[0] != '5' {
				continue
			}
			resp, _ := rawResp.(map[string]any)
			ref, _ := resp["$ref"].(string)
			const prefix = "#/components/responses/"
			if !strings.HasPrefix(ref, prefix) {
				t.Errorf("%s %s %s 错误响应应为 components.responses 引用，实际 %q", op.Method, op.Path, code, ref)
				continue
			}
			comp := doc.Components.Responses[strings.TrimPrefix(ref, prefix)]
			content, _ := comp["content"].(map[string]any)
			appJSON, _ := content["application/json"].(map[string]any)
			schema, _ := appJSON["schema"].(map[string]any)
			if schema["$ref"] != "#/components/schemas/ErrorResponse" {
				t.Errorf("%s %s %s 响应 schema 应为 ErrorResponse: %v", op.Method, op.Path, code, schema)
			}
		}
	}
	// 每个 components.responses 均引用 ErrorResponse。
	for name, comp := range doc.Components.Responses {
		content, _ := comp["content"].(map[string]any)
		appJSON, _ := content["application/json"].(map[string]any)
		schema, _ := appJSON["schema"].(map[string]any)
		if schema["$ref"] != "#/components/schemas/ErrorResponse" {
			t.Errorf("components.responses.%s 未引用 ErrorResponse", name)
		}
	}
}

func TestContractOperationsMatchGeneratedAndRouter(t *testing.T) {
	doc := loadSpec(t)
	ops := doc.operations(t)

	specAll := map[string]struct{}{}
	specPublic := map[string]struct{}{}
	for _, op := range ops {
		key := op.Method + " " + toGinPath(op.Path)
		if _, dup := specAll[key]; dup {
			t.Errorf("OpenAPI 重复操作: %s", key)
		}
		specAll[key] = struct{}{}
		if isPublicOp(op) {
			specPublic[key] = struct{}{}
		}
	}
	if len(ops) != 207 {
		t.Errorf("OpenAPI 操作数 = %d, want 207", len(ops))
	}
	if len(specPublic) != 17 {
		t.Errorf("公开操作数 = %d, want 17", len(specPublic))
	}

	if got := mapKeys(AllOperations); !reflect.DeepEqual(got, mapKeys(specAll)) {
		t.Errorf("AllOperations 与 OpenAPI 不一致:\n  only gen:  %v\n  only spec: %v", diffKeys(got, mapKeys(specAll)), diffKeys(mapKeys(specAll), got))
	}
	if got := mapKeys(PublicOperations); !reflect.DeepEqual(got, mapKeys(specPublic)) {
		t.Errorf("PublicOperations 与 OpenAPI security:[] 不一致:\n  only gen:  %v\n  only spec: %v", diffKeys(got, mapKeys(specPublic)), diffKeys(mapKeys(specPublic), got))
	}

	// 路由表与 OpenAPI 一一对应。
	r, _ := newTestRouter(t, nil)
	routerRoutes := map[string]struct{}{}
	for _, route := range r.Routes() {
		routerRoutes[route.Method+" "+route.Path] = struct{}{}
	}
	if got := mapKeys(routerRoutes); !reflect.DeepEqual(got, mapKeys(specAll)) {
		t.Errorf("Gin 路由与 OpenAPI 不一致:\n  only router: %v\n  only spec:   %v", diffKeys(got, mapKeys(specAll)), diffKeys(mapKeys(specAll), got))
	}
}

func diffKeys(a, b []string) []string {
	inB := map[string]struct{}{}
	for _, k := range b {
		inB[k] = struct{}{}
	}
	var out []string
	for _, k := range a {
		if _, ok := inB[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

func TestContractServersAndSecurityScheme(t *testing.T) {
	doc := loadSpec(t)
	if doc.OpenAPI != "3.0.3" {
		t.Errorf("openapi = %s, want 3.0.3", doc.OpenAPI)
	}
	if len(doc.Security) == 0 {
		t.Error("缺少全局 security")
	} else if _, ok := doc.Security[0]["bearerAuth"]; !ok {
		t.Errorf("全局 security 应声明 bearerAuth: %v", doc.Security)
	}
	scheme, ok := doc.Components.SecuritySchemes["bearerAuth"]
	if !ok {
		t.Fatal("缺少 components.securitySchemes.bearerAuth")
	}
	if scheme["type"] != "http" || scheme["scheme"] != "bearer" {
		t.Errorf("bearerAuth = %v, want http bearer", scheme)
	}
	// 除健康检查外，所有路径均位于 /v1 下。
	for path := range doc.Paths {
		if path == "/healthz" || path == "/readyz" {
			continue
		}
		if !strings.HasPrefix(path, "/v1/") {
			t.Errorf("路径 %s 不在 /v1 下", path)
		}
	}
}

func TestContractHealthAndReadySchemas(t *testing.T) {
	doc := loadSpec(t)
	health := doc.Components.Schemas["HealthResponse"]
	ready := doc.Components.Schemas["ReadyResponse"]
	if health == nil || ready == nil {
		t.Fatal("缺少 HealthResponse / ReadyResponse")
	}
	if req, _ := health["required"].([]any); len(req) != 1 || req[0] != "status" {
		t.Errorf("HealthResponse.required = %v, want [status]", req)
	}
	readyReq := toStrings(ready["required"])
	for _, f := range []string{"status", "checks"} {
		if !containsString(readyReq, f) {
			t.Errorf("ReadyResponse.required 缺少 %s", f)
		}
	}
	for code, wantRef := range map[string]string{"200": "#/components/schemas/HealthResponse"} {
		got := responseSchemaRef(t, doc, "/healthz", http.MethodGet, code)
		if got != wantRef {
			t.Errorf("/healthz %s schema = %q, want %q", code, got, wantRef)
		}
	}
	for code, wantRef := range map[string]string{
		"200": "#/components/schemas/ReadyResponse",
		"503": "#/components/responses/ServiceUnavailable",
	} {
		raw := doc.Paths["/readyz"][strings.ToLower(http.MethodGet)].(map[string]any)["responses"].(map[string]any)[code]
		resp := raw.(map[string]any)
		ref, _ := resp["$ref"].(string)
		if code == "200" {
			if got := responseSchemaRef(t, doc, "/readyz", http.MethodGet, code); got != wantRef {
				t.Errorf("/readyz 200 schema = %q, want %q", got, wantRef)
			}
		} else if ref != wantRef {
			t.Errorf("/readyz 503 ref = %q, want %q", ref, wantRef)
		}
	}
}

func responseSchemaRef(t *testing.T, doc *specDoc, path, method, code string) string {
	t.Helper()
	op := doc.Paths[path][strings.ToLower(method)].(map[string]any)
	responses := op["responses"].(map[string]any)
	resp := responses[code].(map[string]any)
	content, _ := resp["content"].(map[string]any)
	appJSON, _ := content["application/json"].(map[string]any)
	schema, _ := appJSON["schema"].(map[string]any)
	ref, _ := schema["$ref"].(string)
	return ref
}

func toStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, it := range list {
		s, _ := it.(string)
		out = append(out, s)
	}
	return out
}

func TestContractPaginationSchemas(t *testing.T) {
	doc := loadSpec(t)
	pageCount := 0
	for name, schema := range doc.Components.Schemas {
		if !strings.HasPrefix(name, "PageOf") {
			continue
		}
		pageCount++
		req := toStrings(schema["required"])
		for _, f := range []string{"items", "page", "page_size", "total"} {
			if !containsString(req, f) {
				t.Errorf("%s.required 缺少 %s", name, f)
			}
		}
		props, _ := schema["properties"].(map[string]any)
		pageProp, _ := props["page"].(map[string]any)
		if pageProp["type"] != "integer" || !numEqual(pageProp["minimum"], 1) {
			t.Errorf("%s.page 定义异常: %v", name, pageProp)
		}
		pageSizeProp, _ := props["page_size"].(map[string]any)
		if pageSizeProp["type"] != "integer" || !numEqual(pageSizeProp["minimum"], 1) || !numEqual(pageSizeProp["maximum"], 100) {
			t.Errorf("%s.page_size 定义异常: %v", name, pageSizeProp)
		}
	}
	if pageCount != 30 {
		t.Errorf("PageOf* schema 数量 = %d, want 30", pageCount)
	}
	// 所有带 page/page_size 查询参数的接口，200 响应均为 PageOf* 分页结构。
	paged := 0
	for _, op := range doc.operations(t) {
		params := toMaps(op.Raw["parameters"])
		hasPage, hasSize := false, false
		for _, p := range params {
			if p["in"] != "query" {
				continue
			}
			switch p["name"] {
			case "page":
				hasPage = true
				assertPageParamSchema(t, op, p, 1, 0)
			case "page_size":
				hasSize = true
				assertPageParamSchema(t, op, p, 1, float64(100))
			}
		}
		if !hasPage && !hasSize {
			continue
		}
		if !hasPage || !hasSize {
			t.Errorf("%s %s 应同时声明 page 与 page_size", op.Method, op.Path)
			continue
		}
		paged++
		ref := responseSchemaRef(t, doc, op.Path, op.Method, "200")
		refName := schemaRefName(ref)
		if !strings.HasPrefix(refName, "PageOf") {
			t.Errorf("%s %s 200 响应应为 PageOf*，实际 %q", op.Method, op.Path, ref)
		}
		if sch := doc.Components.Schemas[refName]; sch != nil {
			items, _ := sch["properties"].(map[string]any)["items"].(map[string]any)
			if items["type"] != "array" {
				t.Errorf("%s.items 应为 array", refName)
			}
		}
	}
	if paged != 47 {
		t.Errorf("分页操作数 = %d, want 47", paged)
	}
}

func assertPageParamSchema(t *testing.T, op specOperation, p map[string]any, min, max float64) {
	t.Helper()
	schema, _ := p["schema"].(map[string]any)
	if schema["type"] != "integer" {
		t.Errorf("%s %s %s 应为 integer", op.Method, op.Path, p["name"])
	}
	if !numEqual(schema["minimum"], min) {
		t.Errorf("%s %s %s minimum = %v, want %v", op.Method, op.Path, p["name"], schema["minimum"], min)
	}
	if max > 0 && !numEqual(schema["maximum"], max) {
		t.Errorf("%s %s %s maximum = %v, want %v", op.Method, op.Path, p["name"], schema["maximum"], max)
	}
}

func numEqual(got any, want float64) bool {
	switch v := got.(type) {
	case int:
		return float64(v) == want
	case int64:
		return float64(v) == want
	case float64:
		return v == want
	default:
		return false
	}
}

func toMaps(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func TestContractPathAndQueryParams(t *testing.T) {
	doc := loadSpec(t)
	for _, op := range doc.operations(t) {
		for _, p := range append(toMaps(doc.Paths[op.Path]["parameters"]), toMaps(op.Raw["parameters"])...) {
			switch p["in"] {
			case "path":
				schema, _ := p["schema"].(map[string]any)
				if schema["type"] != "string" || p["required"] != true {
					t.Errorf("%s %s 路径参数 %v 应为 required string", op.Method, op.Path, p["name"])
				}
			case "header":
				if p["name"] == "Idempotency-Key" {
					schema, _ := p["schema"].(map[string]any)
					if schema["type"] != "string" || !numEqual(schema["maxLength"], 128) {
						t.Errorf("%s %s Idempotency-Key schema = %v", op.Method, op.Path, schema)
					}
					if p["required"] == true {
						t.Errorf("%s %s Idempotency-Key 应为可选请求头", op.Method, op.Path)
					}
				}
			}
		}
	}
	// 写接口中需声明 Idempotency-Key（§5.1）的关键接口。
	for _, key := range []string{"POST /v1/bookings", "POST /v1/bookings/{id}/refund", "POST /v1/admin/bookings/{id}/refund"} {
		if !opHasHeaderParam(doc, key, HeaderIdempotencyKey) {
			t.Errorf("%s 缺少 %s 请求头参数", key, HeaderIdempotencyKey)
		}
	}
	// 请求体 idempotency_key 字段存在。
	createBooking := doc.Components.Schemas["CreateBookingRequest"]
	props, _ := createBooking["properties"].(map[string]any)
	if _, ok := props["idempotency_key"]; !ok {
		t.Error("CreateBookingRequest 缺少 idempotency_key")
	}
	if req := toStrings(createBooking["required"]); containsString(req, "idempotency_key") {
		t.Error("CreateBookingRequest.idempotency_key 应为可选")
	}
}

func opHasHeaderParam(doc *specDoc, key, header string) bool {
	parts := strings.SplitN(key, " ", 2)
	item, ok := doc.Paths[parts[1]]
	if !ok {
		return false
	}
	raw, ok := item[strings.ToLower(parts[0])]
	if !ok {
		return false
	}
	op, _ := raw.(map[string]any)
	for _, p := range toMaps(op["parameters"]) {
		if p["in"] == "header" && p["name"] == header {
			return true
		}
	}
	return false
}

func TestContractAllNonHealthOpsDeclare501(t *testing.T) {
	doc := loadSpec(t)
	for _, op := range doc.operations(t) {
		responses, _ := op.Raw["responses"].(map[string]any)
		if op.Path == "/healthz" {
			if len(responses) != 1 {
				t.Errorf("/healthz responses = %v, want only 200", responses)
			}
			continue
		}
		if op.Path == "/readyz" {
			continue
		}
		if _, ok := responses["501"]; !ok {
			t.Errorf("%s %s 缺少 501 NOT_IMPLEMENTED 占位响应", op.Method, op.Path)
		}
	}
	// /readyz 仅 200 + 503。
	readyOp := doc.Paths["/readyz"][strings.ToLower(http.MethodGet)].(map[string]any)
	readyResp := readyOp["responses"].(map[string]any)
	if len(readyResp) != 2 || readyResp["200"] == nil || readyResp["503"] == nil {
		t.Errorf("/readyz responses = %v, want 200 + 503", readyResp)
	}
}

// ---------- 契约 ↔ 运行时行为：统一错误体 / 401 / 501 / 404 / 400 ----------

func TestContractProtectedOpsReturn401WithoutToken(t *testing.T) {
	doc := loadSpec(t)
	r, _ := newTestRouter(t, nil)
	checked := 0
	for _, op := range doc.operations(t) {
		if isPublicOp(op) {
			continue
		}
		target := samplePath(op)
		w := serve(r, op.Method, target, "{}", nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: status = %d, want 401; body=%s", op.Method, target, w.Code, w.Body.String())
			continue
		}
		env := decodeError(t, w)
		if env.Error.Code != apperr.CodeUnauthenticated {
			t.Errorf("%s %s: code = %s, want UNAUTHENTICATED", op.Method, target, env.Error.Code)
		}
		checked++
	}
	if checked != len(doc.operations(t))-17 {
		t.Errorf("检查的受保护操作数 = %d, want %d", checked, len(doc.operations(t))-17)
	}
	if checked == 0 {
		t.Fatal("未检查任何受保护操作")
	}
}

func TestContractPublicPlaceholderOpsReturn501WithUnifiedError(t *testing.T) {
	doc := loadSpec(t)
	r, _ := newTestRouter(t, nil)
	checked := 0
	for _, op := range doc.operations(t) {
		if !isPublicOp(op) {
			continue
		}
		if op.Path == "/healthz" || op.Path == "/readyz" {
			continue
		}
		target := samplePath(op)
		w := serve(r, op.Method, target, publicSampleBody(op), nil)
		if w.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: status = %d, want 501; body=%s", op.Method, target, w.Code, w.Body.String())
			continue
		}
		env := decodeError(t, w)
		if env.Error.Code != apperr.CodeNotImplemented {
			t.Errorf("%s %s: code = %s, want NOT_IMPLEMENTED", op.Method, target, env.Error.Code)
		}
		checked++
	}
	if checked != 15 {
		t.Errorf("公开占位接口检查数 = %d, want 15", checked)
	}
}

func TestContractAuthenticatedProtectedOpsReachPlaceholder501(t *testing.T) {
	doc := loadSpec(t)
	r, _ := newTestRouter(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{
			"tok": {UserID: "u1", Roles: []string{"platform_admin", "merchant_owner", "customer"}},
		})
	})
	auth := map[string]string{"Authorization": "Bearer tok"}
	for _, op := range doc.operations(t) {
		if isPublicOp(op) {
			continue
		}
		target := samplePath(op)
		w := serve(r, op.Method, target, "{}", auth)
		if w.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: status = %d, want 501; body=%s", op.Method, target, w.Code, w.Body.String())
			continue
		}
		env := decodeError(t, w)
		if env.Error.Code != apperr.CodeNotImplemented {
			t.Errorf("%s %s: code = %s, want NOT_IMPLEMENTED", op.Method, target, env.Error.Code)
		}
	}
}

func TestContractUnknownRouteReturns404Unified(t *testing.T) {
	r, _ := newTestRouter(t, nil)
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "/v1/does-not-exist"},
		{http.MethodPost, "/v1/does-not-exist"},
		{http.MethodGet, "/v2/cities"},
		{http.MethodDelete, "/healthz"},
	} {
		w := serve(r, tc.method, tc.target, "", nil)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s: status = %d, want 404", tc.method, tc.target, w.Code)
			continue
		}
		env := decodeError(t, w)
		if env.Error.Code != apperr.CodeNotFound {
			t.Errorf("%s %s: code = %s, want NOT_FOUND", tc.method, tc.target, env.Error.Code)
		}
	}
}

func TestContractInvalidQueryParamReturns400Unified(t *testing.T) {
	r, _ := newTestRouter(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{"tok": {UserID: "u1"}})
	})
	auth := map[string]string{"Authorization": "Bearer tok"}

	// 非整数 page 参数 → 400 VALIDATION_FAILED + details.fields 含 page。
	w := serve(r, http.MethodGet, "/v1/admin/agent-ledger?page=abc", "", auth)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	env := decodeError(t, w)
	if env.Error.Code != apperr.CodeValidationFailed {
		t.Errorf("code = %s, want VALIDATION_FAILED", env.Error.Code)
	}
	fields, ok := env.Error.Details["fields"].([]any)
	if !ok || len(fields) != 1 {
		t.Fatalf("details.fields = %#v, want 1 item", env.Error.Details["fields"])
	}
	first, _ := fields[0].(map[string]any)
	if first["field"] != "page" || first["message"] == "" {
		t.Errorf("fields[0] = %#v, want field=page 且 message 非空", first)
	}

	// 缺少必填查询参数 → 400 VALIDATION_FAILED + details.fields 含 scope_type。
	w = serve(r, http.MethodDelete, "/v1/admin/pilot-whitelist", "", auth)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	env = decodeError(t, w)
	if env.Error.Code != apperr.CodeValidationFailed {
		t.Errorf("code = %s, want VALIDATION_FAILED", env.Error.Code)
	}
	fields, ok = env.Error.Details["fields"].([]any)
	if !ok || len(fields) != 1 {
		t.Fatalf("details.fields = %#v, want 1 item", env.Error.Details["fields"])
	}
	first, _ = fields[0].(map[string]any)
	if first["field"] != "scope_type" || first["message"] == "" {
		t.Errorf("fields[0] = %#v, want field=scope_type 且 message 非空", first)
	}

	// 缺少必填查询参数（商户核销码查询）→ 400，字段 code。
	w = serve(r, http.MethodGet, "/v1/merchant/redemptions/lookup", "", auth)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	env = decodeError(t, w)
	fields, _ = env.Error.Details["fields"].([]any)
	if len(fields) != 1 || fields[0].(map[string]any)["field"] != "code" {
		t.Errorf("details.fields = %#v, want field=code", env.Error.Details["fields"])
	}
}

func TestContractCopySessionRouteExists(t *testing.T) {
	r, _ := newTestRouter(t, func(d *Deps) {
		d.Auth = stubSessionResolver(map[string]*Session{"tok": {UserID: "u1", Roles: []string{"merchant_owner"}}})
	})
	w := serve(r, http.MethodPost, "/v1/merchant/sessions/copy", "{}", map[string]string{"Authorization": "Bearer tok"})
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("POST /v1/merchant/sessions/copy status = %d, want 501", w.Code)
	}
	if env := decodeError(t, w); env.Error.Code != apperr.CodeNotImplemented {
		t.Errorf("code = %s, want NOT_IMPLEMENTED", env.Error.Code)
	}
}

func TestContractHealthAndReadyRuntimeBodies(t *testing.T) {
	// 健康检查：200 {"status":"ok"}（仅 status 字段）。
	r, _ := newTestRouter(t, nil)
	w := serve(r, http.MethodGet, "/healthz", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", w.Code)
	}
	var health map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &health); err != nil {
		t.Fatalf("/healthz 非 JSON: %v", err)
	}
	if health["status"] != "ok" || len(health) != 1 {
		t.Errorf("/healthz body = %v, want {\"status\":\"ok\"}", health)
	}

	// 就绪检查成功：200 {"status":"ok","checks":{...}}。
	rOK, _ := newTestRouter(t, func(d *Deps) {
		d.ReadyCheck = func(_ context.Context) error { return nil }
	})
	w = serve(rOK, http.MethodGet, "/readyz", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("/readyz(ok) status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var ready map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &ready); err != nil {
		t.Fatalf("/readyz 非 JSON: %v", err)
	}
	if ready["status"] != "ok" {
		t.Errorf("/readyz body.status = %v, want ok", ready["status"])
	}
	if _, ok := ready["checks"].(map[string]any); !ok {
		t.Errorf("/readyz body.checks = %#v, want object", ready["checks"])
	}

	// 就绪检查失败：503 DEPENDENCY_UNAVAILABLE 统一错误体。
	rFail, _ := newTestRouter(t, func(d *Deps) {
		d.ReadyCheck = func(_ context.Context) error { return errors.New("db down") }
	})
	w = serve(rFail, http.MethodGet, "/readyz", "", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz(fail) status = %d, want 503", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.Code != apperr.CodeDependencyUnavailable {
		t.Errorf("/readyz(fail) code = %s, want DEPENDENCY_UNAVAILABLE", env.Error.Code)
	}
	if strings.Contains(w.Body.String(), "db down") {
		t.Errorf("/readyz 错误体泄露底层错误: %s", w.Body.String())
	}
}

func TestContractRequestIDInErrorAndLog(t *testing.T) {
	r, buf := newTestRouter(t, nil)
	req := "req-contract-001"
	w := serve(r, http.MethodGet, "/v1/auth/me", "", map[string]string{HeaderRequestID: req})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	env := decodeError(t, w)
	if env.Error.RequestID != req {
		t.Errorf("error.request_id = %q, want %q", env.Error.RequestID, req)
	}
	if got := w.Header().Get(HeaderRequestID); got != req {
		t.Errorf("X-Request-Id = %q, want %q", got, req)
	}
	// 访问日志为 JSON 行且包含 request_id / route / status / latency_ms。
	var found bool
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("日志不是合法 JSON: %v; line=%s", err, line)
		}
		if entry["msg"] == "http_request" && entry["request_id"] == req {
			found = true
			if entry["route"] != "/v1/auth/me" {
				t.Errorf("log route = %v", entry["route"])
			}
			if entry["status"] != float64(http.StatusUnauthorized) {
				t.Errorf("log status = %v", entry["status"])
			}
			if _, ok := entry["latency_ms"]; !ok {
				t.Error("日志缺少 latency_ms")
			}
		}
	}
	if !found {
		t.Errorf("未在日志中找到 request_id=%s 的 http_request 记录: %s", req, buf.String())
	}
}

// samplePath 将 OpenAPI 路径模板填充为可请求路径，并补齐必填查询参数。
func samplePath(op specOperation) string {
	segments := strings.Split(op.Path, "/")
	for i, seg := range segments {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			segments[i] = "sample"
		}
	}
	path := strings.Join(segments, "/")
	var query []string
	for _, p := range toMaps(op.Raw["parameters"]) {
		if p["in"] == "query" && p["required"] == true {
			name, _ := p["name"].(string)
			query = append(query, name+"=sample")
		}
	}
	if len(query) > 0 {
		path += "?" + strings.Join(query, "&")
	}
	return path
}

// publicSampleBody 仅对声明了 JSON 请求体的公开操作给出合法 JSON 体。
func publicSampleBody(op specOperation) string {
	if _, ok := op.Raw["requestBody"]; ok {
		return "{}"
	}
	return ""
}
