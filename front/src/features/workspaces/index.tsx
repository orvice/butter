import { useEffect, useMemo, useRef, useState } from "react";
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { ConnectError } from "@connectrpc/connect";
import { toast } from "sonner";
import { Building2, Trash2, UserPlus } from "lucide-react";
import { Page, PageHeader, PageScroll } from "@/components/butter/page-parts";
import { DataTable, type Column } from "@/components/data-table";
import { DeleteDialog } from "@/components/delete-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { useUsers } from "@/api/auth";
import {
  useAddWorkspaceMember,
  useDeleteWorkspace,
  useRemoveWorkspaceMember,
  useUpdateWorkspace,
  useUpdateWorkspaceMember,
  useWorkspaceMembers,
} from "@/api/workspaces";
import { useAuth } from "@/hooks/use-auth";
import { useWorkspace } from "@/hooks/use-workspace";
import { useCanManageWorkspace } from "@/hooks/use-workspace-role";
import type { WorkspaceMember } from "@/gen/agents/v1/workspace_pb";

type WorkspaceMemberRecord = WorkspaceMember & {
  workspace_id?: string;
  user_id?: string;
  created_at?: Timestamp;
};

const MEMBER_ROLES = ["owner", "admin", "member"];

function workspaceMemberUserId(member: WorkspaceMemberRecord) {
  return member.userId || member.user_id || "";
}

function workspaceMemberCreatedAt(member: WorkspaceMemberRecord) {
  return member.createdAt || member.created_at;
}

function memberLabel(member: WorkspaceMemberRecord) {
  return member.displayName || member.username || "Unknown user";
}

function formatDate(value?: Timestamp) {
  if (!value) return "-";
  const millis = Number(value.seconds ?? 0) * 1000 + Math.floor((value.nanos ?? 0) / 1_000_000);
  return new Date(millis).toLocaleString();
}

export function WorkspacePage() {
  const { workspaces, selectedWorkspace, selectedWorkspaceId, clearSelectedWorkspace } = useWorkspace();
  const { data: membersData, isLoading: membersLoading } = useWorkspaceMembers(selectedWorkspaceId);
  const { isAdmin } = useAuth();
  const { canOwn } = useCanManageWorkspace();
  // Only global admins may list users. Everyone else types a username.
  const { data: usersData } = useUsers({ enabled: isAdmin });
  const updateWorkspace = useUpdateWorkspace();
  const deleteWorkspace = useDeleteWorkspace();
  const addMember = useAddWorkspaceMember();
  const updateMember = useUpdateWorkspaceMember();
  const removeMember = useRemoveWorkspaceMember();

  const members = useMemo(() => membersData?.members ?? [], [membersData?.members]);

  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [description, setDescription] = useState("");
  const usernameInput = useRef<HTMLInputElement>(null);
  const [memberUsername, setMemberUsername] = useState("");
  const [memberError, setMemberError] = useState("");
  const [memberRole, setMemberRole] = useState("member");
  const [deleteOpen, setDeleteOpen] = useState(false);

  useEffect(() => {
    queueMicrotask(() => {
      setName(selectedWorkspace?.name ?? "");
      setSlug(selectedWorkspace?.slug ?? "");
      setDescription(selectedWorkspace?.description ?? "");
    });
  }, [selectedWorkspace?.description, selectedWorkspace?.id, selectedWorkspace?.name, selectedWorkspace?.slug]);

  const availableUsers = useMemo(
    () => (usersData?.users ?? []).filter((user) => !members.some((member) => workspaceMemberUserId(member) === user.id)),
    [members, usersData?.users],
  );

  function handleWorkspaceUpdate(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedWorkspaceId) return;
    if (!name.trim()) {
      toast.error("Workspace name is required");
      return;
    }
    if (!slug.trim()) {
      toast.error("Workspace slug is required");
      return;
    }

    updateWorkspace.mutate(
      {
        id: selectedWorkspaceId,
        name: name.trim(),
        slug: slug.trim(),
        description: description.trim(),
      },
      {
        onSuccess: () => toast.success("Workspace updated"),
        onError: (error) => toast.error(error.message),
      },
    );
  }

  function handleAddMember(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedWorkspaceId) return;
    addMember.mutate(
      {
        workspace_id: selectedWorkspaceId,
        username: memberUsername.trim(),
        role: memberRole,
      },
      {
        onSuccess: () => {
          toast.success("Member added");
          setMemberUsername("");
          setMemberRole("member");
        },
        onError: (error) => {
          setMemberError(error instanceof ConnectError ? error.rawMessage : error.message);
          usernameInput.current?.focus();
        },
      },
    );
  }

  function handleMemberRoleChange(member: WorkspaceMemberRecord, role: string | null) {
    const userId = workspaceMemberUserId(member);
    if (!selectedWorkspaceId || !userId || !role || role === member.role) return;
    updateMember.mutate(
      {
        workspace_id: selectedWorkspaceId,
        user_id: userId,
        role,
      },
      {
        onSuccess: () => toast.success("Member role updated"),
        onError: (error) => toast.error(error.message),
      },
    );
  }

  function handleRemoveMember(member: WorkspaceMemberRecord) {
    const userId = workspaceMemberUserId(member);
    if (!selectedWorkspaceId || !userId) return;
    removeMember.mutate(
      {
        workspace_id: selectedWorkspaceId,
        user_id: userId,
      },
      {
        onSuccess: () => toast.success("Member removed"),
        onError: (error) => toast.error(error.message),
      },
    );
  }

  function handleDeleteWorkspace() {
    if (!selectedWorkspaceId) return;
    deleteWorkspace.mutate(selectedWorkspaceId, {
      onSuccess: () => {
        clearSelectedWorkspace();
        setDeleteOpen(false);
        toast.success("Workspace deleted");
      },
      onError: (error) => toast.error(error.message),
    });
  }

  const columns: Column<WorkspaceMemberRecord>[] = [
    {
      header: "Member",
      cell: (member) => (
        <div>
          <div className="font-medium">{memberLabel(member)}</div>
          <div className="text-xs text-muted-foreground">
            {member.username ? `@${member.username}` : workspaceMemberUserId(member)}
          </div>
        </div>
      ),
    },
    {
      header: "Role",
      cell: (member) => (
        <Select
          value={member.role || "member"}
          onValueChange={(value) => handleMemberRoleChange(member, value)}
          disabled={!canOwn}
        >
          <SelectTrigger className="w-32" aria-label={`Role of ${memberLabel(member)}`}>
            <SelectValue placeholder="Role" />
          </SelectTrigger>
          <SelectContent>
            {MEMBER_ROLES.map((role) => (
              <SelectItem key={role} value={role}>
                {role}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ),
    },
    {
      header: "Joined",
      cell: (member) => <span className="text-xs text-muted-foreground">{formatDate(workspaceMemberCreatedAt(member))}</span>,
    },
    {
      header: "Actions",
      cell: (member) => (
        <Button
          variant="ghost"
          size="sm"
          onClick={() => handleRemoveMember(member)}
          disabled={!canOwn || removeMember.isPending}
        >
          Remove
        </Button>
      ),
    },
  ];

  return (
    <Page>
      <PageHeader
        title="Workspace Settings"
        subtitle="Manage the active workspace profile and its members."
      />
      <PageScroll className="space-y-6">
      <Card>
        <CardHeader className="flex flex-col items-start justify-between gap-3 sm:flex-row">
          <div>
            <CardTitle className="flex items-center gap-2">
              <Building2 className="h-5 w-5" />
              Workspace Profile
            </CardTitle>
            <CardDescription>Update the active workspace metadata used across the dashboard.</CardDescription>
          </div>
          {workspaces.length > 0 ? <Badge variant="outline">{workspaces.length} available</Badge> : null}
        </CardHeader>
        <CardContent>
          {selectedWorkspace ? (
            <form className="space-y-4" onSubmit={handleWorkspaceUpdate}>
              <div className="grid gap-4 md:grid-cols-2">
                <div className="space-y-2">
                  <Label htmlFor="workspace-name">Name</Label>
                  <Input
                    id="workspace-name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    disabled={updateWorkspace.isPending}
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="workspace-slug">Slug</Label>
                  <Input
                    id="workspace-slug"
                    value={slug}
                    onChange={(e) => setSlug(e.target.value.toLowerCase().trim().replace(/[^a-z0-9-]+/g, "-"))}
                    disabled={updateWorkspace.isPending}
                  />
                </div>
              </div>
              <div className="space-y-2">
                <Label htmlFor="workspace-description">Description</Label>
                <Textarea
                  id="workspace-description"
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  disabled={updateWorkspace.isPending}
                  placeholder="Describe what this workspace is for"
                />
              </div>
              <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:gap-3 [&>*]:w-full sm:[&>*]:w-auto">
                <Button type="submit" disabled={updateWorkspace.isPending}>
                  {updateWorkspace.isPending ? "Saving..." : "Save changes"}
                </Button>
                <Button type="button" variant="destructive" onClick={() => setDeleteOpen(true)}>
                  <Trash2 className="mr-2 h-4 w-4" />
                  Delete workspace
                </Button>
              </div>
            </form>
          ) : (
            <div className="text-sm text-muted-foreground">Select a workspace from the header first.</div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Members</CardTitle>
          <CardDescription>
            {canOwn
              ? "Add people to the active workspace and adjust their roles."
              : "Only an owner can add people and change their roles."}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-6">
          {canOwn ? (
            <form className="space-y-2" onSubmit={handleAddMember}>
              <Label htmlFor="member-username">Username</Label>
              <div className="grid max-w-2xl gap-2 sm:grid-cols-[minmax(0,1fr)_8rem_auto]">
                <Input
                  ref={usernameInput}
                  id="member-username"
                  list="member-usernames"
                  value={memberUsername}
                  onChange={(e) => {
                    setMemberUsername(e.target.value);
                    setMemberError("");
                  }}
                  pattern=".*\S.*"
                  title="A username"
                  autoComplete="off"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  aria-invalid={memberError !== ""}
                  aria-describedby={memberError ? "member-username-error" : "member-username-help"}
                  readOnly={addMember.isPending}
                  required
                />
                <datalist id="member-usernames">
                  {availableUsers.map((user) => (
                    <option key={user.id} value={user.username}>
                      {user.displayName}
                    </option>
                  ))}
                </datalist>
                <Select value={memberRole} onValueChange={(value) => setMemberRole(value ?? "member")}>
                  <SelectTrigger className="w-full" aria-label="Role of the new member">
                    <SelectValue placeholder="Role" />
                  </SelectTrigger>
                  <SelectContent>
                    {MEMBER_ROLES.map((role) => (
                      <SelectItem key={role} value={role}>
                        {role}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button type="submit" disabled={addMember.isPending}>
                  <UserPlus className="mr-2 h-4 w-4" />
                  {addMember.isPending ? "Adding..." : "Add member"}
                </Button>
              </div>
              {memberError ? (
                <p id="member-username-error" className="text-sm text-destructive">
                  {memberError}
                </p>
              ) : (
                <p id="member-username-help" className="text-sm text-muted-foreground">
                  The exact username of someone with an account. People see theirs on their profile page.
                </p>
              )}
            </form>
          ) : null}
          <DataTable columns={columns} data={members} isLoading={membersLoading} emptyMessage="No workspace members found." />
        </CardContent>
      </Card>
      </PageScroll>

      <DeleteDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title="Delete workspace"
        description={`Delete ${selectedWorkspace?.name || selectedWorkspace?.slug || "this workspace"}? This cannot be undone.`}
        onConfirm={handleDeleteWorkspace}
        loading={deleteWorkspace.isPending}
      />
    </Page>
  );
}
