# ADR-0024: Quotas are limits in the database that the stores keep to

- Status: Accepted
- Date: 2027-01-02
- Issue: BUTTER-33 to BUTTER-37

## Context

Anybody with an account can create workspaces, and nothing bounded what a
workspace takes: agents (every change rebuilds those of all workspaces),
automations (one Pod schedules them all), Skills with files in S3. Before sign-up
is opened to more people, the platform has to be able to say how much is enough.

## Decision

**What is limited.** Workspaces per user; and per workspace agents, automations, Skills,
agent runs at the same time, agent runs in 24 hours, and the bytes it stores.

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

### Runs

**A run is asked for before it leaves a trace.** `runner.run` is the one way to an
agent, so it asks there (`internal/runtime/admission`): after the session's turn has
come, since the messages that wait for one session do not run at the same time, and
before it writes a record or a session. What is refused is not recorded, or trying
again would keep the limit reached.

**24 hours are counted in the database**, from the Invocation records: no second count
to keep right, and no time zones. The count comes before the record and there is no
lock, so requests at the same time can pass the limit together, by as many as there
are. An answer to a paused workflow counts but is not refused, or a workflow that has
begun could never end.

**What runs now is counted in Redis**, in a sorted set per workspace whose members lapse
unless they are renewed. One script drops the lapsed, compares and adds. The places of a
Pod that crashes are free 30 seconds later. The existing leases do not fit: they have
one holder, and end the work of a holder that loses them. Here nothing ends a run. A
place that lapsed is taken again with the next renewal.

**Without an answer the run starts.** When Redis does not answer within a second, or the
limit cannot be read, there is no limit. A quota protects the platform's resources; it
is not a security boundary, and an outage of Redis should not become one of every chat.

**An entry point can ask first** and hand its place to the runner in the context. The
Chat does, because a Detached Run has its own record before it reaches the runner;
automations do, because nobody is waiting for them: they wait up to 10 minutes for a
place. The OpenAI-compatible endpoint does not have to: it sends no headers before the
first chunk, so a refusal by the runner can still be a 429. "Run now" asks only for the
runs within 24 hours, if the automation begins with an agent, so that the user is told at
once; a run that only has to wait for a place is accepted.

**A refused message is answered and not kept.** Each protocol says it in its own way:
`resource_exhausted` with the detail over RPC; `RUN_ERROR` with `quota_exceeded` in
AG-UI, so that clients show it in the conversation; HTTP 429 with `insufficient_quota` in
the OpenAI-compatible API, as client libraries repeat `rate_limit_exceeded` on their own;
-32029 in A2A. Telegram, Linear and Plane store the reason and send it like a reply. They
mark a message as running before they ask the runner, and a failure after that is for a
person to look at; this one is not, since the agent did not run. This rests on one rule: a
`*quota.ExceededError` leaves the runner only when the run never began. What a tool runs
into goes to the model.

### Storage

**What counts is what is in S3 for a workspace**: the kept versions of agent files, the
files of Skills, the images of sessions. Text is in the database and is not counted,
which is accepted.

**Old versions of files go.** Every save and every append stored a full copy forever,
which nobody could see or delete. The last 20 are kept. A save drops what is older in
its transaction and is checked without that, so a file can be made smaller when the
storage is full.

**Files are exact, images are not.** A file is stored by one request, which checks under
the lock. An image comes with a message and is stored while the agent runs, so the
message is checked before the run, and each run at the same time can add up to 20 MiB.
The entry points check when the message arrives, so that it is refused at once, and the
runner again when its turn in the session has come: messages for one session wait for each
other, and together would pass the limit by any amount.

**Nobody holds the lock of the workspace during an upload.** What is new is uploaded
first and deleted again if it is refused. A Skill file is overwritten under a fixed key, so
for one that grows the refusal has to come before: a short transaction raises its recorded
size and checks that, and the upload goes on only while the size is still there. The
janitor corrects what a failed upload leaves too high. An upload that has begun goes on to
its end even if the client is gone, or that could leave content behind that counts for
nothing.

**Waiting for a lock costs a database connection**, so of the saves of files and Skills in
one workspace only two at a time get that far in a Pod (`postgres.Turns`). The others wait
without a connection, and give up when their client does. So a workspace that saves
hundreds of files at once does not take the connections of the others.

**An image that the model makes is dropped when the storage is full**, and the history
says so. Otherwise messages with only text would go on filling it.

## Alternatives considered

- **Refusing runs when Redis is down**: see above.
- **A running total of bytes per workspace**: every place that stores or deletes would
  have to keep it right. A sum over the workspace's rows is fast enough.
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
- With a limit on storage, saves in one workspace take turns for the time of one sum.
- Versions beyond the last 20 are deleted after the upgrade, whether there is a limit or
  not.
- Automations that wait for a place have no order; each asks again every few seconds.
- The app tells the limit of a refused Chat run from the text of the error, as `RUN_ERROR`
  has no place for a detail. A contract test pins the text.
- Text, calls through the MCP Gateway, and runs of global admins without a workspace are
  not limited.
