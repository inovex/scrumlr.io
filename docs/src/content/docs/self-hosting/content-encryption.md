---
title: Encrypting board contents
description: Encrypt the texts of notes in the database with keys that only the Scrumlr servers hold, rotate the keys and recover from incidents.
sidebar:
    order: 7
---

Scrumlr can store the texts of notes encrypted in PostgreSQL. Every board gets its own random data key, which is
stored in the database wrapped (encrypted) with a key encryption key from your configuration. Without that key, a
database dump, a backup or a WAL archive does not reveal what people wrote on their notes.

The feature is opt-in. Nothing changes until you set `SCRUMLR_CONTENT_ENCRYPTION` and run the steps below.
It complements, but does not replace, the measures described in
[Encryption in transit and at rest](/self-hosting/encryption/).

## What is protected and what is not

**Protected:** the texts of notes in database dumps, backups and WAL archives, and against database administrators
who do not have the key encryption key.

**Not protected:**

- A compromised Scrumlr server. The servers hold the keys and decrypt notes for every request.
- Someone who has both the key encryption key and the database or a backup.
- Realtime events on NATS or Redis. They still carry plaintext; encrypt those connections with TLS.
- Everything except the note texts: IDs, timestamps, the length of each note, board names, column names and
  descriptions, user names, reactions and votes stay readable in the database.
- Data written before the migration: old plaintext stays in dead tuples until `VACUUM` and in WAL archives and backups
  until their retention ends (see [Upgrade notes](#upgrade-notes)).

**Deleted boards in old backups.** Deleting a board deletes its data key. A backup taken before the deletion still
contains the wrapped data key and the encrypted notes, so the board stays readable from that backup as long as the key
encryption key it was wrapped with exists. It becomes unreadable once that key version is destroyed after a
[rotation](#rotating-the-key-encryption-key). Plan with: a deleted board is unreadable in backups at the latest after
the backup retention plus one rotation interval.

## Keys

The key encryption keys are a list of versioned 32 byte keys, `<version>:<base64 key>`, separated by commas. One of
them is active and wraps the data keys of new boards; the others are only used to read.

| Flag                               | Environment variable                    | Description                                                                 |
|------------------------------------|-----------------------------------------|-----------------------------------------------------------------------------|
| `--content-encryption`             | `SCRUMLR_CONTENT_ENCRYPTION`            | `off` (default), `decrypt` or `on`, see [Modes](#modes).                    |
| `--content-encryption-keys-file`   | `SCRUMLR_CONTENT_ENCRYPTION_KEYS_FILE`  | File with the keys. Preferred: files do not show up in `docker inspect`.    |
| `--content-encryption-keys`        | `SCRUMLR_CONTENT_ENCRYPTION_KEYS`       | The keys directly, for development. Not together with the file.             |
| `--content-encryption-active-key`  | `SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY` | Version of the active key. Required with more than one key.                 |
| `--content-key-escrow-confirmed`   | `SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED`  | Fingerprint of the active key, confirming that it is stored safely.         |

The key file contains the same list; line breaks around the entries are allowed, the commas are not optional:

```text
1:<base64 key of version 1>,
2:<base64 key of version 2>
```

### Creating a key

```bash
scrumlr encryption keygen --version 1
```

The command prints a new random key, its fingerprint and, with `--version`, the ready keyring entry. It needs no
database. With `--json` the output is machine readable.

### Storing the key (escrow)

**If the key encryption key is lost, all encrypted notes are lost.** There is no recovery without it.

- Store every key version in a secret store **apart from the database backups**: another system, other people with
  access, e.g. Vault or a password manager with restricted access, and additionally an offline copy.
- Keep every version as long as backups exist that need it.
- Use the same keyring on all backend replicas.

Before a server encrypts anything in mode `on`, it requires `SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED` to be the
fingerprint of the active key. This does not prove that you stored the key, but it makes the step a deliberate one,
for every new active key. The server also stores a check value per key version in the database and refuses to start
with a key that does not match it.

## Modes

| Mode      | Reads                         | Writes                |
|-----------|-------------------------------|-----------------------|
| `off`     | plaintext only                | plaintext             |
| `decrypt` | plaintext and encrypted notes | plaintext             |
| `on`      | plaintext and encrypted notes | encrypted notes only  |

The mode may only change one step at a time: `off` ↔ `decrypt` ↔ `on`. Every server checks this at startup
against the mode stored in the database and records each change as `encryption.mode_changed` in the audit log.
`decrypt` is the safe intermediate step: in a rolling update no server without the keys ever meets an encrypted note.
A server refuses to start in mode `off` while encrypted notes or board keys exist.

> **Plaintext lock and modes:** once `scrumlr encryption lock` is set, the database refuses plaintext note texts.
> A server in mode `off` or `decrypt` writes plaintext, so every creation or edit of a note on it fails until
> `scrumlr encryption unlock`. Such servers therefore refuse to start while the lock is set, and `lock` refuses while a
> live replica runs in another mode than `on`. Always run `unlock` before rolling out `decrypt`.

## Enabling encryption step by step

1. **Upgrade** every replica to a release with content encryption, still with mode `off`. Its database migration
   (version 35) adds the needed tables and columns; see [Upgrade notes](#upgrade-notes).
2. **Create a key** with `scrumlr encryption keygen --version 1` and store it as described above.
3. **Roll out mode `decrypt`** with the key file and the active key on all replicas. Wait until all replicas run with
   it; `scrumlr encryption status` lists the replicas and whether their keyrings agree.
4. **Roll out mode `on`** with `SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED` set to the fingerprint of the active key. From
   now on, new and edited notes are stored encrypted.
5. **Encrypt the existing notes** with `scrumlr encryption migrate` (see [Commands](#commands)). Try it with
   `--dry-run` first. The command can run while Scrumlr is in use, can be stopped at any time and simply be run again.
   It refuses to start until every live replica runs with the same active key version and fingerprint as the
   command, so no server meets a board key wrapped with a key it lacks.
6. **Check** with `scrumlr encryption status` that no plaintext notes remain.
7. **Optional: lock** with `scrumlr encryption lock`. The database then refuses plaintext note texts, so a misconfigured
   server cannot write them. **Warning:** from now on every server in mode `off` or `decrypt` fails on each write of a
   note, and such servers refuse to start, until `scrumlr encryption unlock`. `lock` refuses while a live replica runs
   in another mode than `on`; a replica that stopped sending heartbeats only counts as stopped after two heartbeat
   intervals (1 minute by default). Adding the constraint needs an `ACCESS EXCLUSIVE` lock on `notes` for a moment:
   while it waits for that lock (at most `--lock-timeout`), reads and writes of notes queue behind it, so run it when no
   long query or transaction on `notes` is open.
8. **Clean up** old plaintext: run `VACUUM (ANALYZE) notes` (or `pg_repack`) and keep in mind that WAL archives and
   backups contain plaintext until their retention ends.

### Running the commands

The commands read the same flags and environment variables as the server, so the easiest way is to run them in a
backend container:

```bash
# Docker Compose
docker compose exec scrumlr-backend /main encryption status

# Kubernetes
kubectl exec deploy/<release>-deployment-backend -- /main encryption migrate --dry-run
```

For long runs, use a Kubernetes Job with the same environment and volumes as the backend.

## Commands

All commands print for humans; `--json` prints JSON to the standard output, while progress and warnings go to the
error output. They never print key material, except `keygen`.

| Command   | What it does                                                                                                                                                                    |
|-----------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `keygen`  | Creates a key and prints it with its fingerprint. `--version N` also prints the keyring entry `N:<key>`.                                                                         |
| `status`  | Stored mode, keyring and check values, board keys per key version (with age), notes per form, replicas with their heartbeats, and the plaintext lock. Counting the notes scans the table. |
| `migrate` | Encrypts all plaintext notes. Needs the stored mode `on`.                                                                                                                        |
| `decrypt` | Stores all encrypted notes as plaintext again. Needs the stored mode `decrypt` and no plaintext lock. `--delete-board-keys` deletes all board keys afterwards, see [Disabling](#disabling-encryption). |
| `rewrap`  | Wraps all board keys with the active key, see [Rotation](#rotating-the-key-encryption-key).                                                                                      |
| `lock`    | Adds the constraint `notes_text_must_be_encrypted` (`CHECK (text IS NULL)`). Needs the stored mode `on`, all live replicas in mode `on` and no plaintext notes.                   |
| `unlock`  | Removes that constraint again.                                                                                                                                                  |

`migrate` and `decrypt` work board by board, in short transactions with at most 500 notes each. A board that another
run is converting at the same moment is skipped and handled by the next run. A note that a user edits while it is
converted is not overwritten; it is counted as changed and converted by the next run. Options:

- `--dry-run` only counts.
- `--batch-size N` notes per transaction (1 to 500, default 500).
- `--max-rows-per-sec N` limits the load; the WAL grows by about twice the size of the converted texts, so watch the
  replication lag and the WAL archive.
- `--workers N` converts N boards at the same time (1 to 32, default 1). The command opens at most `2 × N + 2`
  database connections.

A note that cannot be converted (e.g. a damaged ciphertext or a missing board key) does not stop the run: its id and
its board id are printed to the error output (never its text), it stays as it is and is counted as `failed`. A board
that is deleted while the run handles it is skipped and counted as `deletedBoards`. If any note failed, the run ends
with a non-zero exit code and is not `completed`; fix the cause and run the command again.

SIGINT (Ctrl+C) or SIGTERM (e.g. when a pod or Job is stopped) stops a run after its current transaction. Everything
converted until then stays converted; run the command again to continue.

Both commands record `encryption.migration_started` and `encryption.migration_finished` (with the counters, including
`failed` and `deletedBoards`) in the audit log. The end entry is also written for a run that stopped early: then
`completed` is `false` and `stoppedBy` is `error` or `interrupt`. Its outcome stays `SUCCESS`, because the audit log
only knows `SUCCESS` and `DENIED`; `completed` and `stoppedBy` tell such runs apart. `rewrap` records
`encryption.rewrapped` with its counters unless it is a dry run; `lock` and `unlock` record `encryption.locked` and
`encryption.unlocked`.

`lock` and `unlock` wait at most `--lock-timeout` (default 5s) for their lock on the notes table. Adding and
removing the constraint needs an `ACCESS EXCLUSIVE` lock on `notes`, which is held only for a moment; but while the
command waits for it, all other reads and writes of notes wait behind it, for up to `--lock-timeout`. Run them when no
long query or transaction on `notes` is open, and keep the timeout short. `lock` adds the constraint `NOT VALID`
first and validates it in a second transaction, which does not block reads or writes. If a plaintext note appears in
between, the validation fails and the constraint is removed again; a constraint that was added but not validated is
validated by the next `lock`.

## Rotating the key encryption key

A rotation only rewraps the board keys; no note is touched.

A new key is rolled out in **two rollouts**, so that every replica knows it before any replica wraps a board key with
it. Otherwise a replica that still runs with the old keyring would meet a board key it cannot unwrap.

1. Create a new key with `scrumlr encryption keygen --version 2` and store it.
2. **First rollout:** add version 2 to the keyring of all replicas, but keep version 1 active
   (`SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY=1`) and leave `SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED` unchanged. Each server
   stores the check values of all versions of its keyring at startup, so the new key is confirmed in the database.
   Wait until all replicas run with it (`scrumlr encryption status`).
3. **Second rollout:** make version 2 active (`SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY=2`), set
   `SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED` to its fingerprint and roll this out. Keep version 1 in the keyring.
4. Run `scrumlr encryption rewrap` (optionally with `--dry-run` first). It refuses to start until a server has
   started with the new key and all live replicas run with it as their active key.
5. Check `scrumlr encryption status`: no board key may use the old version any more.
6. Remove the old version from the keyring of all replicas and roll this out. Check `status` again.
7. Destroy the old key only after the retention of all backups that need it has ended. Until then, a restored backup
   needs it.

## Disabling encryption

Mode `on` can go back to `decrypt` at any time. To return to `off`:

1. `scrumlr encryption unlock`, if the lock is set. Servers in mode `decrypt` write plaintext, which the lock refuses;
   they do not even start while it is set.
2. Roll out mode `decrypt` on all replicas.
3. `scrumlr encryption decrypt --delete-board-keys`. After decrypting, it checks and deletes in one transaction that
   blocks writes of notes and board keys for a moment (each lock waits at most `--lock-timeout`, default 5s). The board
   keys are deleted only when the stored mode is `decrypt`, no encrypted note remains and no replica reported mode
   `on` within the last 10 heartbeat intervals (5 minutes by default). The window is much longer than the 1 minute
   after which `status` calls a replica stale, because deleting the board keys cannot be undone: a replica whose
   heartbeat is merely delayed could still write notes with a cached board key, which nobody could read afterwards.
   If the deletion is refused, the output says that all notes are decrypted but the board keys were not deleted, and
   why; resolve the cause and run `scrumlr encryption decrypt --delete-board-keys` again, which then only deletes the
   keys.
4. Roll out mode `off`. The keys can then be removed from the configuration. Keep them as long as backups with
   encrypted notes exist.

## Runbooks

### Key lost

1. Stop changing anything. Do not delete board keys or notes.
2. Restore the key from the escrow, configure it with the same version on all replicas and start them. The servers
   verify it against the stored check value.
3. Without an escrow copy, the encrypted notes **cannot be recovered**. Neither Scrumlr nor anyone else can decrypt
   them. The servers will not start in modes `decrypt` or `on` without the keys used by the board keys.

### Key compromised

1. Create and store a new key and roll it out in two rollouts (rotation steps 1 to 3): first add it to the keyring
   while the compromised version stays active, then make it active and set the escrow confirmation to its fingerprint.
2. Run `scrumlr encryption rewrap` and check `status`.
3. Remove the compromised version from the keyring and destroy it. Backups that still need it become unreadable;
   decide this consciously.
4. Limits: someone who also had the database or a backup at that time can decrypt the data keys of that time with the
   old key. Rewrapping does not change the data keys, so the notes of those boards stay readable for them. Treat the
   database or backups as compromised as well if that may be the case.

### Disaster recovery drill

Repeat this regularly, e.g. every quarter, and after each rotation:

1. Restore a backup (or a point in time) into an isolated environment.
2. Take the keys from the escrow, not from the production configuration.
3. Run `scrumlr encryption status` with these keys against the restored database: every check value must report
   `matches`, and no board key may use a version that is missing from the keyring.
4. Start a server with these keys in mode `decrypt` against the restored database, open a few boards and read their
   notes. Measure the time it took.

### Refused downgrade or dirty migration

golang-migrate marks the target version as dirty before it runs a migration and leaves it dirty when the migration
fails. Migration 35 runs in a single transaction, so a failed run changes nothing in the schema, but the server does
not start again until the recorded version is set back. Check it with `scrumlr database migrate version`.

**Refused downgrade.** The down migration of version 35 refuses to run while encrypted notes or board keys exist,
because the older release cannot read them. The database is then recorded as version 34, dirty, although the schema
is still that of version 35. Set it back and start the current release again:

```sql
UPDATE schema_migrations SET version = 35, dirty = false;
```

Then run `scrumlr encryption decrypt --delete-board-keys` (see [Disabling](#disabling-encryption)) before you try the
downgrade again.

**Failed upgrade.** If migration 35 did not get its locks within 10 seconds (e.g. because of long running queries on
`notes`), the database is recorded as version 35, dirty, with the schema of version 34. Set it back and start the
server again, ideally at a quiet time:

```sql
UPDATE schema_migrations SET version = 34, dirty = false;
```

With the golang-migrate CLI the same is `migrate -database "$DATABASE_URL" -path <migrations> force <version>`.

## Docker Compose example

Store the keyring in a file and mount it as a secret. The image runs as the non-root user 65532, which must be able
to read the file.

```bash
mkdir -p secrets
scrumlr encryption keygen --version 1          # store the key in your escrow, then:
printf '1:<key>' > secrets/content-keys
sudo chown 65532 secrets/content-keys && chmod 0400 secrets/content-keys
```

```yaml
services:
  scrumlr-backend:
    environment:
      SCRUMLR_CONTENT_ENCRYPTION: "on"
      SCRUMLR_CONTENT_ENCRYPTION_KEYS_FILE: /run/secrets/content-keys
      SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY: "1"
      SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED: "<fingerprint of key 1>"
    secrets:
      - content-keys

secrets:
  content-keys:
    file: ./secrets/content-keys
```

## Helm example

Create the secret outside the chart, so that `helm uninstall` or a reinstall can never delete or replace it. The
chart never creates content encryption keys.

```bash
kubectl create secret generic scrumlr-content-keys --from-file=keys=./content-keys
```

```yaml
backend:
  env:
    - name: SCRUMLR_CONTENT_ENCRYPTION
      value: "on"
    - name: SCRUMLR_CONTENT_ENCRYPTION_KEYS_FILE
      value: /etc/scrumlr/content-keys/keys
    - name: SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY
      value: "1"
    - name: SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED
      value: "<fingerprint of key 1>"
  podSecurityContext:
    seccompProfile:
      type: RuntimeDefault
    fsGroup: 65532
  extraVolumes:
    - name: content-keys
      secret:
        secretName: scrumlr-content-keys
        defaultMode: 0440
  extraVolumeMounts:
    - name: content-keys
      mountPath: /etc/scrumlr/content-keys
      readOnly: true
```

Changing the secret does not restart the pods; run `kubectl rollout restart` after every change of the keyring.

## Upgrade notes

- **Migration 35** makes `notes.text` nullable and adds the columns `text_enc` and `text_length`, the tables
  `board_keys`, `encryption_key_checks`, `encryption_replicas` and `encryption_settings`, and new check constraints.
  It holds an exclusive lock on `notes` while it checks the existing rows, so reads and writes of notes wait for a
  moment. It waits at most 10 seconds for its locks and otherwise fails without changing the schema; see
  [dirty migration](#refused-downgrade-or-dirty-migration) for the recovery.
- **Nothing is encrypted by the upgrade.** Mode `off` stays the default; existing notes are only encrypted by
  `scrumlr encryption migrate`, never at startup.
- **Order matters:** first the new release with `off` everywhere, then `decrypt`, then `on`, then `migrate`.
- **Plaintext remains** after `migrate`: in dead tuples and TOAST data until `VACUUM`, and in WAL archives and backups
  until their retention ends.
- **No downgrade without decrypting:** releases before version 35 cannot read encrypted notes. Decrypt everything and
  delete the board keys first; the down migration refuses otherwise.
- **Statistics** of deleted boards use the stored length of encrypted notes, so they keep working.
