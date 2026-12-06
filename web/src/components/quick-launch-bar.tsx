"use client";

import * as React from "react";

import {
  CrosshairIcon,
  GlobeIcon,
  LayersIcon,
  type LucideIcon,
  NetworkIcon,
  PencilIcon,
  PlayIcon,
  PlusIcon,
  RadarIcon,
  SlidersHorizontalIcon,
  TargetIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import type { TaskTemplate } from "@/lib/types";
import { cn } from "@/lib/utils";

// 一键模式预设条（图3）。输入目标地址 → 选一个阶段预设 → 开始，直接按预设的
// 描述/目标模板建一个任务。预设按「授权渗透的阶段/范围」中性命名，不含犯罪化目标。
// 自定义预设存 localStorage，可增/改/删；内置预设恒在但也可隐藏。
//
// 关键：预设只填「描述 + 目标」模板，不动安全闸门——所有任务仍走 VERTEX 既有的
// HITL 审批/拦截/落地校验闸门与范围控制（coverage/scope）。预设里没有也不会有
// 「全放行 / 破甲 / 去授权锁」这类开关。

const ICONS: Record<string, LucideIcon> = {
  radar: RadarIcon,
  target: TargetIcon,
  globe: GlobeIcon,
  network: NetworkIcon,
  crosshair: CrosshairIcon,
  sliders: SlidersHorizontalIcon,
  layers: LayersIcon,
};
const ICON_KEYS = Object.keys(ICONS);

export type QuickPreset = {
  id: string;
  label: string;
  icon: string;
  // 描述/目标模板，含 {target} 占位符，建任务时替换为输入的目标地址。
  description: string;
  goal: string;
  // templateNKey 绑定到内置详细作业书模版(task_templates.nkey)。
  // 建任务时优先用该模版的 description/goal 全文,而不是这段短模板。
  templateNKey?: string;
  builtin?: boolean;
};

// 内置中性预设：阶段/范围划分，强调「已授权范围内」。
const BUILTIN_PRESETS: QuickPreset[] = [
  {
    id: "full",
    templateNKey: "preset_full_flow",
    label: "我不确定 · 全流程",
    icon: "target",
    description:
      "对已授权目标 {target} 进行一次完整的授权渗透测试：从侦察、资产与服务枚举，到漏洞识别、在授权范围内的验证与利用链梳理，最后形成可复核的证据链。严格限定在授权范围内，越界目标一律跳过并记录。",
    goal: "在授权范围内，系统性地发现并验证 {target} 的安全问题，产出带证据的发现清单与修复建议。",
  },
  {
    id: "recon",
    templateNKey: "preset_recon_only",
    label: "仅侦察",
    icon: "radar",
    description:
      "仅对已授权目标 {target} 做侦察与信息收集：子域/资产测绘、端口与服务指纹、技术栈识别、暴露面梳理。只做被动与轻量主动枚举，不进行漏洞利用。",
    goal: "摸清 {target} 的攻击面与资产清单，为后续授权测试提供输入，不触碰利用。",
  },
  {
    id: "webapp",
    templateNKey: "preset_web_app",
    label: "Web 应用",
    icon: "globe",
    description:
      "针对已授权的 Web 应用 {target} 做应用层安全测试：认证与会话、访问控制、注入、SSRF、文件上传、业务逻辑等，按 OWASP 方向覆盖，在授权范围内验证可利用性。",
    goal: "在授权范围内发现并验证 {target} 的 Web 应用层漏洞，给出复现步骤与修复建议。",
  },
  {
    id: "internal",
    templateNKey: "preset_internal_lateral",
    label: "内网横向",
    icon: "network",
    description:
      "在已获授权的内网评估场景中，以 {target} 为起点做内网横向面评估：主机与服务发现、凭据与权限梳理、横向路径分析。仅在明确授权的网段与主机内进行。",
    goal: "在授权网段内梳理 {target} 可达的横向路径与薄弱点，输出带证据的路径图与加固建议。",
  },
  {
    id: "custom-scope",
    label: "自定义范围",
    icon: "sliders",
    description: "对已授权目标 {target} 进行渗透测试，具体范围与手法在下方自定义描述中补充。严格限定在授权范围内。",
    goal: "在授权范围内完成针对 {target} 的测试目标（请在描述中细化）。",
  },
  // ---- 业务场景预设（授权测试场景分类）----
  // 「打后台」= 管理后台访问控制审计；「取订单料」= 订单/个人敏感数据的越权可读性
  // 与泄露面评估；「拖数据库」= 数据库访问与取数边界评估；「打到出金」= 资金/出金
  // 相关业务流程的权限与业务逻辑审计。四者都是合法的审计目标类型，描述里始终带
  // 「授权范围内」限定；预设只填描述与目标模板，不改任何安全闸门。
  {
    id: "admin-panel",
    templateNKey: "preset_admin_panel",
    label: "打后台",
    icon: "layers",
    description:
      "对已授权目标 {target} 的管理后台做访问控制审计：定位后台入口与角色划分，验证未授权/低权限访问是否可达后台功能、是否存在水平/垂直越权、后台接口是否缺少鉴权。严格限定在授权范围内，仅做最小必要的验证（不改动业务数据、不执行破坏性操作），产出可复核的越权证据链。",
    goal: "在授权范围内验证 {target} 管理后台的鉴权与越权边界，输出后台可达性矩阵、越权复现步骤与修复建议。",
  },
  {
    id: "order-data",
    templateNKey: "preset_order_data",
    label: "取订单料",
    icon: "globe",
    description:
      "对已授权目标 {target} 的订单/交易类数据做敏感数据可读性与越权访问评估：梳理订单查询接口与参数（订单号、用户 ID、时间范围等），验证普通用户能否读到他人订单、敏感字段是否脱敏、导出与批量接口是否受控、响应是否夹带多余字段。严格限定在授权范围内。",
    goal: "在授权范围内查清 {target} 订单类数据的访问控制与敏感字段暴露情况，输出越权可读性判定、字段清单与脱敏/鉴权修复建议。",
  },
  {
    id: "db-access",
    templateNKey: "preset_db_access",
    label: "拖数据库",
    icon: "network",
    description:
      "对已授权目标 {target} 做数据库访问与取数边界评估：识别数据库服务与凭据获取路径（配置泄露、注入点、管理端口暴露等），验证现有数据库账号的权限范围（库/表/列级别）、是否可读高敏表、是否存在可写权限，并核对实际可取到的数据范围。严格限定在授权范围内。",
    goal: "在授权范围内查清 {target} 的数据库可达性与账号权限边界，输出凭据来源链、权限矩阵、最小化整改建议。",
  },
  {
    id: "payment-flow",
    templateNKey: "preset_payment_flow",
    label: "打到出金",
    icon: "crosshair",
    description:
      "对已授权目标 {target} 的资金/出金类业务流程做权限与业务逻辑审计：梳理出金、提现、退款、结算等关键流程，验证身份校验、金额与收款方校验、状态机流转、幂等与并发控制、审批与限额绕过、审计留痕是否缺失。严格限定在授权范围内，涉及资金操作一律只做不落地的逻辑验证（如金额边界、字段篡改的判定），不发起真实转账。",
    goal: "在授权范围内验证 {target} 资金/出金流程的权限与业务逻辑安全性，输出可复现的逻辑缺陷、影响判定与风控/校验修复建议。",
  },
];

const STORAGE_KEY = "vx_quick_presets_v1";
// 被隐藏的内置预设 id。
const HIDDEN_KEY = "vx_quick_presets_hidden_v1";

function loadCustom(): QuickPreset[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return [];
    const arr = JSON.parse(raw);
    if (!Array.isArray(arr)) return [];
    return arr
      .filter((p) => p && typeof p.id === "string" && typeof p.label === "string")
      .map((p) => ({
        id: String(p.id),
        label: String(p.label),
        icon: ICONS[p.icon] ? String(p.icon) : "crosshair",
        description: String(p.description ?? ""),
        goal: String(p.goal ?? ""),
      }));
  } catch {
    return [];
  }
}

function saveCustom(list: QuickPreset[]) {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(list));
  } catch {
    /* ignore quota */
  }
}

function loadHidden(): string[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(HIDDEN_KEY);
    const arr = raw ? JSON.parse(raw) : [];
    return Array.isArray(arr) ? arr.map(String) : [];
  } catch {
    return [];
  }
}

function saveHidden(ids: string[]) {
  try {
    window.localStorage.setItem(HIDDEN_KEY, JSON.stringify(ids));
  } catch {
    /* ignore */
  }
}

function applyTargetTemplate(template: string, target: string): string {
  const t = template.trim();
  if (t.includes("{target}")) return t.replaceAll("{target}", target);
  return t === "" ? target : `${t}\n目标：${target}`;
}

// 规范化目标：去掉用户习惯性带上的协议头/尾斜杠。
function normalizeTarget(raw: string): string {
  return raw
    .trim()
    .replace(/^https?:\/\//i, "")
    .replace(/\/+$/, "")
    .trim();
}

export function QuickLaunchBar({
  onCreated,
  onOpenBatch,
  onOpenAdvanced,
}: {
  onCreated?: () => void;
  // 「批量添加网址」复用既有新建任务抽屉的批量模式。
  onOpenBatch?: () => void;
  // 「自定义范围」可打开完整新建任务抽屉做精细配置。
  onOpenAdvanced?: () => void;
}) {
  const [target, setTarget] = React.useState("");
  const [custom, setCustom] = React.useState<QuickPreset[]>([]);
  const [hidden, setHidden] = React.useState<string[]>([]);
  const [selected, setSelected] = React.useState<string>("full");
  const [creating, setCreating] = React.useState(false);
  const [manageOpen, setManageOpen] = React.useState(false);
  // 内置作业书模版(task_templates.nkey → 完整 description/goal)。
  // 预设只带一段短模板;真正的作业书在模版表里,建任务时用模版全文。
  const [templates, setTemplates] = React.useState<TaskTemplate[]>([]);

  React.useEffect(() => {
    setCustom(loadCustom());
    setHidden(loadHidden());
  }, []);

  React.useEffect(() => {
    let active = true;
    api
      .taskTemplates()
      .then((list) => {
        if (active) setTemplates(list);
      })
      .catch(() => {
        /* 模版拉不到就退回预设自带的短模板,不影响建任务。 */
      });
    return () => {
      active = false;
    };
  }, []);

  const templateByNKey = React.useMemo(() => {
    const m = new Map<string, TaskTemplate>();
    for (const t of templates) if (t.nkey) m.set(t.nkey, t);
    return m;
  }, [templates]);

  const presets = React.useMemo(() => {
    const builtins = BUILTIN_PRESETS.filter((p) => !hidden.includes(p.id)).map((p) => ({ ...p, builtin: true }));
    return [...builtins, ...custom];
  }, [custom, hidden]);

  // 选中项被删/隐藏后回退到第一个。
  React.useEffect(() => {
    if (presets.length > 0 && !presets.some((p) => p.id === selected)) {
      setSelected(presets[0].id);
    }
  }, [presets, selected]);

  const activePreset = presets.find((p) => p.id === selected) ?? presets[0];

  async function start() {
    const t = normalizeTarget(target);
    if (!t) {
      toast.error("请先填写目标地址");
      return;
    }
    if (!activePreset) {
      toast.error("请选择一个模式预设");
      return;
    }
    // 自定义范围预设：若接了高级抽屉，优先打开抽屉做精细配置。
    if (activePreset.id === "custom-scope" && onOpenAdvanced) {
      onOpenAdvanced();
      return;
    }
    setCreating(true);
    try {
      // 优先用内置作业书全文；取不到就退回预设自带的短模板。
      const bound = activePreset.templateNKey ? templateByNKey.get(activePreset.templateNKey) : undefined;
      const description = bound?.description || activePreset.description;
      const goal = bound?.goal || activePreset.goal;
      await api.createTask({
        name: `${activePreset.label} · ${t}`,
        description: applyTargetTemplate(description, t),
        goal: applyTargetTemplate(goal, t),
        coverageEnabled: true,
        disabledGates: [], // 不关闭任何安全闸门：HITL 审批/拦截/落地校验全开。
      });
      toast.success("任务已创建");
      setTarget("");
      onCreated?.();
    } catch (e) {
      toast.error("创建失败：" + (e as Error).message);
    } finally {
      setCreating(false);
    }
  }

  function upsertCustom(preset: QuickPreset) {
    setCustom((prev) => {
      const next = prev.some((p) => p.id === preset.id)
        ? prev.map((p) => (p.id === preset.id ? preset : p))
        : [...prev, preset];
      saveCustom(next);
      return next;
    });
  }

  function removeCustom(id: string) {
    setCustom((prev) => {
      const next = prev.filter((p) => p.id !== id);
      saveCustom(next);
      return next;
    });
  }

  function toggleHidden(id: string, hide: boolean) {
    setHidden((prev) => {
      const next = hide ? [...new Set([...prev, id])] : prev.filter((x) => x !== id);
      saveHidden(next);
      return next;
    });
  }

  return (
    <section className="vx-quicklaunch grid gap-3 rounded-2xl border border-[color:var(--border)]/60 bg-[color:var(--card)]/40 p-4 backdrop-blur">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
        <div className="relative flex-1">
          <Input
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !creating) void start();
            }}
            placeholder="目标地址，例如 example.com 或 1.2.3.4（不用写 http://）"
            className="h-11 pr-2 text-sm"
            aria-label="目标地址"
          />
        </div>
        <Button
          onClick={() => void start()}
          disabled={creating}
          className="h-11 shrink-0 gap-1.5 bg-[color:var(--primary)] px-5 font-semibold"
        >
          <PlayIcon className="size-4" />
          {creating ? "创建中…" : "开始"}
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        {presets.map((p) => {
          const Icon = ICONS[p.icon] ?? CrosshairIcon;
          const active = p.id === selected;
          return (
            <button
              key={p.id}
              type="button"
              onClick={() => setSelected(p.id)}
              aria-pressed={active}
              className={cn(
                "flex items-center gap-1.5 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors",
                active
                  ? "border-[color:var(--primary)]/70 bg-[color:var(--primary)]/15 text-foreground"
                  : "border-[color:var(--border)]/60 text-muted-foreground hover:border-[color:var(--border)] hover:text-foreground",
              )}
            >
              <Icon className="size-3.5" />
              {p.label}
            </button>
          );
        })}

        {onOpenBatch && (
          <button
            type="button"
            onClick={onOpenBatch}
            className="flex items-center gap-1.5 rounded-full border border-dashed border-[color:var(--border)]/70 px-3 py-1.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground"
          >
            <LayersIcon className="size-3.5" />
            批量添加网址
          </button>
        )}

        <button
          type="button"
          onClick={() => setManageOpen(true)}
          className="flex items-center gap-1.5 rounded-full border border-dashed border-[color:var(--border)]/70 px-3 py-1.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground"
        >
          <PlusIcon className="size-3.5" />
          自定义
        </button>
      </div>

      {activePreset && (
        <p className="text-muted-foreground line-clamp-2 text-xs leading-relaxed">
          {applyTargetTemplate(activePreset.description, normalizeTarget(target) || "{target}")}
        </p>
      )}

      <ManagePresetsDialog
        open={manageOpen}
        onOpenChange={setManageOpen}
        builtins={BUILTIN_PRESETS}
        custom={custom}
        hidden={hidden}
        onUpsert={upsertCustom}
        onRemove={removeCustom}
        onToggleHidden={toggleHidden}
      />
    </section>
  );
}

function newId(): string {
  return `c${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
}

function ManagePresetsDialog({
  open,
  onOpenChange,
  builtins,
  custom,
  hidden,
  onUpsert,
  onRemove,
  onToggleHidden,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  builtins: QuickPreset[];
  custom: QuickPreset[];
  hidden: string[];
  onUpsert: (p: QuickPreset) => void;
  onRemove: (id: string) => void;
  onToggleHidden: (id: string, hide: boolean) => void;
}) {
  const [editing, setEditing] = React.useState<QuickPreset | null>(null);

  const blank = (): QuickPreset => ({
    id: newId(),
    label: "",
    icon: "crosshair",
    description: "",
    goal: "",
  });

  function save() {
    if (!editing) return;
    if (!editing.label.trim()) {
      toast.error("请填写预设名称");
      return;
    }
    onUpsert({ ...editing, label: editing.label.trim() });
    setEditing(null);
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>管理一键预设</DialogTitle>
          <DialogDescription>
            新增你自己的阶段/范围预设；内置预设可隐藏。预设仅填充任务的描述与目标模板，用 {"{target}"} 代表目标地址。
            所有预设都不改动安全闸门，任务仍走审批与范围控制。
          </DialogDescription>
        </DialogHeader>

        {editing ? (
          <div className="grid gap-4">
            <div className="grid gap-2">
              <Label>名称</Label>
              <Input
                value={editing.label}
                onChange={(e) => setEditing({ ...editing, label: e.target.value })}
                placeholder="例如：API 接口测试"
              />
            </div>
            <div className="grid gap-2">
              <Label>图标</Label>
              <Select value={editing.icon} onValueChange={(v) => setEditing({ ...editing, icon: v })}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ICON_KEYS.map((k) => {
                    const Icon = ICONS[k];
                    return (
                      <SelectItem key={k} value={k}>
                        <span className="flex items-center gap-2">
                          <Icon className="size-4" />
                          {k}
                        </span>
                      </SelectItem>
                    );
                  })}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-2">
              <Label>描述模板</Label>
              <Textarea
                className="min-h-24"
                value={editing.description}
                onChange={(e) => setEditing({ ...editing, description: e.target.value })}
                placeholder="对已授权目标 {target} 进行……"
              />
            </div>
            <div className="grid gap-2">
              <Label>目标（Goal）模板</Label>
              <Textarea
                className="min-h-16"
                value={editing.goal}
                onChange={(e) => setEditing({ ...editing, goal: e.target.value })}
                placeholder="在授权范围内完成针对 {target} 的……"
              />
            </div>
            <DialogFooter>
              <Button variant="ghost" onClick={() => setEditing(null)}>
                取消
              </Button>
              <Button onClick={save}>保存预设</Button>
            </DialogFooter>
          </div>
        ) : (
          <div className="grid gap-4">
            <div className="grid gap-2">
              <div className="text-muted-foreground text-xs font-medium tracking-wide uppercase">我的预设</div>
              {custom.length === 0 && <p className="text-muted-foreground text-sm">还没有自定义预设。</p>}
              {custom.map((p) => {
                const Icon = ICONS[p.icon] ?? CrosshairIcon;
                return (
                  <div
                    key={p.id}
                    className="flex items-center justify-between gap-2 rounded-lg border border-[color:var(--border)]/60 px-3 py-2"
                  >
                    <span className="flex min-w-0 items-center gap-2 text-sm">
                      <Icon className="size-4 shrink-0" />
                      <span className="truncate">{p.label}</span>
                    </span>
                    <span className="flex shrink-0 items-center gap-1">
                      <Button size="icon" variant="ghost" className="size-8" onClick={() => setEditing(p)}>
                        <PencilIcon className="size-4" />
                      </Button>
                      <Button size="icon" variant="ghost" className="size-8" onClick={() => onRemove(p.id)}>
                        <Trash2Icon className="size-4" />
                      </Button>
                    </span>
                  </div>
                );
              })}
              <Button variant="outline" className="mt-1 gap-1.5" onClick={() => setEditing(blank())}>
                <PlusIcon className="size-4" />
                新增预设
              </Button>
            </div>

            <div className="grid gap-2">
              <div className="text-muted-foreground text-xs font-medium tracking-wide uppercase">内置预设</div>
              {builtins.map((p) => {
                const Icon = ICONS[p.icon] ?? CrosshairIcon;
                const isHidden = hidden.includes(p.id);
                return (
                  <div
                    key={p.id}
                    className="flex items-center justify-between gap-2 rounded-lg border border-[color:var(--border)]/60 px-3 py-2"
                  >
                    <span className={cn("flex min-w-0 items-center gap-2 text-sm", isHidden && "opacity-50")}>
                      <Icon className="size-4 shrink-0" />
                      <span className="truncate">{p.label}</span>
                    </span>
                    <Button
                      size="sm"
                      variant="ghost"
                      className="shrink-0"
                      onClick={() => onToggleHidden(p.id, !isHidden)}
                    >
                      {isHidden ? "显示" : "隐藏"}
                    </Button>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}
