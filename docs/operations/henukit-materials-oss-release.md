# Complete OSS material release operations

This runbook describes the release boundary implemented for Issue #334. The
repository change does not itself upload or activate a production release.

## Preconditions

- The sealed release and raw `sealed-release.json` digest have passed the
  ADR-0024 review boundary.
- Bucket `henukit` is private, Standard, ZRS, versioned, and SSE-OSS AES256 in
  `cn-beijing`. The publishing and Library activation processes run on ECS RAM
  roles through IMDSv2; do not configure an AccessKey, secret, or caller STS
  token.
- The root-owned activation configuration includes the sealed/public roots,
  OSS audit root, activation staging root, fixed Library database URL, and
  dedicated Library activation RAM role. Existing installations must add the
  new #334 keys before activation; missing keys fail closed.

## Publication and activation

1. Run `/usr/local/libexec/henukit/henukit-materials-publish-release-oss` as
   root with only `--release-id` and `--receipt-sha256`. The wrapper fixes the
   publisher binary, root-owned configuration, Beijing Bucket authority, and a
   clean IMDSv2-only environment. Keep its `release-commit.json`; per-object
   receipts are not activation evidence.
2. Inspect the commit: every reviewed non-`待复核` manifest path must have its
   size, SHA-256, derived Object key, and exact OSS VersionId. A complete release
   supports up to 1,000 reviewed materials, subject to the existing metadata,
   disk and runtime limits. Above 500 materials, activation also checks that
   the complete catalog with escaped attribution fits the 4 MiB encoded
   response budget before it creates the maintenance fence. An empty reviewed
   release is valid and has `asset_count: 0`.
3. Run the root activation wrapper with the same two identity arguments. It
   regenerates and pins the Library bundle, verifies derived slides/index for
   the same release, and keeps the maintenance fence until the Library catalog,
   static tree and active marker converge. Activation reads every sealed asset
   once and hard-links it into the installed tree, so the sealed and public
   roots must share one filesystem mount; it never writes a second copy.
4. Do not remove `activation-journal.json` or `.maintenance` by hand. A
   `library_running` or later failure is uncertain. Restart only the same
   release identity; the Library CLI replays the exact package. A different
   release is rejected while recovery is pending.

## Resume a committed release after a capacity failure

1. Keep the materials path disabled and wait for the runner to be idle. Check
   that there is no waiting or running delivery, unresolved admin request,
   maintenance fence or activation journal. Resolve any existing recovery
   state using the [materials sync runbook](henukit-materials-sync.md).
2. Record the previous active release and its retained receipt and OSS commit.
   Verify the Library database backup and available disk before activation.
   Follow the [signed artifact deployment procedure](henukit-artifact-deployment.md)
   for an approved main release containing the capacity update. Verify the
   installed materials runtime and the running Library, Portal Gateway and
   Library MCP artifact versions before activating a catalog over 500.
3. Verify that the intended sealed target still matches the approved source
   SHA and full manifest digest. Compare the raw sealed receipt digest with
   the retained publication evidence. Verify that its existing root-owned
   `release-commit.json` binds that receipt, manifest, inventory, tree and
   complete reviewed count. Retain the approved receipt and OSS commit digests
   for readback. If a newer source revision has been approved, stop and confirm
   the intended target before continuing.
4. With that same ID and receipt, use the signed runtime's activation wrapper.
   It builds the bundle from the retained commit and verifies each pinned
   VersionId, size, SHA-256, encryption and private access before the Library
   transaction. This reuses the committed OSS versions.

   ```bash
   sudo /usr/local/libexec/henukit/henukit-materials-activate \
     --release-id <approved-sealed-release-id> \
     --receipt-sha256 <approved-raw-sealed-receipt-sha256>
   ```

5. Read back `ACTIVE_RELEASE`, the activation audit, Library owner catalog
   and type counts, and Portal catalog and counts. Require the exact release
   ID and complete reviewed count, no fence or journal, and a successful
   Portal download before restoring the approved watcher state. Keep the
   original delivery and failed-event audit.

## Forward rollback

Select a retained prior release only after the current activation is complete.
Re-run the same publication verification and activation entry with that prior
release's original receipt digest. This is a new forward activation: it retains
the newer OSS versions, release commits, installed derived tree, Library audit,
and activation history. Before rolling consumer or runtime artifacts back
to their 500-material capacity, use the current signed activator to restore
the retained release within that capacity and verify both catalog surfaces.
Never delete an Object version to perform rollback.

## Failure evidence

- No `release-commit.json`: publication is incomplete; do not activate.
- Per-object receipt without a release commit: an unactivated verified object
  or orphan may remain. Diagnose and clean only by its exact key and VersionId.
- Maintenance fence plus journal: recovery is required. Preserve the journal,
  bundle, commit receipt, and Library stderr; replay the same release.
- Failed or invalid Library response: assume the database may already have
  committed. Keep the fence and reconcile by same-release replay.
- When the activation itself fails, the Library CLI reports one line of fixed
  identifiers:
  `Library public release activation failed: stage=<stage> category=<category> commit_outcome=<outcome>`.
  It never prints paths, Object keys, VersionIds, addresses, accounts or
  credentials; anything it cannot classify reads
  `stage=unknown category=unclassified commit_outcome=unknown`. Failures
  before the activation starts, such as an unreadable bundle or incomplete
  configuration, keep their own fixed sentences.
  - Stages run in this order: `prepare` (bundle), `object_verification`
    (exact OSS versions), `database_begin` (opening the catalog transaction),
    `database_transaction` and `database_commit`.
  - Categories form a closed set. `prepare`: `bundle_rejected`.
    `object_verification`: `object_lookup_failed`, `object_missing`,
    `object_metadata_mismatch`, `object_privacy_check_failed`. Database
    stages: `database_unreachable`, `database_authentication_rejected`,
    `database_not_found`, `database_schema_mismatch`,
    `database_constraint_violation`, `database_transaction_rollback`,
    `database_server_error`, `database_connection_error`,
    `deadline_exceeded`, `canceled`, or the stage fallback
    `database_unavailable`, `transaction_failed` or `commit_failed`.
  - `commit_outcome=not_committed` means this attempt failed before COMMIT
    was sent. `unknown` means the commit outcome is not known: the release may
    already be active. Neither value changes recovery. The journal stays at
    `library_running` behind the fence, and only a same-release replay
    reconciles it; an already committed release reports itself as replayed.
  - The `database_begin` stage means the attempt never reached the catalog
    transaction. Before a replay, check that the activation host can reach the
    Library database named in the activation configuration.
- The read-only precheck before a same-release replay is described in the
  [materials sync runbook](henukit-materials-sync.md). Each line reports
  `outcome=passed`, `mismatch` (a contradiction was observed) or `unknown`
  (the check could not decide). The last line is `verdict=not_verified`
  (exit 2) only when identity, catalog and objects matched and the route and
  write capability carry their fixed findings, and `verdict=stop` (exit 1)
  otherwise. The wrapper may exit 64 without a verdict when it rejects its
  arguments or configuration. The precheck never reports that a replay may
  proceed, and it does not change the same-release replay rule above.
  - `part=recovery` lines carry only `outcome` and `category`. The wrapper
    prints `activation_lock_unavailable` and `activation_lock_busy`; the
    activator prints the others: `matched`, `no_pending_recovery`,
    `journal_target_mismatch`, `journal_receipt_mismatch`,
    `journal_phase_unsupported`, `fence_missing`, `fence_invalid`,
    `active_marker_mismatch`, `current_pointer_mismatch`,
    `sealed_receipt_mismatch`, `oss_commit_mismatch`, `bundle_missing`,
    `bundle_mismatch`, `previous_release_unavailable`,
    `sealed_release_unverified`, `installed_release_unverified`,
    `derived_inventory_mismatch`, `local_state_unreadable`,
    `library_output_unrecognized` or `precheck_unavailable`.
  - The Library CLI's lines add `stage`. `part=bundle` reports `prepare` /
    `bundle_rejected`. `part=objects` uses the `object_verification`
    categories above. A part left unchecked after an earlier finding reports
    `stage=skipped category=not_checked`.
  - `part=database_identity` uses `database_begin` with the database
    categories above, and `database_inspection` with
    `read_only_not_effective`, `database_in_recovery`,
    `transaction_id_assigned`, `database_identity_unavailable`,
    `database_identity_mismatch` or a database error category with the
    fallback `inspection_failed`.
  - `part=database_route` is always `route_reference_unavailable` (no
    reviewed route reference exists to compare with), or `route_ambiguous`
    when the URL names several distinct host/port pairs.
  - `part=catalog` uses `database_inspection` with `activation_lock_held`,
    `schema_missing`, `schema_resolution_mismatch`, `schema_column_missing`,
    `target_release_active`, `target_release_retained`,
    `active_release_mismatch`, `active_receipt_mismatch`,
    `transaction_id_assigned` or a database error category with the fallback
    `inspection_failed`.
  - `part=write_capability` is `write_privilege_missing`, or
    `write_not_proven` when the catalog records every privilege: a read
    cannot prove a write.
