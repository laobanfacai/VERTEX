"use client";

import { type ReactNode, useCallback, useEffect, useId, useMemo, useState } from "react";

import {
  ArrowRight,
  History,
  LayoutGrid,
  List,
  Pencil,
  Plus,
  Search,
  ShieldCheck,
  Trash2,
  UsersRound,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { StudioCover } from "@/components/studio/cover";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import type { RBACRole, RBACUser } from "@/lib/types";

type TFn = ReturnType<typeof useTranslation>["t"];

const auditText = {
  "en-US": ["Login audit", "No login or permission records yet"],
  "zh-TW": ["登入稽核", "暫無登入或權限操作記錄"],
  "zh-CN": ["登录审计", "暂无登录或权限操作记录"],
};

const SCOPE_KEYS: Record<string, string> = {
  all: "rbac.scope.all",
  assigned: "rbac.scope.assigned",
  own: "rbac.scope.own",
};

function scopeLabel(s: string, t: TFn) {
  return SCOPE_KEYS[s] ? t(SCOPE_KEYS[s]) : s;
}

// module display name — tech-term modules (Agent/MCP/Skill/LLM/RBAC) stay English via the catalog values.
function moduleLabel(m: string, t: TFn) {
  return t(`rbac.module.${m}`, { defaultValue: m });
}

// permission description — client-side i18n label, falling back to the server-provided description.
function permLabel(k: string, fallback: string, t: TFn) {
  return t(`rbac.perm.${k.split(":").join(".")}`, { defaultValue: fallback });
}

const directoryText = {
  "zh-CN": {
    list: "列表视图",
    grid: "网格视图",
    search: "搜索姓名、用户名或角色",
    none: "没有符合条件的成员",
    clear: "清空搜索",
  },
  "zh-TW": {
    list: "清單檢視",
    grid: "格狀檢視",
    search: "搜尋姓名、使用者名稱或角色",
    none: "沒有符合條件的成員",
    clear: "清除搜尋",
  },
  "en-US": {
    list: "List view",
    grid: "Grid view",
    search: "Search names, usernames or roles",
    none: "No matching members",
    clear: "Clear search",
  },
};

// A stable, non-photographic identity mark. No profile data leaves the client.
function MemberMark({ id }: { id: string }) {
  const stamp = Array.from(id).reduce((hash, c) => (hash * 31 + c.charCodeAt(0)) >>> 0, 0) % 6;
  return (
    <svg className="vx-membership__stamp" aria-hidden="true" data-stamp={stamp} viewBox="0 0 64 64" fill="currentColor">
      {stamp === 0 && (
        <g transform="rotate(-35 32 32)">
          {[14, 26, 38, 50].map((x) => (
            <ellipse key={x} cx={x} cy={32} rx={5.6} ry={x === 14 || x === 50 ? 14 : 24} />
          ))}
        </g>
      )}
      {stamp === 1 &&
        [0, 45, 90, 135].map((turn) => (
          <rect key={turn} x={27} y={7} width={10} height={50} rx={5} transform={`rotate(${turn} 32 32)`} />
        ))}
      {stamp === 2 && (
        <path d="M9 32A23 23 0 0 1 32 9v23h23a23 23 0 0 1-23 23V32ZM32 18a14 14 0 0 1 14 14H32ZM18 32h14v14a14 14 0 0 1-14-14Z" />
      )}
      {stamp === 3 && (
        <g fill="none" stroke="currentColor" strokeWidth="4">
          {[9, 16, 23].map((r) => (
            <circle key={r} cx={32} cy={32} r={r} />
          ))}
        </g>
      )}
      {stamp === 4 && (
        <g transform="rotate(35 32 32)">
          {[20, 44].map((x) =>
            [20, 44].map((y) => <rect key={`${x}-${y}`} x={x - 11} y={y - 11} width={22} height={22} rx={9} />),
          )}
        </g>
      )}
      {stamp === 5 && (
        <path d="M9 34C9 19 17 9 32 9S55 19 55 34H43c0-8-4-13-11-13s-11 5-11 13Zm0 3h46a23 23 0 0 1-46 0Z" />
      )}
    </svg>
  );
}

function useDirectoryOrientation() {
  const [stacked, setStacked] = useState(false);
  useEffect(() => {
    const narrow = matchMedia("(max-width: 900px)");
    const sync = () => setStacked(narrow.matches);
    sync();
    narrow.addEventListener("change", sync);
    return () => narrow.removeEventListener("change", sync);
  }, []);
  return stacked ? "horizontal" : "vertical";
}

function DirectoryTitle({ title, count, children }: { title: string; count?: number; children?: ReactNode }) {
  return (
    <header className="vx-membership__title">
      <h2>
        {title}
        {count !== undefined && (
          <sup className="vx-membership__count" aria-live="polite">
            {String(count).padStart(2, "0")}
          </sup>
        )}
      </h2>
      {children}
    </header>
  );
}

export default function RbacPage() {
  const { t, i18n } = useTranslation();
  const [tab, setTab] = useState("members");
  const [users, setUsers] = useState<RBACUser[]>([]);
  const [roles, setRoles] = useState<RBACRole[]>([]);
  const [permCatalog, setPermCatalog] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    try {
      const [u, r, meta] = await Promise.all([api.rbacUsers(), api.rbacRoles(), api.rbacMetadata()]);
      setUsers(u);
      setRoles(r);
      setPermCatalog(meta.permissions ?? {});
    } catch (e) {
      toast.error((e as Error)?.message ?? t("rbac.toast.loadFailed"));
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    void load();
  }, [load]);

  const roleName = useCallback((id: string) => roles.find((r) => r.id === id)?.name ?? id, [roles]);

  const orientation = useDirectoryOrientation();
  const labels = [
    { value: "members", text: t("rbac.tab.members") },
    { value: "roles", text: t("rbac.tab.roles") },
    {
      value: "audit",
      text: t("rbac.audit.title", {
        defaultValue: (auditText[i18n.language as keyof typeof auditText] ?? auditText["zh-CN"])[0],
      }),
    },
  ];
  return (
    <Tabs value={tab} onValueChange={setTab} orientation={orientation} className="vx-membership vx-spread">
      <StudioCover kind="members" title={t("rbac.title")}>
        <div className="vx-membership__summary" aria-busy={loading}>
          <span>
            <strong>{loading ? "—" : users.length}</strong>
            {t("rbac.summary.accounts")}
          </span>
          <span>
            <strong>{loading ? "—" : roles.length}</strong>
            {t("rbac.summary.roles")}
          </span>
        </div>
        <TabsList variant="line" aria-label={t("rbac.title")} className="vx-membership__index">
          {labels.map((l, index) => (
            <TabsTrigger key={l.value} value={l.value}>
              <span aria-hidden="true">0{index + 1}</span>
              {l.text}
              <ArrowRight aria-hidden="true" />
            </TabsTrigger>
          ))}
        </TabsList>
      </StudioCover>
      <div className="vx-paper">
        <TabsContent value="members">
          <MembersTab users={users} roles={roles} roleName={roleName} loading={loading} reload={load} />
        </TabsContent>
        <TabsContent value="roles">
          <RolesTab roles={roles} users={users} permCatalog={permCatalog} loading={loading} reload={load} />
        </TabsContent>
        <TabsContent value="audit">
          <AuditTab title={labels[2].text} />
        </TabsContent>
      </div>
    </Tabs>
  );
}

function AuditTab({ title }: { title: string }) {
  const { t, i18n } = useTranslation();
  const [items, setItems] = useState<Awaited<ReturnType<typeof api.rbacAudit>>>([]);
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    api
      .rbacAudit()
      .then(setItems)
      .catch((e) => toast.error((e as Error).message))
      .finally(() => setLoading(false));
  }, []);
  const dateFormat = new Intl.DateTimeFormat(i18n.language, {
    year: "numeric",
    month: "short",
    day: "numeric",
    weekday: "short",
  });
  const timeFormat = new Intl.DateTimeFormat(i18n.language, {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
  let lastDay = "";
  return (
    <>
      <DirectoryTitle title={title} count={loading ? undefined : items.length} />
      {loading && (
        <p className="vx-membership__empty" role="status">
          {t("common.loading", { defaultValue: "加载中…" })}
        </p>
      )}
      {!loading && !items.length && (
        <div className="vx-membership__empty">
          <History aria-hidden="true" />
          {t("rbac.audit.empty", {
            defaultValue: (auditText[i18n.language as keyof typeof auditText] ?? auditText["zh-CN"])[1],
          })}
        </div>
      )}
      {!loading && items.length > 0 && (
        <ol className="vx-membership__audit">
          {items.map((item) => {
            const date = new Date(item.created_at);
            const hasDate = Number.isFinite(date.getTime());
            const day = hasDate ? dateFormat.format(date) : "—";
            const first = day !== lastDay;
            lastDay = day;
            return (
              <li key={item.id} data-success={item.result === "success"}>
                {first && <h3>{day}</h3>}
                <div className="vx-membership__event">
                  <time dateTime={hasDate ? date.toISOString() : undefined}>
                    {hasDate ? timeFormat.format(date) : item.created_at}
                  </time>
                  <div>
                    <strong>{item.actor || "—"}</strong>
                    <p>{item.message || `${item.category} / ${item.action}`}</p>
                  </div>
                  <div className="vx-membership__outcome">
                    <b>{item.result}</b>
                    <span>{item.ip}</span>
                  </div>
                </div>
              </li>
            );
          })}
        </ol>
      )}
    </>
  );
}

/* ============================ 成员管理 ============================ */

function MembersTab({
  users,
  roles,
  roleName,
  loading,
  reload,
}: {
  users: RBACUser[];
  roles: RBACRole[];
  roleName: (id: string) => string;
  loading: boolean;
  reload: () => Promise<void>;
}) {
  const { t, i18n } = useTranslation();
  const [editing, setEditing] = useState<RBACUser | null>(null);
  const [creating, setCreating] = useState(false);
  const [cards, setCards] = useState(false);
  const [query, setQuery] = useState("");
  const display = directoryText[i18n.language as keyof typeof directoryText] ?? directoryText["zh-CN"];
  const filter = query.trim().toLowerCase();
  const visible = filter
    ? users.filter((u) =>
        [u.username, u.display_name, ...(u.role_ids ?? []).map(roleName)].some((field) =>
          field?.toLowerCase().includes(filter),
        ),
      )
    : users;

  async function onDelete(u: RBACUser) {
    if (u.username === "admin") return;
    if (!confirm(t("rbac.member.confirmDelete", { name: u.username }))) return;
    try {
      await api.rbacDeleteUser(u.id);
      toast.success(t("rbac.toast.deleted"));
      await reload();
    } catch (e) {
      toast.error((e as Error)?.message ?? t("rbac.toast.deleteFailed"));
    }
  }

  return (
    <div className="vx-membership__members" data-cards={cards}>
      <DirectoryTitle title={t("rbac.tab.members")} count={loading ? undefined : visible.length}>
        <button type="button" className="vx-membership__create" onClick={() => setCreating(true)}>
          <Plus aria-hidden="true" size={18} /> {t("rbac.member.create")}
        </button>
      </DirectoryTitle>
      <div className="vx-membership__tools">
        <label className="vx-membership__find">
          <Search size={18} aria-hidden="true" />
          <input
            type="search"
            value={query}
            data-member-query=""
            aria-label={display.search}
            placeholder={display.search}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
        <div className="vx-membership__switch">
          <button
            type="button"
            title={display.list}
            aria-label={display.list}
            aria-pressed={!cards}
            onClick={() => setCards(false)}
          >
            <List size={20} aria-hidden="true" />
          </button>
          <button
            type="button"
            title={display.grid}
            aria-label={display.grid}
            aria-pressed={cards}
            onClick={() => setCards(true)}
          >
            <LayoutGrid size={18} aria-hidden="true" />
          </button>
        </div>
      </div>
      {loading && (
        <p className="vx-membership__empty" role="status">
          {t("common.loading")}
        </p>
      )}
      {!loading && visible.length === 0 && (
        <div className="vx-membership__empty" role="status">
          <UsersRound aria-hidden="true" />
          {users.length ? display.none : t("rbac.member.empty")}
          {users.length > 0 && (
            <button type="button" onClick={() => setQuery("")}>
              {display.clear}
            </button>
          )}
        </div>
      )}
      {!loading && visible.length > 0 && (
        <ul className="vx-membership__directory" aria-label={t("rbac.tab.members")}>
          {visible.map((u) => (
            <li key={u.id} className="vx-membership__person">
              <MemberMark id={u.id} />
              <div className="vx-membership__identity">
                <h3>
                  {u.display_name || u.username}
                  {u.is_builtin && (
                    <span title={t("rbac.member.builtin")}>
                      <ShieldCheck size={16} aria-label={t("rbac.member.builtin")} />
                    </span>
                  )}
                </h3>
                <span>
                  <span className="sr-only">{t("rbac.member.username")} </span>@{u.username}
                </span>
              </div>
              <div className="vx-membership__job">
                <span className="sr-only">{t("rbac.member.role")} </span>
                {(u.role_ids ?? []).map(roleName).join("、") || "—"}
              </div>
              <span className="vx-membership__state" data-on={u.enabled}>
                <span className="sr-only">{t("common.status")} </span>
                {u.enabled ? t("common.enabled") : t("rbac.member.disabled")}
              </span>
              <div className="vx-membership__actions">
                <button
                  type="button"
                  title={t("common.edit")}
                  aria-label={`${t("common.edit")} ${u.username}`}
                  onClick={() => setEditing(u)}
                >
                  <Pencil size={16} aria-hidden="true" />
                </button>
                {u.username !== "admin" && (
                  <button
                    type="button"
                    title={t("common.delete")}
                    aria-label={`${t("common.delete")} ${u.username}`}
                    data-remove=""
                    onClick={() => onDelete(u)}
                  >
                    <Trash2 size={16} aria-hidden="true" />
                  </button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}

      {(creating || editing) && (
        <UserDialog
          user={editing}
          roles={roles}
          onClose={() => {
            setCreating(false);
            setEditing(null);
          }}
          onSaved={async () => {
            setCreating(false);
            setEditing(null);
            await reload();
          }}
        />
      )}
    </div>
  );
}

function UserDialog({
  user,
  roles,
  onClose,
  onSaved,
}: {
  user: RBACUser | null;
  roles: RBACRole[];
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const isEdit = !!user;
  const [username, setUsername] = useState(user?.username ?? "");
  const [displayName, setDisplayName] = useState(user?.display_name ?? "");
  const [password, setPassword] = useState("");
  const [enabled, setEnabled] = useState(user?.enabled ?? true);
  const [roleId, setRoleId] = useState(user?.role_ids?.[0] ?? "viewer");
  const [saving, setSaving] = useState(false);

  async function save() {
    setSaving(true);
    try {
      if (isEdit) {
        await api.rbacUpdateUser(user.id, {
          display_name: displayName,
          enabled,
          role_ids: [roleId],
          ...(password ? { password } : {}),
        });
      } else {
        if (username.trim().length === 0 || password.length < 8) {
          toast.error(t("rbac.userDialog.errValidation"));
          setSaving(false);
          return;
        }
        await api.rbacCreateUser({
          username: username.trim(),
          display_name: displayName,
          password,
          enabled,
          role_ids: [roleId],
        });
      }
      toast.success(isEdit ? t("rbac.toast.updated") : t("rbac.toast.created"));
      await onSaved();
    } catch (e) {
      toast.error((e as Error)?.message ?? t("rbac.toast.saveFailed"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="vx-membership__dialog sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{isEdit ? t("rbac.userDialog.editTitle") : t("rbac.userDialog.createTitle")}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <div className="space-y-1.5">
            <Label>{t("rbac.member.username")}</Label>
            <Input
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              disabled={isEdit}
              placeholder={t("rbac.userDialog.usernamePlaceholder")}
            />
          </div>
          <div className="space-y-1.5">
            <Label>{t("rbac.member.displayName")}</Label>
            <Input value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <Label>{isEdit ? t("rbac.userDialog.newPasswordLabel") : t("rbac.userDialog.passwordLabel")}</Label>
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="new-password"
            />
          </div>
          <div className="space-y-1.5">
            <Label>{t("rbac.member.role")}</Label>
            <Select value={roleId} onValueChange={setRoleId}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {roles.map((r) => (
                  <SelectItem key={r.id} value={r.id}>
                    {r.name}
                    {r.is_system ? "" : t("rbac.role.customSuffix")}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center gap-2">
            <Switch checked={enabled} onCheckedChange={setEnabled} id="u-enabled" />
            <Label htmlFor="u-enabled">{t("rbac.userDialog.enableAccount")}</Label>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button onClick={save} disabled={saving}>
            {saving ? t("common.saving") : t("common.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/* ============================ 角色管理 ============================ */

function RolesTab({
  roles,
  users,
  permCatalog,
  loading,
  reload,
}: {
  roles: RBACRole[];
  users: RBACUser[];
  permCatalog: Record<string, string>;
  loading: boolean;
  reload: () => Promise<void>;
}) {
  const { t, i18n } = useTranslation();
  const [editing, setEditing] = useState<RBACRole | null>(null);
  const [creating, setCreating] = useState(false);

  const memberCount = useCallback(
    (roleId: string) => users.filter((u) => (u.role_ids ?? []).includes(roleId)).length,
    [users],
  );

  async function onDelete(r: RBACRole) {
    if (r.is_system) return;
    if (!confirm(t("rbac.role.confirmDelete", { name: r.name }))) return;
    try {
      await api.rbacDeleteRole(r.id);
      toast.success(t("rbac.toast.deleted"));
      await reload();
    } catch (e) {
      toast.error((e as Error)?.message ?? t("rbac.toast.deleteFailed"));
    }
  }

  return (
    <div>
      <DirectoryTitle title={t("rbac.tab.roles")} count={loading ? undefined : roles.length}>
        <button type="button" className="vx-membership__create" onClick={() => setCreating(true)}>
          <Plus size={18} aria-hidden="true" /> {t("rbac.role.create")}
        </button>
      </DirectoryTitle>
      {loading ? (
        <p className="vx-membership__empty" role="status">
          {t("common.loading")}
        </p>
      ) : (
        <div className="vx-membership__roles">
          {!roles.length && (
            <div className="vx-membership__empty">
              <ShieldCheck aria-hidden="true" />
              {t("rbac.role.empty", {
                defaultValue: { "en-US": "No roles yet", "zh-TW": "暫無角色" }[i18n.language] ?? "暂无角色",
              })}
            </div>
          )}
          {roles.map((r, index) => {
            const modules = [...new Set((r.permissions ?? []).map((k) => k.split(":")[0]))];
            return (
              <article key={r.id} className="vx-membership__role">
                <span aria-hidden="true" className="vx-membership__folio">
                  {String(index + 1).padStart(2, "0")}
                </span>
                <div className="vx-membership__definition">
                  <h3>{r.name}</h3>
                  <p>{r.description || t("rbac.role.noDesc")}</p>
                  <div className="vx-membership__kind">
                    {r.is_system ? t("rbac.role.system") : t("rbac.role.custom")}
                  </div>
                </div>
                <dl className="vx-membership__stats">
                  {[
                    { v: (r.permissions ?? []).length, l: t("rbac.role.statPerms") },
                    { v: memberCount(r.id), l: t("rbac.role.statMembers") },
                    { v: scopeLabel(r.scope, t), l: t("rbac.role.statScope") },
                  ].map((s) => (
                    <div key={s.l}>
                      <dt>{s.l}</dt>
                      <dd>{s.v}</dd>
                    </div>
                  ))}
                </dl>
                <div className="vx-membership__modules">
                  {modules.slice(0, 6).map((m) => (
                    <span key={m}>{moduleLabel(m, t)}</span>
                  ))}
                  {modules.length > 6 && <span>+{modules.length - 6}</span>}
                </div>
                <div className="vx-membership__actions">
                  <button type="button" onClick={() => setEditing(r)}>
                    {r.is_system ? t("rbac.role.view") : t("common.edit")}
                  </button>
                  {!r.is_system && (
                    <button type="button" data-remove="" onClick={() => onDelete(r)}>
                      {t("common.delete")}
                    </button>
                  )}
                </div>
              </article>
            );
          })}
        </div>
      )}

      {(creating || editing) && (
        <RoleDialog
          role={editing}
          permCatalog={permCatalog}
          onClose={() => {
            setCreating(false);
            setEditing(null);
          }}
          onSaved={async () => {
            setCreating(false);
            setEditing(null);
            await reload();
          }}
        />
      )}
    </div>
  );
}

function RoleDialog({
  role,
  permCatalog,
  onClose,
  onSaved,
}: {
  role: RBACRole | null;
  permCatalog: Record<string, string>;
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const readonly = role?.is_system ?? false;
  const checkboxPrefix = useId();
  const editableTitle = role ? t("rbac.roleDialog.editTitle") : t("rbac.roleDialog.createTitle");
  const [name, setName] = useState(role?.name ?? "");
  const [description, setDescription] = useState(role?.description ?? "");
  const [scope, setScope] = useState(role?.scope ?? "assigned");
  const [selected, setSelected] = useState<Set<string>>(new Set(role?.permissions ?? ["auth:self", "dashboard:read"]));
  const [search, setSearch] = useState("");
  const [saving, setSaving] = useState(false);

  // 按模块分组
  const groups = useMemo(() => {
    const g: Record<string, string[]> = {};
    Object.keys(permCatalog)
      .sort()
      .forEach((k) => {
        const m = k.split(":")[0];
        g[m] ??= [];
        g[m].push(k);
      });
    return g;
  }, [permCatalog]);

  const q = search.trim().toLowerCase();

  function toggle(key: string, on: boolean) {
    setSelected((prev) => {
      const n = new Set(prev);
      if (on) n.add(key);
      else n.delete(key);
      return n;
    });
  }

  async function save() {
    if (readonly) {
      onClose();
      return;
    }
    if (name.trim().length === 0) {
      toast.error(t("rbac.roleDialog.errNameRequired"));
      return;
    }
    setSaving(true);
    try {
      const body = { name: name.trim(), description, scope, permissions: [...selected] };
      if (role && !role.is_system) await api.rbacUpdateRole(role.id, body);
      else await api.rbacCreateRole(body);
      toast.success(t("rbac.toast.saved"));
      await onSaved();
    } catch (e) {
      toast.error((e as Error)?.message ?? t("rbac.toast.saveFailed"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="vx-membership__dialog max-h-[88vh] overflow-hidden sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{readonly ? t("rbac.roleDialog.viewTitle") : editableTitle}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 overflow-y-auto py-2">
          <div className="flex gap-3">
            <div className="flex-1 space-y-1.5">
              <Label>{t("rbac.roleDialog.name")}</Label>
              <Input value={name} onChange={(e) => setName(e.target.value)} disabled={readonly} />
            </div>
            <div className="w-40 space-y-1.5">
              <Label>{t("rbac.roleDialog.scopeLabel")}</Label>
              <Select value={scope} onValueChange={setScope} disabled={readonly}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("rbac.scope.all")}</SelectItem>
                  <SelectItem value="assigned">{t("rbac.scope.assigned")}</SelectItem>
                  <SelectItem value="own">{t("rbac.scope.own")}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
          <div className="space-y-1.5">
            <Label>{t("rbac.roleDialog.desc")}</Label>
            <Input value={description} onChange={(e) => setDescription(e.target.value)} disabled={readonly} />
          </div>
          <div className="space-y-1.5">
            <Label>{t("rbac.roleDialog.permsLabel", { count: selected.size })}</Label>
            <Input
              placeholder={t("rbac.roleDialog.searchPlaceholder")}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="mb-2"
            />
            <div className="max-h-[38vh] space-y-3 overflow-y-auto rounded-lg border bg-muted/30 p-2">
              {Object.keys(groups)
                .sort()
                .map((mod) => {
                  const items = groups[mod].filter(
                    (k) => !q || k.toLowerCase().includes(q) || (permCatalog[k] ?? "").toLowerCase().includes(q),
                  );
                  if (items.length === 0) return null;
                  return (
                    <div key={mod} className="rounded-lg border bg-background p-2.5">
                      <div className="mb-2 flex items-center gap-2">
                        <span className="font-medium text-primary text-sm">{moduleLabel(mod, t)}</span>
                      </div>
                      <div className="grid gap-1.5 sm:grid-cols-2">
                        {items.map((k) => (
                          <label
                            key={k}
                            htmlFor={`${checkboxPrefix}-${k}`}
                            className="flex cursor-pointer items-start gap-2 rounded-md border bg-muted/40 p-2 text-xs"
                          >
                            <Checkbox
                              id={`${checkboxPrefix}-${k}`}
                              checked={selected.has(k)}
                              onCheckedChange={(v) => toggle(k, !!v)}
                              disabled={readonly}
                              className="mt-0.5"
                            />
                            <span className="min-w-0">
                              <span className="block font-medium">{permLabel(k, permCatalog[k] ?? k, t)}</span>
                              <code className="block truncate text-[0.65rem] text-muted-foreground">{k}</code>
                            </span>
                          </label>
                        ))}
                      </div>
                    </div>
                  );
                })}
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {readonly ? t("common.close") : t("common.cancel")}
          </Button>
          {!readonly && (
            <Button onClick={save} disabled={saving}>
              {saving ? t("common.saving") : t("common.save")}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
