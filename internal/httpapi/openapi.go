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
  "tags": [
    {"name": "auth", "description": "Authentication and team access"},
    {"name": "categories", "description": "Menu categories"},
    {"name": "products", "description": "Menu products"},
    {"name": "orders", "description": "Order creation, tracking and operations"},
    {"name": "tables", "description": "Dining tables and QR tokens"}
  ],
  "paths": {
    "/auth/login": {
      "post": {
        "tags": ["auth"],
        "operationId": "login",
        "summary": "Exchange credentials for an access token",
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["email", "password"], "properties": {"email": {"type": "string", "format": "email"}, "password": {"type": "string", "minLength": 12, "maxLength": 128}}}}}},
        "responses": {"200": {"description": "Authenticated", "headers": {"Set-Cookie": {"schema": {"type": "string"}}}, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/LoginResponse"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}}
      }
    },
    "/auth/refresh": {
      "post": {
        "tags": ["auth"],
        "operationId": "refresh",
        "summary": "Rotate the refresh token",
        "security": [{"RefreshCookie": []}],
        "parameters": [{"name": "Origin", "in": "header", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "Rotated", "headers": {"Set-Cookie": {"schema": {"type": "string"}}}, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/LoginResponse"}}}}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}
      }
    },
    "/auth/logout": {
      "post": {
        "tags": ["auth"],
        "operationId": "logout",
        "summary": "Revoke the refresh session",
        "security": [{"RefreshCookie": []}],
        "parameters": [{"name": "Origin", "in": "header", "required": true, "schema": {"type": "string"}}],
        "responses": {"204": {"description": "Logged out; refresh cookie cleared"}, "403": {"$ref": "#/components/responses/Forbidden"}}
      }
    },
    "/team-members": {
      "get": {
        "tags": ["auth"],
        "operationId": "listTeamMembers",
        "security": [{"BearerAuth": []}],
        "responses": {
          "200": {"description": "Team members", "content": {"application/json": {"schema": {"type": "array", "items": {"$ref": "#/components/schemas/TeamMember"}}}}},
          "401": {"$ref": "#/components/responses/Unauthorized"},
          "403": {"$ref": "#/components/responses/Forbidden"}
        }
      },
      "post": {
        "tags": ["auth"],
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
    "/categories": {
      "get": {"tags": ["categories"], "operationId": "listCategories", "responses": {"200": {"description": "Categories"}}},
      "post": {"tags": ["categories"], "operationId": "createCategory", "security": [{"BearerAuth": []}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/CategoryInput"}}}}, "responses": {"201": {"description": "Created"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}}
    },
    "/categories/{id}": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["categories"], "operationId": "getCategory", "responses": {"200": {"description": "Category"}, "404": {"description": "Not found"}}},
      "put": {"tags": ["categories"], "operationId": "updateCategory", "security": [{"BearerAuth": []}], "responses": {"200": {"description": "Updated"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Not found"}}},
      "delete": {"tags": ["categories"], "operationId": "deleteCategory", "security": [{"BearerAuth": []}], "responses": {"204": {"description": "Deleted"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Not found"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/products": {
      "get": {"tags": ["products"], "operationId": "listProducts", "parameters": [{"name": "name", "in": "query", "schema": {"type": "string"}}, {"name": "categoryId", "in": "query", "schema": {"type": "string", "format": "uuid"}}, {"name": "available", "in": "query", "schema": {"type": "boolean"}}, {"name": "deleted", "in": "query", "schema": {"type": "boolean"}}, {"name": "page", "in": "query", "schema": {"type": "integer", "minimum": 1, "default": 1}}, {"name": "limit", "in": "query", "schema": {"type": "integer", "minimum": 1, "maximum": 20, "default": 20}}], "responses": {"200": {"description": "Product page"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}},
      "post": {"tags": ["products"], "operationId": "createProduct", "security": [{"BearerAuth": []}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ProductInput"}}}}, "responses": {"201": {"description": "Created"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}}
    },
    "/products/{id}": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["products"], "operationId": "getProduct", "responses": {"200": {"description": "Product"}, "404": {"description": "Not found"}}},
      "put": {"tags": ["products"], "operationId": "updateProduct", "security": [{"BearerAuth": []}], "responses": {"200": {"description": "Updated"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Not found"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}},
      "delete": {"tags": ["products"], "operationId": "deleteProduct", "security": [{"BearerAuth": []}], "responses": {"204": {"description": "Soft deleted"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Not found"}}}
    },
    "/tables/resolve/{token}": {
      "parameters": [{"name": "token", "in": "path", "required": true, "schema": {"type": "string"}}],
      "get": {"tags": ["tables"], "operationId": "resolveTableQR", "responses": {"200": {"description": "Active table label", "content": {"application/json": {"schema": {"type": "object", "required": ["label"], "properties": {"label": {"type": "string"}}}}}}, "404": {"description": "Table not found"}}}
    },
    "/tables": {
      "get": {"tags": ["tables"], "operationId": "listTables", "security": [{"BearerAuth": []}], "parameters": [{"name": "active", "in": "query", "schema": {"type": "boolean"}}, {"name": "from", "in": "query", "schema": {"type": "string", "format": "date-time"}}, {"name": "to", "in": "query", "schema": {"type": "string", "format": "date-time"}}], "responses": {"200": {"description": "Tables"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}},
      "post": {"tags": ["tables"], "operationId": "createTable", "security": [{"BearerAuth": []}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["label"], "properties": {"label": {"type": "string", "minLength": 1, "maxLength": 120}}}}}}, "responses": {"201": {"description": "Created with a relative menu URL"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}}
    },
    "/tables/{tableId}/orders": {
      "parameters": [{"name": "tableId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["tables"], "operationId": "listActiveTableOrders", "security": [{"BearerAuth": []}], "description": "OWNER, MANAGER and WAITER can view non-cancelled orders from the active account, including pending orders.", "responses": {"200": {"description": "Active account orders and their total snapshots"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "No active account"}}}
    },
    "/tables/{tableId}/orders/send-to-kitchen": {
      "parameters": [{"name": "tableId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "sendActiveTableOrdersToKitchen", "security": [{"BearerAuth": []}], "description": "OWNER, MANAGER and WAITER approve all pending orders in one transaction and receive the affected count.", "responses": {"200": {"description": "Batch result with affectedCount"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "No active account"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/tables/{tableId}/orders/cancel": {
      "parameters": [{"name": "tableId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "cancelActiveTableOrders", "security": [{"BearerAuth": []}], "description": "OWNER, MANAGER and WAITER cancel all pending and sent orders in one transaction and receive the affected count.", "responses": {"200": {"description": "Batch result with affectedCount"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "No active account"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/tables/account-close-requests": {
      "get": {"tags": ["tables"], "operationId": "listAccountCloseRequests", "security": [{"BearerAuth": []}], "description": "WAITER only. Lists table accounts waiting for final close.", "responses": {"200": {"description": "Accounts waiting for close"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}}
    },
    "/tables/{tableId}/account": {
      "parameters": [{"name": "tableId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["tables"], "operationId": "getActiveTableAccount", "security": [{"BearerAuth": []}], "description": "WAITER only. Returns the active visit total, visible orders and totals grouped by participant ID.", "responses": {"200": {"description": "Operational account"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "No active account"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}}
    },
    "/tables/{tableId}/account/close": {
      "parameters": [{"name": "tableId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "closeRequestedTableAccount", "security": [{"BearerAuth": []}], "description": "WAITER only. Closes a requested account, freezes its total and releases the table.", "responses": {"204": {"description": "Account closed"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "No active account"}, "409": {"$ref": "#/components/responses/Conflict"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}}
    },
    "/tables/{id}/deactivate": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "patch": {"tags": ["tables"], "operationId": "deactivateTable", "security": [{"BearerAuth": []}], "responses": {"204": {"description": "Deactivated"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Not found"}}}
    },
    "/tables/{id}/qr-token": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "patch": {"tags": ["tables"], "operationId": "rotateTableQRToken", "security": [{"BearerAuth": []}], "responses": {"200": {"description": "New relative menu URL"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Not found"}}}
    },
    "/tables/{id}": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "delete": {"tags": ["tables"], "operationId": "deleteTable", "security": [{"BearerAuth": []}], "responses": {"204": {"description": "Soft deleted and QR token revoked"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Not found"}}}
    },
    "/table-order-sessions": {
      "post": {"tags": ["tables"], "operationId": "joinTableOrderSession", "summary": "Join or create the open table visit", "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["tableToken", "name"], "properties": {"tableToken": {"type": "string"}, "name": {"type": "string", "minLength": 1, "maxLength": 120}}}}}}, "responses": {"201": {"description": "Joined with one-time participant token"}, "400": {"$ref": "#/components/responses/BadRequest"}, "404": {"description": "Table not found"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/table-order-sessions/{sessionId}": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["tables"], "operationId": "getTableOrderSession", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "Shared session, active participants, baskets, orders, revision and basket total", "headers": {"ETag": {"schema": {"type": "string"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "404": {"description": "Session not found"}}}
    },
    "/table-order-sessions/{sessionId}/items": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "upsertBasketItem", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}, {"name": "If-Match", "in": "header", "required": true, "description": "Current session revision as a quoted ETag", "schema": {"type": "string", "pattern": "^\\\"[0-9]+\\\"$"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["productId", "quantity"], "properties": {"productId": {"type": "string", "format": "uuid"}, "quantity": {"type": "integer", "minimum": 1, "maximum": 99}, "observation": {"type": "string", "maxLength": 500}}}}}}, "responses": {"200": {"description": "Basket item upserted with the new revision", "headers": {"ETag": {"schema": {"type": "string"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/table-order-sessions/{sessionId}/participants/me/observation": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "put": {"tags": ["tables"], "operationId": "setParticipantObservation", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}, {"name": "If-Match", "in": "header", "required": true, "schema": {"type": "string"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["observation"], "properties": {"observation": {"type": "string", "maxLength": 500}}}}}}, "responses": {"200": {"description": "Observation updated or cleared", "headers": {"ETag": {"schema": {"type": "string"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/table-order-sessions/{sessionId}/items/{itemId}": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "itemId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "delete": {"tags": ["tables"], "operationId": "removeBasketItem", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}, {"name": "If-Match", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "Basket item removed", "headers": {"ETag": {"schema": {"type": "string"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "404": {"description": "Basket item not found"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/table-order-sessions/{sessionId}/leave": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "leaveTableOrderSession", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}, {"name": "If-Match", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "Participant deactivated and basket cleared", "headers": {"ETag": {"schema": {"type": "string"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/table-order-sessions/{sessionId}/orders": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "sendParticipantBasket", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}, {"name": "If-Match", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"201": {"description": "Individual order with one-time tracking token", "headers": {"ETag": {"schema": {"type": "string"}}}, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/SentTableOrder"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "409": {"$ref": "#/components/responses/Conflict"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}}
    },
    "/table-order-sessions/{sessionId}/confirm": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "confirmParticipantBasket", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}, {"name": "If-Match", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"201": {"description": "Same result as basket send with confirmed:true", "headers": {"ETag": {"schema": {"type": "string"}}}, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ConfirmedTableOrder"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "409": {"$ref": "#/components/responses/Conflict"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}}
    },
    "/table-order-sessions/{sessionId}/account": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["tables"], "operationId": "getParticipantTableAccount", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}], "description": "Returns the visit account to its participant, including after close. Total includes all non-cancelled orders; orders contains only non-cancelled orders approved by a WAITER.", "responses": {"200": {"description": "Participant account"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "404": {"description": "Session not found"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}}
    },
    "/table-order-sessions/{sessionId}/close-request": {
      "parameters": [{"name": "sessionId", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["tables"], "operationId": "requestParticipantAccountClose", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}], "description": "Requires all active participant baskets to be empty and blocks further order sends.", "responses": {"200": {"description": "Close requested"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "404": {"description": "Session not found"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/orders": {
      "get": {"tags": ["orders"], "operationId": "listOrders", "security": [{"BearerAuth": []}], "responses": {"200": {"description": "Operational queue visible to the authenticated profile"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}},
      "post": {"tags": ["orders"], "operationId": "createOrder", "summary": "Create a public standalone order", "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/CreateOrder"}}}}, "responses": {"201": {"description": "Created with one-time tracking token", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/CreatedOrder"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "409": {"$ref": "#/components/responses/Conflict"}, "422": {"$ref": "#/components/responses/UnprocessableEntity"}}}
    },
    "/orders/summary": {
      "get": {"tags": ["orders"], "operationId": "getOrdersSummary", "security": [{"BearerAuth": []}], "parameters": [{"name": "from", "in": "query", "schema": {"type": "string", "format": "date-time"}}, {"name": "to", "in": "query", "schema": {"type": "string", "format": "date-time"}}], "responses": {"200": {"description": "Global queue counts and period metrics", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/OrdersSummary"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}}
    },
    "/orders/approvals/summary": {
      "get": {"tags": ["orders"], "operationId": "getOrderApprovalsSummary", "security": [{"BearerAuth": []}], "parameters": [{"name": "from", "in": "query", "schema": {"type": "string", "format": "date-time"}}, {"name": "to", "in": "query", "schema": {"type": "string", "format": "date-time"}}], "responses": {"200": {"description": "Approval counts grouped by WAITER", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ApprovalsSummary"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}}}
    },
    "/orders/{id}": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["orders"], "operationId": "getOrder", "security": [{"BearerAuth": []}], "responses": {"200": {"description": "Order detail visible to the authenticated profile", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Order"}}}}, "401": {"$ref": "#/components/responses/Unauthorized"}, "404": {"description": "Not found"}}}
    },
    "/orders/{id}/tracking": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {"tags": ["orders"], "operationId": "trackOrder", "security": [{"OrderTrackingToken": []}], "parameters": [{"name": "X-Order-Tracking-Token", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "Order tracking details", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Order"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}}}
    },
    "/orders/{id}/participant-cancellation": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "post": {"tags": ["orders"], "operationId": "cancelOrderByParticipant", "security": [{"TableParticipantToken": []}], "parameters": [{"name": "X-Table-Participant-Token", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "Order cancelled before preparation starts", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Order"}}}}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/orders/{id}/status": {
      "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "patch": {"tags": ["orders"], "operationId": "transitionOrder", "security": [{"BearerAuth": []}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/OrderStatusUpdate"}}}}, "responses": {"200": {"description": "Order status changed"}, "400": {"$ref": "#/components/responses/BadRequest"}, "401": {"$ref": "#/components/responses/Unauthorized"}, "403": {"$ref": "#/components/responses/Forbidden"}, "404": {"description": "Order not found"}, "409": {"$ref": "#/components/responses/Conflict"}}}
    },
    "/": {
      "get": {
        "tags": ["auth"],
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
      "CategoryInput": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string", "minLength": 1, "maxLength": 120}}},
      "Category": {"type": "object", "required": ["id", "name", "products", "createdAt", "updatedAt"], "properties": {"id": {"type": "string", "format": "uuid"}, "name": {"type": "string"}, "products": {"type": "array", "items": {"$ref": "#/components/schemas/Product"}}, "createdAt": {"type": "string", "format": "date-time"}, "updatedAt": {"type": "string", "format": "date-time"}}},
      "ProductInput": {"type": "object", "required": ["name", "price", "categoryId"], "properties": {"name": {"type": "string", "minLength": 1, "maxLength": 120}, "description": {"type": "string", "nullable": true}, "price": {"type": "number", "exclusiveMinimum": 0, "multipleOf": 0.01}, "available": {"type": "boolean", "default": true}, "categoryId": {"type": "string", "format": "uuid"}}},
      "ProductUpdate": {"type": "object", "minProperties": 1, "properties": {"name": {"type": "string", "minLength": 1, "maxLength": 120}, "description": {"type": "string", "nullable": true}, "price": {"type": "number", "exclusiveMinimum": 0, "multipleOf": 0.01}, "available": {"type": "boolean"}, "categoryId": {"type": "string", "format": "uuid"}}},
      "Product": {"type": "object", "required": ["id", "name", "price", "available", "categoryId", "category", "createdAt", "updatedAt"], "properties": {"id": {"type": "string", "format": "uuid"}, "name": {"type": "string"}, "description": {"type": "string", "nullable": true}, "price": {"type": "number", "example": 12.34}, "available": {"type": "boolean"}, "categoryId": {"type": "string", "format": "uuid"}, "category": {"$ref": "#/components/schemas/CategorySummary"}, "deletedAt": {"type": "string", "format": "date-time", "nullable": true}, "createdAt": {"type": "string", "format": "date-time"}, "updatedAt": {"type": "string", "format": "date-time"}}},
      "CategorySummary": {"type": "object", "required": ["id", "name"], "properties": {"id": {"type": "string", "format": "uuid"}, "name": {"type": "string"}}},
      "ProductPage": {"type": "object", "required": ["items", "meta"], "properties": {"items": {"type": "array", "items": {"$ref": "#/components/schemas/Product"}}, "meta": {"$ref": "#/components/schemas/PageMeta"}}},
      "PageMeta": {"type": "object", "required": ["page", "limit", "totalItems", "hasNextPage"], "properties": {"page": {"type": "integer"}, "limit": {"type": "integer"}, "totalItems": {"type": "integer"}, "hasNextPage": {"type": "boolean"}}},
      "CreateOrder": {"type": "object", "required": ["customerName", "items"], "properties": {"customerName": {"type": "string", "minLength": 1, "maxLength": 120}, "items": {"type": "array", "minItems": 1, "maxItems": 50, "items": {"$ref": "#/components/schemas/CreateOrderItem"}}}},
      "CreateOrderItem": {"type": "object", "required": ["productId", "quantity"], "properties": {"productId": {"type": "string", "format": "uuid"}, "quantity": {"type": "integer", "minimum": 1, "maximum": 99}}},
      "OrderStatusUpdate": {"type": "object", "required": ["status"], "properties": {"status": {"type": "string", "enum": ["SENT_TO_KITCHEN", "PREPARING", "READY", "DELIVERED", "CANCELLED"]}}},
      "CreatedOrder": {"allOf": [{"$ref": "#/components/schemas/Order"}, {"type": "object", "required": ["trackingToken"], "properties": {"trackingToken": {"type": "string"}}}]},
      "SentTableOrder": {"allOf": [{"$ref": "#/components/schemas/CreatedOrder"}, {"type": "object", "required": ["revision"], "properties": {"revision": {"type": "integer", "minimum": 0}}}]},
      "ConfirmedTableOrder": {"allOf": [{"$ref": "#/components/schemas/SentTableOrder"}, {"type": "object", "required": ["confirmed"], "properties": {"confirmed": {"type": "boolean", "const": true}}}]},
      "Order": {"type": "object", "required": ["id", "status", "subtotalCents", "totalCents", "createdAt", "updatedAt", "items"], "properties": {"id": {"type": "string", "format": "uuid"}, "customerName": {"type": "string", "maxLength": 120}, "status": {"type": "string", "enum": ["PENDING_WAITRESS", "SENT_TO_KITCHEN", "PREPARING", "READY", "DELIVERED", "CANCELLED"]}, "subtotalCents": {"type": "integer", "minimum": 0, "maximum": 2147483647}, "totalCents": {"type": "integer", "minimum": 0, "maximum": 2147483647}, "createdAt": {"type": "string", "format": "date-time"}, "updatedAt": {"type": "string", "format": "date-time"}, "items": {"type": "array", "items": {"$ref": "#/components/schemas/OrderItem"}}}},
      "OrderItem": {"type": "object", "required": ["id", "productId", "productName", "unitPriceCents", "quantity", "lineTotalCents"], "properties": {"id": {"type": "string", "format": "uuid"}, "productId": {"type": "string", "format": "uuid"}, "productName": {"type": "string"}, "unitPriceCents": {"type": "integer", "minimum": 1, "maximum": 2147483647}, "quantity": {"type": "integer", "minimum": 1, "maximum": 99}, "lineTotalCents": {"type": "integer", "minimum": 1, "maximum": 2147483647}, "participantName": {"type": "string"}, "observation": {"type": "string", "maxLength": 500}}},
      "OrdersSummary": {"type": "object", "required": ["from", "to", "totalOrders", "pendingApprovalCount", "waitingForPreparationCount", "preparingCount", "averageApprovalWaitMs", "averageKitchenQueueWaitMs", "averagePreparationDurationMs"], "properties": {"from": {"type": "string", "format": "date-time"}, "to": {"type": "string", "format": "date-time"}, "totalOrders": {"type": "integer"}, "pendingApprovalCount": {"type": "integer"}, "waitingForPreparationCount": {"type": "integer"}, "preparingCount": {"type": "integer"}, "averageApprovalWaitMs": {"type": "number", "nullable": true}, "averageKitchenQueueWaitMs": {"type": "number", "nullable": true}, "averagePreparationDurationMs": {"type": "number", "nullable": true}}},
      "ApprovalsSummary": {"type": "object", "required": ["items"], "properties": {"items": {"type": "array", "items": {"$ref": "#/components/schemas/WaiterApprovalCount"}}}},
      "WaiterApprovalCount": {"type": "object", "required": ["waiterId", "waiterName", "approvalCount"], "properties": {"waiterId": {"type": "string", "format": "uuid"}, "waiterName": {"type": "string"}, "approvalCount": {"type": "integer"}}},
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
      "BearerAuth": {"type": "http", "scheme": "bearer", "bearerFormat": "JWT"},
      "RefreshCookie": {"type": "apiKey", "in": "cookie", "name": "refresh_token"},
      "OrderTrackingToken": {"type": "apiKey", "in": "header", "name": "X-Order-Tracking-Token"},
      "TableParticipantToken": {"type": "apiKey", "in": "header", "name": "X-Table-Participant-Token"}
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
