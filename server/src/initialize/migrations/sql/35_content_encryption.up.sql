/* schema for encrypting note texts with a data key per board.
    golang-migrate sends this whole file as one statement string (no multi-statement mode), so postgres runs it in a
    single implicit transaction: either everything below is applied or nothing.
    SET LOCAL limits the lock timeout to this transaction: if a lock (notes, boards for the foreign key) cannot be
    taken within 10 seconds, the migration fails without changes and can simply be run again. */
set local lock_timeout = '10s';

/* data key of a board, wrapped with the key encryption key of version kek_version.
    rewrapping with another key encryption key only changes this row; notes are not touched. */
create table if not exists board_keys
(
    board        uuid        not null
        constraint board_keys_pkey primary key
        constraint board_keys_board_fkey references boards (id) on delete cascade,
    kek_version  integer     not null
        constraint board_keys_kek_version_check check (kek_version > 0),
    dek_version  integer     not null default 1
        constraint board_keys_dek_version_check check (dek_version > 0),
    wrapped_key  bytea       not null
        constraint board_keys_wrapped_key_check check (octet_length(wrapped_key) > 0),
    created_at   timestamptz not null default now(),
    rewrapped_at timestamptz null
);

/* finds the board keys that still need a rewrap and counts them per key version */
create index if not exists board_keys_kek_version_idx on board_keys (kek_version);

/* fingerprint per key encryption key version, to detect a wrong key at startup without decrypting a note */
create table if not exists encryption_key_checks
(
    kek_version integer     not null
        constraint encryption_key_checks_pkey primary key
        constraint encryption_key_checks_kek_version_check check (kek_version > 0),
    check_value text        not null
        constraint encryption_key_checks_check_value_check check (check_value ~ '^[0-9a-f]{32}$'),
    created_at  timestamptz not null default now()
);

/* heartbeat of each running server instance: release, encryption mode and keyring it runs with */
create table if not exists encryption_replicas
(
    instance_id         text        not null
        constraint encryption_replicas_pkey primary key,
    release             text        not null,
    mode                text        not null
        constraint encryption_replicas_mode_check check (mode in ('off', 'decrypt', 'on')),
    keyring_fingerprint text        null,
    active_kek_version  integer     null,
    last_seen           timestamptz not null default now()
);

/* the encryption mode of the instance; the primary key on a column that can only be true allows a single row */
create table if not exists encryption_settings
(
    id         boolean     not null default true
        constraint encryption_settings_pkey primary key
        constraint encryption_settings_id_check check (id),
    mode       text        not null default 'off'
        constraint encryption_settings_mode_check check (mode in ('off', 'decrypt', 'on')),
    changed_at timestamptz not null default now()
);

insert into encryption_settings (id, mode)
values (true, 'off')
on conflict (id) do nothing;

/* a note keeps its text either as plaintext (text) or as ciphertext (text_enc), never both.
    the plaintext column stays: instances without a key encryption key keep using it.
    text_length is the number of characters of the plaintext; an encrypted note needs it so statistics work without
    decrypting. the existing check against empty text (notes_text_check) stays and ignores NULL.
    one ALTER TABLE, so postgres checks all new constraints in a single pass over notes. its ACCESS EXCLUSIVE lock
    blocks reads and writes on notes during that pass and is released when the migration commits right after.
    existing rows all have text set and text_enc NULL, so they satisfy every new check. */
alter table notes
    alter column text drop not null,
    add column text_enc bytea null,
    add column text_length integer null
        constraint notes_text_length_check check (text_length is null or text_length between 1 and 2048),
    add constraint notes_text_or_text_enc check ((text is null) <> (text_enc is null)),
    add constraint notes_text_enc_requires_length check (text_enc is null or text_length is not null);

/* lets the server check at startup whether any encrypted note exists without scanning all notes;
    the index is empty as long as nothing is encrypted */
create index if not exists notes_text_enc_present_idx on notes (id) where text_enc is not null;

/* statistics of deleted boards: the plaintext length wins; encrypted notes count with their stored length
    (otherwise as in migration 9) */
CREATE OR REPLACE FUNCTION record_deleted_board_statistics()
    RETURNS TRIGGER AS $$
    DECLARE 
        total_columns int;
        hidden_columns int;
        total_notes int;
        hidden_notes int;
        first_note_created timestamptz;
        last_note_created timestamptz;
        avg_chars_per_note int;
        total_participants int;
        total_moderators int;
        total_votes int;
        total_votings int;

        BEGIN 
            -- Retrieve all needed stats
            SELECT count(id) INTO total_columns FROM columns WHERE board = OLD.id;
            SELECT count(id) INTO hidden_columns FROM columns c WHERE board = OLD.id AND c."visible" = false;

            SELECT count(id) INTO total_notes FROM notes WHERE board = OLD.id;
            SELECT count(n.id) INTO hidden_notes FROM notes n INNER JOIN columns c ON n."column" = c.id WHERE c."visible" = false AND n."board" = OLD.id;
            SELECT min(created_at) INTO first_note_created FROM notes WHERE board = OLD.id;
            SELECT max(created_at) INTO last_note_created FROM notes WHERE board = OLD.id;
            SELECT AVG(COALESCE(LENGTH(text), text_length)) INTO avg_chars_per_note FROM notes WHERE board = OLD.id;

            SELECT count(user) INTO total_participants FROM board_sessions s WHERE s.board = OLD.id AND s.role = 'PARTICIPANT';
            SELECT count(user) INTO total_moderators FROM board_sessions s WHERE s.board = OLD.id AND s.role = 'OWNER' OR s.role = 'MODERATOR';

            SELECT count(board) INTO total_votes FROM votes WHERE board = OLD.id;
            SELECT count(id) INTO total_votings FROM votings WHERE board = OLD.id;

            --  Insert data
            INSERT INTO deleted_boards (id, access_policy, total_columns, hidden_columns, total_notes, hidden_notes, avg_chars_per_note, first_note_created, last_note_created, total_participants, total_moderators, total_votes, total_votings, created_at) 
                VALUES (OLD.id, OLD.access_policy, total_columns, hidden_columns, total_notes, hidden_notes, avg_chars_per_note, first_note_created, last_note_created, total_participants, total_moderators, total_votes, total_votings, OLD.created_at);
            RETURN OLD;
        END;
    $$ LANGUAGE plpgsql;
