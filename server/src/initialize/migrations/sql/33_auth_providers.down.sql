/* a subject is unique again across all providers, so the OIDC logins of custom providers are removed.
    their users keep their boards but can no longer sign in. */
delete from oidc_users
where provider_id <> '00000000-0000-0000-0000-00000000001d';

alter table oidc_users
    drop constraint oidc_users_provider_id_id_key;

alter table oidc_users
    drop column provider_id;

alter table oidc_users
    add constraint oidc_users_id_key unique (id);

drop table deployment_auth_providers;

drop table auth_providers;
