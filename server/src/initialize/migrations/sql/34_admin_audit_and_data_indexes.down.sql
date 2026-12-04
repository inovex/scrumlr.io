drop index if exists board_sessions_owner_board_idx;
drop index if exists oidc_users_id_idx;
drop index if exists users_lower_name_idx;
drop index if exists board_templates_creator_idx;
drop index if exists reactions_user_idx;
drop index if exists votes_user_idx;
drop index if exists notes_author_idx;

drop index if exists admin_audit_log_target_id_action_idx;
drop index if exists admin_audit_log_actor_id_occurred_at_idx;
drop index if exists admin_audit_log_action_occurred_at_idx;
drop index if exists admin_audit_log_occurred_at_id_idx;

drop table if exists admin_audit_log;
