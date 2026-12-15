-- Idempotent seed data for local development and manual testing.
-- All seeded users share the demo password: Password@123!

INSERT INTO tenants (id, name, code, status) VALUES
    ('11111111-1111-1111-1111-111111111111', 'Acme Corporation', 'acme',         'active'),
    ('22222222-2222-2222-2222-222222222222', 'Globex Inc.',      'globex',       'active'),
    ('33333333-3333-3333-3333-333333333333', 'Suspended Co.',    'suspended-co', 'suspended')
ON CONFLICT (code) DO NOTHING;

INSERT INTO users (id, email, password_hash, full_name, is_platform_admin) VALUES
    ('aaaaaaa1-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'admin@acme.test',   crypt('Password@123!', gen_salt('bf', 10)), 'Platform Super Admin', TRUE),
    ('aaaaaaa2-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'alice@example.com', crypt('Password@123!', gen_salt('bf', 10)), 'Alice MultiTenant',    FALSE),
    ('aaaaaaa3-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bob@globex.test',   crypt('Password@123!', gen_salt('bf', 10)), 'Bob Globex Admin',     FALSE),
    ('aaaaaaa4-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'carol@acme.test',   crypt('Password@123!', gen_salt('bf', 10)), 'Carol Viewer',         FALSE)
ON CONFLICT (email) DO NOTHING;

-- Memberships: Alice belongs to BOTH acme and globex!
INSERT INTO tenant_users (tenant_id, user_id, status) VALUES
    ('11111111-1111-1111-1111-111111111111', 'aaaaaaa1-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'active'),
    ('11111111-1111-1111-1111-111111111111', 'aaaaaaa2-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'active'),
    ('22222222-2222-2222-2222-222222222222', 'aaaaaaa2-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'active'),
    ('22222222-2222-2222-2222-222222222222', 'aaaaaaa3-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'active'),
    ('11111111-1111-1111-1111-111111111111', 'aaaaaaa4-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'active'),
    ('33333333-3333-3333-3333-333333333333', 'aaaaaaa4-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'active')
ON CONFLICT (tenant_id, user_id) DO NOTHING;

-- Tenant-specific roles
INSERT INTO roles (id, tenant_id, name, description, is_system) VALUES
    ('bbbbbbb1-1111-1111-1111-111111111111', '11111111-1111-1111-1111-111111111111', 'admin',   'Full tenant administrator', TRUE),
    ('bbbbbbb2-1111-1111-1111-111111111111', '11111111-1111-1111-1111-111111111111', 'manager', 'User and role manager',     FALSE),
    ('bbbbbbb3-1111-1111-1111-111111111111', '11111111-1111-1111-1111-111111111111', 'viewer',  'Read-only viewer',          FALSE),
    ('bbbbbbb1-2222-2222-2222-222222222222', '22222222-2222-2222-2222-222222222222', 'admin',   'Full tenant administrator', TRUE),
    ('bbbbbbb2-2222-2222-2222-222222222222', '22222222-2222-2222-2222-222222222222', 'viewer',  'Read-only viewer',          FALSE)
ON CONFLICT (tenant_id, name) DO NOTHING;

-- Grant all permissions to both tenant admin roles
INSERT INTO role_permissions (tenant_id, role_id, permission_id)
SELECT '11111111-1111-1111-1111-111111111111', 'bbbbbbb1-1111-1111-1111-111111111111', id FROM permissions
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (tenant_id, role_id, permission_id)
SELECT '22222222-2222-2222-2222-222222222222', 'bbbbbbb1-2222-2222-2222-222222222222', id FROM permissions
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- Grant user/role management permissions to acme manager
INSERT INTO role_permissions (tenant_id, role_id, permission_id)
SELECT '11111111-1111-1111-1111-111111111111', 'bbbbbbb2-1111-1111-1111-111111111111', id
FROM permissions
WHERE code IN ('user:create', 'user:read', 'user:update', 'role:read', 'role:assign', 'permission:read', 'audit:read')
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- Grant read permissions to viewers
INSERT INTO role_permissions (tenant_id, role_id, permission_id)
SELECT '11111111-1111-1111-1111-111111111111', 'bbbbbbb3-1111-1111-1111-111111111111', id
FROM permissions
WHERE code IN ('tenant:read', 'user:read', 'role:read', 'permission:read')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (tenant_id, role_id, permission_id)
SELECT '22222222-2222-2222-2222-222222222222', 'bbbbbbb2-2222-2222-2222-222222222222', id
FROM permissions
WHERE code IN ('tenant:read', 'user:read', 'role:read', 'permission:read')
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- Assign user roles per tenant
INSERT INTO user_roles (tenant_id, user_id, role_id) VALUES
    ('11111111-1111-1111-1111-111111111111', 'aaaaaaa1-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bbbbbbb1-1111-1111-1111-111111111111'),
    ('11111111-1111-1111-1111-111111111111', 'aaaaaaa2-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bbbbbbb2-1111-1111-1111-111111111111'),
    ('11111111-1111-1111-1111-111111111111', 'aaaaaaa4-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bbbbbbb3-1111-1111-1111-111111111111'),
    ('22222222-2222-2222-2222-222222222222', 'aaaaaaa2-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bbbbbbb2-2222-2222-2222-222222222222'),
    ('22222222-2222-2222-2222-222222222222', 'aaaaaaa3-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'bbbbbbb1-2222-2222-2222-222222222222')
ON CONFLICT (tenant_id, user_id, role_id) DO NOTHING;
