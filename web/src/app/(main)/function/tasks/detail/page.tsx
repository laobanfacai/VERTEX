"use client";

import * as React from "react";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";

import {
  ArchiveIcon,
  ArrowLeftIcon,
  BrainIcon,
  CheckIcon,
  ChevronDownIcon,
  CircleAlertIcon,
  CopyIcon,
  Link2Icon,
  PauseIcon,
  PlayIcon,
  RefreshCwIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { StatusBadge } from "@/components/status-badge";
import { TaskLLMProfileChain } from "@/components/task-llm-profile-chain";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Separator } from "@/components/ui/separator";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { Spinner } from "@/components/ui/spinner";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { api } from "@/lib/api";
import type { LLMProfile, Task, TaskShare } from "@/lib/types";

import { ArtifactsTab } from "./_tabs/artifacts-tab";
import { AssetsTab } from "./_tabs/assets-tab";
import { AttackIntelTab } from "./_tabs/attack-intel-tab";
import { AttackPathsTab } from "./_tabs/attack-paths-tab";
import { BroadcastTab } from "./_tabs/broadcast-tab";
import { CoverageGraphTab } from "./_tabs/coverage-graph-tab";
import { ExploitChainsTab } from "./_tabs/exploit-chains-tab";
import { FilesTab } from "./_tabs/files-tab";
import { FindingsTab } from "./_tabs/findings-tab";
import { GraphTab } from "./_tabs/graph-tab";
import { InterceptTab } from "./_tabs/intercept-tab";
import { OpsTab } from "./_tabs/ops-tab";
import { OverviewTab } from "./_tabs/overview-tab";
import { ReportTab } from "./_tabs/report-tab";
import { RetestsTab } from "./_tabs/retests-tab";
import { SessionsTab } from "./_tabs/sessions-tab";
import { TrajectoryTab } from "./_tabs/trajectory-tab";

const TABS = [
  { value: "sessions", label: "会话" },
  { value: "trajectory", label: "执行轨迹" },
  { value: "overview", label: "总览" },
  { value: "graph", label: "探索链路" },
  { value: "attack", label: "攻击路径" },
  { value: "exploit", label: "利用链" },
  { value: "intel", label: "攻击情报" },
  { value: "broadcast", label: "播报板" },
  { value: "findings", label: "发现" },
  { value: "retests", label: "复测" },
  { value: "assets", label: "测试资产" },
  { value: "files", label: "任务文件" },
  { value: "artifacts", label: "证据附件" },
  { value: "coverage", label: "资产覆盖图" },
  { value: "intercept", label: "拦截审批" },
  { value: "ops", label: "作战编队" },
  { value: "report", label: "报告" },
];

function taskProfileIDs(task: Task): string[] {
  if (task.llm_profile_ids && task.llm_profile_ids.length > 0) {
    return task.llm_profile_ids.map(String);
  }
  return task.llm_profile_id ? [String(task.llm_profile_id)] : [];
}

function TaskLLMControl({ task, profiles, onUpdated }: { task: Task; profiles: LLMProfile[]; onUpdated: () => void }) {
  const [open, setOpen] = React.useState(false);
  const [profileIDs, setProfileIDs] = React.useState<string[]>(() => taskProfileIDs(task));
  const [activeProfileID, setActiveProfileID] = React.useState(
    task.active_llm_profile_id ? String(task.active_llm_profile_id) : (taskProfileIDs(task)[0] ?? ""),
  );
  const [saving, setSaving] = React.useState(false);
  const popoverContentRef = React.useRef<HTMLDivElement>(null);

  const chain = taskProfileIDs(task);
  const exhausted = task.llm_failover_state === "chain_exhausted";
  // 任何状态都可以改链,终态也不例外:任务结束后主 Agent 对话仍走这条链,
  // 链上模型出问题时必须能换掉,否则已完成任务就没法继续交互。
  const terminal = ["done", "failed", "timeout"].includes(task.status);
  // A null active profile on an exhausted, non-empty chain is a persisted end
  // cursor. Keep the status display honest; choosing the first profile is only
  // the editor's reset draft and does not mean it is currently active.
  let activeID = chain[0] ?? "";
  if (exhausted) activeID = "";
  if (task.active_llm_profile_id) activeID = String(task.active_llm_profile_id);
  const activeProfile = profiles.find((profile) => profile.id === activeID);
  const currentLabel = exhausted
    ? "配置链已耗尽"
    : (activeProfile?.name ?? (activeID ? `配置 #${activeID}` : "跟随默认配置"));
  const activeIndex = chain.indexOf(activeID);
  const backupCount = activeIndex >= 0 ? Math.max(0, chain.length - activeIndex - 1) : 0;
  const currentTitle = [currentLabel, activeProfile?.model, backupCount > 0 ? `${backupCount} 个备用` : ""]
    .filter(Boolean)
    .join(" · ");
  let editorDescription = "调整顺序或当前配置后，将从下一次 LLM 调用开始生效。";
  if (terminal) editorDescription = "任务已结束，改动只影响后续的主 Agent 对话。";
  let saveLabel = "保存";
  if (exhausted) saveLabel = "保存并重置";
  if (saving) saveLabel = "保存中";

  const syncDraft = React.useCallback(() => {
    const next = taskProfileIDs(task);
    setProfileIDs(next);
    setActiveProfileID(task.active_llm_profile_id ? String(task.active_llm_profile_id) : (next[0] ?? ""));
  }, [task]);

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (next) syncDraft();
  };

  const handleProfileIDsChange = (next: string[]) => {
    setProfileIDs(next);
    setActiveProfileID((current) => (next.includes(current) ? current : (next[0] ?? "")));
  };

  const save = async () => {
    setSaving(true);
    try {
      const result = await api.updateTaskLLMProfiles(
        task.id,
        profileIDs.map(Number),
        activeProfileID ? Number(activeProfileID) : undefined,
      );
      if (result.switch_event) {
        toast.info(result.switch_event.summary, { id: `task-${task.id}-llm-${result.switch_event.seq}` });
      } else {
        toast.success(
          result.reopened_intents > 0
            ? `LLM 配置已更新，并恢复 ${result.reopened_intents} 条额度阻塞意图`
            : "LLM 配置已更新",
        );
      }
      setOpen(false);
      onUpdated();
    } catch (error) {
      toast.error("更新失败：" + (error as Error).message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <Button
          size="sm"
          variant={exhausted ? "destructive" : "outline"}
          aria-label="查看或切换任务 LLM 配置"
          title={currentTitle}
        >
          <BrainIcon data-icon="inline-start" />
          <span className="hidden max-w-36 truncate lg:inline">{currentLabel}</span>
          {backupCount > 0 && <span className="hidden text-muted-foreground xl:inline">+{backupCount}</span>}
        </Button>
      </PopoverTrigger>
      <PopoverContent ref={popoverContentRef} align="start" className="w-[min(28rem,calc(100vw-2rem))] gap-4 p-4">
        <PopoverHeader>
          <PopoverTitle>任务 LLM 配置链</PopoverTitle>
          <PopoverDescription>{editorDescription}</PopoverDescription>
        </PopoverHeader>

        {exhausted && (
          <Alert variant="destructive">
            <CircleAlertIcon />
            <AlertTitle>配置链额度已耗尽</AlertTitle>
            <AlertDescription>
              {task.llm_failover_reason ?? "所有已选配置均被判定为额度不足。保存配置链可重置故障状态。"}
            </AlertDescription>
          </Alert>
        )}

        <TaskLLMProfileChain
          profiles={profiles}
          value={profileIDs}
          onValueChange={handleProfileIDsChange}
          activeProfileId={activeProfileID}
          onActiveProfileChange={setActiveProfileID}
          inputId="task-llm-profiles"
          disabled={saving}
          portalContainer={popoverContentRef}
        />

        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => setOpen(false)}>
            关闭
          </Button>
          <Button type="button" size="sm" onClick={save} disabled={saving}>
            {saving && <Spinner data-icon="inline-start" />}
            {saveLabel}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

function TaskShareControl({ task }: { task: Task }) {
  const [open, setOpen] = React.useState(false);
  const [share, setShare] = React.useState<TaskShare | null>(null);
  const [busy, setBusy] = React.useState(false);
  const [promptOpen, setPromptOpen] = React.useState(false);

  React.useEffect(() => {
    if (!open) return;
    api
      .taskShare(task.id)
      .then(setShare)
      .catch((e) => toast.error(`读取分享状态失败：${(e as Error).message}`));
  }, [open, task.id]);

  async function mint() {
    setBusy(true);
    try {
      setShare(await api.taskShareCreate(task.id));
      toast.success("已生成 Agent 链接");
    } catch (e) {
      toast.error(`生成失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }
  async function revoke() {
    setBusy(true);
    try {
      setShare(await api.taskShareRevoke(task.id));
      toast.success("链接已撤销");
    } catch (e) {
      toast.error(`撤销失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }
  async function copy(text?: string) {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      toast.success("已复制");
    } catch {
      toast.error("复制失败，请手动选择");
    }
  }

  // 后端看到的是反向代理回源的 Host（常为 127.0.0.1），据此拼的绝对 URL 不可达。
  // 只有浏览器知道真实公网 origin，所以分享链接由 window.location.origin + 后端
  // 返回的根相对 path 拼出。
  const shareOrigin = typeof window !== "undefined" ? window.location.origin : "";
  const feedUrl = share?.path ? shareOrigin + share.path : (share?.url ?? "");
  const feedMdUrl = share?.path ? `${shareOrigin + share.path}&format=md` : (share?.feed_md ?? "");
  // 全量 ZIP 导出：把 feed 路径 /task-feed/{id} 改成 /task-feed/{id}/export，保留 token。
  const feedPathBase = share?.path ? share.path.split("?")[0] : "";
  const feedQuery = share?.path && share.path.includes("?") ? share.path.slice(share.path.indexOf("?")) : "";
  const exportUrl = share?.path ? `${shareOrigin}${feedPathBase}/export${feedQuery}` : (share?.export ?? "");
  const exportJsonUrl = exportUrl ? `${exportUrl}&format=json` : (share?.export_json ?? "");

  // 一键交给 Cursor 等外部 Agent 的提示词，内嵌真实 ZIP / feed 链接。
  const promptText = React.useMemo(() => {
    const zip = exportUrl || "<任务页「拉取 ZIP」链接>";
    const feed = feedUrl || "<任务页「拉取内容」链接>";
    return [
      "你是一名资深渗透测试 Agent，现在接手一个 VERTEX 任务并继续把它往前推。下面是该任务的只读全量导出链接（一个 zip，里面是该任务从头到尾每一步的执行记录和已发现的漏洞）。读取它只是为了掌握现状，你的职责不是写总结，而是基于已有成果继续实战、串联漏洞、拿下目标。",
      "",
      "导出链接（ZIP）：",
      zip,
      "",
      "请按步骤执行：",
      "1. 在终端下载并解压：",
      `   curl -s -o feed.zip '${zip}' && unzip -o feed.zip`,
      "   解压后得到 feed.md；要完整未截断内容就在链接后加 &format=json，得到 feed.json。",
      "2. 通读 feed，掌握现状：任务头（目标/描述/状态）、findings（已确认/候选漏洞）、逐条执行步骤。判断已确认了什么、卡在哪一步、哪些 finding 还没被利用或验证。涉及 feed 里的事实请引用具体 step seq 或 finding id，不要臆造 feed 里没有的记录。",
      "3. 立即动手利用：从最有希望的已确认高危 finding 入手，给出并执行可直接运行的利用步骤 / PoC（具体请求、参数、预期响应），验证真实可利用性。",
      "4. 持续串联成完整攻击链：每拿到一个新结果（凭据、路径、接口、权限、回显）都要判断它能否推进链条，并立刻据此展开下一步，不要停在单点漏洞。",
      "5. 最终目标（按优先级）：① 拿下目标系统的 Shell / 远程命令执行（最重要）；② 获取数据库访问权限；③ 取得管理员 / 最高权限。每一步都要围绕这个目标选择动作，并说明当前已推进到链条的哪一环、距最终目标还差哪些步骤。",
      "6. 结论先行，再给依据与可复现步骤；最后附修复建议与复测方法。",
      "",
      `若任务还在跑、要增量跟进：改用 feed 链接 ${feed}，读 next_after，然后 curl '<feed链接>&after=<next_after>' 只取新增步骤，直到 has_more=false。`,
    ].join("\n");
  }, [exportUrl, feedUrl]);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="icon-sm" variant="ghost" aria-label="生成 Agent 链接">
          <Link2Icon />
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>Agent 链接</DialogTitle>
          <DialogDescription>
            生成一个只读链接，交给外部 Agent。两种拿法：<strong>拉取内容</strong>——GET 该 URL 逐步读每一步，用{" "}
            <code>after=&lt;游标&gt;</code> 增量拉取后续；<strong>拉取 ZIP</strong>——GET export
            链接，服务端一次性打包整份记录为 zip（无需翻页，<code>format=json</code> 得完整未截断
            detail）。链接仅限本任务、可随时撤销。
          </DialogDescription>
        </DialogHeader>
        {share?.shared ? (
          <div className="flex flex-col gap-4">
            <div className="flex flex-col gap-2">
              <div className="text-xs font-medium text-muted-foreground">拉取内容（逐步读 / 游标增量）</div>
              <div className="flex items-center gap-2">
                <Input readOnly value={feedUrl} onFocus={(e) => e.currentTarget.select()} />
                <Button size="icon-sm" variant="outline" onClick={() => copy(feedUrl)} aria-label="复制内容链接">
                  <CopyIcon />
                </Button>
              </div>
              <Button size="sm" variant="ghost" className="self-start px-0 text-xs" onClick={() => copy(feedMdUrl)}>
                复制 Markdown 版链接
              </Button>
            </div>
            <div className="flex flex-col gap-2">
              <div className="text-xs font-medium text-muted-foreground">拉取 ZIP（一次性全量，无需翻页）</div>
              <div className="flex items-center gap-2">
                <Input readOnly value={exportUrl} onFocus={(e) => e.currentTarget.select()} />
                <Button size="icon-sm" variant="outline" onClick={() => copy(exportUrl)} aria-label="复制 ZIP 链接">
                  <CopyIcon />
                </Button>
              </div>
              <Button size="sm" variant="ghost" className="self-start px-0 text-xs" onClick={() => copy(exportJsonUrl)}>
                复制 JSON 完整版链接
              </Button>
            </div>
            <div className="flex flex-col gap-2 rounded-lg border border-border/60 bg-muted/20 p-2.5">
              <div className="flex items-center justify-between gap-2">
                <button
                  type="button"
                  onClick={() => setPromptOpen((v) => !v)}
                  className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground"
                  aria-expanded={promptOpen}
                >
                  <ChevronDownIcon
                    className={`size-3.5 transition-transform duration-300 ${promptOpen ? "rotate-180" : ""}`}
                  />
                  Agent 提示词模板（可交给 Cursor 等）
                </button>
                <Button size="sm" variant="outline" onClick={() => copy(promptText)}>
                  <CopyIcon /> 一键复制
                </Button>
              </div>
              <div
                className={`grid transition-all duration-300 ease-out ${
                  promptOpen ? "grid-rows-[1fr] opacity-100" : "grid-rows-[0fr] opacity-0"
                }`}
              >
                <div className="overflow-hidden">
                  <Textarea
                    readOnly
                    value={promptText}
                    onFocus={(e) => e.currentTarget.select()}
                    className="mt-1 max-h-72 min-h-48 resize-none font-mono text-xs leading-relaxed"
                  />
                </div>
              </div>
            </div>
            <div className="flex items-center justify-end gap-2">
              <Button size="sm" variant="outline" onClick={() => void mint()} disabled={busy}>
                <RefreshCwIcon /> 轮换
              </Button>
              <Button size="sm" variant="destructive" onClick={() => void revoke()} disabled={busy}>
                <Trash2Icon /> 撤销
              </Button>
            </div>
          </div>
        ) : (
          <DialogFooter>
            <Button onClick={() => void mint()} disabled={busy}>
              {busy ? <Spinner /> : <Link2Icon />} 生成链接
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}

function TaskDetailInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const id = searchParams.get("id") ?? "";
  const [task, setTask] = React.useState<Task | null>(null);
  const [paused, setPaused] = React.useState(false);
  const [loaded, setLoaded] = React.useState(false);
  const [tab, setTab] = React.useState("sessions");
  const [interceptPendingCount, setInterceptPendingCount] = React.useState(0);
  const [profiles, setProfiles] = React.useState<LLMProfile[]>([]);
  const [archiving, setArchiving] = React.useState(false);

  React.useEffect(() => {
    api
      .llmProfiles()
      .then(setProfiles)
      .catch(() => setProfiles([]));
  }, []);

  React.useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .interceptTask(id)
        .then((rows) => {
          if (alive) setInterceptPendingCount(rows.filter((r) => r.status === "pending").length);
        })
        .catch(() => {
          // Polling is best-effort; the next interval retries automatically.
        });
    void load();
    const t = setInterval(load, 5000);
    return () => {
      alive = false;
      clearInterval(t);
    };
  }, [id]);

  const taskLoadInFlight = React.useRef<string | null>(null);
  const load = React.useCallback(() => {
    if (taskLoadInFlight.current === id) return;
    taskLoadInFlight.current = id;
    Promise.all([api.task(id), api.stats(id).catch(() => null)])
      .then(([task, s]) => {
        if (taskLoadInFlight.current !== id) return;
        const base = { ...task };
        const at = s?.active_task;
        if (at) {
          base.in_flight = at.in_flight;
          base.goals_total = at.goals_total;
          base.goals_met = at.goals_met;
          base.engine_mode = s?.engine_mode ?? at.engine_mode;
          base.paused = at.paused;
        }
        setTask(base);
        setPaused(at?.paused ?? base.paused ?? false);
      })
      .catch(() => {
        // Keep the last rendered task state during a transient poll failure.
      })
      .finally(() => {
        if (taskLoadInFlight.current === id) {
          taskLoadInFlight.current = null;
          setLoaded(true);
        }
      });
  }, [id]);
  React.useEffect(() => {
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  }, [load]);

  async function togglePause() {
    if (task && ["done", "failed", "timeout"].includes(task.status)) return;
    const next = !paused;
    try {
      await api.controlTask(id, next ? "pause" : "resume");
      setPaused(next);
      toast.success(next ? "已暂停探索" : "已恢复探索");
    } catch (e) {
      toast.error("操作失败：" + (e as Error).message);
    }
  }

  async function archiveTask() {
    if (!task || archiving) return;
    setArchiving(true);
    try {
      await api.archiveTask(task.id);
      toast.success("任务已加入归档队列");
      router.push("/function/tasks");
    } catch (error) {
      toast.error(`归档失败：${(error as Error).message}`);
      setArchiving(false);
    }
  }

  if (!task) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3 p-10 text-center">
        <p className="text-muted-foreground">{loaded ? `任务 ${id} 已被删除、归档或不存在` : "加载中…"}</p>
        {loaded && (
          <Button asChild variant="outline">
            <Link href="/function/tasks">
              <ArrowLeftIcon /> 返回任务列表
            </Link>
          </Button>
        )}
      </div>
    );
  }

  const completed = task.status === "done";
  const terminal = ["done", "failed", "timeout"].includes(task.status);
  const archiveLifecycleEligible = terminal || paused || task.status === "paused";
  const canArchive = archiveLifecycleEligible && !task.archive_blocked_by_task_id;
  let archiveDisabledReason = task.queued ? "排队中的任务必须先暂停" : "运行中的任务必须先暂停";
  if (archiveLifecycleEligible && task.archive_blocked_by_task_id) {
    archiveDisabledReason = `任务被未归档任务 #${task.archive_blocked_by_task_id} 直接继承，请先归档依赖任务`;
  }
  const engineMode = paused ? "paused" : (task.engine_mode ?? "idle");
  let controlVariant: "default" | "secondary" | "outline" = "outline";
  let controlIcon = <PauseIcon data-icon="inline-start" />;
  let controlLabel = "暂停";
  if (terminal) {
    controlVariant = "secondary";
    controlIcon = <CheckIcon data-icon="inline-start" />;
    controlLabel = completed ? "已完成" : "已结束";
  } else if (paused) {
    controlVariant = "default";
    controlIcon = <PlayIcon data-icon="inline-start" />;
    controlLabel = "恢复";
  }
  const archiveTrigger = (
    <Button
      size="icon-sm"
      variant="ghost"
      disabled={!canArchive || archiving}
      aria-label={canArchive ? "归档任务" : archiveDisabledReason}
    >
      {archiving ? <Spinner /> : <ArchiveIcon />}
    </Button>
  );

  return (
    <Tabs value={tab} onValueChange={setTab} className="vx-main flex flex-1 flex-col gap-0">
      {/* Top fixed area */}
      <header className="sticky top-0 z-10 flex flex-col gap-2 border-b bg-background/95 px-4 py-2.5 backdrop-blur lg:px-6">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
          <SidebarTrigger className="-ml-1" />
          <Button asChild variant="ghost" size="icon" className="size-7">
            <Link href="/function/tasks">
              <ArrowLeftIcon />
            </Link>
          </Button>
          <h1 className="min-w-[8rem] flex-1 truncate whitespace-nowrap text-sm font-semibold" style={{ whiteSpace: "nowrap" }} title={task.name || task.description}>
            {task.name || task.description}
          </h1>
          <div className="ml-auto flex items-center gap-1.5">
          <code className="hidden rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground sm:inline">
            {task.id}
          </code>
          <Separator orientation="vertical" className="mx-1 hidden h-4 sm:block" />
          <TaskLLMControl task={task} profiles={profiles} onUpdated={load} />
          <StatusBadge domain={terminal ? "task" : "engine"} value={terminal ? task.status : engineMode} dot />
          {canArchive ? (
            <AlertDialog>
              <AlertDialogTrigger asChild>{archiveTrigger}</AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>归档任务 #{task.id}？</AlertDialogTitle>
                  <AlertDialogDescription>
                    任务图谱、关联记录、独占资产与流量、工作文件和 LLM
                    历史将压缩到冷存储。归档完成后可在任务列表的“已归档”页还原。
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>取消</AlertDialogCancel>
                  <AlertDialogAction onClick={() => void archiveTask()}>确认归档</AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          ) : (
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex">{archiveTrigger}</span>
              </TooltipTrigger>
              <TooltipContent>{archiveDisabledReason}</TooltipContent>
            </Tooltip>
          )}
          <TaskShareControl task={task} />
          <Button size="sm" variant={controlVariant} onClick={togglePause} disabled={terminal}>
            {controlIcon}
            {controlLabel}
          </Button>
          </div>
        </div>
        <p className="truncate text-xs text-muted-foreground" style={{ whiteSpace: "nowrap" }}>{task.goal}</p>
        {/* Tabs */}
        <div className="no-scrollbar min-w-0 overflow-x-auto">
          <TabsList variant="default" className="min-w-max">
            {TABS.map((t) => (
              <TabsTrigger key={t.value} value={t.value}>
                {t.label}
                {t.value === "intercept" && interceptPendingCount > 0 && (
                  <span className="ml-1.5 inline-flex h-4 min-w-[16px] items-center justify-center rounded-full bg-amber-500 px-1 text-[10px] font-semibold leading-none text-white">
                    {interceptPendingCount > 99 ? "99+" : interceptPendingCount}
                  </span>
                )}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
      </header>

      {/* Tab content */}
      <div className="flex-1 p-4 lg:p-6">
        <TabsContent value="sessions" className="mt-0">
          <SessionsTab taskId={id} />
        </TabsContent>
        <TabsContent value="trajectory" className="mt-0">
          {tab === "trajectory" && <TrajectoryTab taskId={id} />}
        </TabsContent>
        <TabsContent value="overview" className="mt-0">
          <OverviewTab taskId={id} />
        </TabsContent>
        <TabsContent value="graph" className="mt-0">
          <GraphTab taskId={id} />
        </TabsContent>
        <TabsContent value="attack" className="mt-0">
          <AttackPathsTab taskId={id} />
        </TabsContent>
        <TabsContent value="exploit" className="mt-0">
          <ExploitChainsTab taskId={id} onJumpToProgress={() => setTab("sessions")} />
        </TabsContent>
        <TabsContent value="intel" className="mt-0">
          <AttackIntelTab taskId={id} />
        </TabsContent>
        <TabsContent value="broadcast" className="mt-0">
          <BroadcastTab taskId={id} />
        </TabsContent>
        <TabsContent value="findings" className="mt-0">
          <FindingsTab taskId={id} />
        </TabsContent>
        <TabsContent value="retests" className="mt-0">
          <RetestsTab key={id} taskId={id} />
        </TabsContent>
        <TabsContent value="assets" className="mt-0">
          <AssetsTab taskId={id} />
        </TabsContent>
        <TabsContent value="files" className="mt-0">
          {task && <FilesTab task={task} active={tab === "files"} />}
        </TabsContent>
        <TabsContent value="artifacts" className="mt-0">
          <ArtifactsTab taskId={id} active={tab === "artifacts"} />
        </TabsContent>
        <TabsContent value="coverage" className="mt-0">
          <CoverageGraphTab taskId={id} coverageEnabled={task?.coverage_enabled !== false} />
        </TabsContent>
        <TabsContent value="intercept" className="mt-0">
          <InterceptTab taskId={id} />
        </TabsContent>
        <TabsContent value="ops" className="mt-0">
          <OpsTab taskId={id} />
        </TabsContent>
        <TabsContent value="report" className="mt-0">
          <ReportTab taskId={id} />
        </TabsContent>
      </div>
    </Tabs>
  );
}

// useSearchParams must sit under a Suspense boundary for static export.
export default function TaskDetailPage() {
  return (
    <React.Suspense fallback={null}>
      <TaskDetailInner />
    </React.Suspense>
  );
}
