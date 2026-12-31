package api

import (
	"encoding/json"
	"net/http"
)

func extEnvelopeSuccess(dataSchemaRef string, withMeta bool) map[string]any {
	props := map[string]any{
		"success": map[string]any{"type": "boolean", "example": true},
		"data":    map[string]any{"$ref": dataSchemaRef},
	}
	if withMeta {
		props["meta"] = map[string]any{"$ref": "#/components/schemas/PageMeta"}
	}
	return map[string]any{
		"type":       "object",
		"required":   []string{"success", "data"},
		"properties": props,
	}
}

func extJSONResponse(desc, schemaRef string, withMeta bool) map[string]any {
	return map[string]any{
		"description": desc,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": extEnvelopeSuccess(schemaRef, withMeta),
			},
		},
	}
}

func extErrorResponse(desc string) map[string]any {
	return map[string]any{
		"description": desc,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/ErrorEnvelope"},
			},
		},
	}
}

func extDefaultErrorResponses() map[string]any {
	return map[string]any{
		"400": map[string]any{"$ref": "#/components/responses/BadRequest"},
		"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
		"403": map[string]any{"$ref": "#/components/responses/Forbidden"},
		"404": map[string]any{"$ref": "#/components/responses/NotFound"},
		"409": map[string]any{"$ref": "#/components/responses/Conflict"},
		"429": map[string]any{"$ref": "#/components/responses/TooManyRequests"},
	}
}

func extOp(summary, tag string, params []map[string]any, bodySchemaRef string, okSchemaRef string, okStatus string, withMeta bool) map[string]any {
	responses := extDefaultErrorResponses()
	responses[okStatus] = extJSONResponse("Success", okSchemaRef, withMeta)
	op := map[string]any{
		"tags":      []string{tag},
		"summary":   summary,
		"responses": responses,
	}
	if len(params) > 0 {
		op["parameters"] = params
	}
	if bodySchemaRef != "" {
		op["requestBody"] = map[string]any{
			"required": true,
			"content": map[string]any{
				"application/json": map[string]any{
					"schema": map[string]any{"$ref": bodySchemaRef},
				},
			},
		}
	}
	return op
}

func extIDParam() []map[string]any {
	return []map[string]any{
		{
			"name":        "id",
			"in":          "path",
			"required":    true,
			"description": "Resource identifier",
			"schema":      map[string]any{"type": "string"},
		},
	}
}

func extPaginationParams() []map[string]any {
	return []map[string]any{
		{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1, "default": 1}},
		{"name": "pageSize", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 50}},
	}
}

// ExternalAPIOpenAPISpec returns the machine-readable OpenAPI 3.1.0 specification for /api/ext/v1/*.
func ExternalAPIOpenAPISpec() map[string]any {
	idParam := extIDParam()
	pageParams := extPaginationParams()

	paths := map[string]any{
		"/api/ext/v1/openapi.json": map[string]any{
			"get": map[string]any{
				"tags":    []string{"Meta"},
				"summary": "Get machine-readable External API OpenAPI 3.1 specification",
				"responses": map[string]any{
					"200": map[string]any{
						"description": "OpenAPI 3.1 JSON document",
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{"type": "object"},
							},
						},
					},
					"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
					"403": map[string]any{"$ref": "#/components/responses/Forbidden"},
				},
			},
		},
		"/api/ext/v1/subscriptions": map[string]any{
			"get":  extOp("List remote subscriptions", "Subscriptions", pageParams, "", "#/components/schemas/SubscriptionList", "200", true),
			"post": extOp("Create a remote subscription", "Subscriptions", nil, "#/components/schemas/SubscriptionCreateRequest", "#/components/schemas/Subscription", "201", false),
		},
		"/api/ext/v1/subscriptions/validate": map[string]any{
			"post": extOp("Validate/fetch an upstream subscription URL without persisting", "Subscriptions", nil, "#/components/schemas/ValidateSubscriptionRequest", "#/components/schemas/GenericObject", "200", false),
		},
		"/api/ext/v1/subscriptions/batch-refresh": map[string]any{
			"post": extOp("Batch refresh remote subscriptions", "Subscriptions", nil, "#/components/schemas/BatchRefreshRequest", "#/components/schemas/GenericObject", "200", false),
		},
		"/api/ext/v1/subscriptions/{id}/refresh": map[string]any{
			"post": extOp("Refresh a single subscription cache & node count", "Subscriptions", idParam, "#/components/schemas/EmptyOrOptionalObject", "#/components/schemas/GenericObject", "200", false),
		},
		"/api/ext/v1/subscriptions/{id}": map[string]any{
			"get":    extOp("Get subscription details by ID", "Subscriptions", idParam, "", "#/components/schemas/Subscription", "200", false),
			"patch":  extOp("Update a subscription", "Subscriptions", idParam, "#/components/schemas/SubscriptionPatchRequest", "#/components/schemas/Subscription", "200", false),
			"delete": extOp("Delete a subscription", "Subscriptions", idParam, "", "#/components/schemas/DeleteResult", "200", false),
		},
		"/api/ext/v1/manual-nodes": map[string]any{
			"get":  extOp("List manual nodes", "ManualNodes", pageParams, "", "#/components/schemas/ManualNodeList", "200", true),
			"post": extOp("Create a manual node", "ManualNodes", nil, "#/components/schemas/ManualNodeCreateRequest", "#/components/schemas/ManualNode", "201", false),
		},
		"/api/ext/v1/manual-nodes/validate": map[string]any{
			"post": extOp("Validate manual node URLs or raw Clash/Sing-box configs", "ManualNodes", nil, "#/components/schemas/ValidateManualNodeRequest", "#/components/schemas/GenericObject", "200", false),
		},
		"/api/ext/v1/manual-nodes/{id}": map[string]any{
			"get":    extOp("Get manual node details by ID", "ManualNodes", idParam, "", "#/components/schemas/ManualNode", "200", false),
			"patch":  extOp("Update a manual node", "ManualNodes", idParam, "#/components/schemas/ManualNodePatchRequest", "#/components/schemas/ManualNode", "200", false),
			"delete": extOp("Delete a manual node", "ManualNodes", idParam, "", "#/components/schemas/DeleteResult", "200", false),
		},
		"/api/ext/v1/profiles": map[string]any{
			"get":  extOp("List subscription profiles", "Profiles", pageParams, "", "#/components/schemas/ProfileList", "200", true),
			"post": extOp("Create a subscription profile", "Profiles", nil, "#/components/schemas/ProfileCreateRequest", "#/components/schemas/Profile", "201", false),
		},
		"/api/ext/v1/profiles/{id}/preview": map[string]any{
			"post": extOp("Preview compiled nodes for a profile", "Profiles", idParam, "#/components/schemas/ProfilePreviewRequest", "#/components/schemas/GenericObject", "200", false),
		},
		"/api/ext/v1/profiles/{id}/refresh": map[string]any{
			"post": extOp("Refresh all upstream sources referenced by a profile", "Profiles", idParam, "#/components/schemas/EmptyOrOptionalObject", "#/components/schemas/GenericObject", "200", false),
		},
		"/api/ext/v1/profiles/{id}/subscriptions": map[string]any{
			"post":   extOp("Attach subscription IDs to a profile", "Profiles", idParam, "#/components/schemas/ProfileSubscriptionRefsRequest", "#/components/schemas/Profile", "200", false),
			"delete": extOp("Detach subscription IDs from a profile", "Profiles", idParam, "#/components/schemas/ProfileSubscriptionRefsRequest", "#/components/schemas/Profile", "200", false),
		},
		"/api/ext/v1/profiles/{id}/manual-nodes": map[string]any{
			"post":   extOp("Attach manual node IDs to a profile", "Profiles", idParam, "#/components/schemas/ProfileManualNodeRefsRequest", "#/components/schemas/Profile", "200", false),
			"delete": extOp("Detach manual node IDs from a profile", "Profiles", idParam, "#/components/schemas/ProfileManualNodeRefsRequest", "#/components/schemas/Profile", "200", false),
		},
		"/api/ext/v1/profiles/{id}/self-hosted-users": map[string]any{
			"post":   extOp("Attach self-hosted user IDs to a profile", "Profiles", idParam, "#/components/schemas/ProfileSelfHostedUserRefsRequest", "#/components/schemas/Profile", "200", false),
			"delete": extOp("Detach self-hosted user IDs from a profile", "Profiles", idParam, "#/components/schemas/ProfileSelfHostedUserRefsRequest", "#/components/schemas/Profile", "200", false),
		},
		"/api/ext/v1/profiles/{id}": map[string]any{
			"get":    extOp("Get profile details by ID", "Profiles", idParam, "", "#/components/schemas/Profile", "200", false),
			"patch":  extOp("Update a profile", "Profiles", idParam, "#/components/schemas/ProfilePatchRequest", "#/components/schemas/Profile", "200", false),
			"delete": extOp("Delete a profile", "Profiles", idParam, "", "#/components/schemas/DeleteResult", "200", false),
		},
	}

	schemas := map[string]any{
		"GenericObject": map[string]any{
			"type":                 "object",
			"additionalProperties": true,
		},
		"EmptyOrOptionalObject": map[string]any{
			"type":                 "object",
			"additionalProperties": true,
		},
		"PageMeta": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"page":      map[string]any{"type": "integer"},
				"pageSize":  map[string]any{"type": "integer"},
				"total":     map[string]any{"type": "integer"},
				"requestId": map[string]any{"type": "string"},
			},
		},
		"ErrorEnvelope": map[string]any{
			"type":     "object",
			"required": []string{"success", "error"},
			"properties": map[string]any{
				"success": map[string]any{"type": "boolean", "example": false},
				"error": map[string]any{
					"type":     "object",
					"required": []string{"code", "message"},
					"properties": map[string]any{
						"code":    map[string]any{"type": "string"},
						"message": map[string]any{"type": "string"},
						"details": map[string]any{"type": "object", "additionalProperties": true},
					},
				},
			},
		},
		"DeleteResult": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":              map[string]any{"type": "string"},
				"updatedProfiles": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Profile"}},
			},
		},
		"Subscription": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":              map[string]any{"type": "string"},
				"name":            map[string]any{"type": "string"},
				"url":             map[string]any{"type": "string"},
				"enabled":         map[string]any{"type": "boolean"},
				"tags":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"exclude":         map[string]any{"type": "string"},
				"include":         map[string]any{"type": "string"},
				"nodeCount":       map[string]any{"type": "integer"},
				"version":         map[string]any{"type": "integer"},
				"customUserAgent": map[string]any{"type": "string"},
			},
			"additionalProperties": true,
		},
		"SubscriptionList": map[string]any{
			"type":  "array",
			"items": map[string]any{"$ref": "#/components/schemas/Subscription"},
		},
		"SubscriptionCreateRequest": map[string]any{
			"type":     "object",
			"required": []string{"url"},
			"properties": map[string]any{
				"name":            map[string]any{"type": "string"},
				"url":             map[string]any{"type": "string"},
				"enabled":         map[string]any{"type": "boolean", "default": true},
				"tags":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"exclude":         map[string]any{"type": "string"},
				"include":         map[string]any{"type": "string"},
				"customUserAgent": map[string]any{"type": "string"},
			},
			"additionalProperties": true,
		},
		"SubscriptionPatchRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":    map[string]any{"type": "string"},
				"url":     map[string]any{"type": "string"},
				"enabled": map[string]any{"type": "boolean"},
				"tags":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"exclude": map[string]any{"type": "string"},
				"include": map[string]any{"type": "string"},
				"version": map[string]any{"type": "integer"},
			},
			"additionalProperties": true,
		},
		"ValidateSubscriptionRequest": map[string]any{
			"type":     "object",
			"required": []string{"url"},
			"properties": map[string]any{
				"url":       map[string]any{"type": "string"},
				"userAgent": map[string]any{"type": "string"},
			},
		},
		"BatchRefreshRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
		},
		"ManualNode": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":        map[string]any{"type": "string"},
				"name":      map[string]any{"type": "string"},
				"url":       map[string]any{"type": "string"},
				"rawFormat": map[string]any{"type": "string"},
				"rawConfig": map[string]any{"type": "object", "additionalProperties": true},
				"enabled":   map[string]any{"type": "boolean"},
				"tags":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"version":   map[string]any{"type": "integer"},
			},
			"additionalProperties": true,
		},
		"ManualNodeList": map[string]any{
			"type":  "array",
			"items": map[string]any{"$ref": "#/components/schemas/ManualNode"},
		},
		"ManualNodeCreateRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":      map[string]any{"type": "string"},
				"url":       map[string]any{"type": "string"},
				"rawFormat": map[string]any{"type": "string"},
				"rawConfig": map[string]any{"type": "object", "additionalProperties": true},
				"enabled":   map[string]any{"type": "boolean", "default": true},
				"tags":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
			"additionalProperties": true,
		},
		"ManualNodePatchRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":      map[string]any{"type": "string"},
				"url":       map[string]any{"type": "string"},
				"rawFormat": map[string]any{"type": "string"},
				"rawConfig": map[string]any{"type": "object", "additionalProperties": true},
				"enabled":   map[string]any{"type": "boolean"},
				"tags":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"version":   map[string]any{"type": "integer"},
			},
			"additionalProperties": true,
		},
		"ValidateManualNodeRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url":       map[string]any{"type": "string"},
				"urls":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"rawFormat": map[string]any{"type": "string"},
				"rawConfig": map[string]any{"type": "object", "additionalProperties": true},
			},
		},
		"Profile": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":                  map[string]any{"type": "string"},
				"name":                map[string]any{"type": "string"},
				"enabled":             map[string]any{"type": "boolean"},
				"subscriptionIds":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"manualNodeIds":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"selfHostedUserIds":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"selfHostedNodeCount": map[string]any{"type": "integer"},
				"tags":                map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"version":             map[string]any{"type": "integer"},
			},
			"additionalProperties": true,
		},
		"ProfileList": map[string]any{
			"type":  "array",
			"items": map[string]any{"$ref": "#/components/schemas/Profile"},
		},
		"ProfileCreateRequest": map[string]any{
			"type":     "object",
			"required": []string{"name"},
			"properties": map[string]any{
				"name":              map[string]any{"type": "string"},
				"enabled":           map[string]any{"type": "boolean", "default": true},
				"subscriptionIds":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"manualNodeIds":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"selfHostedUserIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"tags":              map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
			"additionalProperties": true,
		},
		"ProfilePatchRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":              map[string]any{"type": "string"},
				"enabled":           map[string]any{"type": "boolean"},
				"subscriptionIds":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"manualNodeIds":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"selfHostedUserIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"tags":              map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"version":           map[string]any{"type": "integer"},
			},
			"additionalProperties": true,
		},
		"ProfileSubscriptionRefsRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"subscriptionIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
		},
		"ProfileManualNodeRefsRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"manualNodeIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
		},
		"ProfileSelfHostedUserRefsRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"selfHostedUserIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
		},
		"ProfilePreviewRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"forceRefresh": map[string]any{"type": "boolean"},
				"userAgent":    map[string]any{"type": "string"},
				"target":       map[string]any{"type": "string"},
			},
		},
	}

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "MiHub External API",
			"version":     "1.0.0",
			"description": "Programmatic Bearer-authenticated External API for subscriptions, manual nodes, and profiles.",
		},
		"security": []map[string]any{
			{"bearerAuth": []string{}},
		},
		"paths": paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "Opaque Token",
					"description":  "External API bearer token configured under settings.externalApi.tokens.",
				},
			},
			"responses": map[string]any{
				"BadRequest":      extErrorResponse("Invalid request payload or validation error"),
				"Unauthorized":    extErrorResponse("Missing or invalid Bearer token"),
				"Forbidden":       extErrorResponse("External API disabled or insufficient permissions"),
				"NotFound":        extErrorResponse("Resource not found"),
				"Conflict":        extErrorResponse("Optimistic concurrency version conflict"),
				"TooManyRequests": extErrorResponse("Too many failed authentication attempts"),
			},
			"schemas": schemas,
		},
	}
}

// ExternalAPIOpenAPIJSON encodes ExternalAPIOpenAPISpec deterministically as formatted JSON.
func ExternalAPIOpenAPIJSON() ([]byte, error) {
	b, err := json.MarshalIndent(ExternalAPIOpenAPISpec(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func (rt *Router) extOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	payload, err := ExternalAPIOpenAPIJSON()
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.openapi", err, "Failed to serialize OpenAPI specification")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}
