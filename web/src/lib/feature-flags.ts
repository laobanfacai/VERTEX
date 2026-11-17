/**
 * 前端功能开关集中管理。
 *
 * INTRANET_CREDENTIALS_UI：内网凭据（asset_credentials / asset_credential_links）的
 * 资产页「内网凭据」标签页与资产行「认证」列。后端能力(record_credential /
 * mark_credential_verified 工具 + GET /api/credentials/intranet)始终可用；此开关只
 * 控制前端展示，默认开启。
 */
export const INTRANET_CREDENTIALS_UI = true;
