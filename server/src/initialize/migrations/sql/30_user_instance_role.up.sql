alter table users
    add column instance_role varchar(16) not null default 'USER'
        constraint users_instance_role_check check (instance_role in ('USER', 'ADMIN'));

create index users_instance_role_admin_idx on users (instance_role) where instance_role = 'ADMIN';
