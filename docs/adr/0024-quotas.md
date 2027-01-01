# ADR-0024: Quotas are limits in the database that the stores keep to

- Status: Accepted
- Date: 2027-01-02
- Issue: BUTTER-33, BUTTER-34

## Context

Anybody with an account can create workspaces, and nothing bounded what a
workspace takes: agents (every change rebuilds those of all workspaces),
automations (one Pod schedules them all), Skills with files in S3. Before sign-up
is opened to more people, the platform has to be able to say how much is enough.

## Decision

**What is limited.** Workspaces per user, and agents, automations and Skills per
workspace. Running turns, turns per day and storage follow (BUTTER-35, BUTTER-36).

**Limits are data, and there are none at first.** They are in the table
`quota_limits`: a global one per resource, and one of its own for a workspace that
needs more or less, which comes first. Only global admins set them
(`QuotaAdminService`). There is no setting for them in the configuration file, so
there is only one place to look. Until an admin sets one nothing is limited, so an
upgrade changes nothing. Every check reads the database, so a change holds from the
next request on, on every Pod.

**A limit refuses what is new and touches nothing else.** With more in use than a
limit allows, everything goes on working.

**The stores check it, in the transaction that creates.** Not the services: there
are several ways to create an automation or to bring an agent back, and a check in
each is one that somebody forgets. The transaction

1. creates, so that a name that is taken is refused as such. An agent that took the
   last place exists already when its creation is retried, and that has to succeed;
2. reads the limit, and is done if there is none;
3. takes an advisory lock for this resource of this workspace or user;
4. counts, its own row included, and rolls back if that is one too many.

Those who came before have committed when it gets the lock, and in READ COMMITTED
its count sees what they did. The lock is held for one count and the commit. A Skill
uploads its `SKILL.md` between 1 and 3, so nobody waits for the upload of another
with a database connection in hand.

Creating and restoring an agent in a workspace with a Git repository begins an
operation, which can be retried. Whether there is room is asked before that, too, so
a refusal leaves none: a script could cause any number of them, and a retry weeks
later could find another agent under the ID.

The memory backend does the same under its mutex, and one suite runs against both
(`internal/repo/quota/repotest`).

**Clients can tell.** The refusal is `resource_exhausted` with an
`agents.v1.QuotaExceeded` detail: which resource, how much is used, what the limit
is. Other refusals have the same code, so clients have to look for the detail.

**A workspace counts for who created it**, not for its owners, since anybody can
make somebody else an owner. The creator is a column and not in the `Workspace`
message, which owners can write. It counts

- until another owner takes it over, by removing the creator or taking the role of
  owner from them. The creator cannot delete it any more then, and gets the place
  back. Stepping down or leaving alone does not give it back. Otherwise one user
  could make anybody an owner, become an admin, and go on using any number of
  workspaces. Who hands a workspace over has the new owner do it;
- for 24 hours after its deletion, as its data takes time to go.

Workspaces from before this have no creator and count for nobody. Global admins are
not limited, as they could raise the limit. A request without a user, such as one
with an API token, cannot create a workspace, as it would count for nobody.

**Deleted agents do not count, and only the last 50 are kept.** They used to stay
forever, and not counting them would have made the limit pointless. What is older is
purged, as ADR-0006 now says. Bringing one back counts as creating it: on
`RestoreAgent`, on a retry of that, and on a retry of its creation. Undoing a
deletion that failed does not.

## Alternatives considered

- **Limits in the configuration file**, as defaults: two places that can disagree,
  and a restart for a change.
- **Counting first, then creating, without a lock**: simpler, and several requests
  at the same time pass the limit together.
- **A counter per workspace**: every way to create and delete would have to keep it
  right, and a count over one workspace's rows is cheap.
- **Deleting old deleted agents after a number of days**: does not bound how many
  there are.

## Consequences

- Two users who work together can pass the limit on workspaces, by taking over each
  other's. That is accepted: the alternative is a place that its user can never get
  back.
- With 50 deleted agents in a full workspace, deleting one more to make room purges the
  oldest, which then cannot be restored.
- After an upgrade, `agents.deleted_at` is filled in at the start and by the janitor,
  as Pods of the earlier version go on writing without it for a while.
- Who changed a limit is in the log of the program (`audit=quota_limit_update`, with
  the user, the resource, and the old and the new value), not in the dashboard.
- Messages and calls through the MCP Gateway are not limited.
