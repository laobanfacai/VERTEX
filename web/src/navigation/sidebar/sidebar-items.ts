import {
  Activity,
  Antenna,
  ArrowLeftRight,
  Bell,
  BrainCircuit,
  Bot,
  Globe,
  Bug,
  ClipboardCheck,
  Film,
  Filter,
  FolderKanban,
  FolderSync,
  LayoutDashboard,
  Library,
  type LucideIcon,
  MessageSquare,
  Network,
  Package,
  FileCode2,
  FileText,
  FlaskConical,
  Plug,
  ScrollText,
  ShieldAlert,
  ShieldBan,
  SlidersHorizontal,
  Sparkles,
  Swords,
  Radar,
  Radio,
  RadioTower,
  RefreshCw,
  Settings2,
  SquareTerminal,
  Target,
  TerminalSquare,
  Users,
  Waypoints,
  Wrench,
} from "lucide-react";

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  /** 鼠标悬停时在侧栏右侧弹出的一行说明，告诉用户这个页面做什么用。 */
  desc?: string;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  /** 鼠标悬停时在侧栏右侧弹出的一行说明，告诉用户这个页面做什么用。 */
  desc?: string;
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
      { id: "dashboard", title: "仪表盘", url: "/dashboard", icon: LayoutDashboard, desc: "全局态势与关键指标总览" },
      {
        id: "warroom",
        title: "作战室",
        url: "/function/warroom",
        icon: Radar,
        badge: "new",
        desc: "多任务实时协同的作战视图",
      },
      { id: "chat", title: "对话", url: "/chat", icon: MessageSquare, desc: "与 Agent 直接对话、下达指令" },
      { id: "tasks", title: "任务", url: "/function/tasks", icon: Target, desc: "渗透任务的创建与全程跟踪" },
      { id: "findings", title: "发现", url: "/function/findings", icon: Bug, desc: "漏洞与风险发现的统一清单" },
      { id: "assets", title: "资产", url: "/function/assets", icon: Network, desc: "目标资产测绘与关系图谱" },
      {
        id: "webshell",
        title: "WebShell",
        url: "/function/webshell",
        icon: SquareTerminal,
        desc: "管理已获取的 WebShell 会话",
      },
      { id: "listeners", title: "TCP 监听器", url: "/function/listeners", icon: Radio, desc: "反连监听与会话接管" },
      {
        id: "c2",
        title: "C2 控制台",
        url: "/function/c2",
        icon: RadioTower,
        badge: "new",
        desc: "被控端台账、指令队列与结果回传",
      },
      {
        id: "stage",
        title: "受管暂存",
        url: "/function/stage",
        icon: Package,
        badge: "new",
        desc: "向目标投递工具/载荷的暂存文件区",
      },
      {
        id: "intranet",
        title: "内网作战",
        url: "/function/intranet",
        icon: Network,
        desc: "立足点会话 / 隧道 / 凭据台账与内网拓扑",
      },
      {
        id: "payload-lab",
        title: "Payload 实验室",
        url: "/function/payload-lab",
        icon: FlaskConical,
        badge: "new",
        desc: "载荷生成、变异与编码调试",
      },
      {
        id: "oob",
        title: "OOB 监测",
        url: "/function/oob",
        icon: Antenna,
        badge: "new",
        desc: "带外交互（DNS/HTTP）回连捕获",
      },
      {
        id: "copilot",
        title: "Shell Copilot",
        url: "/function/copilot",
        icon: TerminalSquare,
        badge: "new",
        desc: "命令行智能辅助与下一步建议",
      },
      {
        id: "browser-agent",
        title: "浏览器 Agent",
        url: "/function/browser-agent",
        icon: Globe,
        badge: "new",
        desc: "自动化浏览器操作与取证",
      },
      {
        id: "attack-lab",
        title: "攻击工坊",
        url: "/function/attack-lab",
        icon: Swords,
        badge: "new",
        desc: "攻击链规划与利用编排",
      },
      {
        id: "code-audit",
        title: "源码审计",
        url: "/function/code-audit",
        icon: FileCode2,
        badge: "new",
        desc: "白盒源码审查与漏洞挖掘",
      },
      {
        id: "operations",
        title: "运行记录",
        icon: Activity,
        desc: "流量、工具、LLM 等运行留痕",
        subItems: [
          { id: "traffic", title: "流量", url: "/function/traffic", icon: ArrowLeftRight },
          { id: "commands", title: "工具执行", url: "/function/commands", icon: TerminalSquare },
          { id: "llm-records", title: "LLM 录制", url: "/function/llm-records", icon: Film },
          { id: "sync", title: "资产同步", url: "/function/sync", icon: FolderSync },
          { id: "workspace", title: "工作空间", url: "/function/workspace", icon: FolderKanban },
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
        desc: "平台与 Agent 的全部配置",
        subItems: [
          { id: "llm", title: "LLM", url: "/system/llm", icon: BrainCircuit },
          { id: "agents", title: "Agent", url: "/system/agents", icon: Bot },
          { id: "mcp", title: "MCP", url: "/system/mcp", icon: Plug },
          { id: "skills", title: "Skill", url: "/system/skills", icon: Sparkles },
          { id: "tools", title: "工具", url: "/system/tools", icon: Wrench },
          { id: "notify", title: "通知推送", url: "/system/notify", icon: Bell },
          { id: "intercept", title: "拦截规则", url: "/system/intercept", icon: Filter },
          { id: "asset-intercept", title: "资产拦截", url: "/system/intercept/assets", icon: ShieldBan },
          { id: "approvals", title: "审批记录", url: "/system/intercept/approvals", icon: ClipboardCheck },
          { id: "logs", title: "日志", url: "/system/logs", icon: ScrollText },
          { id: "settings", title: "系统配置", url: "/system/settings", icon: SlidersHorizontal },
          {
            id: "proxy-pool",
            title: "代理池",
            url: "/system/proxy-pool",
            icon: Waypoints,
            badge: "new",
            desc: "订阅代理池与出口节点管理",
          },
          {
            id: "cfgsync",
            title: "配置同步",
            url: "/system/config-sync",
            icon: RefreshCw,
            badge: "new",
            desc: "配置加密导出、远端同步与迁移",
          },
          { id: "knowledge", title: "知识库", url: "/system/knowledge", icon: Library },
          { id: "vulnintel", title: "漏洞情报", url: "/system/vulnintel", icon: ShieldAlert },
          { id: "rbac", title: "用户与权限", url: "/system/rbac", icon: Users },
          { id: "reports", title: "报告管理", url: "/system/reports", icon: FileText },
        ],
      },
    ],
  },
];
