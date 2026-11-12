"use client";

import * as React from "react";
import { ArchiveIcon, ArrowLeftIcon, ChevronRightIcon, DownloadIcon, FileIcon, FolderIcon, RefreshCwIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type { Task, TaskFileEntry, TaskFileListing } from "@/lib/types";

const formatSize = (n: number) => n < 1024 ? `${n} B` : n < 1024 ** 2 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1024 ** 2).toFixed(1)} MB`;
const imageFile = (path: string) => /\.(png|jpe?g|webp|gif)$/i.test(path);

export function FilesTab({ task, active }: { task: Task; active: boolean }) {
  const [path, setPath] = React.useState("");
  const [listing, setListing] = React.useState<TaskFileListing | null>(null);
  const [recent, setRecent] = React.useState<TaskFileListing | null>(null);
  const [recentMode, setRecentMode] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");
  const [preview, setPreview] = React.useState<{ path: string; content?: string; url?: string; error?: string } | null>(null);
  const objectURL = React.useRef("");

  const load = React.useCallback(async () => {
    setBusy(true);
    setError("");
    try {
      const [current, all] = await Promise.all([api.taskFiles(task.id, path), api.taskFilesAll(task.id)]);
      setListing(current);
      setRecent(all);
    } catch (e) {
      setError((e as Error).message || "读取任务文件失败");
    } finally {
      setBusy(false);
    }
  }, [task.id, path]);

  React.useEffect(() => {
    if (active) void load();
  }, [active, load]);

  React.useEffect(() => () => {
    if (objectURL.current) URL.revokeObjectURL(objectURL.current);
  }, []);

  const openFile = async (filePath: string) => {
    if (objectURL.current) URL.revokeObjectURL(objectURL.current);
    objectURL.current = "";
    setPreview({ path: filePath });
    if (imageFile(filePath)) {
      try {
        const url = await api.taskFilePreview(task.id, filePath);
        objectURL.current = url;
        setPreview({ path: filePath, url });
      } catch (e) {
        setPreview({ path: filePath, error: (e as Error).message });
      }
    } else {
      try {
        const file = await api.taskFileRead(task.id, filePath);
        setPreview({ path: filePath, content: file.content ?? (file.too_large ? "文件过大，请下载查看。" : "二进制文件，请下载查看。") });
      } catch (e) {
        setPreview({ path: filePath, error: (e as Error).message });
      }
    }
  };

  const rows: TaskFileEntry[] = recentMode ? recent?.entries ?? [] : listing?.entries ?? [];
  const crumbs = path ? path.split("/") : [];
  const displayedPath = (entry: TaskFileEntry) => recentMode ? entry.path : [path, entry.name].filter(Boolean).join("/");
  const download = async (filePath: string, archive = false) => {
    try {
      await api.taskFileDownload(task.id, filePath, archive);
    } catch (e) {
      toast.error((e as Error).message || "下载失败");
    }
  };

  return (
    <section className="overflow-hidden rounded-2xl border bg-card shadow-sm">
      <div className="flex flex-wrap items-center gap-3 border-b px-5 py-4">
        <div className="mr-auto">
          <h2 className="font-semibold tracking-tight">任务产物</h2>
          <p className="mt-1 text-sm text-muted-foreground">只读浏览本次任务生成的文件与报告</p>
        </div>
        <Button variant={recentMode ? "ghost" : "secondary"} size="sm" onClick={() => setRecentMode(false)}>目录</Button>
        <Button variant={recentMode ? "secondary" : "ghost"} size="sm" onClick={() => setRecentMode(true)}>最近文件</Button>
        <Button variant="outline" size="sm" disabled={busy} onClick={() => void load()}><RefreshCwIcon className={busy ? "animate-spin" : ""} />刷新</Button>
        <Button variant="outline" size="sm" disabled={!listing || listing.missing} onClick={() => void download("", true)}><ArchiveIcon />打包下载</Button>
      </div>
      <div className="flex flex-wrap items-center gap-2 border-b px-5 py-3 text-sm">
        <Button variant="ghost" size="sm" disabled={!path || busy} onClick={() => setPath(crumbs.slice(0, -1).join("/"))}><ArrowLeftIcon />上一级</Button>
        <button className="text-muted-foreground hover:text-foreground" onClick={() => { setPath(""); setRecentMode(false); }}>任务目录</button>
        {crumbs.map((crumb, index) => (
          <React.Fragment key={index}><ChevronRightIcon className="size-3 text-muted-foreground" /><button className="hover:text-foreground" onClick={() => { setPath(crumbs.slice(0, index + 1).join("/")); setRecentMode(false); }}>{crumb}</button></React.Fragment>
        ))}
        {recent && <span className="ml-auto text-xs text-muted-foreground">{recent.total} 个文件 · {formatSize(recent.size)}</span>}
      </div>
      {error ? <div className="p-8 text-center text-sm text-destructive">{error}</div> : listing?.missing ? (
        <div className="p-12 text-center"><div className="text-muted-foreground">任务尚未生成文件</div></div>
      ) : rows.length === 0 ? (
        <div className="p-12 text-center text-sm text-muted-foreground">{busy ? "正在读取…" : "此目录暂无文件"}</div>
      ) : (
        <Table>
          <TableHeader><TableRow><TableHead>名称</TableHead><TableHead className="w-32">大小</TableHead><TableHead className="w-48">修改时间</TableHead><TableHead className="w-24 text-right">操作</TableHead></TableRow></TableHeader>
          <TableBody>{rows.map((entry) => {
            const target = displayedPath(entry);
            return <TableRow key={entry.path} className="group">
              <TableCell><button className="flex max-w-full items-center gap-2 text-left hover:text-primary" onClick={() => entry.dir ? (setRecentMode(false), setPath(target)) : void openFile(target)}>{entry.dir ? <FolderIcon className="size-4 shrink-0 text-amber-500" /> : <FileIcon className="size-4 shrink-0 text-muted-foreground" />}<span className="truncate">{entry.intent_title ? `意图 #${entry.intent_id} · ${entry.intent_title}` : entry.name}</span>{entry.symlink && <span className="text-xs text-muted-foreground">符号链接</span>}</button></TableCell>
              <TableCell className="text-muted-foreground">{entry.dir ? "—" : formatSize(entry.size)}</TableCell>
              <TableCell className="text-muted-foreground">{new Date(entry.mtime).toLocaleString()}</TableCell>
              <TableCell className="text-right">{entry.dir ? <Button variant="ghost" size="icon-sm" title="打包目录" onClick={() => void download(target, true)}><ArchiveIcon /></Button> : <Button variant="ghost" size="icon-sm" title="下载文件" onClick={() => void download(target)}><DownloadIcon /></Button>}</TableCell>
            </TableRow>;
          })}</TableBody>
        </Table>
      )}
      {recent?.truncated && recentMode && <p className="border-t px-5 py-3 text-xs text-muted-foreground">仅显示最近的 2000 个文件；统计包含全部文件。</p>}
      <Dialog open={!!preview} onOpenChange={(open) => { if (!open) { setPreview(null); if (objectURL.current) URL.revokeObjectURL(objectURL.current); objectURL.current = ""; } }}>
        <DialogContent className="max-h-[85vh] max-w-4xl overflow-hidden">
          <DialogHeader><DialogTitle className="truncate">{preview?.path}</DialogTitle></DialogHeader>
          <div className="max-h-[70vh] overflow-auto rounded-lg bg-muted/40 p-4">
            {preview?.error ? <p className="text-destructive">{preview.error}</p> : preview?.url ? <img src={preview.url} alt={preview.path} className="mx-auto max-h-[65vh] max-w-full object-contain" /> : preview?.content !== undefined ? <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed">{preview.content}</pre> : <p className="text-sm text-muted-foreground">正在读取…</p>}
          </div>
        </DialogContent>
      </Dialog>
    </section>
  );
}
