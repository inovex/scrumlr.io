/* audit log of the changes made by instance admins (who, when, what, which target), without contents or secrets.
    entries are only appended; there is no update or delete in the application.
    actor_id has no foreign key on purpose: an entry outlives the deletion of its actor.
    actor_label is only stored for deletions (name of the admin at that time); all other names are resolved when
    the log is read. USER actors are signed-in users without admin role whose access was denied. */
create table if not exists admin_audit_log
(
    id          uuid primary key     default gen_random_uuid(),
    occurred_at timestamptz not null default now(),
    actor_type  varchar(8)  not null
        constraint admin_audit_log_actor_type_check check (actor_type in ('ADMIN', 'CLI', 'SYSTEM', 'USER')),
    actor_id    uuid        null,
    actor_label varchar(64) null,
    action      varchar(64) not null
        constraint admin_audit_log_action_check check (action ~ '^[a-z_]+\.[a-z_]+$'),
    target_type varchar(16) null
        constraint admin_audit_log_target_type_check check (target_type in ('USER', 'BOARD', 'SETTING', 'PROVIDER', 'TEMPLATE')),
    target_id   varchar(64) null,
    outcome     varchar(8)  not null default 'SUCCESS'
        constraint admin_audit_log_outcome_check check (outcome in ('SUCCESS', 'DENIED')),
    reason_code varchar(32) null
        constraint admin_audit_log_reason_code_check check (reason_code in ('DATA_SUBJECT_REQUEST', 'ABUSE', 'OTHER', 'ABANDONED')),
    ticket_ref  varchar(64) null,
    details     jsonb       not null default '{}'
        constraint admin_audit_log_details_check check (jsonb_typeof(details) = 'object'),
    constraint admin_audit_log_target_check check ((target_type is null) = (target_id is null))
);

/* pages newest first (keyset on occurred_at, id) and the filters by action, actor and target */
create index if not exists admin_audit_log_occurred_at_id_idx on admin_audit_log (occurred_at desc, id desc);
create index if not exists admin_audit_log_action_occurred_at_idx on admin_audit_log (action, occurred_at desc);
create index if not exists admin_audit_log_actor_id_occurred_at_idx on admin_audit_log (actor_id, occurred_at desc)
    where actor_id is not null;
create index if not exists admin_audit_log_target_id_action_idx on admin_audit_log (target_id, action)
    where target_id is not null;

/* data indexes to find, export and delete the data of a user and the boards they own.
    not created concurrently because migrations run in a transaction: building them briefly blocks writes on
    notes, votes and reactions. */
create index if not exists notes_author_idx on notes (author);
create index if not exists votes_user_idx on votes ("user");
create index if not exists reactions_user_idx on reactions ("user");
create index if not exists board_templates_creator_idx on board_templates (creator) where creator is not null;
create index if not exists users_lower_name_idx on users (lower(name) text_pattern_ops);
create index if not exists oidc_users_id_idx on oidc_users (id);
create index if not exists board_sessions_owner_board_idx on board_sessions (board) where role = 'OWNER';
