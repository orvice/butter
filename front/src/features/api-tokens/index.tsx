import { useState } from "react";
import { toast } from "sonner";
import {
  MCP_AGENT_WRITE_SCOPE,
  MCP_AUTOMATION_WRITE_SCOPE,
  useAPITokens,
  useCreateAPIToken,
  useRevokeAPIToken,
} from "@/api/apitokens";
import { BASE_URL } from "@/api/transport";
import { useCanManageWorkspace } from "@/hooks/use-workspace-role";
import { useWorkspace } from "@/hooks/use-workspace";
import { Page, PageHeader, PageScroll } from "@/components/butter/page-parts";
import { StatusBadge } from "@/components/butter/primitives";
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { DataTable, type Column } from "@/components/data-table";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Copy, KeyRound, Trash2 } from "lucide-react";
import type { APIToken } from "@/types/api";

function apiOrigin(): string {
  const configuredBaseURL = BASE_URL.replace(/\/+$/, "");
  return configuredBaseURL || window.location.origin;
}

function openAISDKBaseURL(): string {
  return `${apiOrigin()}/api/v1`;
}

function workspaceMCPURL(workspaceId: string): string {
  return `${apiOrigin()}/api/workspaces/${encodeURIComponent(workspaceId)}/mcp`;
}

function MCPEditorOption({
  id,
  name,
  label,
  description,
  checked,
  onChange,
}: {
  id: string;
  name: string;
  label: string;
  description: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div>
      <label className="flex min-h-12 cursor-pointer items-center gap-2 text-sm font-medium" htmlFor={id}>
        <input
          id={id}
          name={name}
          type="checkbox"
          className="size-4 shrink-0 accent-primary"
          aria-describedby={`${id}-description`}
          checked={checked}
          onChange={(event) => onChange(event.target.checked)}
        />
        {label}
      </label>
      <p id={`${id}-description`} className="text-xs text-muted-foreground">
        {description}
      </p>
    </div>
  );
}

export function APITokens() {
  const { data, isLoading } = useAPITokens();
  const create = useCreateAPIToken();
  const revoke = useRevokeAPIToken();
  // A token acts for the whole workspace, so only owners and admins mint or
  // revoke one (the server enforces it).
  const { canManage, canOwn } = useCanManageWorkspace();

  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [mcpAutomationEditor, setMcpAutomationEditor] = useState(false);
  const [mcpAgentEditor, setMcpAgentEditor] = useState(false);
  const [revealedSecret, setRevealedSecret] = useState<{ name: string; secret: string } | null>(null);

  const tokens = data?.tokens ?? [];
  const sdkBaseURL = openAISDKBaseURL();
  const { selectedWorkspaceId } = useWorkspace();
  const mcpURL = selectedWorkspaceId ? workspaceMCPURL(selectedWorkspaceId) : "";

  function handleCreateOpenChange(open: boolean) {
    setCreateOpen(open);
    if (!open) {
      setMcpAutomationEditor(false);
      setMcpAgentEditor(false);
    }
  }

  function handleCreate() {
    if (!newName.trim()) {
      toast.error("Name is required");
      return;
    }
    create.mutate(
      { name: newName.trim(), mcpAutomationEditor, mcpAgentEditor },
      {
        onSuccess: (res) => {
          handleCreateOpenChange(false);
          setNewName("");
          setRevealedSecret({ name: res.token.name, secret: res.secret });
        },
        onError: (e) => toast.error(e.message),
      },
    );
  }

  const columns: Column<APIToken>[] = [
    {
      header: "Name",
      cell: (token) => (
        <div className="flex flex-wrap items-center gap-2">
          {token.name}
          {token.scopes?.includes(MCP_AUTOMATION_WRITE_SCOPE) && (
            <Badge variant="secondary">MCP automation editor</Badge>
          )}
          {token.scopes?.includes(MCP_AGENT_WRITE_SCOPE) && (
            <Badge variant="secondary">MCP agent editor</Badge>
          )}
        </div>
      ),
    },
    {
      header: "Prefix",
      cell: (t) => <span className="font-mono text-xs">{t.prefix ?? "-"}…</span>,
    },
    {
      header: "Created",
      cell: (t) => (
        <span className="text-xs text-muted-foreground">
          {t.created_at ? new Date(t.created_at).toLocaleDateString() : "-"}
        </span>
      ),
    },
    {
      header: "Last used",
      cell: (t) => (
        <span className="text-xs text-muted-foreground">
          {t.last_used_at ? new Date(t.last_used_at).toLocaleString() : "Never"}
        </span>
      ),
    },
    {
      header: "Status",
      cell: (t) =>
        t.revoked ? (
          <StatusBadge status="disabled" label="Revoked" />
        ) : (
          <StatusBadge status="success" label="Active" />
        ),
    },
    {
      header: "Actions",
      cell: (t) =>
        t.revoked || !canManage ? null : (
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              revoke.mutate(t.id, {
                onSuccess: () => toast.success("Token revoked"),
                onError: (e) => toast.error(e.message),
              })
            }
          >
            <Trash2 className="mr-1 h-3 w-3" /> Revoke
          </Button>
        ),
    },
  ];

  return (
    <Page>
      <PageHeader
        title="API Tokens"
        subtitle="Manage bearer tokens for external integrations and Workspace MCP."
        actions={
          canManage ? (
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <KeyRound />
              Generate New Token
            </Button>
          ) : undefined
        }
      />
      <PageScroll>
        <Card>
          <CardHeader>
            <CardTitle>Bearer Tokens</CardTitle>
            <CardDescription>
              General API tokens can reach every session in the workspace. MCP editor tokens are scoped to
              Workspace MCP.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-5">
            <div className="border-b pb-5">
              <div className="mb-2 space-y-0.5">
                <Label htmlFor="openai-sdk-base-url">OpenAI SDK Base URL</Label>
                <p className="text-xs text-muted-foreground">Use a generated bearer token to authenticate requests to this endpoint.</p>
              </div>
              <div className="flex items-center gap-2">
                <Input id="openai-sdk-base-url" readOnly value={sdkBaseURL} className="font-mono text-xs" />
                <Button
                  type="button"
                  size="icon"
                  variant="outline"
                  aria-label="Copy OpenAI SDK Base URL"
                  title="Copy OpenAI SDK Base URL"
                  onClick={() => {
                    navigator.clipboard.writeText(sdkBaseURL);
                    toast.success("OpenAI SDK Base URL copied");
                  }}
                >
                  <Copy className="h-4 w-4" />
                </Button>
              </div>
            </div>
            <div className="border-b pb-5">
              <div className="mb-2 space-y-0.5">
                <Label htmlFor="workspace-mcp-url">Workspace MCP URL</Label>
                <p className="text-xs text-muted-foreground">
                  Connect clients over Streamable HTTP and authenticate with{" "}
                  <code className="font-mono">Authorization: Bearer &lt;token&gt;</code>.
                </p>
              </div>
              <div className="flex items-center gap-2">
                <Input
                  id="workspace-mcp-url"
                  readOnly
                  value={mcpURL}
                  placeholder="Select a workspace to see its MCP URL"
                  className="font-mono text-xs"
                />
                <Button
                  type="button"
                  size="icon"
                  variant="outline"
                  aria-label="Copy Workspace MCP URL"
                  title="Copy Workspace MCP URL"
                  disabled={!mcpURL}
                  onClick={() => {
                    navigator.clipboard.writeText(mcpURL);
                    toast.success("Workspace MCP URL copied");
                  }}
                >
                  <Copy className="h-4 w-4" />
                </Button>
              </div>
            </div>
            <DataTable
              columns={columns}
              data={tokens}
              isLoading={isLoading}
              emptyMessage="No tokens yet. Generate one to enable external API access."
            />
          </CardContent>
        </Card>
      </PageScroll>

      {/* Create dialog */}
      <Dialog open={createOpen} onOpenChange={handleCreateOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>New API Token</DialogTitle>
            <DialogDescription>
              The secret will be shown once after creation. Save it somewhere safe.
            </DialogDescription>
          </DialogHeader>
          <form
            method="post"
            className="space-y-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (!create.isPending) handleCreate();
            }}
          >
            <div className="space-y-2">
              <Label htmlFor="token-name">Name</Label>
              <Input
                id="token-name"
                name="name"
                placeholder="e.g. Zendesk Ingestion"
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                autoFocus
                required
              />
            </div>
            {canOwn && (
              <fieldset>
                <legend className="text-sm font-medium">Workspace MCP editing</legend>
                <p className="text-xs text-muted-foreground">
                  Either option limits the token to Workspace MCP: it can read the workspace inventory and edit
                  only what you allow here.
                </p>
                <MCPEditorOption
                  id="mcp-automation-editor"
                  name="mcp_automation_editor"
                  label="Allow editing automations through MCP"
                  description="Create, run and update automations."
                  checked={mcpAutomationEditor}
                  onChange={setMcpAutomationEditor}
                />
                <MCPEditorOption
                  id="mcp-agent-editor"
                  name="mcp_agent_editor"
                  label="Allow editing agents through MCP"
                  description="Change the instructions, model, tools and other settings of existing agents."
                  checked={mcpAgentEditor}
                  onChange={setMcpAgentEditor}
                />
              </fieldset>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => handleCreateOpenChange(false)}>
                Cancel
              </Button>
              <Button type="submit" disabled={create.isPending}>
                {create.isPending ? "Creating…" : "Generate"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Reveal secret once */}
      <Dialog open={!!revealedSecret} onOpenChange={(o) => !o && setRevealedSecret(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Token created: {revealedSecret?.name}</DialogTitle>
            <DialogDescription>
              Copy this secret now. You will not be able to see it again.
            </DialogDescription>
          </DialogHeader>
          <div className="flex items-center gap-2 rounded-md border bg-muted p-3 font-mono text-xs">
            <span className="flex-1 break-all">{revealedSecret?.secret}</span>
            <Button
              size="icon"
              variant="ghost"
              onClick={() => {
                if (revealedSecret?.secret) {
                  navigator.clipboard.writeText(revealedSecret.secret);
                  toast.success("Copied to clipboard");
                }
              }}
            >
              <Copy className="h-4 w-4" />
            </Button>
          </div>
          <DialogFooter>
            <Button onClick={() => setRevealedSecret(null)}>Done</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Page>
  );
}
