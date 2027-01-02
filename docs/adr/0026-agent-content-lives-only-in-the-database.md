# ADR-0026: Agents have their texts in the database only

- Status: Accepted
- Date: 2027-01-02
- Supersedes: ADR-0005 (repository binding PATs), ADR-0007 (onboarding and
  detachment)
- Amends: ADR-0006 (agent lifecycle operations)

## Context

A workspace could bind a Git repository, which then owned the description and the
prompts of its agents (PRD issue #210, #214 to #219). Butter cached the repository,
published a validated revision, and put its texts over the agents' own whenever they
were read. Edits became commits, through a saga that spanned the database and Git.

The reason was to edit agents with the tools and the review of a repository, because
there was no other way from outside the Dashboard. There is now: `AgentService`, and
`update_agent` of the Workspace MCP, which checks the version it read.

What remained was the price: two owners for one agent, a sync that could be stale,
degraded or diverged, a token and a webhook secret per workspace, and every read and
every save of an agent asking first who owned its text.

## Decision

- **An agent's description and prompts are fields of the agent**, in the database.
  `WorkspaceRepoBindingService`, the repository webhook, `UpdateAgentConfiguration`,
  the `git` block of the configuration file and everything behind them are gone,
  without a period of deprecation.
- **Git Hosts stay.** They are the list of Git services that Work Station may connect
  to, which has its own adapters.
- **Operations stay for deleting and restoring an agent.** Creating one is a single
  write again, so the lifecycle states PROVISIONING and ERROR are gone, too.
- **The migration makes the texts that are in effect the agents' own**, also those of
  deleted agents, before it drops the tables. Dropping them alone would have put the
  texts from before the binding back in effect. It is a Go migration in one
  transaction (`internal/postgres/migrate_git_content.go`), because PostgreSQL cannot
  read a `json` document that has a `\u0000` in it.
- **It refuses rather than guesses.** If a workspace has a published revision whose
  texts are not stored, Butter does not start, and the previous version still can.
- **It deletes the operations that created or saved an agent through Git.** Only such a
  workspace had them, and nothing could retry them. An agent whose creation was cut
  short gets the texts it was to have and becomes active.

## Consequences

- There is no history of an agent's texts and no review before they take effect. Who
  wants that keeps the texts in a repository and writes them through the API.
- Every member of a workspace can edit its agents' texts. In a bound workspace only
  owners and admins could.
- The repositories themselves are not touched. Their webhooks get 404 and their
  access tokens are no longer used; both have to be removed at the Git service.
- The upgrade cannot be undone: an earlier version needs the tables. See
  `docs/postgres.md` for what Pods of the earlier version do meanwhile.
