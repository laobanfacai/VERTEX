"use client";

import * as React from "react";
import { ImagePlusIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";
import type { FindingEvidence } from "@/lib/types";

export function FindingEvidencePanel({ findingId, readOnly = false }: { findingId: string; readOnly?: boolean }) {
  const [items, setItems] = React.useState<FindingEvidence[]>([]);
  const [caption, setCaption] = React.useState("");
  const [step, setStep] = React.useState("0");
  const [busy, setBusy] = React.useState(false);
  const [version, setVersion] = React.useState(0);
  React.useEffect(() => { api.findingEvidence(findingId).then(setItems).catch(() => setItems([])); }, [findingId, version]);

  async function upload(file?: File) {
    if (!file) return;
    setBusy(true);
    try { await api.uploadFindingEvidence(findingId, file, caption, Number(step) || 0); setCaption(""); setVersion((v) => v + 1); toast.success("截图证据已保存"); }
    catch (e) { toast.error((e as Error).message); }
    finally { setBusy(false); }
  }

  return <Card>
    <CardHeader className="pb-3"><CardTitle className="text-sm">复现截图</CardTitle><CardDescription>截图可关联到复现步骤，生成交付报告时会随步骤一起展示。</CardDescription></CardHeader>
    <CardContent className="space-y-4">
      {!readOnly && <div className="flex flex-wrap items-center gap-2">
        <Input className="w-24" type="number" min="0" value={step} onChange={(e) => setStep(e.target.value)} aria-label="复现步骤编号，0 表示概览" placeholder="步骤 #" />
        <Input className="min-w-48 flex-1" value={caption} onChange={(e) => setCaption(e.target.value)} placeholder="截图说明（可选）" />
        <Button size="sm" variant="outline" disabled={busy} asChild><label className="cursor-pointer"><ImagePlusIcon />添加截图<input className="sr-only" type="file" accept="image/png,image/jpeg,image/gif" onChange={(e) => { void upload(e.target.files?.[0]); e.currentTarget.value = ""; }} /></label></Button>
      </div>}
      {items.length ? <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">{items.map((item) => <figure key={item.id} className="group relative overflow-hidden rounded-lg border bg-muted/30">
        <img src={api.findingEvidenceImageUrl(item.url)} alt={item.caption || `复现步骤 ${item.step_index}`} className="aspect-video w-full object-cover" />
        <figcaption className="flex items-start justify-between gap-2 p-2 text-xs"><span><b>{item.step_index ? `步骤 ${item.step_index}` : "概览"}</b>{item.caption && <span className="mt-1 block text-muted-foreground">{item.caption}</span>}</span>
          {!readOnly && <Button size="icon-xs" variant="ghost" aria-label="删除截图" onClick={() => api.deleteFindingEvidence(findingId, item.id).then(() => setVersion((v) => v + 1)).catch((e) => toast.error((e as Error).message))}><Trash2Icon /></Button>}</figcaption>
      </figure>)}</div> : <p className="text-sm text-muted-foreground">尚未添加复现截图</p>}
    </CardContent>
  </Card>;
}
