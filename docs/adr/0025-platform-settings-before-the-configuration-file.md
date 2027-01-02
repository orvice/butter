# ADR-0025: What an admin sets in the dashboard comes before the configuration file

- Status: Accepted
- Date: 2027-01-02

## Context

Whoever runs a deployment kept everything that is not a resource of a workspace in
the configuration file. Some of it is daily work: to let one more person sign up, they
had to edit `auth.oauth_signup_emails` and restart every Pod. The rest of the file is
either needed before there is a database, or a boundary that nobody with only an
account should move.

Signing in is the first part to move to the dashboard: who may sign up, how long a
sign-in lasts, and the OAuth providers (`AuthAdminService`, `/admin/sign-in`).

## Decision

- **Three sources, in this order**: what a global admin set, the configuration file,
  what Butter does without either. Each setting is decided for itself. A deployment
  that upgrades changes nothing until an admin does.
- **Unset is not empty.** An empty sign-up list lets nobody in. No list leaves the
  question to the file. The API returns what is set and the defaults separately, so
  that the page can say where a value comes from, and one can go back.
- **An OAuth provider is one setting.** An entry from the dashboard replaces the whole
  entry of the file, and one that is turned off does not fall back to it. A mix, such
  as the client ID of one and the secret of the other, would be wrong in a way that
  only shows when people sign in.
- **Read at every use**, from the database, by `internal/auth/signin`. There is no
  cache and no reload message, so a change holds at every Pod from the next sign-in on.
  A sign-in is rare enough for a query more. If the database does not answer, nobody
  signs up; the file is no substitute, since it may allow more than the admin did.
- **The client secret is write-only** and sealed with a key of the database, in a column
  of `login_providers`. It stays when it is left out, but only for the same client ID.
  The secret of the file is taken over when an admin changes something else about that
  provider. A secret that can no longer be read takes only its own provider away.
- **What stays in the file**: what Butter needs before it has a database (storage,
  Redis, S3, the first admin), and what an account must not decide: `outbound.allow`
  ([ADR-0022](0022-addresses-users-enter-lead-outside.md)), the provider profile of
  Plane, `apiToken`, `auth.allow_unauthenticated`, `mcp_oauth.allow_insecure_http` and
  `auth.native_return_uris`, which says where sign-in codes for apps may go.
- **A key is no setting.** `mcp_oauth.encryption_key` cannot be set or seen in the
  dashboard, but is not needed any more either: without it, the master key of the
  database seals the tokens of MCP servers, as it does other credentials. Where it is
  set it is used, and nothing is moved to the other key, since a key that is kept apart
  from the database protects more. What the master key sealed says so, by the ID of the
  key before the ciphertext, and stays readable when a key is configured later.

## Alternatives considered

- **Copy the file into the database at the first start** and ignore it after that: one
  source, but a change to the file would silently do nothing, and those who keep their
  configuration in Git could no longer.
- **The file comes first**: a setting in the file could then not be changed in the
  dashboard at all, which is the reason to have it there.
- **Keep a copy in every Pod and reload it**: saves a query, and needs a way to tell the
  other Pods. Until they know, somebody taken off the list could still sign up.

## Consequences

- A change to the file has no effect on a setting that an admin has set. The page shows
  the value of the file next to it.
- During a rolling update, Pods of the version before know only the file.
- An admin cannot lock all admins out with this: accounts with the role `admin` have a
  password, and that way to sign in cannot be turned off.
- Other settings for the whole deployment can follow the same rules, such as how long
  data is kept.

## Amendment: public addresses (2027-01-02)

> The webhooks of Git hosts and `git.webhook_base_url` went with the repository
> bindings ([ADR-0026](0026-agent-content-lives-only-in-the-database.md)).

The address at which others reach Butter was in up to five places: a setting each for
Telegram, Linear and Plane, and `mcp_oauth.callback_base_url` and `git.webhook_base_url`
in the file. `DeploymentAdminService` (`/admin/endpoints`) has it once, and the one of the
dashboard. The rules above apply, with these additions:

- **Four sources instead of three.** The settings of Telegram, Linear and Plane stay, as
  exceptions, and come first. What had an address keeps it, and a platform behind another
  host still can have one.
- **The file's addresses stay where they were.** Telegram, Linear and Plane had none in the
  file. If they fell back to `mcp_oauth.callback_base_url` now, an upgrade would start to
  register webhooks that nobody asked for.
- **Empty means unset.** An address that is empty says nothing, unlike an empty list. So one
  platform cannot be told to have no address while there is a common one. Before, clearing
  Telegram's stopped the webhooks of all bots; now inbound is turned off on the channel.
- **An address that cannot work does not count.** Telegram delivers only to https, so a
  common address with http, as in development, leaves Telegram without one.
- **Read at every use**, by `internal/publicurl`. If the database does not answer, a flow
  does not start, rather than send an authorization code to an address that may be out of
  date. Only the page that a browser is sent to at the end falls back to a relative one.
- **The API says which address is in use for what**, and where it comes from, since with
  four sources an admin could not tell from the fields alone.

What is registered elsewhere does not follow: the callback and webhook addresses at Linear
and Plane, webhooks at Git hosts, and OAuth clients that were made by hand for MCP servers.
Only Telegram is told by Butter, within a minute.
