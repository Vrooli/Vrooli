import { useCallback, useRef, useState } from "react";

import {
  createRole as createRoleAPI,
  deleteRole as deleteRoleAPI,
  updateRole as updateRoleAPI,
  type RoleDTO,
} from "../api/workspaceRoles";
import { useWorkspaceStore, type RoleMeta } from "../stores/useWorkspaceStore";
import { logActionFailure, type ErrorInfo } from "../lib/errors";

// [REQ:P0-014e] Waiting Roles
function queueRoleWrite<T>(
  tails: Map<string, Promise<void>>,
  roleId: string,
  action: () => Promise<T>,
): Promise<T> {
  const previous = tails.get(roleId) ?? Promise.resolve();
  const request = previous.then(action);
  const tail = request.then(() => undefined, () => undefined);
  tails.set(roleId, tail);
  void tail.then(() => {
    if (tails.get(roleId) === tail) tails.delete(roleId);
  });
  return request;
}

/** Translate the wire shape into the store's shape, in exactly one place. */
export function roleFromDTO(dto: RoleDTO): RoleMeta {
  return {
    id: dto.id,
    groupId: dto.group_id,
    label: dto.label,
    command: dto.command,
    workingDir: dto.working_dir,
    incomingPrompt: dto.incoming_prompt,
    backend: dto.backend,
    targetId: dto.target_id,
    sessionId: dto.session_id,
    sortOrder: dto.sort_order,
  };
}

export interface CreateRoleOptions {
  groupId: string;
  label: string;
  command?: string;
  workingDir?: string;
  incomingPrompt?: string;
  backend?: string;
  targetId?: string;
  /** Set to attach the role to an already-running session. */
  sessionId?: string | null;
}

/**
 * Role operations commit to the server before changing local state. A failed
 * request leaves the last confirmed role visible and exposes the structured
 * failure for dismissal. Repeating an action starts a new request through its
 * owning control so stale captured updates cannot be replayed later.
 *
 * Creation is SERVER-FIRST and awaited: the backend mints the role id, and a
 * client-fabricated id would produce a role that no later update could reach.
 */
export function useRoleActions() {
  const addRole = useWorkspaceStore((s) => s.addRole);
  const updateRoleLocal = useWorkspaceStore((s) => s.updateRole);
  const removeRoleLocal = useWorkspaceStore((s) => s.removeRole);
  const setRoleSessionLocal = useWorkspaceStore((s) => s.setRoleSession);
  // The banner reflects the latest initiated action; every rejection is still logged.
  const [failure, setFailure] = useState<ErrorInfo | null>(null);
  const nextActionId = useRef(0);
  const latestActionId = useRef(0);
  const roleWriteTails = useRef(new Map<string, Promise<void>>());

  const run = useCallback(async function execute<T>(
    operation: string,
    context: Record<string, string | number | boolean>,
    action: () => Promise<T>,
  ): Promise<T> {
    const actionId = ++nextActionId.current;
    latestActionId.current = actionId;
    setFailure(null);
    const roleId = typeof context.role_id === "string" ? context.role_id : undefined;
    try {
      const result = await (roleId ? queueRoleWrite(roleWriteTails.current, roleId, action) : action());
      if (latestActionId.current === actionId) setFailure(null);
      return result;
    } catch (error) {
      const errorInfo = logActionFailure(operation, error, context);
      if (latestActionId.current === actionId) setFailure(errorInfo);
      throw error;
    }
  }, []);

  const createRole = useCallback(async (options: CreateRoleOptions): Promise<RoleMeta> => {
    return run("workspace.role.create", { group_id: options.groupId }, async () => {
      const dto = await createRoleAPI({
        group_id: options.groupId,
        label: options.label,
        command: options.command ?? "",
        working_dir: options.workingDir ?? "",
        incoming_prompt: options.incomingPrompt ?? "",
        backend: options.backend ?? "",
        target_id: options.targetId ?? "",
        session_id: options.sessionId ?? null,
      });
      const role = roleFromDTO(dto);
      addRole(role);
      return role;
    });
  }, [addRole, run]);

  const updateRole = useCallback((roleId: string, update: Partial<Omit<RoleMeta, "id">>) => run(
    "workspace.role.update", { role_id: roleId }, async () => {
      const dto = await updateRoleAPI(roleId, {
        ...(update.label !== undefined ? { label: update.label } : {}),
        ...(update.command !== undefined ? { command: update.command } : {}),
        ...(update.workingDir !== undefined ? { working_dir: update.workingDir } : {}),
        ...(update.incomingPrompt !== undefined ? { incoming_prompt: update.incomingPrompt } : {}),
        ...(update.backend !== undefined ? { backend: update.backend } : {}),
        ...(update.targetId !== undefined ? { target_id: update.targetId } : {}),
        ...(update.sortOrder !== undefined ? { sort_order: update.sortOrder } : {}),
        ...(update.groupId !== undefined ? { group_id: update.groupId } : {}),
        ...(update.sessionId !== undefined ? { session_id: update.sessionId } : {}),
      });
      updateRoleLocal(roleId, roleFromDTO(dto));
    },
  ), [run, updateRoleLocal]);

  const removeRole = useCallback((roleId: string) => run(
    "workspace.role.delete", { role_id: roleId }, async () => {
      await deleteRoleAPI(roleId);
      removeRoleLocal(roleId);
    },
  ), [removeRoleLocal, run]);

  /**
   * Point a role at a session, or (with null) return it to waiting.
   *
   * This is the one call the session-reconcile effect makes when a started
   * role's session finally appears, so it must stay cheap and idempotent.
   */
  const setRoleSession = useCallback((roleId: string, sessionId: string | null) => run(
    "workspace.role.session.sync", { role_id: roleId }, async () => {
      const dto = await updateRoleAPI(roleId, { session_id: sessionId });
      setRoleSessionLocal(roleId, roleFromDTO(dto).sessionId);
    },
  ), [run, setRoleSessionLocal]);

  const clearFailure = useCallback(() => { setFailure(null); }, []);
  return {
    createRole, updateRole, removeRole, setRoleSession,
    failure,
    clearFailure,
  };
}
