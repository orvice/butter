# ADR-0023: MCP clients reach a workspace's MCP servers through Butter, with keys of their own

- Status: Accepted
- Date: 2027-01-01
- Issue: BUTTER-38 (BUTTER-40, BUTTER-41, BUTTER-42)
- Builds on: ADR-0005 / ADR-0008 (credentials that are written and never read),
  ADR-0021 (expiry in two steps), ADR-0022 (addresses that users enter)

## Context

Claude Code, Cursor and other MCP clients connect to each MCP server on their
own. Every client holds the real token of every server, a server with OAuth has to
be authorized once per client, and nobody can say afterwards what was called.

Butter already has what a place in between needs. It knows the MCP servers of a
workspace, holds their credentials, and renews their OAuth tokens for its own
agents. What it has no fitting credential for is the client: an API token (`api:*`)
reaches everything in its workspace.

Two generations of the protocol are in use, and both have to work:

- Up to version `2025-11-25`, a client begins with `initialize` and may get a
  session. A server may drop the stream of an answer and have the client fetch the
  rest.
- From version `2026-07-28` on, every request stands alone. `server/discover` takes
  the place of `initialize`, there are no sessions, and headers repeat parts of the
  message.

## Decision

Butter passes the requests of MCP clients on to the servers of a workspace, in
`internal/mcpgateway`.

### 1. One address per server, and nothing is joined together

```
/api/workspaces/<workspace_id>/mcp-gateway/<server_id>
```

A client sees the one server it asked for, with its own tool names, sessions and
errors. A single address for all servers would have to rename tools that two of them
share, join their lists and their sessions, and explain what it means when one of
five is down.

The address uses the ID that the server already has. It does not change with the
name that is shown, and another alias would be one more thing to keep unique. New
IDs are therefore limited to lower-case letters, digits and hyphens. Servers that
have another ID keep it.

### 2. Keys of their own, not API tokens

A gateway key (`mgw_…`) is a row in `mcp_gateway_keys`, stored as a hash and shown
once. It names the servers it may use, and for each either the tools or, in so many
words, all tools. A key that names nothing can use nothing. That is the opposite of
a server's `tool_filter`, where an empty list lets everything through, and it is
deliberate: a key goes to a program on somebody's laptop.

With a table and a prefix of their own, keys and API tokens cannot be taken for
each other. The route is the only one that `AuthMiddleware` leaves alone; the
gateway looks the key up itself, accepts nothing else there, and the key opens
nothing else. Owners and admins manage keys, as they manage API tokens.

A key is sent as `Authorization: Bearer` or as `X-MCP-Key`. If the second is there,
only it counts, so that a client with a bearer token of another kind can still say
which one is meant.

### 3. The database is asked on every request

Key and server are read for every request. Revoking a key, taking a tool from it, or
changing a server's `tool_filter` holds from the next request on, at every Pod. The
runtime configuration that agents use is not good enough for that: it is brought up
to date only where the change was made.

The gateway keeps no state between requests, so the requests of one session may
reach different Pods.

### 4. Only what has to do with tools, read strictly

Passed on are `initialize`, `server/discover`, `ping`, `tools/list` and `tools/call`,
four notifications that go with them, and the client's answers to what the server
asks during a call. Everything else is refused: `resources/read` would give a key
more than the tools it names.

A check is worth nothing if the server reads the message differently from the
gateway. Parsers disagree on names that are repeated, on other spellings of a name
(Go's `encoding/json` takes `Name` for `name`, and also `paramſ`, with a long s, for
`params`) and on text that is not valid UTF-8. So these are refused, and with them
fields that JSON-RPC does not have, batches, messages that are a request and a
response at once, calls without an ID, and headers that contradict the body. What is
sent on is the message as it was understood, not the bytes that came in. The arguments
of a tool are its own affair: there, only repeated names are refused.

From the client's headers, only those of the protocol are sent on, and nothing of
the query in its address: some servers take their limits from the query, and a
client could lift them.

### 5. Refusals fit the generation of the client

The newer protocol expects an HTTP error together with the JSON-RPC error. In the
older one a 404 means that the session has ended, and a client would start over. So
a method that is not passed on is answered with 404 in the newer protocol and with 200
in the older one, and a tool that the key may not use with 400 and 200, each with the
same JSON-RPC error.

A tool that the key may not use is answered like one that does not exist, and so is
a server. A key that is revoked, expired, unknown or of another workspace is always
the same 401. It names no way to sign in, because clients would follow it.

From answers, the capabilities other than tools are taken out, together with the
promise to report changes of the tool list. Otherwise clients ask for what the
gateway refuses. Lists are filtered and marked as not to be cached, because each
key sees another one.

### 6. The gateway resumes broken streams itself

When an older server drops the stream of an answer, the gateway fetches the rest and
the client keeps its one stream. If clients did this, the rest would be the answer to
another request, in which the gateway cannot see what was asked and so how to filter
it, and one call would leave several records.

What is left of GET is a stream for what the server says of its own accord. Clients
work without it, so GET is answered with 405.

### 7. A refused token is renewed once

A server can refuse an OAuth token before it expires, for example after it was
revoked. The token is then renewed and the request is sent once more. It runs under
the same lease as every other renewal, so several callers renew it once. A token
that was stored less than 30 seconds ago is not renewed again: a server that refuses
every token would otherwise cost a renewal with every request. This is part of
`internal/mcpoauth`, so agents have it as well.

If that does not help, somebody has to authorize the server again. The client is
told so in a JSON-RPC error with status 200. With a 401 or 403 it would try to sign
in by itself, at Butter.

### 8. Errors of the server become fixed texts

A server's URL can hold a key, and error pages, redirects and network errors repeat
the URL. So none of them is passed on or logged. The client gets one of a few fixed
texts, the log and the record a short code.

Two errors do pass, since clients act on them: 400, by which they tell the versions
of the protocol apart, and 404, which ends a session. Of these, a JSON-RPC error is
kept, unless it repeats a part of the URL. What a tool itself returns is not touched.

### 9. What was called is on record, and what came back is not

Each `tools/call` and `tools/list` with a valid key leaves one record in
`mcp_gateway_calls`, refused ones included. Only what is not one valid message, such as
a batch or one that repeats a name, leaves none.

- **It is written after the answer.** The client does not wait for the database, and
  a record that cannot be written costs a warning in the log, not the call.
- **There are six results**: success, tool error, upstream failure, denied, input
  required, and interrupted. They are read from the answer as it passes by, since
  the HTTP status is 200 for most of them.
- **Arguments are kept without their secrets**, cut to 4096 bytes. A field whose
  name says that it is secret goes as a whole, and known shapes of keys go from
  every other text.
- **Results are never kept**, nor is the server's own wording of an error.
- **Invalid keys leave no record**, at most a line in the process log, so that nobody
  without a key can fill the table.
- **The expiry is fixed when a record is written**, from the number of days set at
  the server (1 to 365, otherwise 30). Changing it later affects later records only.
  Only owners and admins may change it: whoever could shorten it could shorten the
  trace of their own calls.

### 10. A new server ends the access to an earlier one

A later server with the same ID must not inherit the keys of the earlier one. The
obvious moment to take a server out of all keys is its deletion, but a deletion can
be undone: Butter brings the server back when an agent turns out to need it, and the
keys would have lost it for good. So the keys are cleaned when the deletion is final,
and that may fail. What the next server can rely on is that they are cleaned again
once it was created, or it is not created at all: its ID was free, so whatever the
keys still say is not about it.

### 11. At shutdown the gateway counts its own calls

On SIGTERM it refuses new requests with 503, waits up to 10 seconds for the calls
under way and their records, and then cuts the rest short. Those are recorded as
interrupted, for which there are 3 more seconds. The storage closes after that.

The HTTP servers cannot do this waiting. They know nothing of the records, which are
written after the answer, and the one on `:8081` also holds the connections of the
daemons, which never end.

A client could keep a call from ever ending, and so from being recorded, by not
reading its answer. So the client gets 30 seconds for every piece of an answer and for
sending its request, and one second at shutdown.

### 12. Nobody reads the credentials of a server back

A member who can read a server's token can go past the gateway. So every RPC that
returns an MCP server of a workspace shows header values and the `client_secret` as
`***`, to owners, admins and API tokens too. `UpdateMCPServerKeepingCredentials`
keeps what was not entered again, as long as it goes where it went before.

A secret that is set is shown as `***` and not as empty. Older apps send the whole
server back when they save it. They would delete the secret with an empty value,
while `***` is refused and nothing is lost.

Global presets are the exception: global admins still see them in full, since there
is no update for them that keeps the stored credentials.

## Not done

- Servers that run as a local process (stdio), and the old SSE transport.
- One address for several servers.
- `resources`, `prompts`, and news about changed tool lists.
- Comparing the `Mcp-Param-*` headers of the newer protocol with the arguments. They
  are passed on as they are, and the server has to refuse those that do not match.
- Limits on how often a key may call.
- Sending Butter's own agents through the gateway. They go to the servers directly,
  and their calls are not in this log.
- Servers written into an agent's own configuration (`mcp_servers`). The gateway does
  not serve them, and whoever can read the agent still reads their credentials.
- Pages for keys and the log in the Flutter app.

## Consequences

- A client needs an address and a key. A server with OAuth is authorized once, in
  the dashboard, for all of them.
- **All keys share one identity at the server.** It cannot tell clients apart, and
  its own log names whoever authorized it. Only Butter's log says which key was used.
- **A session is not tied to a key.** In the older protocol, another key of the
  workspace that gets hold of a session ID can go on with that session, though only
  with the tools it may use itself.
- **Members can still change MCP servers**, and so decide where existing keys lead
  and what `tool_filter` lets through. A key that has to stay narrow should name its
  tools instead of taking all of them.
- **The URL of a server is still shown**, because it has to be edited. Secrets
  belong in headers.
- **Secrets can remain in the log.** One that stands in a field with an innocent
  name, in no known shape, is kept until the record expires. Only owners and admins
  can read the log.
- **The log is not proof.** A process that is killed leaves no record of the calls
  it was busy with, and neither does one that cannot reach the database.
- Every request costs two reads, and every call one write.
- Nobody can look up a credential in Butter any more. Who wants to use one elsewhere
  has to keep it elsewhere.
