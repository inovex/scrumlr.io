drop index if exists users_instance_role_admin_idx;
alter table users drop column if exists instance_role;
