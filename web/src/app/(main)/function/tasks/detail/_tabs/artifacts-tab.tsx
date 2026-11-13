"use client";

import * as React from "react";

import {
  DownloadIcon,
  EyeIcon,
  FileImageIcon,
  FileTextIcon,
  RefreshCwIcon,
  Trash2Icon,
  WandSparklesIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type { TaskArtifact } from "@/lib/types";

const sizeLabel = (n: number) => {
  if (n < 1024) return `${n} B`;
  if (n < 1024 ** 2) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 ** 2).toFixed(1)} MB`;
};

export function ArtifactsTab({ taskId, active }: { taskId: string; active: boolean }) {
  const [items, setItems] = React.useState<TaskArtifact[]>([]);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");
  const [preview, setPreview] = React.useState<{
    name: string;
    kind: string;
    url?: string;
    text?: string;
    error?: string;
  } | null>(null);
  const objectURL = React.useRef("");
  const load = React.useCallback(async () => {
    setBusy(true);
    setError("");
    try {
      setItems(await api.taskArtifacts(taskId));
    } catch (e) {
      setError((e as Error).message || "读取证据附件失败");
    } finally {
      setBusy(false);
    }
  }, [taskId]);
  React.useEffect(() => {
    if (active) void load();
  }, [active, load]);
  React.useEffect(
    () => () => {
      if (objectURL.current) URL.revokeObjectURL(objectURL.current);
    },
    [],
  );

  const openPreview = async (item: TaskArtifact) => {
    if (objectURL.current) URL.revokeObjectURL(objectURL.current);
    objectURL.current = "";
    setPreview({ name: item.name, kind: item.kind });
    try {
      const blob = await api.previewTaskArtifact(item.id);
      if (item.kind === "image") {
        objectURL.current = URL.createObjectURL(blob);
        setPreview({ name: item.name, kind: item.kind, url: objectURL.current });
      } else {
        setPreview({ name: item.name, kind: item.kind, text: await blob.text() });
      }
    } catch (e) {
      setPreview({ name: item.name, kind: item.kind, error: (e as Error).message || "预览失败" });
    }
  };

  const remove = async (item: TaskArtifact) => {
    if (!window.confirm(`删除附件“${item.name}”？`)) return;
    try {
      await api.deleteTaskArtifact(item.id);
      setItems((current) => current.filter((entry) => entry.id !== item.id));
      toast.success("附件已删除");
    } catch (e) {
      toast.error((e as Error).message || "删除失败");
    }
  };

  const autoBind = async () => {
    if (!window.confirm("只会为主机名匹配到唯一漏洞的数据/日志附件建立关联；多重匹配会跳过。继续？")) return;
    try {
      const result = await api.autoBindTaskArtifacts(taskId);
      toast.success(`已关联 ${result.bound} 个附件，跳过 ${result.skipped} 个`);
      await load();
    } catch (e) {
      toast.error((e as Error).message || "自动关联失败");
    }
  };

  return (
    <section className="overflow-hidden rounded-2xl border bg-card shadow-sm">
      <div className="flex flex-wrap items-center gap-3 border-b px-5 py-4">
        <div className="mr-auto">
          <h2 className="font-semibold tracking-tight">证据附件</h2>
          <p className="mt-1 text-muted-foreground text-sm">
            Agent 登记的截图、日志和数据文件；报告会附带附件清单与完整性哈希。
          </p>
        </div>
        <Button variant="outline" size="sm" disabled={busy} onClick={() => void load()}>
          <RefreshCwIcon className={busy ? "animate-spin" : ""} />
          刷新
        </Button>
        <Button variant="outline" size="sm" disabled={busy || items.length === 0} onClick={() => void autoBind()}>
          <WandSparklesIcon />
          唯一主机名关联
        </Button>
      </div>
      {error ? <div className="p-8 text-center text-destructive text-sm">{error}</div> : null}
      {!error && items.length === 0 ? (
        <div className="p-12 text-center text-muted-foreground text-sm">
          {busy ? "正在读取…" : "任务还没有登记证据附件"}
        </div>
      ) : null}
      {!error && items.length > 0 ? (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>附件</TableHead>
              <TableHead className="w-24">类型</TableHead>
              <TableHead className="w-24">大小</TableHead>
              <TableHead>说明 / SHA-256</TableHead>
              <TableHead className="w-32">登记时间</TableHead>
              <TableHead className="w-24 text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((item) => (
              <TableRow key={item.id}>
                <TableCell>
                  <div className="flex min-w-0 items-center gap-2">
                    {item.kind === "image" ? (
                      <FileImageIcon className="size-4 shrink-0 text-primary" />
                    ) : (
                      <FileTextIcon className="size-4 shrink-0 text-muted-foreground" />
                    )}
                    <span className="truncate font-medium" title={item.name}>
                      {item.name}
                    </span>
                    {item.finding_id ? (
                      <span className="shrink-0 text-muted-foreground text-xs">发现 #{item.finding_id}</span>
                    ) : null}
                  </div>
                </TableCell>
                <TableCell className="text-muted-foreground">{item.kind}</TableCell>
                <TableCell className="text-muted-foreground">{sizeLabel(item.size_bytes)}</TableCell>
                <TableCell>
                  <div className="max-w-[32rem] truncate" title={item.note}>
                    {item.note || "—"}
                  </div>
                  {item.source_url ? (
                    <div className="max-w-[32rem] truncate text-xs text-muted-foreground" title={item.source_url}>
                      {item.source_url}
                    </div>
                  ) : null}
                  <code className="text-[10px] text-muted-foreground" title={item.sha256}>
                    {item.sha256}
                  </code>
                </TableCell>
                <TableCell className="text-muted-foreground text-xs">
                  {new Date(item.created_at).toLocaleString()}
                </TableCell>
                <TableCell className="text-right">
                  <Button variant="ghost" size="icon-sm" title="预览附件" onClick={() => void openPreview(item)}>
                    <EyeIcon />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    title="下载附件"
                    onClick={() =>
                      void api
                        .downloadTaskArtifact(item.id, item.name)
                        .catch((e) => toast.error((e as Error).message || "下载失败"))
                    }
                  >
                    <DownloadIcon />
                  </Button>
                  <Button variant="ghost" size="icon-sm" title="删除附件" onClick={() => void remove(item)}>
                    <Trash2Icon />
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      ) : null}
      <Dialog
        open={!!preview}
        onOpenChange={(open) => {
          if (!open) {
            setPreview(null);
            if (objectURL.current) URL.revokeObjectURL(objectURL.current);
            objectURL.current = "";
          }
        }}
      >
        <DialogContent className="max-h-[85vh] max-w-4xl overflow-hidden">
          <DialogHeader>
            <DialogTitle className="truncate">{preview?.name}</DialogTitle>
          </DialogHeader>
          <div className="max-h-[70vh] overflow-auto rounded-lg bg-muted/40 p-4">
            {preview?.error ? <p className="text-destructive">{preview.error}</p> : null}
            {preview?.url ? (
              // biome-ignore lint/performance/noImgElement: verified local Blob URLs cannot use Next image optimization.
              <img src={preview.url} alt={preview.name} className="mx-auto max-h-[65vh] max-w-full object-contain" />
            ) : null}
            {preview?.text !== undefined ? (
              <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed">{preview.text}</pre>
            ) : null}
            {!preview?.error && !preview?.url && preview?.text === undefined ? (
              <p className="text-muted-foreground text-sm">正在读取…</p>
            ) : null}
          </div>
        </DialogContent>
      </Dialog>
    </section>
  );
}
