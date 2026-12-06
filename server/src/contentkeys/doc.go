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
// A key encryption key is rotated without touching a note: add the new version to the keyring of every replica,
// make it active (and confirm its escrow), then call [Rewrap]. Rewrap unwraps the data key of each board key that
// is not wrapped with the active version and wraps the same data key with the active version; the data key and its
// version stay, so all sealed values remain readable. It works in batches, can be limited in rate, has a dry run
// and only updates a board key that is unchanged since it was read, so it can run next to the server, be
// cancelled at any time and simply be repeated.
//
// [Status] reports the stored mode, the board keys per key version with their oldest creation and rewrap, the
// stored check values compared with a keyring, the notes per stored form and the replicas with their heartbeats,
// including whether all replicas that are not stale run with the same active key. It contains fingerprints only.
//
// [CanRetireVersion] tells from a status report whether a version can be retired: it is neither active nor used by
// a board key. Then remove the version from the keyring of every replica and destroy the key. Backups taken while
// board keys were wrapped with it stay readable with that key until their retention ends; deleted boards in them
// become unreadable only once the key is destroyed.
package contentkeys
