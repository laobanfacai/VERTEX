# penelope.py — 第三方工具（受管反弹 shell handler）

- **上游**: brightio/penelope — https://github.com/brightio/penelope （`penelope.py`，单文件，纯 Python 标准库）。
- **用途**: WSARTEX `reverse_*` 工具（server/reverse.go）把它作为受管子进程拉起，带 `--mcp` 本地 token 认证的 MCP 桥，把反弹会话同步进 `sessions` 台账（kind="reverse"）。
- **本仓改动（WSARTEX headless 守卫补丁，2026-12-05）**: 上游在 `--mcp` 的「反弹监听」分支恒调 `listener_menu()`→`tty.setraw(sys.stdin)`，在无 TTY 的受管环境（systemd，stdin=/dev/null）下抛 `termios.error: Inappropriate ioctl for device` 导致进程崩溃。补丁在该分支加 `if not sys.stdin.isatty():` 守卫：无终端时跳过交互菜单（`listener_menu()`/`menu.start()`），改 `threading.Event().wait()` 阻塞，让 MCP server 守护线程常驻、反弹会话经 MCP 处理；有终端时保持上游交互逻辑不变。
- **钉版哈希**: `packaging/tools-manifest.json` 中 `penelope.sha256` 必须等于本文件（含补丁）的 sha256。换版本（重新拉上游或改补丁）时，重算 sha256 并同步更新清单，否则启动自检会告警（仅警告不阻断）。
- **许可**: 遵循上游 penelope 的开源许可；本补丁仅为部署适配，未改变其功能语义。
