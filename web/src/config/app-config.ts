import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "黑帽互联",
  version: packageJson.version,
  copyright: `© ${currentYear}, 黑帽互联.`,
  meta: {
    title: "黑帽互联",
    description: "LLM 驱动的自主渗透测试系统控制台",
  },
};
