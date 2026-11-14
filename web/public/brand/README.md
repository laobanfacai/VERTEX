# 黑帽互联 品牌资源

标志是一顶礼帽：帽带上的信号绿节点代表正在执行的 Agent，帽檐两端的节点代表互联的对端。所有文件均为透明背景。

- `mark-light.svg` / `mark-light-512.png` / `mark-light-1024.png`：骨白帽身，用于深色背景。
- `mark-dark.svg` / `mark-dark-512.png` / `mark-dark-1024.png`：墨黑帽身，用于浅色背景。
- `lockup-light.png` / `lockup-dark.png`：标志加「黑帽互联」字标的横版组合，分别用于深色、浅色背景。
- `icon.svg`：浏览器标签图标，随系统深浅色切换。

`../logo.svg`、`../logo.png`、`../../src/app/icon.png` 与 `../../src/app/favicon.ico` 由墨黑版导出。
界面内的标志由 `src/components/vertex-mark.tsx` 以内联 SVG 绘制，帽身跟随 `currentColor`。
