# ADR-0022: Addresses that users enter lead outside, unless an administrator allows more

- Status: Accepted
- Date: 2026-12-29
- Issue: BUTTER-29

## Context

Members of a workspace enter the addresses of models, MCP servers, remote agents,
ButterBoxes, mem0 servers and webhooks, and Butter connects to them. It runs
inside a network whose services often trust whoever reaches them: databases,
dashboards, the metadata service of a cloud. Some of these features return part of
the answer. Since anybody with an account can own a workspace, that gave every
user a way into that network.

## Decision

Butter connects to an address that a user entered only if it is public. An
administrator can allow more in the configuration, for the whole deployment:

```yaml
outbound:
  allow: ["10.1.0.0/16", "192.168.1.5", "mem0.internal", "*.svc.cluster.local"]
```

- **The check is made on the IP address of each connection**, in
  `internal/netguard`, not on the text of the URL when it is saved. A name that
  later resolves to something else, a redirect, and an address that another
  server names (an agent card, OAuth metadata) are therefore checked as well.
- **An entry with a name allows whatever it resolves to**, since the IP addresses
  of services in a cluster change.
- **The same rule holds for everybody**, global admins included. What is inside is
  the business of who runs the deployment, not of an account.
- **Addresses that only an administrator enters are exempt**: Git hosts, sign-in
  providers, storage, the provider profile of Plane.
- **It fails closed.** Without a configuration nothing inside can be reached, and
  an entry that cannot be read keeps the program from starting.

Through a proxy from the environment, the proxy makes the connection. There the
address is resolved and checked before the request is handed over. A name that only
the proxy can resolve is left to it.

## Alternatives considered

- **Check the URL when it is saved**: gives an earlier error, but a name can
  resolve to something else a minute later.
- **A list per workspace, kept by its owner**: anybody can own a workspace.
- **Leave it to the network policy of the cluster**: still a good idea, but it
  cannot tell Butter's own connections to its database from those for a user.

## Consequences

- A deployment that uses a model, an MCP server, a ButterBox or a mem0 server in
  its own network has to allow it, or it stops working with an error that names
  the setting.
- Behind a transparent proxy that answers DNS with made-up addresses (the "fake
  IP" mode of Clash and others), every name looks internal. The range it uses,
  usually `198.18.0.0/15`, has to be allowed. The proxy then decides what can be
  reached.
- What an administrator allows, every user of the deployment can reach.
