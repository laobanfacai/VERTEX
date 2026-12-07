// Real backend client. /api/* is proxied to the Go backend (next.config rewrites).
// Returns the domain types in lib/types.ts. Shapes match the backend handlers;
// a few fields the backend serializes differently (e.g. created_at as a unix int)
// are passed through and formatted at the call site.

import type { ChatMention } from "@/lib/chat-mentions";
import { MOCK } from "@/lib/mock/enabled";
import { mockHandle } from "@/lib/mock/handler";
import type {
  RescanConfig,
  TaskOrchestration,
  OrchestrateAssignment,
  OrchestrateResult,
  CopilotSuggestion,
  BrowserAgentStatus,
  OobToken,
  OobDNSConfig,
  ActiveFindingRetest,
  Activity,
  Agent,
  AgentDetail,
  AgentTrigger,
  ArchiveBatchItem,
  Asset,
  AssetAuthHealth,
  IntranetCredential,
  IntranetTopology,
  ShellSession,
  SessionExecResult,
  SessionFsEntry,
  SessionReadResult,
  TunnelInfo,
  Credential,
  AssetInterceptRule,
  AssetInterceptRuleInput,
  Audit,
  BatchCategoryItem,
  BatchControlItem,
  ChatAttachment,
  CommandRecord,
  Company,
  CompanyScopeMutation,
  CompanyScopeRule,
  Conversation,
  ConvTokenSummary,
  CoverageAssetRefs,
  CoverageGraphData,
  DailyTokenBucket,
  DeleteTaskOptions,
  DeleteTaskResult,
  TaskDeleteEstimate,
  Edge,
  EvidenceBodyPreview,
  ExplorationNodePage,
  ExplorationNodeQuery,
  Finding,
  FindingAdvice,
  FindingPoC,
  FPSignature,
  FPSuggestion,
  FindingEnrichment,
  FindingUpdate,
  FindingTokenCost,
  FindingMergeCandidate,
  FindingAssetTree,
  FindingDeepenResponse,
  FindingGroupsPage,
  FindingQuery,
  FindingRetest,
  FindingStats,
  FindingStatus,
  ReportJob,
  ReportRecord,
  ReportSettings,
  ReportTemplate,
  Personnel,
  KnowledgeDoc,
  KnowledgeHit,
  KnowledgeFilter,
  KnowledgeConfig,
  KnowledgeLog,
  VulnIntelStatus,
  FindingEvidence,
  RBACUser,
  RBACRole,
  RBACMetadata,
  RBACAuditLog,
  FindingsPage,
  FindingTraffic,
  FindingTrafficDetail,
  IntentAsset,
  InterceptApprovalFilter,
  InterceptApprovalRow,
  InterceptDetail,
  InterceptPending,
  InterceptRule,
  InterceptRuleStats,
  JudgeConfig,
  JudgeUsage,
  LLMPoolStatus,
  LLMProfile,
  LLMRecordDetail,
  LLMRecordItem,
  LLMRetryOverride,
  LLMRetryPolicy,
  LLMTask,
  MCPServer,
  MCPTool,
  MissingSkill,
  ModelTokenStat,
  NotificationChannel,
  NotificationDelivery,
  NotificationFilter,
  NotificationMeta,
  PromptVar,
  PromptVersion,
  SessionTokenUsage,
  Settings,
  Severity,
  SkillCall,
  SkillItem,
  FofaRow,
  Collection,
  SSProject,
  SSTask,
  Stats,
  SystemMetrics,
  DbMaintenanceStats,
  DbCompactResult,
  Task,
  TaskFileListing,
  TaskArtifact,
  TCPListener,
  TaskArchive,
  TaskArchivePage,
  TaskShare,
  AttackPath,
  ExploitChain,
  ExploitChainsResult,
  PayloadVariant,
  TaskAssetMutation,
  TaskAssetScopeMutation,
  TaskCategory,
  TaskConstraint,
  TaskGoal,
  TaskLLMResolutions,
  TaskNode,
  TaskScopeRow,
  TaskTemplate,
  TokenTotal,
  TokenUsage,
  Tool,
  ToolStat,
  TrafficDetail,
  TrafficEvidenceRef,
  TrafficEvidenceRole,
  TrafficHost,
  TrafficResp,
  UsageStats,
  WebshellDownloadResult,
  WebshellExecResult,
  WebshellPayloadDetail,
  WebshellPayloadsResponse,
  WebshellSession,
  WebshellSessionInput,
  WebshellSessionsResponse,
  WebshellUploadResult,
  WorkspaceFile,
  WorkspaceListing,
  AttackGraphResult,
  ArmorPresetPayload,
  ArmorTierPayload,
  CustomArmorPreset,
  C2Client,
  C2Task,
  StageEntry,
  StageStats,
  GateStatus,
  CodeSource,
  ProxySub,
  ProxyNode,
  ProxyNodeTraffic,
  ConfigSyncStatus,
  ConfigSyncSettingsInput,
  ConfigSyncJob,
  AttackMitreResult,
  AuthzSurfaceResult,
  BlindPlanResult,
  BoardResult,
  ClaimResult,
  CveMatchResult,
  ExploitExecResult,
  ExploitStepLite,
  FuzzSample,
  FuzzClusterResult,
  Hypothesis,
  HoneypotAsset,
  HoneypotDisposition,
  LateralResult,
  LootItem,
  PersistenceResult,
  PoCVerifyResult,
  PrivescResult,
  ReconPlanResult,
  TargetScopeRule,
} from "@/lib/types";

function getToken(): string | null {
  if (typeof window === "undefined") return null;
  return localStorage.getItem("wsartex_token");
}

export async function http<T>(path: string, init?: RequestInit): Promise<T> {
  if (MOCK) return mockHandle<T>(init?.method ?? "GET", path, init?.body ?? null);
  const token = getToken();
  const r = await fetch(`/api${path}`, {
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(init?.headers as Record<string, string> | undefined),
    },
  });
  if (r.status === 401) {
    if (typeof window !== "undefined") {
      // Keep the reset progress screen alive when the replacement invalidates
      // the old session before its health check has confirmed completion.
      if (sessionStorage.getItem("wsartex_factory_reset_pending")) {
        throw new Error("正在清除所有数据，请等待服务重新就绪");
      }
      localStorage.removeItem("wsartex_token");
      document.cookie = "wsartex_token=; path=/; max-age=0";
      window.location.href = "/affadsense";
    }
    throw new Error("未授权");
  }
  if (!r.ok) {
    const fallback = `${init?.method ?? "GET"} ${path}: ${r.status}`;
    let message = fallback;
    try {
      const payload = (await r.json()) as { error?: unknown };
      if (typeof payload.error === "string" && payload.error.trim()) {
        message = payload.error.trim();
      }
    } catch {
      // Keep the status-based fallback for empty or non-JSON error responses.
    }
    throw new Error(message);
  }
  if (r.status === 204) return undefined as T;
  return r.json();
}

// sseUrl builds a URL for Server-Sent Events streams.
//
// Production (static export): the Go backend serves the web UI *and* the
// SSE streams on the same port, so we default to a same-origin (relative) URL.
// This is what makes reverse-proxy deploys work: a page loaded from
// https://<domain>/ connects to https://<domain>/api/..., which the proxy forwards
// to the backend — no need to expose :8787 publicly. Hardcoding :8787 here used to
// break exactly that (https://<domain>:8787/... is unreachable when only 443 is open).
//
// Dev (next dev): SSE must NOT go through the Next.js `/api` rewrite — that proxy
// buffers the streamed response, so event frames never reach the browser (the
// EventSource opens but receives 0 messages). So in dev only we connect straight
// to the Go backend on :8787, whose CORS is open.
//
// Override either default with NEXT_PUBLIC_SSE_BASE (set it to "" to force same-origin).
// Token is appended as ?token= because SSE can't carry cookies cross-origin.
// mockReport returns a canned Markdown report for the demo.
function mockReport(_task?: string, audience?: "tech" | "exec"): string {
  if (audience === "exec") {
    return `# 安全评估报告（管理层版）— Acme Corp

- **评估目标**：获取 acme.com 后台管理权限，确认可读取用户敏感数据
- **生成时间**：2026-11-15 01:00:00

## 整体风险评级

**严峻 — 存在可被直接利用的严重风险，建议立即处置**

## 风险概览

| 严重度 | 数量 |
| --- | ---: |
| 严重 | 2 |
| 高危 | 3 |
| 中危 | 3 |
| 低危 | 2 |
| **合计** | **10** |

## 关键风险

1. **[严重] 后台默认口令** — 可完全接管后台管理系统
2. **[严重] SQL 注入** — 可读取生产数据库全量数据
3. **[高危] 越权访问（IDOR）** — 可越权读取他人订单（含手机号/地址）
4. **[高危] 暴露 .git 源码** — 源代码与配置泄露
5. **[中危] 反射型 XSS** — 可用于钓鱼与会话窃取

## 处置建议

- 按严重度优先级安排修复，严重与高危项应在最短周期内闭环。
- 修复后建议进行复测，确认风险已消除。
- 技术细节与复现步骤见《技术版》报告。

> （demo）本报告由 mock 数据生成，仅用于界面演示。`;
  }
  return `# WSARTEX 渗透测试报告 — Acme Corp

## 概览
- 范围：acme.com（含 www / admin / api / shop / vpn 子域）
- 已确认发现：6 项（高危 3 · 中危 3 · 低危 2）
- 引擎模式：exploring

## 关键发现
1. **[高] 后台默认口令** admin.acme.com admin/admin123 → 可完全接管后台。
2. **[高] SQL 注入** www.acme.com/search?q= → 可读取 acme_prod 库。
3. **[高] IDOR** api.acme.com/v1/orders?id= → 可越权读取他人订单（含手机号/地址）。
4. **[中] 反射型 XSS**、**暴露 .git 源码**、**登录无速率限制**。

## 建议
- 后台强制改密 + 启用 MFA、封禁默认口令。
- search 接口参数化查询、输出编码。
- API 增加对象级授权校验（IDOR）、更换强 JWT 密钥。

> （demo）本报告由 mock 数据生成，仅用于界面演示。`;
}

export function sseUrl(path: string): string {
  const base =
    process.env.NEXT_PUBLIC_SSE_BASE ??
    (process.env.NODE_ENV !== "production" && typeof window !== "undefined"
      ? `${window.location.protocol}//${window.location.hostname}:8787`
      : "");
  const token = getToken();
  const sep = path.includes("?") ? "&" : "?";
  return token ? `${base}${path}${sep}token=${encodeURIComponent(token)}` : `${base}${path}`;
}

const get = <T>(p: string) => http<T>(p);
const post = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "POST", body: body ? JSON.stringify(body) : undefined });
const put = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "PUT", body: body ? JSON.stringify(body) : undefined });
const patch = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "PATCH", body: body ? JSON.stringify(body) : undefined });
const del = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "DELETE", body: body ? JSON.stringify(body) : undefined });

// Go serializes nil slices as JSON null — coerce to [].
const arr = <T>(x: T[] | null | undefined): T[] => x ?? [];
const taskQuery = (taskId?: string) => (taskId && taskId !== "all" ? `?task_id=${encodeURIComponent(taskId)}` : "");

// honeypotQuery 拼蜜罐清单的查询串。所有参数都是可选的,所以必须由这个函数
// 统一决定分隔符——早先的写法在没有 task_id 时会拼出
// "/assets/honeypots&limit=200"(缺 "?"),后端收到的是一条不存在的路径,返回 404。
const honeypotQuery = (taskId: string | number, minScore: number, limit: number) => {
  const parts: string[] = [];
  if (taskId !== "" && taskId !== 0) parts.push(`task_id=${encodeURIComponent(String(taskId))}`);
  if (minScore) parts.push(`min_score=${encodeURIComponent(String(minScore))}`);
  if (limit) parts.push(`limit=${encodeURIComponent(String(limit))}`);
  return parts.length ? `?${parts.join("&")}` : "";
};
const tq = (task?: string, sep: "?" | "&" = "?") => (task ? `${sep}task=${encodeURIComponent(task)}` : "");

// findingFilterParams 把发现页的筛选条件序列化成 query string。列表 / 分组 /
// 资产树 / 导出共用同一份,新增筛选项只改这里(后端也只解析这一份)。
function findingFilterParams(q: Omit<FindingQuery, "page" | "pageSize">): URLSearchParams {
  const p = new URLSearchParams();
  if (q.severity && q.severity !== "all") p.set("severity", q.severity);
  if (q.status && q.status !== "all") p.set("status", q.status);
  if (q.vulnclass && q.vulnclass !== "all") p.set("vulnclass", q.vulnclass);
  if (q.task && q.task !== "all") p.set("task_id", q.task);
  if (q.query?.trim()) p.set("q", q.query.trim());
  if (q.sort) p.set("sort", q.sort);
  if (q.assetScope) p.set("asset_scope", q.assetScope);
  return p;
}

function interceptPageQuery(page: number, size: number, filter: InterceptApprovalFilter) {
  const query = new URLSearchParams({ page: String(page), size: String(size) });
  if (filter.status) query.set("status", filter.status);
  if (filter.decision_source) query.set("decision_source", filter.decision_source);
  return query.toString();
}

export const api = {
  // 后端应用版本号（release 时由 ldflags 注入，默认 "dev"）。
  health: () => get<{ ok: boolean; service: string; version: string }>("/health"),

  // ---- auth ----
  authStatus: () => get<{ initialized: boolean }>("/auth/status"),
  login: (username: string, password: string) => post<{ token: string }>("/auth/login", { username, password }),
  initPassword: (password: string) => post<{ token: string }>("/auth/init", { password }),
  changePassword: (oldPassword: string, newPassword: string) =>
    post<{ ok: boolean; token?: string }>("/auth/change-password", {
      old_password: oldPassword,
      new_password: newPassword,
    }),
  resetAllData: (password: string) =>
    post<{ id: string; status: "pending" }>("/settings/reset", { password, confirm: true }),

  // ---- tasks ----
  tasks: () =>
    get<{ tasks: Task[]; active: string }>("/tasks").then((r) => ({ tasks: arr(r.tasks), active: r.active ?? "" })),
  task: (id: string) => get<Task>(`/tasks/${encodeURIComponent(id)}`),
  createTask: (input: {
    name?: string;
    categoryId?: number;
    description: string;
    goal: string;
    llmProfileIds?: number[];
    sourceTaskIds?: string[];
    companyIds?: number[];
    collectionIds?: number[];
    timeoutSeconds?: number;
    seedFirstIntent?: boolean;
    planHeartbeatSeconds?: number;
    coverageEnabled?: boolean;
    disabledGates?: string[];
    interceptRules?: AssetInterceptRuleInput[];
  }) =>
    post<Task>("/tasks", {
      name: input.name ?? "",
      category_id: input.categoryId ?? null,
      description: input.description,
      goal: input.goal,
      llm_profile_ids: input.llmProfileIds ?? [],
      source_task_ids: input.sourceTaskIds ?? [],
      company_ids: input.companyIds ?? [],
      collection_ids: input.collectionIds ?? [],
      timeout_seconds: input.timeoutSeconds ?? 0,
      seed_first_intent: input.seedFirstIntent ?? false,
      plan_heartbeat_seconds: input.planHeartbeatSeconds ?? 0, // 0 = 后端归一到默认 600(10min)
      coverage_enabled: input.coverageEnabled ?? true, // 默认开;false=关闭资产覆盖度功能
      disabled_gates: input.disabledGates ?? [], // 任务级关闭的安全闸门;空=全开
      intercept_rules: input.interceptRules ?? [], // 任务级资产拦截规则
    }),
  taskCategories: () => get<{ categories: TaskCategory[] }>("/task-categories").then((r) => arr(r.categories)),
  updateTask: (id: string, input: { name?: string; pinned?: boolean }) => patch<Task>(`/tasks/${id}`, input),
  renameTask: (id: string, name: string) => patch<Task>(`/tasks/${id}`, { name }),
  pinTask: (id: string, pinned: boolean) => patch<Task>(`/tasks/${id}`, { pinned }),
  createTaskCategory: (name: string) => post<TaskCategory>("/task-categories", { name }),
  renameTaskCategory: (id: number, name: string) => patch<TaskCategory>(`/task-categories/${id}`, { name }),
  deleteTaskCategory: (id: number) => del<{ deleted: number }>(`/task-categories/${id}`),
  updateTaskCategory: (taskId: string, categoryId?: number) =>
    patch<Task>(`/tasks/${taskId}/category`, { category_id: categoryId ?? null }),
  // categoryId 省略/undefined = 移出分类（后端收到 null）
  updateTasksCategory: (taskIds: string[], categoryId?: number) =>
    post<{ items: BatchCategoryItem[]; category: TaskCategory | null }>("/tasks/category/batch", {
      task_ids: taskIds,
      category_id: categoryId ?? null,
    }),
  taskTemplates: () => get<{ templates: TaskTemplate[] }>("/task-templates").then((r) => arr(r.templates)),
  createTaskTemplate: (
    input: Pick<TaskTemplate, "name" | "description" | "goal" | "category_id" | "intercept_rules">,
  ) => post<TaskTemplate>("/task-templates", input),
  updateTaskTemplate: (
    id: number,
    input: Partial<Pick<TaskTemplate, "name" | "description" | "goal" | "category_id" | "intercept_rules">>,
  ) => patch<TaskTemplate>(`/task-templates/${id}`, input),
  deleteTaskTemplate: (id: number) => del<{ deleted: number }>(`/task-templates/${id}`),
  updateTaskLLMProfiles: (id: string, llmProfileIds: number[], activeLLMProfileId?: number) =>
    put<{
      id: string;
      llm_profile_ids: number[];
      active_llm_profile_id?: number;
      llm_failover_state: string;
      reopened_intents: number;
      switch_event?: Activity;
    }>(`/tasks/${id}/llm`, {
      llm_profile_ids: llmProfileIds,
      active_llm_profile_id: activeLLMProfileId ?? null,
    }),
  deleteTask: (id: string, options: DeleteTaskOptions) => del<DeleteTaskResult>(`/tasks/${id}`, options),
  taskDeleteEstimate: (id: string) => get<TaskDeleteEstimate>(`/tasks/${id}/delete-estimate`),
  controlTask: (id: string, action: "pause" | "resume") =>
    post<{ id: string; paused: boolean; queued: boolean; status: string }>(`/tasks/${id}/control`, { action }),
  controlTasksBatch: (taskIds: string[], action: "pause" | "resume") =>
    post<{ items: BatchControlItem[] }>("/tasks/control/batch", { task_ids: taskIds, action }),
  // 置顶插队：把排队中的任务排到队首，下一个空出的并发槽就跑它（仍受并发上限约束）。
  prioritizeTask: (id: string) =>
    post<{ id: string; paused: boolean; queued: boolean; status: string }>(`/tasks/${id}/prioritize`, {}),
  // 忽略并发强启：越过并发上限立即运行该任务（有压垮主机的风险，谨慎使用）。
  forceStartTask: (id: string) =>
    post<{ id: string; paused: boolean; queued: boolean; status: string }>(`/tasks/${id}/force-start`, {}),
  taskArchives: (input?: { page?: number; size?: number; q?: string; state?: string }) => {
    const query = new URLSearchParams();
    query.set("page", String(input?.page ?? 1));
    query.set("size", String(input?.size ?? 20));
    if (input?.q) query.set("q", input.q);
    if (input?.state) query.set("state", input.state);
    return get<TaskArchivePage>(`/task-archives?${query.toString()}`).then((response) => ({
      ...response,
      items: arr(response.items),
    }));
  },
  taskArchive: (id: number) => get<TaskArchive>(`/task-archives/${id}`),
  archiveTask: (id: string) => post<TaskArchive>(`/tasks/${id}/archive`),
  // 任务执行记录外部分享：生成/查询/撤销只读 URL，交给外部 Agent 逐步读取
  taskShare: (id: string) => get<TaskShare>(`/tasks/${id}/share`),
  taskShareCreate: (id: string) => post<TaskShare>(`/tasks/${id}/share`),
  taskShareRevoke: (id: string) => del<TaskShare>(`/tasks/${id}/share`),
  attackPaths: (id: string) => get<{ paths: AttackPath[] }>(`/tasks/${id}/attack-paths`),
  exploitChains: (id: string) => get<ExploitChainsResult>(`/tasks/${id}/exploit-chains`),
  exploitChainVerify: (id: string, body: ExploitChain) =>
    post<{ ok: boolean; message: string }>(`/tasks/${id}/exploit-chains/verify`, body),
  // ── 攻击路线图扩建（A1-E2）────────────────────────────────
  attackGraph: (id: string) => get<AttackGraphResult>(`/tasks/${id}/attack-graph`),
  taskLoot: (id: string) => get<{ items: LootItem[] }>(`/tasks/${id}/loot`).then((r) => ({ items: arr(r.items) })),
  lootAdd: (id: string, body: Partial<LootItem> & { value?: string }) =>
    post<{ ok: boolean; id: number }>(`/tasks/${id}/loot`, body),
  lootDelete: (lid: number) => del<{ ok: boolean }>(`/loot/${lid}`),
  taskBoard: (id: string) =>
    get<BoardResult>(`/tasks/${id}/board`).then((r) => ({ entries: arr(r.entries), claims: arr(r.claims) })),
  boardWrite: (id: string, body: { lane?: string; key?: string; value?: string }) =>
    post<{ ok: boolean }>(`/tasks/${id}/board`, body),
  claimAsset: (id: string, body: { asset_key: string; by?: string; note?: string }) =>
    post<ClaimResult>(`/tasks/${id}/claim`, body),
  claimRelease: (cid: number, status: string) => post<{ ok: boolean }>(`/claims/${cid}/release`, { status }),
  taskHypotheses: (id: string) =>
    get<{ items: Hypothesis[] }>(`/tasks/${id}/hypotheses`).then((r) => ({ items: arr(r.items) })),
  hypothesisAdd: (
    id: string,
    body: { statement: string; rationale?: string; value_score?: number; cost_score?: number },
  ) => post<{ ok: boolean; id: number }>(`/tasks/${id}/hypotheses`, body),
  hypothesesGenerate: (id: string) =>
    post<{ added: number; items: Hypothesis[] }>(`/tasks/${id}/hypotheses/generate`, {}).then((r) => ({
      added: r.added,
      items: arr(r.items),
    })),
  hypothesisUpdate: (hid: number, body: { status?: string; evidence?: string }) =>
    patch<{ ok: boolean }>(`/hypotheses/${hid}`, body),
  hypothesisDelete: (hid: number) => del<{ ok: boolean }>(`/hypotheses/${hid}`),
  pocVerify: (id: string) => get<PoCVerifyResult>(`/exploration/findings/${id}/poc-verify`),
  // 单漏洞只读分享：生成/查询/撤销公开 URL，打开即展示该漏洞完整细节（含请求/响应原文）
  findingShare: (id: string) => get<TaskShare>(`/findings/${id}/share`),
  findingShareCreate: (id: string) => post<TaskShare>(`/findings/${id}/share`),
  findingShareRevoke: (id: string) => del<TaskShare>(`/findings/${id}/share`),
  blindPlan: (body: { type?: string; charset?: string; max_len?: number; expr?: string; oracle_hint?: string }) =>
    post<BlindPlanResult>(`/blind/plan`, body),
  fuzzCluster: (samples: FuzzSample[]) => post<FuzzClusterResult>(`/fuzz/cluster`, { samples }),
  reconPlan: (domain: string) => post<ReconPlanResult>(`/recon/plan`, { domain }),
  cveMatch: (product: string, version?: string) =>
    post<CveMatchResult>(`/cve/match`, { product, version: version ?? "" }),
  exploitExecPlan: (body: { steps: ExploitStepLite[]; satisfied?: number[]; confirmed?: number[] }) =>
    post<ExploitExecResult>(`/exploit/exec-plan`, body),
  privescPlan: (os: string) => post<PrivescResult>(`/privesc/plan`, { os }),
  taskLateral: (id: string) => get<LateralResult>(`/tasks/${id}/lateral`),
  authzSurface: (id: string) => get<AuthzSurfaceResult>(`/tasks/${id}/authz-surface`),
  attackMitre: (id: string) => get<AttackMitreResult>(`/tasks/${id}/attack-mitre`),
  taskTargetScope: (id: string) =>
    get<{ rules: TargetScopeRule[] }>(`/tasks/${id}/target-scope`).then((r) => ({ rules: arr(r.rules) })),
  targetScopeAdd: (id: string, body: { kind: string; pattern: string; note?: string }) =>
    post<{ ok: boolean; id: number }>(`/tasks/${id}/target-scope`, body),
  targetScopeDelete: (sid: number) => del<{ ok: boolean }>(`/target-scope/${sid}`),
  targetScopeCheck: (id: string, target: string) =>
    get<{ target: string; in_scope: boolean; reason: string }>(
      `/tasks/${id}/target-scope/check?target=${encodeURIComponent(target)}`,
    ),
  taskPersistence: (id: string) =>
    get<PersistenceResult>(`/tasks/${id}/persistence`).then((r) => ({ marks: arr(r.marks), active: r.active })),
  persistenceAdd: (id: string, body: { host?: string; kind?: string; location?: string; cleanup?: string }) =>
    post<{ ok: boolean; id: number }>(`/tasks/${id}/persistence`, body),
  persistenceSet: (pid: number, status: string) => patch<{ ok: boolean }>(`/persistence/${pid}`, { status }),
  payloadMutate: (payload: string, context?: string) =>
    post<{ variants: PayloadVariant[] }>(`/payload/mutate`, { payload, context: context ?? "" }).then((r) => ({
      variants: arr(r.variants),
    })),
  // #7 持续重扫
  rescanGet: (id: string) => get<RescanConfig>(`/tasks/${id}/rescan`),
  rescanSet: (id: string, enabled: boolean, intervalMin: number) =>
    put<RescanConfig>(`/tasks/${id}/rescan`, { enabled, interval_min: intervalMin }),
  // #10 回放分叉
  taskFork: (id: string, body: { node_id?: string; note?: string; name?: string }) =>
    post<{ id: string; name: string; parent_id: string; seed: string }>(`/tasks/${id}/fork`, body),
  // #11 多 Agent 协作
  taskOrchestration: (id: string) =>
    get<TaskOrchestration>(`/tasks/${id}/orchestration`).then((r) => ({
      parent: r.parent,
      children: arr(r.children),
      roles: arr(r.roles),
    })),
  taskOrchestrate: (id: string, body: { strategy: string; note?: string; assignments: OrchestrateAssignment[] }) =>
    post<OrchestrateResult>(`/tasks/${id}/orchestrate`, body),
  // #8 WebShell copilot
  webshellCopilot: (os: string, stage?: string) =>
    post<{ os: string; suggestions: CopilotSuggestion[] }>(`/webshell/copilot`, { os, stage: stage ?? "all" }).then(
      (r) => ({ os: r.os, suggestions: arr(r.suggestions) }),
    ),
  // #14 浏览器 Agent 驾驶舱
  browserAgentStatus: () => get<BrowserAgentStatus>(`/browser-agent/status`),
  // #6 OOB 带外监测
  oobRegister: (note?: string) => post<OobToken>(`/oob/register`, { note: note ?? "" }),
  oobTokens: () => get<{ tokens: OobToken[] }>(`/oob/tokens`).then((r) => ({ tokens: arr(r.tokens) })),
  oobToken: (token: string) => get<OobToken>(`/oob/tokens/${token}`),
  oobRevoke: (token: string) => del<{ ok: boolean }>(`/oob/tokens/${token}`),
  oobDNSConfig: () => get<OobDNSConfig>(`/oob/dns-config`),
  oobDNSConfigSet: (cfg: OobDNSConfig) => put<OobDNSConfig>(`/oob/dns-config`, cfg),
  archiveTasks: (taskIds: string[]) =>
    post<{ items: ArchiveBatchItem[] }>("/tasks/archive/batch", { task_ids: taskIds }),
  restoreTaskArchive: (id: number) => post<TaskArchive>(`/task-archives/${id}/restore`),
  restoreTaskArchives: (archiveIds: number[]) =>
    post<{ items: ArchiveBatchItem[] }>("/task-archives/restore/batch", { archive_ids: archiveIds }),
  deleteTaskArchive: (id: number) => del<TaskArchive>(`/task-archives/${id}`),
  deleteTaskArchives: (archiveIds: number[]) =>
    post<{ items: ArchiveBatchItem[] }>("/task-archives/delete/batch", { archive_ids: archiveIds }),
  controlIntent: (
    taskId: string,
    intentId: string,
    action: "pause" | "resume" | "cancel",
    reason?: string,
    // cancel 专用:soft(默认,假删除,意图置 deleted + 记删除原因)| hard(真删除,级联移除独占子孙)。
    mode?: "soft" | "hard",
  ) =>
    post<{
      id: number;
      state: "paused" | "open" | "deleted" | "";
      deleted?: { intents: number; facts: number; findings: number; activities: number };
    }>(`/tasks/${taskId}/intents/${intentId}/control`, { action, reason: reason ?? "", mode: mode ?? "soft" }),
  sendWorkerMessage: (taskId: string, intentId: string, message: string, requestId: string) =>
    post<{
      id: number;
      state: "running";
      accepted: true;
      request_id: string;
    }>(`/tasks/${taskId}/intents/${intentId}/messages`, { message, request_id: requestId }),
  taskLLMResolution: (id: string) => get<TaskLLMResolutions>(`/tasks/${id}/llm/resolution`),
  // 重跑一条没跑成功的意图(blocked/exhausted/stopped)：置回 open，worker 会重新认领、从头再跑。
  rerunIntent: (taskId: string, intentId: string) =>
    post<{ id: string; reopened: number }>(`/tasks/${taskId}/intents/${intentId}/rerun`),
  // 批量重跑本任务全部 blocked 意图（一次网络/LLM 断连导致多条 blocked 时一键全部重试）。
  rerunBlocked: (taskId: string) =>
    post<{ id: string; reopened: number; queued?: boolean }>(`/tasks/${taskId}/intents/rerun-blocked`),
  setActive: (id: string) => post<{ active: string }>("/active", { id }),
  // ---- stats ----
  stats: (task?: string) => get<Stats>(`/stats${tq(task)}`),
  systemMetrics: () => get<SystemMetrics>("/system/metrics"),
  dbStats: () => get<DbMaintenanceStats>("/system/db-stats"),
  dbCompact: () => post<DbCompactResult>("/system/db-compact", { confirm: true }),
  // 资产测试覆盖度(粗估，供参考)：范围内资产被 fact 碰过的占比 + 按类型的 总数/已测。
  taskCoverage: (id: string) =>
    get<{
      enabled: boolean; // 资产覆盖度功能是否开启；false 时其余字段为零值
      scope_rows: number;
      denominator: number;
      tested: number;
      pct: number | null;
      by_type: { type: string; total: number; tested: number }[];
    }>(`/tasks/${id}/coverage`),
  // 资产覆盖图：范围内全部资产 + 连接用的根域名/公司节点，含 tested/in_scope。
  taskCoverageGraph: (id: string) => get<CoverageGraphData>(`/tasks/${id}/coverage-graph`),
  // 全局 llm_usage 聚合（仪表盘新版 token 视图）：按 profile 总量 + 按天分桶。
  usageStats: (days = 365) => get<UsageStats>(`/tokens/usage?days=${days}`),
  // ---- 目标管理（总览）----
  // 本任务全部目标（text/vulnclass/state）。
  taskGoals: (id: string) =>
    get<{ goals: TaskGoal[] | null }>(`/tasks/${id}/goals`).then((response) => ({ goals: arr(response.goals) })),
  // 人工新增目标：写入图谱并通知 planner、复活任务。
  addGoal: (id: string, text: string, vulnclass?: string, criteria?: string) =>
    post<TaskGoal>(`/tasks/${id}/goals`, { text, vulnclass: vulnclass ?? "", criteria: criteria ?? "" }),
  // 人工修改目标文本（及 vulnclass）：通知 planner「由 old 变为 new」、复活任务。
  updateGoal: (id: string, goalId: string, text: string, vulnclass?: string, criteria?: string) =>
    patch<TaskGoal>(`/tasks/${id}/goals/${goalId}`, { text, vulnclass: vulnclass ?? "", criteria: criteria ?? "" }),
  // 人工删除目标（硬删除）：通知 planner，删除不复活任务。
  deleteGoal: (id: string, goalId: string) => del<{ ok: boolean }>(`/tasks/${id}/goals/${goalId}`),

  // ---- 操作约束管理（总览）----
  // 本任务全部操作约束（allow/deny）。
  taskConstraints: (id: string) =>
    get<{ constraints: TaskConstraint[] | null }>(`/tasks/${id}/constraints`).then((response) => ({
      constraints: arr(response.constraints),
    })),
  // 新增约束（不通知 planner，下一轮规划自然读到）。
  addConstraint: (id: string, text: string, kind: TaskConstraint["kind"]) =>
    post<TaskConstraint>(`/tasks/${id}/constraints`, { text, kind }),
  // 修改约束（文本 + allow/deny）。
  updateConstraint: (id: string, constraintId: string, text: string, kind: TaskConstraint["kind"]) =>
    patch<TaskConstraint>(`/tasks/${id}/constraints/${constraintId}`, { text, kind }),
  // 删除约束。
  deleteConstraint: (id: string, constraintId: string) =>
    del<{ ok: boolean }>(`/tasks/${id}/constraints/${constraintId}`),

  // ---- 任务级资产拦截/允许规则（总览）----
  taskInterceptRules: (id: string) =>
    get<{ rules: AssetInterceptRule[] | null }>(`/tasks/${id}/intercept-rules`).then((r) => arr(r.rules)),
  createTaskInterceptRule: (id: string, rule: AssetInterceptRuleInput) =>
    post<AssetInterceptRule>(`/tasks/${id}/intercept-rules`, rule),
  updateTaskInterceptRule: (id: string, ruleId: number, rule: AssetInterceptRuleInput) =>
    put<AssetInterceptRule>(`/tasks/${id}/intercept-rules/${ruleId}`, rule),
  deleteTaskInterceptRule: (id: string, ruleId: number) =>
    del<{ deleted: boolean }>(`/tasks/${id}/intercept-rules/${ruleId}`),
  toggleTaskInterceptRule: (id: string, ruleId: number, enabled: boolean) =>
    post<{ ok: boolean; enabled: boolean }>(`/tasks/${id}/intercept-rules/${ruleId}/toggle`, { enabled }),

  // 本任务测试范围列表（含继承自来源任务的范围）。
  taskScope: (id: string) => get<{ scope: TaskScopeRow[] }>(`/tasks/${id}/scope`),
  // 手动新增一条测试范围（kind=company/root_domain/subdomain/ip/cidr）。
  addTaskScope: (id: string, kind: string, value: string, reason?: string) =>
    post<TaskScopeRow>(`/tasks/${id}/scope`, { kind, value, reason }),
  // 删除本任务的一条测试范围。
  deleteTaskScope: (id: string, scopeId: number) => del<{ ok: boolean }>(`/tasks/${id}/scope/${scopeId}`),
  // 某资产在本任务里关联的意图 / 事实 / 发现（覆盖图节点抽屉用）。
  taskAssetRefs: (id: string, assetId: number) => get<CoverageAssetRefs>(`/tasks/${id}/asset-refs?asset_id=${assetId}`),

  taskFiles: (id: string, path = "") => get<TaskFileListing>(`/tasks/${id}/files?path=${encodeURIComponent(path)}`),
  taskFilesAll: (id: string) => get<TaskFileListing>(`/tasks/${id}/files/all`),
  taskArtifacts: (id: string, findingId = 0) =>
    get<{ items: TaskArtifact[] }>(`/tasks/${id}/artifacts${findingId ? `?finding_id=${findingId}` : ""}`).then((r) =>
      arr(r.items),
    ),
  autoBindTaskArtifacts: (id: string) =>
    post<{ bound: number; skipped: number }>(`/tasks/${id}/artifacts/auto-bind`, {}),
  deleteTaskArtifact: (id: number) => del<{ deleted: number }>(`/artifacts/${id}`),
  downloadTaskArtifact: async (id: number, filename: string) => {
    const token = getToken();
    const response = await fetch(`/api/artifacts/${id}/download`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!response.ok) throw new Error(response.status === 404 ? "附件不存在或校验失败" : "附件下载失败");
    const objectURL = URL.createObjectURL(await response.blob());
    const a = document.createElement("a");
    a.href = objectURL;
    a.download = filename || `artifact-${id}`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(objectURL), 60_000);
  },
  previewTaskArtifact: async (id: number) => {
    const token = getToken();
    const response = await fetch(`/api/artifacts/${id}/preview`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!response.ok)
      throw new Error(response.status === 413 ? "文本附件超过 2 MiB，无法预览" : "此附件类型暂不支持预览");
    return response.blob();
  },
  listeners: () => get<{ listeners: TCPListener[] }>("/listeners").then((r) => arr(r.listeners)),
  startListener: (name: string, port: number) => post<TCPListener>("/listeners", { name, port }),
  stopListener: (name: string) =>
    post<{ stopped: string; sessions: TCPListener["sessions"] }>(`/listeners/${encodeURIComponent(name)}/stop`, {}),
  // ---- C2 子系统（平台管理面）----
  c2Clients: () => get<{ clients: C2Client[] }>("/c2/clients").then((r) => arr(r.clients)),
  c2Tasks: (clientId = "") =>
    get<{ tasks: C2Task[] }>(`/c2/tasks${clientId ? `?client_id=${encodeURIComponent(clientId)}` : ""}`).then(
      (r) => arr(r.tasks),
    ),
  c2SendTask: (clientId: string, command: string, args: string[] = [], timeoutSec = 0) =>
    post<C2Task>("/c2/tasks", { client_id: clientId, command, args, timeout_sec: timeoutSec }),
  c2RemoveClient: (id: string) => del<{ removed: string }>(`/c2/clients/${encodeURIComponent(id)}`),
  // ---- 受管暂存（stage）----
  stageEntries: (taskId = "") =>
    get<{ entries: StageEntry[] }>(
      `/stage${taskId ? `?task_id=${encodeURIComponent(taskId)}` : ""}`,
    ).then((r) => arr(r.entries)),
  stageStats: () => get<StageStats>("/stage/stats"),
  stageDelete: (token: string) => del<{ deleted: string }>(`/stage/${encodeURIComponent(token)}`),
  stageCreate: (input: {
    path?: string;
    name?: string;
    content_base64?: string;
    ttl_minutes?: number;
    one_shot?: boolean;
    task_id?: string;
  }) => post<StageEntry>("/stage", input),
  // ---- 伪装门控(gate)----
  // 状态里没有口令字段;入口路径只有 admin 拿得到。
  gateStatus: () => get<GateStatus>("/gate/status"),
  gateRotate: () => post<{ ok: boolean; path: string; notice: string }>("/gate/rotate"),
  // ---- 破甲预设（方法论风格切换；不改变审批/拦截/范围边界）----
  armorPresets: () => get<ArmorPresetPayload>("/armor/presets"),
  selectArmorPreset: (id: string) => post<{ active: string }>("/armor/presets/active", { id }),
  createArmorPreset: (input: {
    name: string;
    summary?: string;
    description?: string;
    tags?: string[];
    prompt?: Record<string, string>;
  }) => post<CustomArmorPreset>("/armor/presets", input),
  updateArmorPreset: (
    id: string,
    input: {
      name?: string;
      summary?: string;
      description?: string;
      tags?: string[];
      prompt?: Record<string, string>;
    },
  ) => patch<CustomArmorPreset>(`/armor/presets/${encodeURIComponent(id)}`, input),
  deleteArmorPreset: (id: string) =>
    del<{ deleted: string; active: string }>(`/armor/presets/${encodeURIComponent(id)}`),
  // ---- 破甲档位（破限制：取数预算 / 人工审批 / 操作约束 / 内网横向 / 蜜罐降级）----
  armorTiers: () => get<ArmorTierPayload>("/armor/tiers"),
  selectArmorTier: (id: string) => post<ArmorTierPayload>("/armor/tiers/active", { id }),
  taskFileRead: (id: string, path: string) =>
    get<WorkspaceFile>(`/tasks/${id}/files/read?path=${encodeURIComponent(path)}`),
  taskFilePreview: async (id: string, path: string) => {
    const token = getToken();
    const response = await fetch(`/api/tasks/${id}/files/preview?path=${encodeURIComponent(path)}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!response.ok) throw new Error("预览失败");
    return URL.createObjectURL(await response.blob());
  },
  taskFileDownload: async (id: string, path: string, archive = false) => {
    const action = archive ? "archive" : "download";
    const token = getToken();
    const url = `/api/tasks/${id}/files/${action}?path=${encodeURIComponent(path)}`;
    const response = await fetch(url, { headers: token ? { Authorization: `Bearer ${token}` } : {} });
    if (!response.ok) throw new Error(response.status === 404 ? "任务文件不存在" : "下载失败");
    const objectURL = URL.createObjectURL(await response.blob());
    const a = document.createElement("a");
    a.href = objectURL;
    a.download = archive ? `${path.split("/").pop() || `task-${id}`}.zip` : path.split("/").pop() || "download";
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(objectURL), 60_000);
  },

  // ---- workspace file manager (workDir) ----
  // 源码审计（白盒）
  codeSources: (taskId: string) =>
    get<{ items: CodeSource[] }>(`/tasks/${taskId}/code-source`).then((r) => ({ items: arr(r.items) })),
  codeSourceGithub: (taskId: string, body: { url: string; ref?: string; token?: string }) =>
    post<{ ok: boolean; id: number; file_count: number; byte_size: number; note: string }>(
      `/tasks/${taskId}/code-source/github`,
      body,
    ),
  codeSourceDelete: (sid: number) => del<{ ok: boolean }>(`/code-source/${sid}`),
  // 直接新建审计任务（不挂已有任务）：摸清技术栈 → 自动建任务 → 挂源码 → 唤醒 agent
  codeAuditNewGithub: (body: { url: string; ref?: string; token?: string }) =>
    post<{
      ok: boolean;
      task_id: string;
      source_id: number;
      stack: string;
      file_count: number;
      byte_size: number;
      note: string;
    }>(`/code-audit/new/github`, body),
  codeAuditNewZip: async (file: File) => {
    if (MOCK)
      return {
        ok: true,
        task_id: "t-codeaudit-mock",
        source_id: Math.floor(Math.random() * 1e6),
        stack: "PHP / MySQL",
        file_count: 42,
        byte_size: 123456,
        note: "",
      };
    const fd = new FormData();
    fd.append("file", file);
    const token = getToken();
    const r = await fetch(`/api/code-audit/new/zip`, {
      method: "POST",
      headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) },
      body: fd,
    });
    if (!r.ok) {
      let msg = `上传失败: ${r.status}`;
      try {
        const p = (await r.json()) as { error?: string };
        if (p.error) msg = p.error;
      } catch {}
      throw new Error(msg);
    }
    return r.json() as Promise<{
      ok: boolean;
      task_id: string;
      source_id: number;
      stack: string;
      file_count: number;
      byte_size: number;
      note: string;
    }>;
  },
  codeSourceZip: async (taskId: string, file: File) => {
    if (MOCK) return { ok: true, id: Math.floor(Math.random() * 1e6), file_count: 42, byte_size: 123456, note: "" };
    const fd = new FormData();
    fd.append("file", file);
    const token = getToken();
    const r = await fetch(`/api/tasks/${taskId}/code-source/zip`, {
      method: "POST",
      headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) },
      body: fd,
    });
    if (!r.ok) {
      let msg = `上传失败: ${r.status}`;
      try {
        const p = (await r.json()) as { error?: string };
        if (p.error) msg = p.error;
      } catch {}
      throw new Error(msg);
    }
    return r.json() as Promise<{ ok: boolean; id: number; file_count: number; byte_size: number; note: string }>;
  },
  workspaceList: (path = "") => get<WorkspaceListing>(`/workspace/list?path=${encodeURIComponent(path)}`),
  workspaceRead: (path: string) => get<WorkspaceFile>(`/workspace/read?path=${encodeURIComponent(path)}`),
  workspaceWrite: (path: string, content: string) =>
    post<{ ok: boolean; path: string }>(`/workspace/write`, { path, content }),
  workspaceMkdir: (path: string) => post<{ ok: boolean; path: string }>(`/workspace/mkdir`, { path }),
  workspaceDelete: (path: string) => del<{ ok: boolean }>(`/workspace/delete?path=${encodeURIComponent(path)}`),
  workspaceUpload: async (dir: string, files: File[]) => {
    if (MOCK) return { uploaded: files.length };
    const fd = new FormData();
    for (const f of files) fd.append("file", f);
    const token = getToken();
    const r = await fetch(`/api/workspace/upload?path=${encodeURIComponent(dir)}`, {
      method: "POST",
      headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) },
      body: fd,
    });
    if (!r.ok) throw new Error(`上传失败: ${r.status}`);
    return r.json() as Promise<{ uploaded: number }>;
  },
  workspaceDownload: async (path: string) => {
    let blob: Blob;
    if (MOCK) {
      blob = new Blob([`（demo）${path} 的下载内容示例。`], { type: "text/plain" });
    } else {
      const token = getToken();
      const r = await fetch(`/api/workspace/download?path=${encodeURIComponent(path)}`, {
        headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) },
      });
      if (!r.ok) throw new Error(`下载失败: ${r.status}`);
      blob = await r.blob();
    }
    const objUrl = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = objUrl;
    a.download = path.split("/").pop() || "download";
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(objUrl);
  },

  // ---- assets ----
  // Server-side paginated: pass limit/offset, get back the page + full match total.
  assets: (type = "", limit = 50, offset = 0) =>
    get<{ count: number; total: number; assets: Asset[] }>(`/assets?type=${type}&limit=${limit}&offset=${offset}`).then(
      (r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 }),
    ),
  searchAssets: (dsl: string, type = "", limit = 50, offset = 0) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?dsl=${encodeURIComponent(dsl)}${type ? `&type=${encodeURIComponent(type)}` : ""}&limit=${limit}&offset=${offset}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  assetCounts: (taskId = "") =>
    get<Record<string, number>>(`/assets/counts${taskId ? `?task_id=${encodeURIComponent(taskId)}` : ""}`),
  assetAuthHealth: () => get<{ items: AssetAuthHealth[] }>("/assets/auth-health").then((r) => r?.items ?? []),
  // 疑似蜜罐资产(虚标):静态签名命中后已落库,这里只读投影。
  honeypotAssets: (taskId: string | number = "", minScore = 0, limit = 200) =>
    get<{ count: number; assets: HoneypotAsset[] }>(
      `/assets/honeypots${honeypotQuery(taskId, minScore, limit)}`,
    ).then((r) => r?.assets ?? []),
  // 蜜罐处置:记录操作者对某疑似蜜罐资产的处置决定。
  // 只影响"要不要在这个方向继续花资源",不改变审批/拦截/范围控制。
  setHoneypotDisposition: (id: number, disposition: HoneypotDisposition) =>
    put<{ asset?: HoneypotAsset; id: number; disposition: HoneypotDisposition }>(
      `/assets/honeypots/${encodeURIComponent(String(id))}/disposition`,
      { disposition },
    ),
  // 内网（RFC1918）资产上的脱敏凭据关系（discovered/verified，secret 不下发）。
  intranetCredentials: (companyId: number | string = "", limit = 50, offset = 0) =>
    get<{ count: number; total: number; credentials: IntranetCredential[] }>(
      `/credentials/intranet?company_id=${encodeURIComponent(String(companyId || 0))}&limit=${limit}&offset=${offset}`,
    ).then((r) => ({ credentials: r?.credentials ?? [], total: r?.total ?? r?.count ?? 0 })),
  deleteAssets: (ids: number[]) =>
    http<{ deleted: number }>("/assets", { method: "DELETE", body: JSON.stringify({ ids }) }),
  // task-scoped view of the same endpoint — server-side paginated like `assets`
  taskAssets: (taskId: string, type = "", limit = 50, offset = 0) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?task_id=${encodeURIComponent(taskId)}&type=${encodeURIComponent(type)}&limit=${limit}&offset=${offset}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  // DSL search scoped to a task — the backend forces the task_id filter, so it
  // always stays within that task's assets (same DSL grammar as `searchAssets`).
  searchTaskAssets: (taskId: string, dsl: string, type = "", limit = 50, offset = 0) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?task_id=${encodeURIComponent(taskId)}&dsl=${encodeURIComponent(dsl)}&type=${encodeURIComponent(type)}&limit=${limit}&offset=${offset}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  attachTaskAssets: (taskId: string, assetIds: number[], sourceSummary: string) =>
    post<TaskAssetMutation>(`/tasks/${taskId}/assets`, {
      asset_ids: assetIds,
      source_summary: sourceSummary,
    }),
  registerTaskAssetScopes: (taskId: string, scope: CompanyScopeRule[]) =>
    post<TaskAssetScopeMutation>(`/tasks/${taskId}/assets`, { scope }),
  detachTaskAsset: (taskId: string, assetId: number) => del<{ detached: number }>(`/tasks/${taskId}/assets/${assetId}`),
  taskIntentAssets: (taskId: string) =>
    get<{ assets: IntentAsset[] }>(`/tasks/${taskId}/intent-assets`).then((r) => arr(r.assets)),

  // ---- companies (企业 + 资产范围；归属唯一来源) ----
  companies: () => get<Company[]>("/companies").then(arr),
  createCompany: (name: string, scope: CompanyScopeRule[]) =>
    post<{ id: number; created: boolean; scope_added?: number; scope_invalid?: number; scope_errors?: string[] }>(
      "/companies",
      {
        name,
        scope,
      },
    ),
  addCompanyScope: (id: number, scope: CompanyScopeRule[], reason = "") =>
    post<CompanyScopeMutation>(`/companies/${id}/scope`, {
      scope,
      reason,
    }),
  updateCompanyScope: (id: number, scope: CompanyScopeRule[], reason = "") =>
    post<CompanyScopeMutation>(`/companies/${id}/scope`, {
      scope,
      reason,
      reset: true,
    }),
  deleteCompany: (id: number, deleteAssets = false) =>
    http<{ deleted: number; assets_deleted: number }>(`/companies/${id}`, {
      method: "DELETE",
      body: JSON.stringify({ delete_assets: deleteAssets }),
    }),

  // ---- exploration (per task) ----
  frontier: (task?: string) => get<TaskNode[]>(`/exploration/frontier${tq(task)}`).then(arr),
  findings: (task?: string) => get<Finding[]>(`/exploration/findings${tq(task)}`).then(arr),
  findingsPage: (q: FindingQuery) => {
    const p = findingFilterParams(q);
    p.set("page", String(q.page));
    p.set("limit", String(q.pageSize));
    return get<FindingsPage>(`/exploration/findings?${p.toString()}`);
  },
  findingGroups: (q: FindingQuery) => {
    const p = findingFilterParams(q);
    p.set("page", String(q.page));
    p.set("limit", String(q.pageSize));
    return get<FindingGroupsPage>(`/exploration/findings/groups?${p.toString()}`);
  },
  // findingAssetTree 取「按资产」视图的左侧树:只含有发现的资产及其祖先,
  // 节点带子树聚合计数。不分页——树是导航结构,一次取完。
  findingAssetTree: (q: Omit<FindingQuery, "page" | "pageSize">) =>
    get<FindingAssetTree>(`/exploration/findings/asset-tree?${findingFilterParams(q).toString()}`),
  findingStats: () => get<FindingStats>("/exploration/findings/stats"),
  // exportFindings 触发发现页导出并下载文件。scope=selected 时传 ids(finding_id 列表);
  // scope=filtered 时传当前筛选(沿用 FindingQuery 的筛选字段);scope=all 忽略筛选。
  exportFindings: async (opts: {
    format: "md-single" | "md-zip" | "csv" | "json";
    scope: "filtered" | "all" | "selected";
    filters?: Omit<FindingQuery, "page" | "pageSize">;
    ids?: string[];
  }) => {
    const p = new URLSearchParams({ format: opts.format, scope: opts.scope });
    if (opts.scope === "selected") {
      p.set("ids", (opts.ids ?? []).join(","));
    } else if (opts.scope === "filtered" && opts.filters) {
      for (const [k, v] of findingFilterParams(opts.filters)) p.set(k, v);
    }
    const token = getToken();
    const r = await fetch(`/api/exploration/findings/export?${p.toString()}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!r.ok) throw new Error(`export: ${r.status}`);
    const blob = await r.blob();
    // 文件名优先取后端 Content-Disposition,取不到则用默认名。
    const disp = r.headers.get("Content-Disposition") ?? "";
    const m = disp.match(/filename="?([^"]+)"?/);
    const filename = m?.[1] ?? `findings-export`;
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  },
  getFinding: (id: string, contextTaskId?: string) =>
    get<Finding>(
      `/exploration/findings/${id}${contextTaskId ? `?context_task=${encodeURIComponent(contextTaskId)}` : ""}`,
    ),
  findingAdvice: (id: string, topK = 4) => get<FindingAdvice>(`/exploration/findings/${id}/advice?top_k=${topK}`),
  findingPoC: (id: string, format = "curl", mode = "verify") =>
    get<FindingPoC>(`/exploration/findings/${id}/poc?format=${format}&mode=${mode}`),
  findingFPSuggestion: (id: string) => get<FPSuggestion>(`/exploration/findings/${id}/fp-suggestion`),
  fpSignatures: () => get<{ items: FPSignature[] }>(`/findings/fp-signatures`),
  forgetFPSignature: (signature: string) =>
    del<{ ok: boolean }>(`/findings/fp-signatures?signature=${encodeURIComponent(signature)}`),
  findingTraffic: (id: string, contextTask?: string) =>
    get<FindingTraffic>(
      `/exploration/findings/${id}/traffic${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
    ),
  bindFindingTraffic: (id: string, traffic_refs: TrafficEvidenceRef[], contextTask?: string) =>
    post<FindingTraffic>(
      `/exploration/findings/${id}/traffic${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { traffic_refs },
    ),
  editFindingTraffic: (
    id: string,
    bindingId: string,
    version: number,
    fields: { role: TrafficEvidenceRole; note: string },
    contextTask?: string,
  ) =>
    patch<FindingTraffic>(
      `/exploration/findings/${id}/traffic/${bindingId}${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { version, ...fields },
    ),
  removeFindingTraffic: (id: string, bindingId: string, version: number, contextTask?: string) =>
    del<FindingTraffic>(
      `/exploration/findings/${id}/traffic/${bindingId}${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { version },
    ),
  orderFindingTraffic: (id: string, binding_ids: string[], version: number, contextTask?: string) =>
    http<FindingTraffic>(
      `/exploration/findings/${id}/traffic/order${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { method: "PUT", body: JSON.stringify({ binding_ids, version }) },
    ),
  findingTrafficDetail: (id: string, bindingId: string, contextTask?: string) =>
    get<FindingTrafficDetail>(
      `/exploration/findings/${id}/traffic/${bindingId}${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
    ),
  findingTrafficBody: (
    id: string,
    bindingId: string,
    side: "request" | "response",
    offset: number,
    contextTask?: string,
  ) =>
    get<EvidenceBodyPreview>(
      `/exploration/findings/${id}/traffic/${bindingId}/body?side=${side}&offset=${offset}${contextTask ? `&context_task=${encodeURIComponent(contextTask)}` : ""}`,
    ),
  downloadFindingTrafficBody: async (
    id: string,
    bindingId: string,
    side: "request" | "response",
    contextTask?: string,
  ) => {
    const token = getToken();
    const response = await fetch(
      `/api/exploration/findings/${id}/traffic/${bindingId}/body?side=${side}&download=1${contextTask ? `&context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { headers: token ? { Authorization: `Bearer ${token}` } : {} },
    );
    if (!response.ok) {
      const error = await response.json().catch(() => ({ error: "下载失败" }));
      throw new Error(error.error ?? "下载失败");
    }
    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `evidence-${bindingId}-${side}.bin`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  },
  // 漏洞链路:该漏洞节点回溯到任务初始节点的子图(节点 + 关系)。
  findingLineage: (id: string) => get<{ nodes: TaskNode[]; edges: Edge[] }>(`/exploration/findings/${id}/lineage`),
  setFindingStatus: (id: string, status: FindingStatus) => patch<Finding>(`/exploration/findings/${id}`, { status }),
  setFindingSeverity: (id: string, severity: Severity) => patch<Finding>(`/exploration/findings/${id}`, { severity }),
  // 一次保存漏洞的名称/类别/严重等级(发现列表行内编辑用),只传出现的字段。
  updateFinding: (
    id: string,
    fields: { name?: string; vulnclass?: string; severity?: Severity; status?: FindingStatus },
  ) => patch<Finding>(`/exploration/findings/${id}`, fields),
  // 删除漏洞:移除 findings 记录 + 来源探索节点(从发现列表/任务发现 Tab/探索图一并消失)。
  deleteFinding: (id: string) => del<{ deleted: boolean; id: number }>(`/exploration/findings/${id}`),
  findingRetests: (id: string) =>
    get<{ retests: FindingRetest[] }>(`/exploration/findings/${encodeURIComponent(id)}/retests`).then((r) =>
      arr(r.retests),
    ),
  activeFindingRetests: () =>
    get<{ retests: ActiveFindingRetest[] }>("/exploration/findings/retests/active").then((r) => arr(r.retests)),
  startFindingRetest: (id: string, notes: string) =>
    post<{ retest: FindingRetest; created: boolean }>(`/exploration/findings/${encodeURIComponent(id)}/retests`, {
      notes,
    }),
  deepenFinding: (id: string, description: string) =>
    post<FindingDeepenResponse>(`/exploration/findings/${id}/deepen`, { description }),
  // light=true → payload trimmed to a short summary server-side (all rows kept).
  // The task-detail timeline/overview only show the summary truncated, so this
  // avoids pulling the full ~400KB intent list on every open.
  intents: (task?: string, light = false) =>
    get<TaskNode[]>(`/exploration/intents${tq(task)}${light ? `${tq(task) ? "&" : "?"}light=1` : ""}`).then(arr),
  tokenStats: (task?: string) =>
    get<{ workers: TokenUsage[]; sessions: SessionTokenUsage[]; total: TokenTotal }>(
      `/exploration/tokens${tq(task)}`,
    ).then((r) => ({
      workers: arr(r.workers),
      sessions: arr(r.sessions),
      total: r.total,
    })),
  tokenDaily: (days = 30) => get<DailyTokenBucket[]>(`/tokens/daily?days=${days}`).then(arr),
  conversationTokens: () =>
    get<ConvTokenSummary[]>("/tokens/conversations")
      .then(arr)
      .catch(() => [] as ConvTokenSummary[]),
  explorationGraph: (task?: string) => get<{ nodes: TaskNode[]; edges: Edge[] }>(`/exploration/graph${tq(task)}`),
  // 播报板:服务端按创建顺序分页的探索节点(默认最新在前)。
  explorationNodes: (task: string, query: ExplorationNodeQuery = {}) => {
    const q = new URLSearchParams();
    if (task) q.set("task", task);
    q.set("page", String(query.page ?? 1));
    q.set("size", String(query.size ?? 20));
    if (query.kinds?.length) q.set("kind", query.kinds.join(","));
    if (query.states?.length) q.set("state", query.states.join(","));
    if (query.q?.trim()) q.set("q", query.q.trim());
    if (query.order === "asc") q.set("order", "asc");
    return get<ExplorationNodePage>(`/exploration/nodes?${q.toString()}`).then((r) => ({
      items: arr(r.items),
      total: r.total ?? 0,
      page: r.page ?? 1,
      size: r.size ?? query.size ?? 20,
      edges: arr(r.edges),
      refs: r.refs ?? {},
      assets: r.assets ?? {},
    }));
  },
  activity: (task?: string, opts?: { intent?: string; since?: number; limit?: number }) => {
    const q = new URLSearchParams();
    if (task) q.set("task", task);
    if (opts?.intent) q.set("intent", opts.intent);
    if (opts?.since) q.set("since", String(opts.since));
    if (opts?.limit) q.set("limit", String(opts.limit));
    return get<{ items: Activity[]; cursor: number }>(`/exploration/activity?${q.toString()}`).then((r) => ({
      items: arr(r.items),
      cursor: r.cursor ?? 0,
    }));
  },
  activityDetail: (id: number, task?: string) => get<{ detail: string }>(`/exploration/activity/${id}${tq(task)}`),
  // Reverse-paginated session history. session = "main" | "plan" | "intent:<id>".
  // before=0 → latest page; before=<id> → the older page ending before that id.
  // snapshotCursor is the TASK-level max id at query time — open the task SSE at
  // since=snapshotCursor so history (id≤cursor) and the live tail (id>cursor) meet
  // gap-free. hasMore = still-older steps exist (drives scroll-up loading).
  activityHistory: (task: string, session: string, before = 0, limit = 200) => {
    const q = new URLSearchParams({ session, limit: String(limit) });
    if (task) q.set("task", task);
    if (before > 0) q.set("before", String(before));
    return get<{ items: Activity[]; snapshot_cursor: number; earliest_cursor: number; has_more: boolean }>(
      `/exploration/activity/history?${q.toString()}`,
    ).then((r) => ({
      items: arr(r.items),
      snapshotCursor: r.snapshot_cursor ?? 0,
      earliestCursor: r.earliest_cursor ?? 0,
      hasMore: !!r.has_more,
    }));
  },
  // Paged worker (intent) session list — reaches past the legacy fixed 300 cap.
  // before=0 → newest page; before=<id> → older page. has_more = older intents exist.
  intentsPage: (task: string, before = 0, limit = 300) => {
    const q = new URLSearchParams({ limit: String(limit) });
    if (task) q.set("task", task);
    q.set("before", String(before > 0 ? before : 0));
    q.set("page", "1"); // marker so the backend returns the paged {items,has_more} shape
    return get<{ items: TaskNode[]; has_more: boolean }>(`/exploration/intents?${q.toString()}`).then((r) => ({
      items: arr(r.items),
      hasMore: !!r.has_more,
    }));
  },

  // Main-agent conversation segments of a task. Each segment is a resettable session
  // (clean transcript/context) over the same task; `current` is the writable one.
  mainSessions: (task: string) =>
    get<{ sessions: { seq: number; created_at: string }[]; current: number }>(
      `/exploration/main-sessions${tq(task)}`,
    ).then((r) => ({ sessions: arr(r.sessions), current: r.current ?? 0 })),
  // Start a fresh main-agent session segment (does not touch the task's graph/assets/goal).
  newMainSession: (task: string) =>
    post<{ seq: number; created_at: string; current: number }>(`/exploration/main-session/new${tq(task)}`),

  // ---- traffic / audit / report / chat ----
  audit: (task?: string) => get<Audit>(`/audit${tq(task)}`),
  traffic: (
    page = 0,
    size = 100,
    host = "",
    method = "",
    q = "",
    opts: {
      body?: string;
      path?: string;
      status?: string;
      respMin?: string;
      respMax?: string;
      sort?: string;
      order?: string;
    } = {},
  ) =>
    get<TrafficResp>(
      `/traffic?page=${page}&size=${size}` +
        (host ? `&host=${encodeURIComponent(host)}` : "") +
        (method && method !== "all" ? `&method=${encodeURIComponent(method)}` : "") +
        (q ? `&q=${encodeURIComponent(q)}` : "") +
        (opts.body ? `&body=${encodeURIComponent(opts.body)}` : "") +
        (opts.path ? `&path=${encodeURIComponent(opts.path)}` : "") +
        (opts.status && opts.status !== "all" ? `&status=${encodeURIComponent(opts.status)}` : "") +
        (opts.respMin ? `&resp_min=${encodeURIComponent(opts.respMin)}` : "") +
        (opts.respMax ? `&resp_max=${encodeURIComponent(opts.respMax)}` : "") +
        (opts.sort ? `&sort=${encodeURIComponent(opts.sort)}` : "") +
        (opts.order ? `&order=${encodeURIComponent(opts.order)}` : ""),
    ),
  trafficExchange: (id: string) => get<TrafficDetail>(`/traffic/exchange?id=${encodeURIComponent(id)}`),
  trafficHosts: () => get<{ hosts: TrafficHost[] }>(`/traffic/hosts`),
  trafficDeleteHost: (host: string) => del<{ deleted: number }>(`/traffic?host=${encodeURIComponent(host)}`),
  trafficDeleteHosts: (hosts: string[]) => del<{ deleted: number }>(`/traffic/hosts`, { hosts }),
  // Purges every exchange and compacts the index; `reclaimed` is the bytes of
  // index handed back to the filesystem. Evidence bound to findings is kept.
  trafficDeleteAll: () => del<{ deleted: number; reclaimed: number }>(`/traffic/all`),

  // ---- app settings (runtime toggles) ----
  settings: () => get<Settings>(`/settings`),
  setSettings: (patch: Partial<Settings>) => put<Settings>(`/settings`, patch),
  // Run a real "test" search with the given (or saved) config to verify it works.
  testWebSearch: (patch: {
    web_search_backend?: string;
    web_search_proxy?: string;
    brave_search_api_key?: string;
    tavily_search_api_key?: string;
  }) => post<{ ok: boolean; error?: string; count?: number; backend?: string }>(`/settings/web-search/test`, patch),

  // ---- 漏洞 IM 推送 ----
  // 渠道是多实例资源（同一类型可配多个机器人、各有过滤规则），因此独立成组，
  // 不塞进扁平的 settings 键值里。
  notifyMeta: () => get<NotificationMeta>(`/notify/meta`),
  notifyChannels: () => get<{ channels: NotificationChannel[] }>(`/notify/channels`).then((r) => arr(r.channels)),
  notifyCreateChannel: (payload: {
    name: string;
    kind: string;
    enabled?: boolean;
    mode?: string;
    config: Record<string, unknown>;
    filter?: NotificationFilter;
    rate_per_min?: number;
  }) => post<{ id: number }>(`/notify/channels`, payload),
  // PATCH 语义：只提交要改的字段。config 里的掩码值原样回传即表示「保持原值」。
  notifyUpdateChannel: (
    id: number,
    payload: {
      name?: string;
      kind?: string;
      enabled?: boolean;
      mode?: string;
      config?: Record<string, unknown>;
      filter?: NotificationFilter;
      rate_per_min?: number;
    },
  ) => patch<{ id: number }>(`/notify/channels/${id}`, payload),
  notifyDeleteChannel: (id: number) => del<{ ok: boolean }>(`/notify/channels/${id}`),
  // 同步发一条测试消息；失败时后端会把渠道的原始错误回传，供排查配置。
  notifyTestChannel: (id: number) => post<{ ok: boolean; latency_ms: number }>(`/notify/channels/${id}/test`),
  notifyDeliveries: (q: { channelId?: number; state?: string; page?: number; pageSize?: number } = {}) => {
    const p = new URLSearchParams();
    if (q.channelId) p.set("channel_id", String(q.channelId));
    if (q.state) p.set("state", q.state);
    p.set("page", String(q.page ?? 1));
    p.set("page_size", String(q.pageSize ?? 50));
    return get<{ deliveries: NotificationDelivery[]; total: number; page: number; page_size: number }>(
      `/notify/deliveries?${p.toString()}`,
    ).then((r) => ({ ...r, deliveries: arr(r.deliveries) }));
  },
  notifyRetryDelivery: (id: number) => post<{ ok: boolean }>(`/notify/deliveries/${id}/retry`),
  report: async (task?: string, audience?: "tech" | "exec") => {
    if (MOCK) return mockReport(task, audience);
    const token = getToken();
    const sep = task ? "&" : "?";
    const aud = audience === "exec" ? `${sep}audience=exec` : "";
    const r = await fetch(`/api/report${tq(task)}${aud}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!r.ok) throw new Error(`report: ${r.status}`);
    return r.text();
  },
  reportGenerate: (
    task: string,
    opts: {
      locale?: string;
      templateId?: number;
      findingIds?: string[];
      title?: string;
      client?: string;
      format?: string;
    } = {},
  ) => {
    const q = new URLSearchParams({ task });
    if (opts.locale) q.set("locale", opts.locale);
    if (opts.templateId) q.set("template_id", String(opts.templateId));
    if (opts.findingIds?.length) q.set("finding_ids", opts.findingIds.join(","));
    if (opts.title) q.set("title", opts.title);
    if (opts.client) q.set("client", opts.client);
    if (opts.format) q.set("format", opts.format);
    return post<ReportJob>(`/report/generate?${q.toString()}`);
  },
  reportStatus: (task: string) => get<ReportJob>(`/report/status?task=${encodeURIComponent(task)}`),
  reportDownload: async (task: string) => {
    const token = getToken();
    const job = await api.reportStatus(task).catch(() => null);
    const response = await fetch(`/api/report/download?task=${encodeURIComponent(task)}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!response.ok) throw new Error(`报告下载失败：${response.status}`);
    const url = URL.createObjectURL(await response.blob());
    const a = document.createElement("a");
    a.href = url;
    a.download = job?.filename || "渗透测试报告.docx";
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  },
  reportSettings: () => get<ReportSettings>("/report-settings"),
  uploadReportLogo: async (file: File) => {
    const fd = new FormData();
    fd.append("file", file);
    const token = getToken();
    const r = await fetch("/api/report-assets/logo", {
      method: "POST",
      body: fd,
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    const body = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(body?.error || `上传失败(${r.status})`);
    return body as { logo_path: string; url: string };
  },
  saveReportSettings: (value: ReportSettings) => put<ReportSettings>("/report-settings", value),
  reportTemplates: () => get<ReportTemplate[]>("/report-templates").then(arr),
  createReportTemplate: (value: Omit<ReportTemplate, "id" | "created_at" | "updated_at">) =>
    post<ReportTemplate>("/report-templates", value),
  updateReportTemplate: (id: number, value: Omit<ReportTemplate, "id" | "created_at" | "updated_at">) =>
    put<ReportTemplate>(`/report-templates/${id}`, value),
  deleteReportTemplate: (id: number) => del<{ ok: boolean }>(`/report-templates/${id}`),
  generatedReports: () => get<ReportRecord[]>("/reports").then(arr),
  reports: () => get<ReportRecord[]>("/reports").then(arr),
  deleteReport: (id: number) => del<{ ok: boolean }>(`/reports/${id}`),
  reportRecordDownloadUrl: (id: number) => `/api/reports/${id}/download?token=${encodeURIComponent(getToken() ?? "")}`,
  downloadReportRecord: async (id: number, filename: string) => {
    const token = getToken();
    const response = await fetch(`/api/reports/${id}/download`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!response.ok) throw new Error(`报告下载失败：${response.status}`);
    const url = URL.createObjectURL(await response.blob());
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  },
  deleteGeneratedReport: (id: number) => del<{ ok: boolean }>(`/reports/${id}`),
  findingEnrichment: (id: string) =>
    get<{ finding: Finding; enrichment: FindingEnrichment | null; reproduction: unknown }>(
      `/findings/${id}/enrichment`,
    ),
  findingUpdates: (id: string) => get<{ items: FindingUpdate[] }>(`/findings/${id}/updates`).then((x) => arr(x.items)),
  findingTokenCosts: (id: string) => get<{ cost: FindingTokenCost; note: string }>(`/findings/${id}/token-costs`),
  findingMergeCandidates: (id: string) =>
    get<{ items: FindingMergeCandidate[] }>(`/findings/${id}/merge-candidates`).then((x) => arr(x.items)),
  mergeFindings: (id: string, sourceFindingIds: string[], reason: string) =>
    post<Finding>(`/findings/${id}/merge`, { source_finding_ids: sourceFindingIds, reason }),
  enrichFinding: (id: string, locale = "zh-CN") =>
    post<ReportJob>(`/findings/${id}/enrich?locale=${encodeURIComponent(locale)}`),
  findingEnrichmentStatus: (id: string) => get<ReportJob>(`/findings/${id}/enrich/status`),
  findingEvidence: (id: string) =>
    get<{ items: Array<{ evidence: FindingEvidence; url: string }> }>(`/findings/${id}/evidence`).then((x) =>
      arr(x.items).map((v) => ({ ...v.evidence, url: v.url })),
    ),
  findingEvidenceImageUrl: (url: string) =>
    `${url}${url.includes("?") ? "&" : "?"}token=${encodeURIComponent(getToken() ?? "")}`,
  uploadFindingEvidence: async (id: string, file: File, caption: string, stepIndex: number) => {
    const fd = new FormData();
    fd.append("file", file);
    fd.append("caption", caption);
    fd.append("step_index", String(stepIndex));
    const token = getToken();
    const r = await fetch(`/api/findings/${id}/evidence`, {
      method: "POST",
      body: fd,
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    const body = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(body?.error || `上传失败(${r.status})`);
    return body;
  },
  deleteFindingEvidence: (id: string, evidenceId: number) =>
    del<{ deleted: number }>(`/findings/${id}/evidence/${evidenceId}`),
  rbacUsers: () => get<{ users: RBACUser[] }>("/rbac/users").then((x) => arr(x.users)),
  rbacRoles: () => get<{ roles: RBACRole[] }>("/rbac/roles").then((x) => arr(x.roles)),
  rbacMetadata: () => get<RBACMetadata>("/rbac/metadata"),
  rbacAudit: () => get<{ items: RBACAuditLog[]; total: number }>("/rbac/audit?limit=100").then((x) => x.items ?? []),
  rbacCreateUser: (body: {
    username: string;
    display_name: string;
    password: string;
    enabled: boolean;
    role_ids: string[];
  }) => post<{ user: RBACUser }>("/rbac/users", body),
  rbacUpdateUser: (id: string, body: Partial<RBACUser> & { password?: string }) =>
    put<{ ok: boolean }>(`/rbac/users/${id}`, body),
  rbacDeleteUser: (id: string) => del<{ ok: boolean }>(`/rbac/users/${id}`),
  rbacCreateRole: (body: Partial<RBACRole> & { permissions: string[] }) =>
    post<{ role: RBACRole }>("/rbac/roles", body),
  rbacUpdateRole: (id: string, body: Partial<RBACRole> & { permissions: string[] }) =>
    put<{ role: RBACRole }>(`/rbac/roles/${id}`, body),
  rbacDeleteRole: (id: string) => del<{ ok: boolean }>(`/rbac/roles/${id}`),
  knowledgeDocs: (scope = "", task = 0) =>
    get<KnowledgeDoc[]>(`/knowledge?scope=${encodeURIComponent(scope)}&task=${task}`).then(arr),
  knowledgeDoc: (id: number) => get<KnowledgeDoc>(`/knowledge/${id}`),
  createKnowledgeDoc: (body: Partial<KnowledgeDoc>) => post<KnowledgeDoc>("/knowledge", body),
  updateKnowledgeDoc: (id: number, body: Partial<KnowledgeDoc>) => put<KnowledgeDoc>(`/knowledge/${id}`, body),
  deleteKnowledgeDoc: (id: number) => del<{ ok: boolean }>(`/knowledge/${id}`),
  knowledgeCategories: (task = 0) => get<string[]>(`/knowledge/categories?task=${task}`).then(arr),
  knowledgeSearch: (query: string, taskId = 0, topK = 5) =>
    post<{ mode: string; hits: KnowledgeHit[] }>("/knowledge/search", { query, task_id: taskId, top_k: topK }),
  knowledgeSearchFiltered: (filter: KnowledgeFilter, taskId = 0) =>
    post<{ mode: string; hits: KnowledgeHit[] }>("/knowledge/search", { ...filter, task_id: taskId }),
  knowledgeLogs: () => get<KnowledgeLog[]>("/knowledge/logs").then(arr),
  knowledgeConfig: () => get<KnowledgeConfig>("/knowledge/config"),
  vulnIntelStatus: () => get<VulnIntelStatus>("/vulnintel/status"),
  syncVulnIntel: () => post<{ accepted: boolean }>("/vulnintel/sync", {}),
  saveKnowledgeConfig: (body: Partial<KnowledgeConfig>) => put<{ ok: boolean }>("/knowledge/config", body),
  testKnowledgeEmbedder: () => post<{ ok: boolean; dim: number }>("/knowledge/config/test", {}),
  reindexKnowledge: () => post<{ ok: boolean; indexed: number }>("/knowledge/reindex", {}),
  uploadKnowledgeDoc: async (file: File, scope: string, taskId: number, category: string) => {
    const fd = new FormData();
    fd.append("file", file);
    fd.append("scope", scope);
    fd.append("task_id", String(taskId));
    fd.append("category", category);
    const token = getToken();
    const r = await fetch("/api/knowledge/upload", {
      method: "POST",
      body: fd,
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    const body = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(body?.error || `上传失败(${r.status})`);
    return body as KnowledgeDoc;
  },
  chatMentions: (kind: string, query: string, signal?: AbortSignal, cursor = "") =>
    http<{ items: ChatMention[]; next_cursor?: string }>(
      `/chat/mentions?${new URLSearchParams({ kind, q: query, cursor })}`,
      { signal },
    ),
  chat: (message: string, task?: string, attachments?: ChatAttachment[], seg?: number) =>
    post<{ reply: string; mode: string }>(`/chat${tq(task)}`, { message, attachments, seg }),
  chatStatus: (taskId: string) => get<{ running: boolean }>(`/tasks/${taskId}/chat/status`),
  // 方式1 文件上传:落到会话/任务工作目录 uploads/，返回可供 agent Read 的相对路径。
  chatUpload: async (scope: "task" | "session" | "staging", id: string, files: File[]) => {
    if (MOCK)
      return {
        attachments: files.map((f) => ({
          name: f.name,
          path: `uploads/${f.name}`,
          size: f.size,
          abs: `/mock/${f.name}`,
        })),
      };
    const fd = new FormData();
    for (const f of files) fd.append("file", f);
    const token = getToken();
    const r = await fetch(`/api/chat/upload?scope=${scope}&id=${encodeURIComponent(id)}`, {
      method: "POST",
      headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}) },
      body: fd,
    });
    if (!r.ok) throw new Error(`上传失败: ${r.status} ${await r.text()}`);
    return r.json() as Promise<{ attachments: ChatAttachment[] }>;
  },
  stopChat: (taskId: string) => post<{ status: string }>(`/tasks/${taskId}/chat/stop`, {}),
  gc: (ttl = 86400) => post<{ removed: number }>(`/gc?ttl=${ttl}`, {}),

  // ---- LLM ----
  getLLM: () =>
    get<{
      configured: boolean;
      provider: string;
      model: string;
      base_url: string;
      proxy?: string;
      key_set: boolean;
      rate_per_second?: number;
      rate_per_minute?: number;
      context_window_k?: number;
      thinking_type?: string;
      reasoning_effort?: string;
    }>("/llm"),
  setLLM: (
    provider: string,
    model: string,
    base_url: string,
    api_key: string,
    rate_per_second = 0,
    rate_per_minute = 0,
    proxy = "",
    context_window_k = 0,
  ) => post("/llm", { provider, model, base_url, proxy, api_key, rate_per_second, rate_per_minute, context_window_k }),
  testLLM: (
    provider: string,
    model: string,
    base_url: string,
    api_key: string,
    proxy = "",
    thinking_type = "",
    reasoning_effort = "",
    profile_id?: number,
    streaming = true, // 用该配置真实的收发模式来测，别让"流式能通、非流式不通"漏到会话里
    session_header_key = "", // 非空=测试请求也带该自定义会话头（值为一次性 session id）
  ) =>
    // reply = 模型实际回复(已截断);一个字都不回的配置后端直接判失败
    post<{ ok: boolean; error?: string; latency_ms?: number; model?: string; reply?: string }>("/llm/test", {
      provider,
      model,
      base_url,
      proxy,
      api_key,
      thinking_type,
      reasoning_effort,
      profile_id,
      streaming,
      session_header_key,
    }),
  llmProfiles: () => get<{ profiles: LLMProfile[] }>("/llm/profiles").then((r) => arr(r.profiles)),
  saveLLMProfile: (p: {
    id?: number; // omit/0 = create; set = update that profile
    name: string;
    format: string;
    model: string;
    base_url?: string;
    proxy?: string;
    api_key?: string; // blank on update keeps the existing key
    rate_per_second?: number;
    rate_per_minute?: number;
    context_window_k?: number;
    thinking_type?: string; // ""(不发送)|"disabled"|"enabled"
    reasoning_effort?: string; // ""(不发送)|"low"|"medium"|"high"|"xhigh"|"max"
    priority?: number; // 轮询顺位，越大越先用
    pool_exclude?: boolean; // true=不作为故障转移目标
    streaming?: boolean; // true(默认)=流式 | false=非流式
    max_tokens?: number; // 单次回复输出上限；0=不发送，由服务端默认值决定
    max_tokens_field?: string; // ""=max_tokens(默认) | "max_completion_tokens"（仅 openai 格式）
    session_header_key?: string; // 非空=每次请求带该 HTTP 头，头值=当前会话 session id；""=不发送
    retry?: LLMRetryOverride; // 本配置的重试覆盖；各项留 0 = 跟随全局重试策略
  }) => post<{ id: number }>("/llm/profiles", p),
  deleteLLMProfile: (id: string) => del<{ deleted: number }>(`/llm/profiles/${id}`),
  // 复制整档：后端克隆含已存 API Key（前端拿不到 key，故必须在后端复制）。name 可选。
  duplicateLLMProfile: (id: string, name?: string) =>
    post<{ id: number }>(`/llm/profiles/${id}/duplicate`, name ? { name } : {}),
  activateLLMProfile: (id: string) => post<{ ok: boolean }>("/llm/profiles/active", { id: Number(id) }),
  // 轮询链的实际顺序 + 各配置的熔断状态。
  llmPool: () => get<LLMPoolStatus>("/llm/pool"),
  // 清除熔断，让下一次调用立刻重试该配置；不传 id = 全部清除。
  resetLLMPool: (id?: string) => post<LLMPoolStatus>("/llm/pool/reset", { id: id ? Number(id) : 0 }),
  // 全局重试策略（五层各自的次数+间隔）。全 0 = 全部走内置默认。
  llmRetryPolicy: () => get<LLMRetryPolicy>("/llm/retry-policy"),
  saveLLMRetryPolicy: (p: LLMRetryPolicy) => post<LLMRetryPolicy>("/llm/retry-policy", p),
  fetchLLMModels: (provider: string, base_url: string, api_key: string, proxy = "", profile_id?: number) =>
    post<{ ok: boolean; error?: string; models?: string[] }>("/llm/models", {
      provider,
      base_url,
      api_key,
      proxy,
      profile_id,
    }),

  // ---- agents ----
  agents: () => get<{ agents: Agent[] }>("/agents").then((r) => arr(r.agents)),
  getAgent: (key: string) => get<AgentDetail>(`/agents/${key}`),
  createAgent: (key: string, name: string, description = "") => post<Agent>("/agents", { key, name, description }),
  updateAgent: (key: string, name: string, description = "") =>
    patch<{ ok: boolean }>(`/agents/${key}`, { name, description }),
  deleteAgent: (key: string) => del<{ deleted: string }>(`/agents/${key}`),

  // ---- conversations (chat page) ----
  conversations: () => get<{ conversations: Conversation[] }>("/conversations").then((r) => arr(r.conversations)),
  createConversation: (agent_key: string, title = "", llm_profile_id?: number | null) =>
    post<Conversation>("/conversations", { agent_key, title, llm_profile_id: llm_profile_id ?? null }),
  updateConversation: (id: number, input: { title?: string; pinned?: boolean }) =>
    patch<Conversation>(`/conversations/${id}`, input),
  renameConversation: (id: number, title: string) => patch<Conversation>(`/conversations/${id}`, { title }),
  pinConversation: (id: number, pinned: boolean) => patch<Conversation>(`/conversations/${id}`, { pinned }),
  updateConversationProfile: (id: number, llm_profile_id: number | null) =>
    patch<{ ok: boolean }>(`/conversations/${id}/profile`, { llm_profile_id }),
  deleteConversation: (id: number) => del<{ deleted: number }>(`/conversations/${id}`),
  deleteConversations: (ids: number[]) =>
    post<{ items: { id: number; ok: boolean; error?: string }[] }>("/conversations/delete/batch", { ids }),
  // Incremental tail: steps after `since` (id ASC) — live poll + post-send fetch.
  conversationMessages: (id: number, since = 0) =>
    get<{ items: Activity[]; cursor: number; running: boolean }>(`/conversations/${id}/messages?since=${since}`).then(
      (r) => ({ items: arr(r.items), cursor: r.cursor ?? 0, running: !!r.running }),
    ),
  // Reverse pagination: the latest `limit` steps (before=0) or the page of older
  // steps ending before id `before`. hasMore = still-older steps exist.
  conversationHistory: (id: number, before = 0, limit = 200) => {
    const q = new URLSearchParams({ limit: String(limit) });
    if (before > 0) q.set("before", String(before));
    return get<{ items: Activity[]; cursor: number; running: boolean; hasMore: boolean }>(
      `/conversations/${id}/messages?${q.toString()}`,
    ).then((r) => ({ items: arr(r.items), cursor: r.cursor ?? 0, running: !!r.running, hasMore: !!r.hasMore }));
  },
  conversationMsgDetail: (id: number, seq: number) =>
    get<{ detail: string }>(`/conversations/${id}/messages/${seq}`).then((r) => r.detail ?? ""),
  sendConversationMessage: (id: number, message: string, attachments?: ChatAttachment[]) =>
    post<{ status: string }>(`/conversations/${id}/messages`, { message, attachments }),
  stopConversation: (id: number) => post<{ status: string }>(`/conversations/${id}/stop`, {}),
  saveAgentPrompt: (key: string, template: string, note = "") =>
    put<{ version: number }>(`/agents/${key}/prompt`, { template, note }),
  resetAgentPrompt: (key: string) => post<{ version: number }>(`/agents/${key}/prompt/reset`, {}),
  // 收尾提示词(超时/步数耗尽的 settlement 提示);prompt 空串=清除覆盖、用内置默认;
  // max_turns 省略则不动、传 0=用内置默认轮数
  saveAgentWrapup: (key: string, prompt: string, maxTurns?: number) =>
    put<{ ok: boolean }>(`/agents/${key}/wrapup`, { prompt, max_turns: maxTurns }),
  resetAgentWrapup: (key: string) =>
    post<{ ok: boolean; wrapup_default: string; wrapup_max_turns_default: number }>(`/agents/${key}/wrapup/reset`, {}),
  // 任务级超时收尾词(仅 worker/planner);prompt 空=清除、用内置默认
  saveAgentTaskTimeoutWrapup: (key: string, prompt: string, maxTurns?: number) =>
    put<{ ok: boolean }>(`/agents/${key}/wrapup/task-timeout`, { prompt, max_turns: maxTurns }),
  resetAgentTaskTimeoutWrapup: (key: string) =>
    post<{ ok: boolean; task_timeout_wrapup_default: string; task_timeout_wrapup_max_turns_default: number }>(
      `/agents/${key}/wrapup/task-timeout/reset`,
      {},
    ),
  // P3 triggers (仅自定义 agent)
  agentTriggers: (key: string) =>
    get<{ triggers: AgentTrigger[] }>(`/agents/${key}/triggers`).then((r) => arr(r.triggers)),
  createTrigger: (key: string, t: Omit<AgentTrigger, "id" | "agent_key" | "last_fire">) =>
    post<AgentTrigger>(`/agents/${key}/triggers`, t),
  updateTrigger: (id: number, t: Omit<AgentTrigger, "id" | "agent_key" | "last_fire">) =>
    patch<{ ok: boolean }>(`/triggers/${id}`, t),
  deleteTrigger: (id: number) => del<{ deleted: number }>(`/triggers/${id}`),
  saveAgentConfig: (
    key: string,
    patch: {
      llm_profile_id?: number | null; // number=绑定；null=解绑(跟随任务/全局)；缺省=不动
      max_turns?: number;
      run_seconds?: number;
      web_search?: boolean;
      interactive_shell?: boolean;
      trigger_run_mode?: "serial" | "parallel";
      trigger_merge_mode?: "by_task" | "all" | "none";
      trigger_max_parallel?: number;
    },
  ) => put<{ ok: boolean }>(`/agents/${key}/config`, patch),
  agentPromptVersions: (key: string) =>
    get<{ versions: PromptVersion[] }>(`/agents/${key}/prompts`).then((r) => arr(r.versions)),
  agentVariables: (key: string) =>
    get<{ variables: PromptVar[] }>(`/agents/${key}/variables`).then((r) => arr(r.variables)),
  previewAgentPrompt: (key: string, template: string, sample?: Record<string, string>) =>
    post<{ rendered: string; error?: string }>(`/agents/${key}/prompt/preview`, { template, sample }),
  getAgentVisibility: (key: string) => get<{ mcp: number[]; skill: string[] }>(`/agents/${key}/visibility`),
  setAgentVisibility: (key: string, mcp: number[], skill: string[]) =>
    put<{ ok: boolean }>(`/agents/${key}/visibility`, { mcp, skill }),

  // ---- tools (内置工具目录) ----
  tools: () => get<{ tools: Tool[] }>("/tools").then((r) => arr(r.tools)),
  saveTool: (key: string, patch: Pick<Tool, "description" | "schema" | "agents" | "enabled">) =>
    put<{ ok: boolean }>(`/tools/${key}`, patch),
  resetTool: (key: string) => post<{ ok: boolean }>(`/tools/${key}/reset`, {}),
  // custom tools (自定义工具)
  createCustomTool: (
    t: Pick<Tool, "key" | "description" | "schema" | "agents" | "enabled" | "kind" | "exec" | "deferred">,
  ) => post<{ key: string }>("/tools/custom", t),
  updateCustomTool: (
    key: string,
    t: Pick<Tool, "description" | "schema" | "agents" | "enabled" | "kind" | "exec" | "deferred">,
  ) => put<{ ok: boolean }>(`/tools/custom/${key}`, t),
  deleteCustomTool: (key: string) => del<{ deleted: string }>(`/tools/custom/${key}`),
  testCustomTool: (body: { kind: string; exec: Record<string, unknown>; params: Record<string, unknown> }) =>
    post<{ output: string; is_error: boolean }>("/tools/custom/test", body),
  detectPython: () => post<{ python_interpreter: string }>("/settings/python/detect", {}),

  // ---- mcp ----
  mcpServers: () => get<{ servers: MCPServer[] }>("/mcp").then((r) => arr(r.servers)),
  saveMcpServer: (m: Partial<MCPServer>) => post<{ id: number }>("/mcp", m),
  deleteMcpServer: (id: number) => del<{ deleted: number }>(`/mcp/${id}`),
  mcpTools: (id: number) => get<{ tools: MCPTool[] }>(`/mcp/${id}/tools`).then((r) => arr(r.tools)),
  refreshMcpServer: (id: number) => post<{ tools: MCPTool[] }>(`/mcp/${id}/refresh`, {}).then((r) => arr(r.tools)),

  // ---- 资产同步 (ScopeSentry 数据源) ----
  ssStatus: () =>
    get<{ exists: boolean; configured: boolean; enabled: boolean; reachable: boolean; url?: string; tools: string[] }>(
      "/sync/scopesentry/status",
    ),
  ssDatasource: (body: { url?: string; api_key?: string }) =>
    post<{ id: number; enabled: boolean }>("/sync/scopesentry/datasource", body),
  ssProjects: (page = 1, size = 50, search = "") =>
    get<{ projects: SSProject[]; tag: Record<string, number> }>(
      `/sync/scopesentry/projects?page=${page}&size=${size}${search ? `&search=${encodeURIComponent(search)}` : ""}`,
    ).then((r) => ({ projects: arr(r.projects), tag: r.tag ?? {} })),
  ssTasks: (page = 1, size = 50, search = "") =>
    get<{ tasks: SSTask[] }>(
      `/sync/scopesentry/tasks?page=${page}&size=${size}${search ? `&search=${encodeURIComponent(search)}` : ""}`,
    ).then((r) => arr(r.tasks)),
  ssSync: (body: {
    dimension: "project" | "task";
    targets: string[];
    asset_types: string[];
    create_company?: boolean;
    page_size?: number;
  }) =>
    post<{
      synced: Record<string, number>;
      companies: string[] | null;
      warnings: string[] | null;
      errors: string[] | null;
    }>("/sync/scopesentry/sync", body),

  // ---- 资产同步 (FOFA 数据源) ----
  fofaStatus: () => get<{ configured: boolean; reachable: boolean; email: string }>("/sync/fofa/status"),
  fofaDatasource: (body: { email?: string; key?: string }) =>
    post<{ configured: boolean; email: string }>("/sync/fofa/datasource", body),
  fofaQuery: (body: { query: string; size?: number }) =>
    post<{ total: number; mode: string; rows: FofaRow[] }>("/sync/fofa/query", body).then((r) => ({
      ...r,
      rows: arr(r.rows),
    })),
  fofaSync: (body: { query: string; size?: number; collection_name?: string; page_size?: number }) =>
    post<{
      synced: Record<string, number>;
      total: number;
      imported: number;
      truncated: boolean;
      collection: { id: number; name: string; members: number } | null;
      warnings: string[] | null;
      errors: string[] | null;
    }>("/sync/fofa/sync", body),

  // ---- IP.THC.ORG asset discovery ----
  ipThcQuery: (body: { type: "subdomain" | "rdns"; value: string; limit?: number }) =>
    post<{ rows: string[]; total: number }>("/sync/ipthc/query", body).then((r) => ({ ...r, rows: arr(r.rows) })),
  ipThcSync: (body: { type: "subdomain" | "rdns"; value: string; limit?: number; collection_name?: string }) =>
    post<{
      synced: Record<string, number>;
      imported: number;
      collection: { id: number; name: string; members: number } | null;
      errors: string[] | null;
      note: string;
    }>("/sync/ipthc/sync", body),

  // ---- Dedicated 711 proxy ----
  proxy711Status: () => get<{ configured: boolean; active: boolean }>("/proxy/711/status"),
  proxy711Config: (body: { proxy_url: string }) => put<{ configured: boolean }>("/proxy/711/config", body),
  proxy711Test: () => post<{ ok: boolean; exit_ip: string }>("/proxy/711/test", {}),
  proxy711Activate: () => post<{ active: boolean }>("/proxy/711/activate", {}),
  proxy711Deactivate: () => post<{ active: boolean }>("/proxy/711/deactivate", {}),

  // ---- 订阅代理池（内置 mihomo 核：多节点订阅 + 测活 + 自动拉取 + WAF 自动切换）----
  proxyPoolStatus: () =>
    get<{
      enabled: boolean;
      waf_switch: boolean;
      running: boolean;
      local_proxy: string;
      sub_count: number;
      node_count: number;
    }>("/proxy/pool/status"),
  proxyPoolSubs: () =>
    get<{ subscriptions: ProxySub[] }>("/proxy/pool/subscriptions").then((r) => arr(r.subscriptions)),
  proxyPoolAddSub: (body: { name: string; url: string; enabled?: boolean }) =>
    post<{ id: number; reload_error?: string }>("/proxy/pool/subscriptions", body),
  proxyPoolSetSubEnabled: (id: number, enabled: boolean) =>
    post<{ ok: boolean; reload_error?: string }>(`/proxy/pool/subscriptions/${id}/enabled`, { enabled }),
  proxyPoolDeleteSub: (id: number) =>
    del<{ deleted: number; reload_error?: string }>(`/proxy/pool/subscriptions/${id}`),
  proxyPoolEnable: (enabled: boolean) =>
    post<{ enabled: boolean; running: boolean }>("/proxy/pool/enable", { enabled }),
  proxyPoolSetWAFSwitch: (enabled: boolean) => post<{ waf_switch: boolean }>("/proxy/pool/waf-switch", { enabled }),
  proxyPoolNodes: () => get<{ ok: boolean; error?: string; nodes: ProxyNode[]; current?: string }>("/proxy/pool/nodes"),
  proxyPoolTraffic: () =>
    get<{ ok: boolean; nodes: ProxyNodeTraffic[]; total_up: number; total_down: number }>("/proxy/pool/traffic"),
  proxyPoolTrafficReset: () => post<{ ok: boolean }>("/proxy/pool/traffic/reset", {}),
  proxyPoolSettings: () =>
    get<{ ok: boolean; health_interval_s: number; pull_interval_s: number }>("/proxy/pool/settings"),
  proxyPoolSaveSettings: (body: { health_interval_s?: number; pull_interval_s?: number }) =>
    post<{ ok: boolean; health_interval_s: number; pull_interval_s: number }>("/proxy/pool/settings", body),
  proxyPoolTest: () => post<{ ok: boolean }>("/proxy/pool/test", {}),
  proxyPoolRefresh: () => post<{ ok: boolean }>("/proxy/pool/refresh", {}),

  // ---- 配置同步 ----
  configSyncStatus: () => get<ConfigSyncStatus>("/config-sync/status"),
  configSyncSave: (body: ConfigSyncSettingsInput) => post<ConfigSyncStatus>("/config-sync/settings", body),
  configSyncTest: () => post<{ ok: boolean; error?: string }>("/config-sync/test", {}),
  configSyncPush: () => post<{ job: string }>("/config-sync/push", {}),
  configSyncPull: () => post<{ job: string }>("/config-sync/pull", {}),
  configSyncProgress: (job: string) => get<ConfigSyncJob>(`/config-sync/progress?job=${encodeURIComponent(job)}`),

  // ---- 资产合集 ----
  collections: () => get<{ collections: Collection[] }>("/collections").then((r) => arr(r.collections)),
  deleteCollection: (id: number) => del<{ deleted: boolean }>(`/collections/${id}`),

  // ---- skills (文件系统) ----
  skills: () => get<{ skills: SkillItem[] }>("/skills").then((r) => arr(r.skills)),
  createSkill: (s: {
    name: string;
    description: string;
    license?: string;
    compatibility?: string;
    mcps?: string[];
    instructions?: string;
  }) => post<{ name: string }>("/skills", s),
  // uploadSkill installs a skill from a .zip (multipart). Surfaces the backend
  // error text (e.g. 已存在 / 缺少 SKILL.md) so the UI can show a precise message.
  uploadSkill: async (file: File, overwrite = false): Promise<{ name: string; files: number }> => {
    if (MOCK) return { name: file.name.replace(/\.zip$/i, ""), files: 1 };
    const fd = new FormData();
    fd.append("file", file);
    const token = getToken();
    const r = await fetch(`/api/skills/upload${overwrite ? "?overwrite=true" : ""}`, {
      method: "POST",
      body: fd,
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    const body = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(body?.error || `上传失败(${r.status})`);
    return body;
  },
  deleteSkill: (name: string) => del<{ deleted: string }>(`/skills/${name}`),
  updateSkillMeta: (
    name: string,
    meta: { mcps?: string[]; description?: string; license?: string; compatibility?: string },
  ) => put<{ ok: boolean }>(`/skills/${name}/meta`, meta),
  createSkillDir: (skill: string, path: string) => post<{ dir: string }>(`/skills/${skill}/dirs`, { path }),
  skillFiles: (name: string) => get<{ files: string[] }>(`/skills/${name}/files`).then((r) => r.files),
  readSkillFile: (name: string, file: string) =>
    get<{ content: string; file: string }>(`/skills/${name}/files/${file}`).then((r) => r.content),
  writeSkillFile: (name: string, file: string, content: string) =>
    put<{ ok: boolean }>(`/skills/${name}/files/${file}`, { content }),
  deleteSkillPath: (skill: string, path: string) => del<{ deleted: string }>(`/skills/${skill}/files/${path}`),
  skillUsage: (name: string, limit = 50) =>
    get<{ calls: SkillCall[] }>(`/skills/${name}/usage?limit=${limit}`).then((r) => arr(r.calls)),
  missingSkills: (limit = 20) =>
    get<{ missing: MissingSkill[] }>(`/skills/missing?limit=${limit}`).then((r) => arr(r.missing)),

  // ---- visibility (MCP resource side) ---- (agent ids are strings per spec)
  resourceVisibility: (kind: string, id: number) =>
    get<{ agents: string[] }>(`/visibility/${kind}/${id}`).then((r) => arr(r.agents)),
  toggleVisibility: (agentId: string, kind: string, resourceId: number, visible: boolean) =>
    post<{ ok: boolean }>("/visibility/toggle", { agent_id: agentId, kind, resource_id: resourceId, visible }),

  // ---- visibility (Skill，按名称) ----
  skillVisibility: (name: string) => get<{ agents: string[] }>(`/visibility/skill/${name}`).then((r) => arr(r.agents)),
  toggleSkillVisibility: (agentId: string, skillName: string, visible: boolean) =>
    post<{ ok: boolean }>("/visibility/skill/toggle", { agent_id: agentId, skill_name: skillName, visible }),

  // ---- intercept rules ----
  interceptRules: () => get<{ rules: InterceptRule[] }>("/intercept/rules").then((r) => arr(r.rules)),
  interceptRuleStats: () => get<{ stats: InterceptRuleStats[] }>("/intercept/rules/stats").then((r) => arr(r.stats)),

  // ---- guard 一键放行 (auto-allow) ----
  guardAutoAllow: () => get<import("@/lib/types").GuardAutoAllowState>("/guard/auto-allow"),
  setGuardAutoAllow: (enabled: boolean, hours = 0) =>
    put<import("@/lib/types").GuardAutoAllowState>("/guard/auto-allow", { enabled, hours }),
  createInterceptRule: (rule: Omit<InterceptRule, "id" | "created_at" | "updated_at">) =>
    post<InterceptRule>("/intercept/rules", rule),
  updateInterceptRule: (id: number, rule: Omit<InterceptRule, "id" | "created_at" | "updated_at">) =>
    put<InterceptRule>(`/intercept/rules/${id}`, rule),
  deleteInterceptRule: (id: number) => del<{ deleted: number }>(`/intercept/rules/${id}`),
  toggleInterceptRule: (id: number, enabled: boolean) =>
    post<{ ok: boolean; enabled: boolean }>(`/intercept/rules/${id}/toggle`, { enabled }),

  // ---- asset intercept rules（资产拦截：全局黑名单） ----
  assetInterceptRules: () => get<{ rules: AssetInterceptRule[] }>("/asset-intercept/rules").then((r) => arr(r.rules)),
  createAssetInterceptRule: (rule: Pick<AssetInterceptRule, "enabled" | "kind" | "pattern" | "note">) =>
    post<AssetInterceptRule>("/asset-intercept/rules", rule),
  updateAssetInterceptRule: (id: number, rule: Pick<AssetInterceptRule, "enabled" | "kind" | "pattern" | "note">) =>
    put<AssetInterceptRule>(`/asset-intercept/rules/${id}`, rule),
  deleteAssetInterceptRule: (id: number) => del<{ deleted: number }>(`/asset-intercept/rules/${id}`),
  toggleAssetInterceptRule: (id: number, enabled: boolean) =>
    post<{ ok: boolean; enabled: boolean }>(`/asset-intercept/rules/${id}/toggle`, { enabled }),

  // ---- intercept pending (ask) ----
  interceptPending: () => get<{ pending: InterceptPending[] }>("/intercept/pending").then((r) => arr(r.pending)),
  interceptGetOne: (id: number) => get<InterceptPending>(`/intercept/pending/${id}`),
  interceptDecide: (id: number, decision: "allowed" | "denied") =>
    post<{ ok: boolean }>(`/intercept/pending/${id}/decide`, { decision }),
  interceptExecution: (id: number, conversationId?: number) =>
    get<import("@/lib/types").InterceptExecution>(
      `/intercept/history/${id}/execution${conversationId ? `?conversation=${conversationId}` : ""}`,
    ),
  interceptDetail: (id: number) => get<InterceptDetail>(`/intercept/history/${id}`),
  interceptHistory: () => get<{ items: InterceptApprovalRow[] }>("/intercept/history").then((r) => arr(r.items)),
  interceptHistoryPage: (page = 1, size = 20, filter: InterceptApprovalFilter = {}) =>
    get<{ items: InterceptApprovalRow[]; total?: number }>(
      `/intercept/history?${interceptPageQuery(page, size, filter)}`,
    ).then((r) => ({
      items: arr(r.items),
      total: r.total ?? r.items?.length ?? 0,
    })),
  interceptTask: (taskId: string) =>
    get<{ items: InterceptApprovalRow[] }>(`/intercept/task/${taskId}`).then((r) => arr(r.items)),
  interceptTaskPage: (taskId: string, page = 1, size = 20, filter: InterceptApprovalFilter = {}) =>
    get<{ items: InterceptApprovalRow[]; total?: number }>(
      `/intercept/task/${encodeURIComponent(taskId)}?${interceptPageQuery(page, size, filter)}`,
    ).then((r) => ({
      items: arr(r.items),
      total: r.total ?? r.items?.length ?? 0,
    })),

  // ---- intercept tool-config (全局工具拦截范围) ----
  interceptGetToolConfig: async (): Promise<{ enabled_tools: string[] }> => {
    if (MOCK) return { enabled_tools: ["bash"] };
    const token = getToken();
    const r = await fetch("/api/intercept/tool-config", {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!r.ok) throw new Error(await r.text());
    return r.json();
  },
  interceptSetToolConfig: async (enabledTools: string[]): Promise<void> => {
    if (MOCK) return;
    const token = getToken();
    const r = await fetch("/api/intercept/tool-config", {
      method: "PUT",
      headers: {
        "Content-Type": "application/json",
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: JSON.stringify({ enabled_tools: enabledTools }),
    });
    if (!r.ok) throw new Error(await r.text());
  },

  // ---- intercept LLM judge (模型兜底审批,全局配置) ----
  interceptGetJudgeConfig: () => get<JudgeConfig>("/intercept/judge"),
  interceptSetJudgeConfig: (cfg: JudgeConfig) => put<{ ok: boolean }>("/intercept/judge", cfg),
  interceptJudgeUsage: (days = 30) => get<JudgeUsage>(`/intercept/judge/usage?days=${days}`),

  // ---- commands (tool execution history, any tool) ----
  commands: (params?: { task?: string; q?: string; page?: number; size?: number }) => {
    const sp = new URLSearchParams();
    if (params?.task) sp.set("task", params.task);
    if (params?.q) sp.set("q", params.q);
    sp.set("page", String(params?.page ?? 0));
    sp.set("size", String(params?.size ?? 50));
    return get<{ commands: CommandRecord[]; total: number }>(`/commands?${sp}`);
  },
  // 各工具调用次数；沿用列表的 task/q 筛选，统计的是整个结果集而非当前页。
  commandStats: (params?: { task?: string; q?: string }) => {
    const sp = new URLSearchParams();
    if (params?.task) sp.set("task", params.task);
    if (params?.q) sp.set("q", params.q);
    return get<{ stats: ToolStat[] }>(`/commands/stats?${sp}`);
  },

  // ---- LLM records ----
  llmRecords: (params?: { model?: string; session?: string; task?: string; page?: number; size?: number }) => {
    const sp = new URLSearchParams();
    if (params?.model) sp.set("model", params.model);
    if (params?.session) sp.set("session", params.session);
    if (params?.task) sp.set("task", params.task);
    if (params?.page !== undefined) sp.set("page", String(params.page));
    sp.set("size", String(params?.size ?? 50));
    return get<{ records: LLMRecordItem[]; total: number }>(`/llm/records?${sp}`);
  },
  llmRecordDetail: (id: number) => get<LLMRecordDetail>(`/llm/records/${id}`),
  llmTasks: () => get<{ tasks: LLMTask[] }>(`/llm/records/tasks`),
  llmRecordsDeleteTask: (task: string) => del<{ deleted: number }>(`/llm/records?task=${encodeURIComponent(task)}`),
  // 按模型聚合本任务的 token 用量（来自常开的 llm_usage 计量账本，逐次调用精确，
  // per-agent 绑定 / 轮询 / 中断消耗都覆盖）。
  tokensByModel: (task: string) =>
    get<{ models: ModelTokenStat[] }>(`/llm/records/by-model?task=${encodeURIComponent(task)}`),

  // ---- WebShell 会话（页面侧）----
  // 会话库与 MCP（webshell_mcp.py）共用同一份 webshells.json；页面直接读写
  // 文件而不经 MCP 子进程，所以点一下就有响应。命令/上传/下载的载荷协议见 server/webshell.go。
  // ---- WebShell 会话（页面侧）----
  // 会话库与 MCP（webshell_mcp.py）共用同一份 webshells.json；这里直接读写文件
  // 而不经 MCP 子进程，所以页面点一下就有响应。
  webshellSessions: () => get<WebshellSessionsResponse>("/webshell/sessions"),
  webshellSaveSession: (input: WebshellSessionInput) =>
    post<{ session: WebshellSession; overwritten: boolean }>("/webshell/sessions", {
      name: input.name,
      url: input.url,
      type: input.type,
      password: input.password ?? "",
      method: input.method ?? "POST",
      header: input.header ?? "",
      note: input.note ?? "",
      remote_path: input.remote_path ?? "",
      proxy: input.proxy ?? "",
      user_agent: input.user_agent ?? "",
    }),
  // 批量改会话：只改备注 / 落地路径 / 出口代理 / UA，留空 = 保持原值。
  // 参数名、自定义头、URL 这些在列表里是打码的，页面改不到——后端也不会碰，
  // 免得把 agent 落的马改坏。
  webshellBulkUpdateSessions: (
    names: string[],
    fields: { note?: string; remote_path?: string; proxy?: string; user_agent?: string },
  ) =>
    post<{ updated: WebshellSession[]; missing: string[] }>("/webshell/sessions/bulk", {
      names,
      note: fields.note ?? "",
      remote_path: fields.remote_path ?? "",
      proxy: fields.proxy ?? "",
      user_agent: fields.user_agent ?? "",
    }),
  // 删除会话。opts.remote=true 会先进远端清痕迹（删马文件 + 上传残留 + 复查），
  // 清不干净时后端回 409 并保留登记（除非再传 force）。
  webshellDeleteSession: (name: string, opts?: { remote?: boolean; force?: boolean; path?: string }) => {
    const qs = new URLSearchParams();
    if (opts?.remote) qs.set("remote", "1");
    if (opts?.force) qs.set("force", "1");
    if (opts?.path) qs.set("path", opts.path);
    const q = qs.toString();
    return del<{
      deleted: string;
      type: string;
      remaining: number;
      purge?: {
        attempted: boolean;
        self_path?: string;
        self_gone: boolean;
        items?: { kind: string; path: string; status: string }[];
        confirm?: string;
        error?: string;
      };
      hint?: string;
    }>(`/webshell/sessions/${encodeURIComponent(name)}${q ? `?${q}` : ""}`);
  },
  // 执行一条命令：后端按会话类型复刻载荷协议（eval / 免杀马 / 命令型）。
  webshellExec: (name: string, cmd: string, timeoutSeconds = 30) =>
    post<WebshellExecResult>("/webshell/exec", { name, cmd, timeout: timeoutSeconds }),
  // 上传：content（文本）与 b64（二进制）二选一。
  webshellUpload: (input: {
    name: string;
    remote_path: string;
    content?: string;
    b64?: string;
    chunk_size?: number;
    timeout?: number;
  }) => post<WebshellUploadResult>("/webshell/upload", input),
  // 下载：as=auto 时后端按内容判断文本/二进制；二进制回 base64。
  webshellDownload: (input: {
    name: string;
    remote_path: string;
    as?: "auto" | "text" | "b64";
    max_bytes?: number;
  }) => {
    const q = new URLSearchParams({
      name: input.name,
      remote_path: input.remote_path,
      as: input.as ?? "auto",
    });
    if (input.max_bytes) q.set("max_bytes", String(input.max_bytes));
    return get<WebshellDownloadResult>(`/webshell/download?${q.toString()}`);
  },
  // 内置 payload 库（php / jsp / aspx 的马），列表只带元信息，全文单独取。
  webshellPayloads: (type?: string) =>
    get<WebshellPayloadsResponse>(`/webshell/payloads${type ? `?type=${encodeURIComponent(type)}` : ""}`),
  webshellPayload: (type: string, file: string) =>
    get<WebshellPayloadDetail>(`/webshell/payloads/${encodeURIComponent(type)}/${encodeURIComponent(file)}`),

  // ---- 内网作战页（intranet war-room）API（artex 对标移植） ----
  intranetTopology: (taskId?: string) =>
    get<IntranetTopology>(`/intranet/topology${taskQuery(taskId)}`).then((r) => ({
      nodes: arr(r?.nodes),
      edges: arr(r?.edges),
      segments: arr(r?.segments),
    })),
  shellSessions: (taskId?: string) =>
    get<{ items: ShellSession[] }>(`/sessions${taskQuery(taskId)}`).then((r) => arr(r?.items)),
  sessionExec: (id: string, command: string, timeout?: number) =>
    post<SessionExecResult>(`/sessions/${encodeURIComponent(id)}/exec`, {
      command,
      ...(timeout ? { timeout } : {}),
    }),
  sessionList: (id: string, path: string) =>
    post<{ entries: SessionFsEntry[] }>(`/sessions/${encodeURIComponent(id)}/list`, { path }).then((r) =>
      arr(r?.entries),
    ),
  sessionRead: (id: string, path: string) =>
    post<SessionReadResult>(`/sessions/${encodeURIComponent(id)}/read`, { path }),
  sessionWrite: (id: string, path: string, contentBase64: string) =>
    post<{ ok: boolean; bytes: number }>(`/sessions/${encodeURIComponent(id)}/write`, {
      path,
      content_base64: contentBase64,
    }),
  probeSession: (id: string) =>
    post<{ alive: boolean; ms?: number; error?: string }>(`/sessions/${encodeURIComponent(id)}/probe`),
  handoffSession: (id: string) => post<{ task_id: string }>(`/sessions/${encodeURIComponent(id)}/handoff`),
  deleteSession: (id: string) => del<{ ok: boolean }>(`/sessions/${encodeURIComponent(id)}`),
  tunnels: (taskId?: string) => get<{ items: TunnelInfo[] }>(`/tunnels${taskQuery(taskId)}`).then((r) => arr(r?.items)),
  teardownTunnel: (id: string) => post<{ ok: boolean }>(`/tunnels/${encodeURIComponent(id)}/teardown`),
  // 建隧道:与 agent 的 tunnel_deploy 工具同一后端实现(同样的适配器选型、
  // RoE 范围校验与失败回滚)。
  createTunnel: (input: {
    session_id: number;
    kind: "socks" | "portfwd";
    target?: string;
    adapter?: "auto" | "chisel" | "suo5";
    task_id?: number;
  }) =>
    post<{
      tunnel_id: number;
      kind: string;
      adapter: string;
      state: string;
      socks_addr?: string;
      socks_url?: string;
      forward_addr?: string;
      forward_to?: string;
      payload_url?: string;
      roe_warning?: string;
      note?: string;
    }>("/tunnels", input),
  // 凭据台账：VERTEX 用内网资产(RFC1918)口径的脱敏凭据(secret 不下发)，
  // 按企业而非任务过滤；映射成作战页 Credential 形状，任务过滤在此口径下为空操作。
  credentials: (_taskId?: string): Promise<Credential[]> =>
    get<{ credentials: IntranetCredential[] }>(`/credentials/intranet?company_id=0&limit=500&offset=0`).then((r) =>
      arr(r?.credentials).map((c) => ({
        id: String(c.id),
        cred_type: c.type || "",
        username: c.username || "",
        domain: c.domain || c.asset_ip || "",
        secret_masked: "（不下发）",
        source: c.source || "",
        verified: c.relation === "verified",
        created_at: c.created_at || "",
      })),
    ),
};
