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
  /** One-line explanation shown on hover (replaces redundant title tooltip). */
  description?: string;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  /** One-line explanation shown on hover (replaces redundant title tooltip). */
  description?: string;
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
      {
        id: "dashboard",
        title: "仪表盘",
        url: "/dashboard",
        icon: LayoutDashboard,
        description: "全局态势：任务、发现、资产一屏总览",
      },
      {
        id: "warroom",
        title: "作战室",
        url: "/function/warroom",
        icon: Radar,
        description: "实时作战视图，统一指挥进行中的测试",
      },
      { id: "chat", title: "对话", url: "/chat", icon: MessageSquare, description: "与 Agent 直接对话、下发指令" },
      {
        id: "tasks",
        title: "任务",
        url: "/function/tasks",
        icon: Target,
        description: "创建与跟踪渗透任务及其目标进度",
      },
      {
        id: "findings",
        title: "发现",
        url: "/function/findings",
        icon: Bug,
        description: "漏洞与风险发现的汇总与研判",
      },
      {
        id: "assets",
        title: "资产",
        url: "/function/assets",
        icon: Network,
        description: "资产图谱：主机、域名、服务与端口",
      },
      {
        id: "webshell",
        title: "WebShell",
        url: "/function/webshell",
        icon: SquareTerminal,
        description: "管理与操作已拿下的 WebShell 会话",
      },
      {
        id: "listeners",
        title: "TCP 监听器",
        url: "/function/listeners",
        icon: Radio,
        description: "反弹 Shell 与 C2 回连的监听端口",
      },
      {
        id: "payload-lab",
        title: "Payload 实验室",
        url: "/function/payload-lab",
        icon: FlaskConical,
        description: "生成、变异与测试攻击载荷",
      },
      {
        id: "oob",
        title: "OOB 监测",
        url: "/function/oob",
        icon: Antenna,
        description: "带外(DNS/HTTP)回连捕获与验证",
      },
      {
        id: "copilot",
        title: "Shell Copilot",
        url: "/function/copilot",
        icon: TerminalSquare,
        description: "命令行助手，边打边给下一步建议",
      },
      {
        id: "browser-agent",
        title: "浏览器 Agent",
        url: "/function/browser-agent",
        icon: Globe,
        description: "驱动真实浏览器完成 Web 侧操作",
      },
      {
        id: "attack-lab",
        title: "攻击工坊",
        url: "/function/attack-lab",
        icon: Swords,
        description: "攻击链规划、利用模板与演练",
      },
      {
        id: "code-audit",
        title: "源码审计",
        url: "/function/code-audit",
        icon: FileCode2,
        description: "白盒审计：交 Agent 读码自挖漏洞",
      },
      {
        id: "operations",
        title: "运行记录",
        icon: Activity,
        description: "流量、命令、LLM 录制等运行留痕",
        subItems: [
          { id: "traffic", title: "流量", url: "/function/traffic", description: "全量流量记录与回放" },
          { id: "commands", title: "工具执行", url: "/function/commands", description: "Agent 工具调用与命令执行日志" },
          {
            id: "llm-records",
            title: "LLM 录制",
            url: "/function/llm-records",
            description: "模型请求与响应的完整录制",
          },
          { id: "sync", title: "资产同步", url: "/function/sync", description: "资产数据的导入与同步" },
          { id: "workspace", title: "工作空间", url: "/function/workspace", description: "任务工作目录与产物文件" },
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
        description: "模型、Agent、权限与全局配置",
        subItems: [
          { id: "llm", title: "LLM", url: "/system/llm", description: "模型接入、密钥与参数配置" },
          { id: "agents", title: "Agent", url: "/system/agents", description: "各类 Agent 的角色与编排配置" },
          { id: "mcp", title: "MCP", url: "/system/mcp", description: "MCP 服务器接入与管理" },
          { id: "skills", title: "Skill", url: "/system/skills", description: "可复用技能的启停与配置" },
          { id: "tools", title: "工具", url: "/system/tools", description: "内置工具清单与权限" },
          { id: "notify", title: "通知推送", url: "/system/notify", description: "告警与事件的推送渠道" },
          { id: "intercept", title: "拦截规则", url: "/system/intercept", description: "高危操作的人工审批拦截规则" },
          {
            id: "asset-intercept",
            title: "资产拦截",
            url: "/system/intercept/assets",
            description: "针对特定资产的操作拦截",
          },
          {
            id: "approvals",
            title: "审批记录",
            url: "/system/intercept/approvals",
            description: "待处理与历史审批记录",
          },
          { id: "logs", title: "日志", url: "/system/logs", description: "系统运行与审计日志" },
          { id: "settings", title: "系统配置", url: "/system/settings", description: "全局参数与配置同步" },
          {
            id: "proxy-pool",
            title: "代理池",
            url: "/system/proxy-pool",
            icon: Waypoints,
            description: "订阅代理池：测活、出口切换与流量统计",
          },
          { id: "knowledge", title: "知识库", url: "/system/knowledge", description: "RAG 知识库文档与语义检索" },
          { id: "vulnintel", title: "漏洞情报", url: "/system/vulnintel", description: "漏洞库与情报来源" },
          { id: "rbac", title: "用户与权限", url: "/system/rbac", description: "用户、角色与访问控制" },
          { id: "reports", title: "报告管理", url: "/system/reports", description: "测试报告的生成与导出" },
        ],
      },
    ],
  },
];
