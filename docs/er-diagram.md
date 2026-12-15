# Database ER Diagram

This schema models a normalized multi-tenant RBAC system in PostgreSQL using a shared-database, shared-schema architecture with composite tenant foreign keys (`tenant_id`) to guarantee tenant isolation at both the application and database constraint levels.

```mermaid
erDiagram
    TENANTS ||--o{ TENANT_USERS : has
    USERS ||--o{ TENANT_USERS : belongs_to
    TENANTS ||--o{ ROLES : defines
    TENANT_USERS ||--o{ USER_ROLES : assigned
    ROLES ||--o{ USER_ROLES : granted_to
    ROLES ||--o{ ROLE_PERMISSIONS : includes
    PERMISSIONS ||--o{ ROLE_PERMISSIONS : mapped_to
    TENANTS ||--o{ REFRESH_TOKENS : scopes
    USERS ||--o{ REFRESH_TOKENS : owns
    TENANTS ||--o{ AUDIT_LOGS : scopes
    USERS ||--o{ AUDIT_LOGS : acts_as

    TENANTS {
        uuid id PK
        varchar name
        varchar code UK
        varchar status "active | suspended"
        timestamptz created_at
        timestamptz updated_at
    }

    USERS {
        uuid id PK
        varchar email UK
        text password_hash
        varchar full_name
        boolean is_platform_admin
        timestamptz deleted_at
        timestamptz created_at
        timestamptz updated_at
    }

    TENANT_USERS {
        uuid id PK
        uuid tenant_id FK
        uuid user_id FK
        varchar status "active | suspended"
        timestamptz deleted_at
        timestamptz created_at
        timestamptz updated_at
    }

    ROLES {
        uuid id PK
        uuid tenant_id FK
        varchar name
        text description
        boolean is_system
        timestamptz created_at
        timestamptz updated_at
    }

    PERMISSIONS {
        uuid id PK
        varchar resource
        varchar action
        varchar code UK "resource:action"
        text description
        timestamptz created_at
    }

    ROLE_PERMISSIONS {
        uuid tenant_id FK
        uuid role_id PK,FK
        uuid permission_id PK,FK
        timestamptz created_at
    }

    USER_ROLES {
        uuid tenant_id PK,FK
        uuid user_id PK,FK
        uuid role_id PK,FK
        timestamptz created_at
    }

    REFRESH_TOKENS {
        uuid id PK
        uuid tenant_id FK
        uuid user_id FK
        varchar token_hash UK
        timestamptz expires_at
        timestamptz revoked_at
        uuid replaced_by_id FK
        timestamptz created_at
    }

    AUDIT_LOGS {
        uuid id PK
        uuid tenant_id FK
        uuid actor_id FK
        varchar action
        varchar target_type
        varchar target_id
        jsonb metadata
        timestamptz created_at
    }
```

## Key Relational Constraints & High-Volume Indexes

| Table | Key Constraints | Performance Indexes |
|---|---|---|
| `tenants` | `UNIQUE (code)`, `CHECK (status IN ('active','suspended'))` | `idx_tenants_status_created_at (status, created_at DESC)` |
| `users` | `UNIQUE (email)` | `idx_users_active_email (LOWER(email)) WHERE deleted_at IS NULL` |
| `tenant_users` | `UNIQUE (tenant_id, user_id)` | `idx_tenant_users_active_list (tenant_id, status, created_at DESC) WHERE deleted_at IS NULL`, `idx_tenant_users_user_active (user_id, tenant_id) WHERE deleted_at IS NULL` |
| `roles` | `UNIQUE (tenant_id, name)`, `UNIQUE (id, tenant_id)` | `idx_roles_tenant_created_at (tenant_id, created_at DESC)` |
| `permissions` | `UNIQUE (code)`, `UNIQUE (resource, action)` | `idx_permissions_resource_action (resource, action)` |
| `role_permissions` | `PK (role_id, permission_id)`, composite `FK (role_id, tenant_id) -> roles(id, tenant_id)` | `idx_role_permissions_tenant_role (tenant_id, role_id)` |
| `user_roles` | `PK (tenant_id, user_id, role_id)`, composite FKs to `tenant_users(tenant_id, user_id)` & `roles(id, tenant_id)` | `idx_user_roles_tenant_user (tenant_id, user_id)`, `idx_user_roles_tenant_role (tenant_id, role_id)` |
| `refresh_tokens` | `UNIQUE (token_hash)`, self-FK `replaced_by_id` | `idx_refresh_tokens_tenant_user_active (tenant_id, user_id) WHERE revoked_at IS NULL` |
| `audit_logs` | FKs `tenant_id` (`ON DELETE SET NULL`), `actor_id` (`ON DELETE SET NULL`) | `idx_audit_logs_tenant_created_at`, `idx_audit_logs_tenant_action`, `idx_audit_logs_tenant_actor`, `idx_audit_logs_tenant_target` |
