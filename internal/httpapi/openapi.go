package httpapi

import (
	"net/http"
)

const openAPIDocument = `{
  "openapi": "3.1.0",
  "info": {
    "title": "Cardápio API",
    "version": "0.1.0",
    "description": "HTTP API contract. Routes are published without an /api prefix."
  },
  "paths": {
    "/": {
      "get": {
        "operationId": "getRoot",
        "summary": "API health response",
        "responses": {
          "200": {"description": "API is available", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/RootResponse"}}}},
          "400": {"$ref": "#/components/responses/BadRequest"},
          "401": {"$ref": "#/components/responses/Unauthorized"},
          "403": {"$ref": "#/components/responses/Forbidden"},
          "409": {"$ref": "#/components/responses/Conflict"},
          "422": {"$ref": "#/components/responses/UnprocessableEntity"},
          "429": {"$ref": "#/components/responses/TooManyRequests"}
        }
      }
    }
  },
  "components": {
    "schemas": {
      "RootResponse": {
        "type": "object",
        "required": ["message", "version"],
        "properties": {
          "message": {"type": "string", "example": "Enjoy the silence..."},
          "version": {"type": "string", "example": "0.1.0"}
        }
      },
      "ErrorResponse": {
        "type": "object",
        "required": ["statusCode", "message", "error"],
        "properties": {
          "statusCode": {"type": "integer", "example": 400},
          "message": {"type": "string"},
          "error": {"type": "string"},
          "code": {"type": "string"},
          "unavailableProductIds": {"type": "array", "items": {"type": "string", "format": "uuid"}}
        }
      }
    },
    "responses": {
      "BadRequest": {"description": "Invalid request", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ErrorResponse"}}}},
      "Unauthorized": {"description": "Authentication required", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ErrorResponse"}}}},
      "Forbidden": {"description": "Access denied", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ErrorResponse"}}}},
      "Conflict": {"description": "Conflict", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ErrorResponse"}}}},
      "UnprocessableEntity": {"description": "Value outside allowed range", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ErrorResponse"}}}},
      "TooManyRequests": {"description": "Rate limit exceeded", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ErrorResponse"}}}}
    }
  }
}`

const swaggerUI = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Cardápio API — Swagger UI</title>
<link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui.css"></head>
<body><div id="swagger-ui"></div>
<script src="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui-bundle.js"></script>
<script>window.onload = () => SwaggerUIBundle({url: '/docs-json', dom_id: '#swagger-ui'});</script>
</body></html>`

func openAPIDocumentHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(openAPIDocument))
}

func swaggerUIHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(swaggerUI))
}
