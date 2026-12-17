\getenv app_password APP_DB_PASSWORD
CREATE ROLE go_starter_app LOGIN PASSWORD :'app_password';
GRANT USAGE ON SCHEMA public TO go_starter_app;
GRANT SELECT, INSERT, UPDATE ON tenants, users, tenant_users, refresh_tokens TO go_starter_app;
GRANT SELECT, INSERT ON permissions, audit_logs TO go_starter_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON roles TO go_starter_app;
GRANT SELECT, INSERT, DELETE ON role_permissions, user_roles TO go_starter_app;
