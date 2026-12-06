/* runs in a single implicit transaction like the up migration: if the check below fails, nothing is changed.
    note that golang-migrate records version 34 as dirty before it runs this file, so after a refused downgrade the
    version has to be set back to 35 and clean (golang-migrate CLI: force 35) before the server starts again.
    the lock keeps new encrypted notes and board keys from appearing between the check and the schema change. */
set local lock_timeout = '10s';
lock table notes, board_keys in access exclusive mode;

do
$$
    begin
        if exists (select 1 from notes where text_enc is not null) or exists (select 1 from board_keys) then
            raise exception 'encrypted notes or board keys exist: decrypt all notes with `scrumlr encryption decrypt` before downgrading';
        end if;
    end
$$;

/* statistics of deleted boards as defined in migration 9 */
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
            SELECT AVG(LENGTH(text)) INTO avg_chars_per_note FROM notes WHERE board = OLD.id;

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

drop index if exists notes_text_enc_present_idx;
/* notes_text_must_be_encrypted is the plaintext lock set by `scrumlr encryption lock`; it allows only text is null,
    so together with "set not null" below no note could be written anymore */
alter table notes
    drop constraint if exists notes_text_enc_requires_length,
    drop constraint if exists notes_text_or_text_enc,
    drop constraint if exists notes_text_must_be_encrypted;
alter table notes
    drop column if exists text_length,
    drop column if exists text_enc,
    alter column text set not null;

drop table if exists encryption_settings;
drop table if exists encryption_replicas;
drop table if exists encryption_key_checks;
drop table if exists board_keys;
