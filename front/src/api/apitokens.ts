import { useMutation, useQuery, useQueryClient, type QueryMeta } from "@tanstack/react-query";
import { APITokenKind, APITokenService, type APIToken as PbAPIToken } from "@/gen/agents/v1/api_token_pb";
import type { APIToken } from "@/types/api";
import { tsToISO } from "./_proto-bridge";
import { makeClient } from "./transport";

const client = makeClient(APITokenService);

export const MCP_AUTOMATION_WRITE_SCOPE = "mcp:automations:write";
export const MCP_AGENT_WRITE_SCOPE = "mcp:agents:write";

export function toAPIToken(t: PbAPIToken): APIToken {
  return {
    id: t.id,
    name: t.name,
    prefix: t.prefix,
    created_at: tsToISO(t.createdAt),
    last_used_at: tsToISO(t.lastUsedAt),
    revoked: t.revoked,
    kind: APITokenKind[t.kind],
    scopes: t.scopes,
    expires_at: tsToISO(t.expiresAt),
    daemon_runtime_id: t.daemonRuntimeId,
    workspace_id: t.workspaceId,
  };
}

async function listAPITokens(): Promise<{ tokens?: APIToken[] }> {
  const res = await client.listAPITokens({});
  return { tokens: res.tokens.map(toAPIToken) };
}

async function createAPIToken(input: {
  name: string;
  mcpAutomationEditor: boolean;
  mcpAgentEditor: boolean;
}): Promise<{ token: APIToken; secret: string }> {
  const res = await client.createAPIToken(input);
  if (!res.token) throw new Error("server returned no token");
  const wanted = [
    input.mcpAutomationEditor && MCP_AUTOMATION_WRITE_SCOPE,
    input.mcpAgentEditor && MCP_AGENT_WRITE_SCOPE,
  ].filter((scope) => scope !== false);
  const { scopes } = res.token;
  if (
    wanted.length > 0 &&
    (scopes.length !== wanted.length || !wanted.every((scope) => scopes.includes(scope)))
  ) {
    // An older server ignores an option it does not know and issues a token
    // that may do more, or less. Revoke that token before returning an error,
    // without revealing its secret.
    await revokeAPIToken(res.token.id);
    throw new Error("Upgrade the server before generating this MCP editor token.");
  }
  return { token: toAPIToken(res.token), secret: res.secret };
}

async function revokeAPIToken(id: string): Promise<{ token: APIToken }> {
  const res = await client.revokeAPIToken({ id });
  if (!res.token) throw new Error("server returned no token");
  return { token: toAPIToken(res.token) };
}

export function useAPITokens(meta?: QueryMeta) {
  return useQuery({ meta, queryKey: ["api-tokens"], queryFn: listAPITokens });
}

export function useCreateAPIToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: createAPIToken,
    onSettled: () => qc.invalidateQueries({ queryKey: ["api-tokens"] }),
  });
}

export function useRevokeAPIToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: revokeAPIToken,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["api-tokens"] }),
  });
}
