import {
  Activity,
  Antenna,
  Globe,
  Bug,
  LayoutDashboard,
  type LucideIcon,
  MessageSquare,
  Network,
  FileCode2,
  FlaskConical,
  Swords,
  Radar,
  Radio,
  Settings2,
  Waypoints,
  SquareTerminal,
  Target,
  TerminalSquare,
} from "lucide-react";

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

export interface NavMainLinkItem extends NavItemBase {
  url: string;
  subItems?: never;
}

export interface NavMainParentItem extends NavItemBase {
  subItems: NavSubItem[];
}

export type NavMainItem = NavMainLinkItem | NavMainParentItem;

export interface NavGroup {
  id: number;
  label?: string;
  items: NavMainItem[];
}

export const sidebarItems: NavGroup[] = [
  {
    id: 1,
    label: "工作台",
    items: [
      { id: "dashboard", title: "仪表盘", url: "/dashboard", icon: LayoutDashboard },
      { id: "warroom", title: "作战室", url: "/function/warroom", icon: Radar, badge: "new" },
      { id: "chat", title: "对话", url: "/chat", icon: MessageSquare },
      { id: "tasks", title: "任务", url: "/function/tasks", icon: Target },
      { id: "findings", title: "发现", url: "/function/findings", icon: Bug },
      { id: "assets", title: "资产", url: "/function/assets", icon: Network },
      { id: "webshell", title: "WebShell", url: "/function/webshell", icon: SquareTerminal },
      { id: "listeners", title: "TCP 监听器", url: "/function/listeners", icon: Radio },
      { id: "payload-lab", title: "Payload 实验室", url: "/function/payload-lab", icon: FlaskConical, badge: "new" },
      { id: "oob", title: "OOB 监测", url: "/function/oob", icon: Antenna, badge: "new" },
      { id: "copilot", title: "Shell Copilot", url: "/function/copilot", icon: TerminalSquare, badge: "new" },
      { id: "browser-agent", title: "浏览器 Agent", url: "/function/browser-agent", icon: Globe, badge: "new" },
      { id: "attack-lab", title: "攻击工坊", url: "/function/attack-lab", icon: Swords, badge: "new" },
      { id: "code-audit", title: "源码审计", url: "/function/code-audit", icon: FileCode2, badge: "new" },
      {
        id: "operations",
        title: "运行记录",
        icon: Activity,
        subItems: [
          { id: "traffic", title: "流量", url: "/function/traffic" },
          { id: "commands", title: "工具执行", url: "/function/commands" },
          { id: "llm-records", title: "LLM 录制", url: "/function/llm-records" },
          { id: "sync", title: "资产同步", url: "/function/sync" },
          { id: "workspace", title: "工作空间", url: "/function/workspace" },
        ],
      },
    ],
  },
  {
    id: 2,
    label: "配置与治理",
    items: [
      {
        id: "system",
        title: "系统设置",
        icon: Settings2,
        subItems: [
          { id: "llm", title: "LLM", url: "/system/llm" },
          { id: "agents", title: "Agent", url: "/system/agents" },
          { id: "mcp", title: "MCP", url: "/system/mcp" },
          { id: "skills", title: "Skill", url: "/system/skills" },
          { id: "tools", title: "工具", url: "/system/tools" },
          { id: "notify", title: "通知推送", url: "/system/notify" },
          { id: "intercept", title: "拦截规则", url: "/system/intercept" },
          { id: "asset-intercept", title: "资产拦截", url: "/system/intercept/assets" },
          { id: "approvals", title: "审批记录", url: "/system/intercept/approvals" },
          { id: "logs", title: "日志", url: "/system/logs" },
          { id: "settings", title: "系统配置", url: "/system/settings" },
          { id: "proxy-pool", title: "代理池", url: "/system/proxy-pool", icon: Waypoints, badge: "new" },
          { id: "knowledge", title: "知识库", url: "/system/knowledge" },
          { id: "vulnintel", title: "漏洞情报", url: "/system/vulnintel" },
          { id: "rbac", title: "用户与权限", url: "/system/rbac" },
          { id: "reports", title: "报告管理", url: "/system/reports" },
        ],
      },
    ],
  },
];
