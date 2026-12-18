# ADR-0020: Bark Destinations are standalone resources that Notify Groups reference

- Status: Accepted
- Date: 2026-12-18
- Issue: KON-275
- Follows: ADR-0008 (Telegram Channels and Destinations)

## Context

A Bark Notify Group target carried its own `device_key` and `server_url`. The
device key is a credential: it was stored in plaintext inside the group, shown
back by every List/Get, and copied into each group that wanted the same device.
It could not be rotated in one place, and nothing recorded which groups used a
device. This is the problem ADR-0008 solved for Telegram.

## Decision

Model a Bark device as its own workspace-scoped resource and make the target a
reference to it.

- A **BarkDestination** owns the server URL, `outbound_enabled`, push defaults
  (`group`, `level`, `sound`, `icon`, `url`) and the device key. The key is
  encrypted through `internal/repo/cryptokey` + `secretbox.Keyring` into a
  dedicated column, exactly like Telegram and ButterBox credentials. It is
  write-only: `credential_state` reports whether one is set, and the key never
  appears in a response, log, or error.
- A `BarkNotifyTarget` binds with `destination_id`. Its `group`, `level`,
  `sound`, `icon`, and `url` stay as per-target overrides: non-empty replaces the
  Destination default, empty inherits it.
- The inline `server_url` (1) and `device_key` (2) are deprecated, kept only so
  old records decode. Create/Update reject them; reads clear them, so a legacy
  group never leaks its key and must be re-saved with a `destination_id`.
- Write-time validation resolves the reference: it must exist in the same
  workspace, be outbound-enabled, and have a device key; one group may not bind
  the same Destination twice.
- `DeleteBarkDestination` is refused (FailedPrecondition, naming the groups)
  while any Notify Group in the workspace references it.
- Delivery is unified behind `internal/barksend`, exposed to `notify.Sender` and
  the Automation engine as the `notify.BarkDelivery` interface. It decrypts the
  key per send (no cache), sends it only in the JSON body, and scrubs it from
  errors. The wire protocol is unchanged: `POST <server>/push`, empty-body
  fallback to the title, and `code != 200` is a failure.

## Consequences

- Rotating or revoking a device is one call, and the set of groups using it is
  enforceable rather than guesswork.
- Existing groups with inline Bark credentials stop delivering until re-bound.
  There is no automatic migration: re-importing a plaintext key from a group
  into a Destination would require the server to read the legacy secret, which
  this change deliberately stops doing.
- Web gets a Bark Destinations page and a destination dropdown in the Notify
  Group form; Flutter selects a Destination in the Notify Group form. Managing
  Destinations is web-only for now.
