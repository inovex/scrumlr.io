// Package contentkeys manages the keys for encrypted board contents in the server: it checks the configured
// keyring and the encryption mode at startup, creates and caches the data key of each board and seals and opens
// field values with it.
//
// # Stored mode
//
// encryption_settings holds the mode of the replica that started last. Each replica compares its configured mode
// with the stored one at startup, under a row lock on that singleton, and stores a changed mode together with the
// audit entry encryption.mode_changed (details: from, to and the instance id). Starts of the same change at the same
// time therefore write a single entry, but during a rolling update replicas of the old and the new configuration can
// start alternately, so one rollout can leave several entries.
//
// # Replicas
//
// Every replica reports its instance id (configured, else the hostname, i.e. the pod or container name, else a
// random UUID), release, mode and active key in encryption_replicas right after the start and then periodically.
// Heartbeats older than a day are deleted.
//
// # Rotation
//
// A key encryption key is rotated without touching a note:
//
//  1. Add the new version to the keyring of every replica, make it active, confirm its escrow and roll the
//     configuration out. The first server that starts with the key records its check value.
//  2. Call [Rewrap]. Before it opens a board key (also in a dry run) it checks that a check value is stored for the
//     active version and matches the key, that every key of the keyring matches its stored check value and that
//     every live replica runs with the same active key; otherwise it stops and asks to start a server with the key
//     or to finish the rollout first. It then unwraps the data key of each board key not wrapped with the active
//     version and wraps the same data key with the active version; data keys and their versions stay, so all
//     sealed values remain readable. It works in batches, can be limited in rate, has a dry run and only updates a
//     board key that is unchanged since it was read, so it can run next to the server, be cancelled at any time
//     and simply be repeated.
//  3. Call [Status] and [CanRetireVersion] for the old version: it must neither be active nor used by a board key.
//  4. Remove the old version from the keyring of every replica and roll that out.
//  5. Call [Status] and [CanRetireVersion] again and check its warnings: a stale replica that last ran with the old
//     version may still be running. Only then destroy the key.
//
// Backups taken while board keys were wrapped with the old version stay readable with that key until their
// retention ends; deleted boards in them become unreadable only once the key is destroyed.
//
// [Status] reads all its parts in one read-only REPEATABLE READ transaction: the stored mode, the board keys per key
// version with their oldest creation and rewrap, the stored check values compared with a keyring, the notes per
// stored form (a count over the whole notes table, so it takes as long as a scan of it) and the replicas with
// their heartbeats, including whether all live replicas run with the same active key. It contains fingerprints
// only.
package contentkeys
