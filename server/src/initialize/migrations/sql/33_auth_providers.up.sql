/* custom OIDC login providers added by instance administrators at runtime.
    the id (not the slug) identifies a provider: a provider created again with the same slug gets a new id
    and does not inherit the accounts of the deleted one. the client secret is stored AES-256-GCM encrypted
    (nonce || ciphertext, the provider id is the associated data). */
create table auth_providers
(
    id                uuid primary key,
    slug              varchar(32)   not null unique
        constraint auth_providers_slug_check check (slug ~ '^[a-z][a-z0-9-]{1,31}$'),
    display_name      varchar(64)   not null,
    discovery_url     varchar(2048) not null,
    client_id         varchar(256)  not null,
    client_secret_enc bytea         not null,
    scopes            varchar(256)  not null default 'openid profile',
    enabled           boolean       not null default false,
    created_at        timestamptz   not null default now(),
    updated_at        timestamptz   not null default now()
);

/* enabled state of the login providers configured by the deployment (google, github, ..., oidc).
    their configuration stays in the deployment, so they get a small table of their own instead of rows with
    empty columns in auth_providers. a provider without a row is enabled. */
create table deployment_auth_providers
(
    slug       varchar(32) primary key,
    enabled    boolean     not null,
    updated_at timestamptz not null default now()
);

/* an OIDC subject is only unique per provider. existing users belong to the OIDC provider of the deployment. */
alter table oidc_users
    add column provider_id uuid not null default '00000000-0000-0000-0000-00000000001d';

alter table oidc_users
    drop constraint oidc_users_id_key;

alter table oidc_users
    add constraint oidc_users_provider_id_id_key unique (provider_id, id);
