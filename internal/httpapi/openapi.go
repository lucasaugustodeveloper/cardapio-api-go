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
    "/auth/login": {
      "post": {
        "operationId": "login",
        "summary": "Exchange credentials for an access token",
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["email", "password"], "properties": {"email": {"type": "string", "format": "email"}, "password": {"type": "string", "minLength": 12, "maxLength": 128}}}}}},
        "responses": {"200": {"description": "Authenticated", "headers": {"Set-Cookie": {"schema": {"type": "string"}}}, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/LoginResponse"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}}
      }
    },
    "/auth/refresh": {
      "post": {
        "operationId": "refresh",
        "summary": "Rotate the refresh token",
        "security": [{"RefreshCookie": []}],
        "parameters": [{"name": "Origin", "in": "header", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "Rotated", "headers": {"Set-Cookie": {"schema": {"type": "string"}}}, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/LoginResponse"}}}}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}
      }
    },
    "/auth/logout": {
      "post": {
        "operationId": "logout",
        "summary": "Revoke the refresh session",
        "parameters": [{"name": "Origin", "in": "header", "required": true, "schema": {"type": "string"}}],
        "responses": {"204": {"description": "Logged out; refresh cookie cleared"}, "403": {"$ref": "#/components/responses/Forbidden"}}
      }
    },
    "/team-members": {
      "get": {
        "operationId": "listTeamMembers",
        "security": [{"BearerAuth": []}],
        "responses": {
          "200": {"description": "Team members", "content": {"application/json": {"schema": {"type": "array", "items": {"$ref": "#/components/schemas/TeamMember"}}}}},
          "401": {"$ref": "#/components/responses/Unauthorized"},
          "403": {"$ref": "#/components/responses/Forbidden"}
        }
      },
      "post": {
        "operationId": "createTeamMember",
        "security": [{"BearerAuth": []}],
        "requestBody": {
          "required": true,
          "content": {"application/json": {"schema": {"$ref": "#/components/schemas/CreateTeamMember"}}}
        },
        "responses": {
          "201": {
            "description": "Created",
            "content": {"application/json": {"schema": {"$ref": "#/components/schemas/TeamMember"}}}
          },
          "400": {"$ref": "#/components/responses/BadRequest"},
          "401": {"$ref": "#/components/responses/Unauthorized"},
          "403": {"$ref": "#/components/responses/Forbidden"},
          "409": {"$ref": "#/components/responses/Conflict"}
        }
      }
    },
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
      "LoginResponse": {"type": "object", "required": ["accessToken", "tokenType", "expiresIn", "role"], "properties": {"accessToken": {"type": "string"}, "tokenType": {"type": "string", "const": "Bearer"}, "expiresIn": {"type": "integer", "example": 900}, "role": {"type": "string", "enum": ["OWNER", "MANAGER", "WAITER", "KITCHEN"]}}},
      "TeamMember": {"type": "object", "required": ["id", "name", "email", "role", "isActive", "createdAt"], "properties": {"id": {"type": "string", "format": "uuid"}, "name": {"type": "string"}, "email": {"type": "string", "format": "email"}, "role": {"type": "string", "enum": ["MANAGER", "WAITER", "KITCHEN"]}, "isActive": {"type": "boolean"}, "createdAt": {"type": "string", "format": "date-time"}}},
      "CreateTeamMember": {"type": "object", "required": ["name", "email", "password", "role"], "properties": {"name": {"type": "string", "minLength": 1, "maxLength": 120}, "email": {"type": "string", "format": "email"}, "password": {"type": "string", "minLength": 12, "maxLength": 128}, "role": {"type": "string", "enum": ["MANAGER", "WAITER", "KITCHEN"]}}},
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
    "securitySchemes": {
      "BearerAuth": {"type": "http", "scheme": "bearer"},
      "RefreshCookie": {"type": "apiKey", "in": "cookie", "name": "refresh_token"}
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
