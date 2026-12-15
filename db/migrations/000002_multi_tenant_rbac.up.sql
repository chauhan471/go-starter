-- Multi-tenant RBAC schema: tenants, users, tenant_users, roles, permissions,
-- role_permissions, user_roles, refresh_tokens, and audit_logs.

CREATE TABLE tenants (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       VARCHAR(150) NOT NULL,
    code       VARCHAR(64)  NOT NULL,
    status     VARCHAR(20)  NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_tenants_code UNIQUE (code)
);

CREATE INDEX idx_tenants_status_created_at
    ON tenants (status, created_at DESC);

CREATE TABLE users (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email             VARCHAR(255) NOT NULL,
    password_hash     TEXT         NOT NULL,
    full_name         VARCHAR(150) NOT NULL,
    is_platform_admin BOOLEAN      NOT NULL DEFAULT FALSE,
    deleted_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_users_email UNIQUE (email)
);

CREATE INDEX idx_users_active_email
    ON users (LOWER(email))
    WHERE deleted_at IS NULL;

CREATE TABLE tenant_users (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status     VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_tenant_users_tenant_user UNIQUE (tenant_id, user_id)
);

CREATE INDEX idx_tenant_users_active_list
    ON tenant_users (tenant_id, status, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_tenant_users_user_active
    ON tenant_users (user_id, tenant_id)
    WHERE deleted_at IS NULL;

CREATE TABLE roles (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID         NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name        VARCHAR(100) NOT NULL,
    description TEXT         NOT NULL DEFAULT '',
    is_system   BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_roles_tenant_name UNIQUE (tenant_id, name),
    CONSTRAINT uq_roles_id_tenant   UNIQUE (id, tenant_id)
);

CREATE INDEX idx_roles_tenant_created_at
    ON roles (tenant_id, created_at DESC);

CREATE TABLE permissions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    resource    VARCHAR(64)  NOT NULL,
    action      VARCHAR(64)  NOT NULL,
    code        VARCHAR(130) NOT NULL,
    description TEXT         NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_permissions_code            UNIQUE (code),
    CONSTRAINT uq_permissions_resource_action UNIQUE (resource, action)
);

CREATE INDEX idx_permissions_resource_action
    ON permissions (resource, action);

CREATE TABLE role_permissions (
    tenant_id     UUID        NOT NULL,
    role_id       UUID        NOT NULL,
    permission_id UUID        NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (role_id, permission_id),
    CONSTRAINT fk_role_permissions_role_tenant
        FOREIGN KEY (role_id, tenant_id) REFERENCES roles(id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX idx_role_permissions_tenant_role
    ON role_permissions (tenant_id, role_id);

CREATE TABLE user_roles (
    tenant_id  UUID        NOT NULL,
    user_id    UUID        NOT NULL,
    role_id    UUID        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, user_id, role_id),
    CONSTRAINT fk_user_roles_tenant_user
        FOREIGN KEY (tenant_id, user_id) REFERENCES tenant_users(tenant_id, user_id) ON DELETE CASCADE,
    CONSTRAINT fk_user_roles_role_tenant
        FOREIGN KEY (role_id, tenant_id) REFERENCES roles(id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX idx_user_roles_tenant_user
    ON user_roles (tenant_id, user_id);

CREATE INDEX idx_user_roles_tenant_role
    ON user_roles (tenant_id, role_id);

CREATE TABLE refresh_tokens (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id        UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash     VARCHAR(64) NOT NULL,
    expires_at     TIMESTAMPTZ NOT NULL,
    revoked_at     TIMESTAMPTZ,
    replaced_by_id UUID        REFERENCES refresh_tokens(id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_refresh_tokens_hash UNIQUE (token_hash)
);

CREATE INDEX idx_refresh_tokens_tenant_user_active
    ON refresh_tokens (tenant_id, user_id)
    WHERE revoked_at IS NULL;

CREATE INDEX idx_refresh_tokens_expires_at
    ON refresh_tokens (expires_at);

CREATE TABLE audit_logs (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID         REFERENCES tenants(id) ON DELETE SET NULL,
    actor_id    UUID         REFERENCES users(id) ON DELETE SET NULL,
    action      VARCHAR(100) NOT NULL,
    target_type VARCHAR(64)  NOT NULL,
    target_id   VARCHAR(128) NOT NULL,
    metadata    JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_tenant_created_at
    ON audit_logs (tenant_id, created_at DESC);

CREATE INDEX idx_audit_logs_tenant_action
    ON audit_logs (tenant_id, action, created_at DESC);

CREATE INDEX idx_audit_logs_tenant_actor
    ON audit_logs (tenant_id, actor_id, created_at DESC);

CREATE INDEX idx_audit_logs_tenant_target
    ON audit_logs (tenant_id, target_type, target_id, created_at DESC);

-- Standard RBAC permission catalog
INSERT INTO permissions (resource, action, code, description) VALUES
    ('tenant',     'create', 'tenant:create',     'Create new tenant organizations'),
    ('tenant',     'read',   'tenant:read',       'Read tenant organization details'),
    ('tenant',     'update', 'tenant:update',     'Update tenant organization name or status'),
    ('user',       'create', 'user:create',       'Create or add users to the tenant'),
    ('user',       'read',   'user:read',         'View and list users in the tenant'),
    ('user',       'update', 'user:update',       'Update user details and status in the tenant'),
    ('user',       'delete', 'user:delete',       'Soft-delete users from the tenant'),
    ('role',       'create', 'role:create',       'Create roles in the tenant'),
    ('role',       'read',   'role:read',         'View and list roles in the tenant'),
    ('role',       'update', 'role:update',       'Update roles in the tenant'),
    ('role',       'delete', 'role:delete',       'Delete roles in the tenant'),
    ('role',       'assign', 'role:assign',       'Assign or revoke roles for users in the tenant'),
    ('permission', 'read',   'permission:read',   'List available permissions'),
    ('permission', 'create', 'permission:create', 'Create new resource:action permissions'),
    ('permission', 'assign', 'permission:assign', 'Grant or revoke permissions on tenant roles'),
    ('audit',      'read',   'audit:read',        'View tenant audit logs')
ON CONFLICT (code) DO NOTHING;
