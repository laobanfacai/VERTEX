"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import { FileCode2, GitBranch, Loader2, Plus, Trash2, Upload } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";
import type { CodeSource, Task } from "@/lib/types";
import { cn } from "@/lib/utils";

function Panel({ children, className }: { children: React.ReactNode; className?: string }) {
  return <div className={cn("vx-glass rounded-xl border border-border/60 p-4", className)}>{children}</div>;
}

function humanBytes(n: number): string {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(1)} KB`;
  return `${n} B`;
}

export default function CodeAuditPage() {
  const router = useRouter();
  const [mode, setMode] = React.useState<"new" | "attach">("new");
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [taskId, setTaskId] = React.useState("");
  const [sources, setSources] = React.useState<CodeSource[]>([]);
  const [ghUrl, setGhUrl] = React.useState("");
  const [ghRef, setGhRef] = React.useState("");
  const [ghToken, setGhToken] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const fileRef = React.useRef<HTMLInputElement>(null);

  React.useEffect(() => {
    api
      .tasks()
      .then((r) => {
        setTasks(r.tasks);
        if (!taskId && r.tasks.length > 0) setTaskId(r.active || r.tasks[0].id);
      })
      .catch((e) => toast.error((e as Error).message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const loadSources = React.useCallback(async (id: string) => {
    if (!id) return;
    try {
      const r = await api.codeSources(id);
      setSources(r.items);
    } catch (e) {
      toast.error((e as Error).message);
    }
  }, []);

  React.useEffect(() => {
    void loadSources(taskId);
  }, [taskId, loadSources]);

  const onPickFile = async (file: File | undefined) => {
    if (!file) return;
    if (mode === "attach" && !taskId) return;
    setBusy(true);
    try {
      if (mode === "new") {
        const r = await api.codeAuditNewZip(file);
        toast.success(
          `已建审计任务（技术栈 ${r.stack}，${r.file_count} 文件，${humanBytes(r.byte_size)}），Agent 开审`,
        );
        router.push(`/tasks/${r.task_id}`);
      } else {
        const r = await api.codeSourceZip(taskId, file);
        toast.success(`已附加 ${file.name}（${r.file_count} 文件，${humanBytes(r.byte_size)}）`);
        await loadSources(taskId);
      }
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  };

  const onClone = async () => {
    if (!ghUrl.trim()) return;
    if (mode === "attach" && !taskId) return;
    setBusy(true);
    try {
      if (mode === "new") {
        const r = await api.codeAuditNewGithub({
          url: ghUrl.trim(),
          ref: ghRef.trim() || undefined,
          token: ghToken.trim() || undefined,
        });
        toast.success(
          `已建审计任务（技术栈 ${r.stack}，${r.file_count} 文件，${humanBytes(r.byte_size)}），Agent 开审`,
        );
        setGhUrl("");
        setGhRef("");
        setGhToken("");
        router.push(`/tasks/${r.task_id}`);
      } else {
        const r = await api.codeSourceGithub(taskId, {
          url: ghUrl.trim(),
          ref: ghRef.trim() || undefined,
          token: ghToken.trim() || undefined,
        });
        toast.success(`已 clone（${r.file_count} 文件，${humanBytes(r.byte_size)}）`);
        setGhUrl("");
        setGhRef("");
        setGhToken("");
        await loadSources(taskId);
      }
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const onDelete = async (sid: number) => {
    try {
      await api.codeSourceDelete(sid);
      setSources((prev) => prev.filter((x) => x.id !== sid));
    } catch (e) {
      toast.error((e as Error).message);
    }
  };

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-5 p-4 sm:p-6">
      <div className="flex items-start gap-3">
        <div className="vx-glass flex size-11 items-center justify-center rounded-xl border border-border/60">
          <FileCode2 className="size-5 text-primary" />
        </div>
        <div>
          <h1 className="text-xl font-semibold">源码审计</h1>
          <p className="text-muted-foreground mt-0.5 text-sm">
            上传 ZIP 源码包或 clone GitHub 仓库，交给 Agent
            做白盒审计——它会用代码导航工具自己定位危险汇聚点、回溯数据流、形成漏洞假设并产出验证。源码只读、绝不执行。
          </p>
        </div>
      </div>

      <Panel className="flex flex-col gap-3">
        <div className="vx-glass inline-flex w-fit gap-1 rounded-lg border border-border/60 p-1">
          <button
            type="button"
            onClick={() => setMode("new")}
            className={cn(
              "flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm transition-colors",
              mode === "new" ? "bg-primary/15 text-primary font-medium" : "text-muted-foreground hover:text-foreground",
            )}
          >
            <Plus className="size-3.5" /> 直接新建审计任务
          </button>
          <button
            type="button"
            onClick={() => setMode("attach")}
            className={cn(
              "flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm transition-colors",
              mode === "attach"
                ? "bg-primary/15 text-primary font-medium"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            <FileCode2 className="size-3.5" /> 附加到已有任务
          </button>
        </div>
        {mode === "new" ? (
          <p className="text-muted-foreground text-xs">
            只需传 ZIP 或填
            GitHub，系统会先摸清技术栈、自动建一个白盒审计任务（任务名/目标按识别出的语言栈生成），再挂源码并唤醒 Agent
            开审，完成后自动跳转到任务页。
          </p>
        ) : (
          <>
            <label className="text-muted-foreground text-xs font-medium">关联任务</label>
            <select
              value={taskId}
              onChange={(e) => setTaskId(e.target.value)}
              className="border-border/60 bg-background/40 w-full rounded-md border px-3 py-2 text-sm"
            >
              {tasks.length === 0 && <option value="">（暂无任务，请先在「任务」页创建）</option>}
              {tasks.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name || t.goal || t.id}
                </option>
              ))}
            </select>
            <p className="text-muted-foreground text-xs">
              附加后会给该任务挂一条审计提示并唤醒规划者；Agent 随即用 list_source_tree / grep_source / read_source
              开审，命中写入该任务的「发现」。
            </p>
          </>
        )}
      </Panel>

      <div className="grid gap-4 md:grid-cols-2">
        <Panel className="flex flex-col gap-3">
          <div className="flex items-center gap-2 text-sm font-medium">
            <Upload className="size-4 text-primary" /> 上传 ZIP 源码包
          </div>
          <input
            ref={fileRef}
            type="file"
            accept=".zip"
            className="hidden"
            onChange={(e) => void onPickFile(e.target.files?.[0])}
          />
          <Button
            variant="outline"
            disabled={busy || (mode === "attach" && !taskId)}
            onClick={() => fileRef.current?.click()}
          >
            {busy ? <Loader2 className="size-4 animate-spin" /> : <Upload className="size-4" />}
            选择 .zip 文件
          </Button>
          <p className="text-muted-foreground text-xs">单包上限 256MB；解包做 zip-slip 防护，跳过超大单文件。</p>
        </Panel>

        <Panel className="flex flex-col gap-3">
          <div className="flex items-center gap-2 text-sm font-medium">
            <GitBranch className="size-4 text-primary" /> clone GitHub 仓库
          </div>
          <Input
            value={ghUrl}
            onChange={(e) => setGhUrl(e.target.value)}
            placeholder="https://github.com/owner/repo"
            className="text-sm"
          />
          <div className="flex gap-2">
            <Input
              value={ghRef}
              onChange={(e) => setGhRef(e.target.value)}
              placeholder="分支/标签（可选）"
              className="text-sm"
            />
            <Input
              value={ghToken}
              onChange={(e) => setGhToken(e.target.value)}
              placeholder="私有仓库 token（可选）"
              type="password"
              className="text-sm"
            />
          </div>
          <Button
            variant="outline"
            disabled={busy || !ghUrl.trim() || (mode === "attach" && !taskId)}
            onClick={() => void onClone()}
          >
            {busy ? <Loader2 className="size-4 animate-spin" /> : <GitBranch className="size-4" />}
            {mode === "new" ? "浅克隆并开审" : "浅克隆并附加"}
          </Button>
          <p className="text-muted-foreground text-xs">
            仅 --depth=1 浅克隆；token 不落盘、不回显，clone 后删除 .git。
          </p>
        </Panel>
      </div>

      {mode === "attach" && (
        <Panel>
          <div className="mb-3 text-sm font-medium">已附加源码</div>
          {sources.length === 0 ? (
            <p className="text-muted-foreground text-sm">暂无。上传 ZIP 或 clone 仓库后出现在这里。</p>
          ) : (
            <div className="flex flex-col gap-2">
              {sources.map((c) => (
                <div
                  key={c.id}
                  className="border-border/60 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border px-3 py-2 text-sm"
                >
                  <span
                    className={cn(
                      "rounded px-1.5 py-0.5 text-xs",
                      c.kind === "github" ? "bg-primary/10 text-primary" : "bg-muted text-muted-foreground",
                    )}
                  >
                    {c.kind === "github" ? "GitHub" : "ZIP"}
                  </span>
                  <span className="min-w-0 flex-1 truncate font-medium">{c.name}</span>
                  <span className="text-muted-foreground text-xs">
                    {c.file_count} 文件 · {humanBytes(c.byte_size)}
                  </span>
                  {c.note && <span className="text-amber-500 basis-full text-xs">{c.note}</span>}
                  <Button size="sm" variant="ghost" className="h-7 shrink-0 px-1.5" onClick={() => void onDelete(c.id)}>
                    <Trash2 className="size-3.5 text-red-500" />
                  </Button>
                </div>
              ))}
            </div>
          )}
        </Panel>
      )}
    </div>
  );
}
