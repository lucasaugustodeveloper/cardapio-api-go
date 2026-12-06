CREATE TABLE "User" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "name" TEXT NOT NULL CHECK (length(btrim("name")) BETWEEN 1 AND 120),
    "email" TEXT NOT NULL,
    "passwordHash" TEXT NOT NULL,
    "role" TEXT NOT NULL,
    "isActive" BOOLEAN NOT NULL DEFAULT TRUE,
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "updatedAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT users_email_unique UNIQUE ("email"),
    CONSTRAINT users_role_check CHECK ("role" IN ('OWNER', 'MANAGER', 'WAITER', 'KITCHEN'))
);

CREATE TABLE "RefreshTokenFamily" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "userId" UUID NOT NULL REFERENCES "User" ("id") ON DELETE CASCADE,
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "absoluteExpiresAt" TIMESTAMPTZ NOT NULL,
    "revokedAt" TIMESTAMPTZ,
    CHECK ("absoluteExpiresAt" > "createdAt")
);

CREATE TABLE "RefreshToken" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "familyId" UUID NOT NULL REFERENCES "RefreshTokenFamily" ("id") ON DELETE CASCADE,
    "tokenHash" BYTEA NOT NULL UNIQUE CHECK (octet_length("tokenHash") = 32),
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "expiresAt" TIMESTAMPTZ NOT NULL,
    "usedAt" TIMESTAMPTZ,
    "revokedAt" TIMESTAMPTZ,
    CHECK ("expiresAt" > "createdAt")
);

CREATE TABLE "Category" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "name" TEXT NOT NULL CHECK (length(btrim("name")) > 0),
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "updatedAt" TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE "Product" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "categoryId" UUID NOT NULL,
    "name" TEXT NOT NULL CHECK (length(btrim("name")) > 0),
    "description" TEXT,
    "priceCents" INTEGER NOT NULL CHECK ("priceCents" BETWEEN 1 AND 2147483647),
    "available" BOOLEAN NOT NULL DEFAULT TRUE,
    "deletedAt" TIMESTAMPTZ,
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "updatedAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT products_category_id_fkey FOREIGN KEY ("categoryId") REFERENCES "Category" ("id") ON DELETE RESTRICT
);

CREATE TABLE "DiningTable" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "label" TEXT NOT NULL CHECK (length(btrim("label")) BETWEEN 1 AND 120),
    "active" BOOLEAN NOT NULL DEFAULT TRUE,
    "qrTokenHash" BYTEA NOT NULL UNIQUE CHECK (octet_length("qrTokenHash") = 32),
    "deletedAt" TIMESTAMPTZ,
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "updatedAt" TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE "TableAccount" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "tableId" UUID NOT NULL REFERENCES "DiningTable" ("id") ON DELETE RESTRICT,
    "status" TEXT NOT NULL DEFAULT 'OPEN' CHECK ("status" IN ('OPEN', 'CLOSE_REQUESTED', 'CLOSED')),
    "finalTotalCents" BIGINT CHECK ("finalTotalCents" >= 0),
    "closedByUserId" UUID REFERENCES "User" ("id") ON DELETE SET NULL,
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "closeRequestedAt" TIMESTAMPTZ,
    "closedAt" TIMESTAMPTZ,
    CHECK (("status" = 'CLOSED') = ("closedAt" IS NOT NULL)),
    CHECK ("status" <> 'CLOSED' OR "finalTotalCents" IS NOT NULL),
    CHECK (("status" = 'CLOSED') = ("closedByUserId" IS NOT NULL))
);

CREATE TABLE "TableOrderSession" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "tableId" UUID NOT NULL REFERENCES "DiningTable" ("id") ON DELETE RESTRICT,
    "accountId" UUID NOT NULL REFERENCES "TableAccount" ("id") ON DELETE RESTRICT,
    "isActive" BOOLEAN NOT NULL DEFAULT TRUE,
    "revision" INTEGER NOT NULL DEFAULT 0 CHECK ("revision" >= 0),
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "closedAt" TIMESTAMPTZ,
    CHECK ("isActive" = ("closedAt" IS NULL))
);

CREATE TABLE "TableOrderParticipant" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "sessionId" UUID NOT NULL REFERENCES "TableOrderSession" ("id") ON DELETE RESTRICT,
    "name" TEXT NOT NULL CHECK (length(btrim("name")) BETWEEN 1 AND 120),
    "observation" TEXT CHECK ("observation" IS NULL OR length("observation") <= 500),
    "tokenHash" BYTEA NOT NULL UNIQUE CHECK (octet_length("tokenHash") = 32),
    "isActive" BOOLEAN NOT NULL DEFAULT TRUE,
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "leftAt" TIMESTAMPTZ,
    CHECK ("isActive" = ("leftAt" IS NULL))
);

CREATE TABLE "TableOrderItem" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "participantId" UUID NOT NULL REFERENCES "TableOrderParticipant" ("id") ON DELETE RESTRICT,
    "productId" UUID NOT NULL REFERENCES "Product" ("id") ON DELETE RESTRICT,
    "quantity" INTEGER NOT NULL CHECK ("quantity" BETWEEN 1 AND 99),
    "observation" TEXT CHECK ("observation" IS NULL OR length("observation") <= 500),
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "updatedAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT table_order_items_participant_product_unique UNIQUE ("participantId", "productId")
);

CREATE TABLE "Order" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "tableId" UUID REFERENCES "DiningTable" ("id") ON DELETE RESTRICT,
    "accountId" UUID REFERENCES "TableAccount" ("id") ON DELETE RESTRICT,
    "sessionId" UUID REFERENCES "TableOrderSession" ("id") ON DELETE RESTRICT,
    "participantId" UUID REFERENCES "TableOrderParticipant" ("id") ON DELETE SET NULL,
    "customerName" TEXT CHECK ("customerName" IS NULL OR length(btrim("customerName")) BETWEEN 1 AND 120),
    "status" TEXT NOT NULL DEFAULT 'PENDING_WAITRESS' CHECK ("status" IN ('PENDING_WAITRESS', 'SENT_TO_KITCHEN', 'PREPARING', 'READY', 'DELIVERED', 'CANCELLED')),
    "subtotalCents" INTEGER NOT NULL CHECK ("subtotalCents" BETWEEN 0 AND 2147483647),
    "totalCents" INTEGER NOT NULL CHECK ("totalCents" BETWEEN 0 AND 2147483647),
    "trackingTokenHash" BYTEA NOT NULL UNIQUE CHECK (octet_length("trackingTokenHash") = 32),
    "approvedByUserId" UUID REFERENCES "User" ("id") ON DELETE SET NULL,
    "approvedByRole" TEXT CHECK ("approvedByRole" IS NULL OR "approvedByRole" IN ('OWNER', 'MANAGER', 'WAITER')),
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "updatedAt" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "approvedAt" TIMESTAMPTZ,
    "preparingAt" TIMESTAMPTZ,
    "readyAt" TIMESTAMPTZ,
    "deliveredAt" TIMESTAMPTZ,
    "cancelledAt" TIMESTAMPTZ,
    CHECK (("approvedByUserId" IS NULL) = ("approvedAt" IS NULL)),
    CHECK (("approvedByRole" IS NULL) = ("approvedAt" IS NULL)),
    CHECK (("tableId" IS NULL) = ("accountId" IS NULL)),
    CHECK (("sessionId" IS NULL) = ("participantId" IS NULL))
);

CREATE TABLE "OrderItem" (
    "id" UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    "orderId" UUID NOT NULL REFERENCES "Order" ("id") ON DELETE CASCADE,
    "productId" UUID REFERENCES "Product" ("id") ON DELETE SET NULL,
    "productName" TEXT NOT NULL CHECK (length(btrim("productName")) > 0),
    "unitPriceCents" INTEGER NOT NULL CHECK ("unitPriceCents" BETWEEN 1 AND 2147483647),
    "quantity" INTEGER NOT NULL CHECK ("quantity" BETWEEN 1 AND 99),
    "lineTotalCents" INTEGER NOT NULL CHECK ("lineTotalCents" BETWEEN 1 AND 2147483647),
    "participantId" UUID REFERENCES "TableOrderParticipant" ("id") ON DELETE SET NULL,
    "participantName" TEXT,
    "observation" TEXT CHECK ("observation" IS NULL OR length("observation") <= 500),
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX refresh_token_families_user_id_idx ON "RefreshTokenFamily" ("userId");
CREATE INDEX refresh_tokens_family_id_idx ON "RefreshToken" ("familyId");
CREATE INDEX products_category_id_idx ON "Product" ("categoryId");
CREATE INDEX products_available_deleted_at_idx ON "Product" ("available", "deletedAt");
CREATE INDEX dining_tables_active_deleted_at_idx ON "DiningTable" ("active", "deletedAt");
CREATE INDEX table_accounts_table_status_idx ON "TableAccount" ("tableId", "status");
CREATE UNIQUE INDEX table_accounts_one_active_per_table ON "TableAccount" ("tableId") WHERE "status" IN ('OPEN', 'CLOSE_REQUESTED');
CREATE INDEX table_order_sessions_account_id_idx ON "TableOrderSession" ("accountId");
CREATE UNIQUE INDEX table_order_sessions_one_active_per_table ON "TableOrderSession" ("tableId") WHERE "isActive";
CREATE INDEX table_order_participants_session_active_idx ON "TableOrderParticipant" ("sessionId", "isActive");
CREATE INDEX table_order_items_product_id_idx ON "TableOrderItem" ("productId");
CREATE INDEX orders_status_created_at_idx ON "Order" ("status", "createdAt");
CREATE INDEX orders_table_account_id_idx ON "Order" ("tableId", "accountId");
CREATE INDEX orders_session_id_idx ON "Order" ("sessionId");
CREATE INDEX orders_approved_by_user_id_idx ON "Order" ("approvedByUserId");
CREATE INDEX order_items_order_id_idx ON "OrderItem" ("orderId");
