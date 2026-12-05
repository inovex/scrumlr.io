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
package contentkeys
