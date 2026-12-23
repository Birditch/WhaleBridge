## WhaleBridge 鲸桥

请先下载完整的 `whalebridge-v版本.tar.gz`、`SHA256SUMS` 和 `SETUP.md`，在新目录校验、解压。可直接把 SETUP.md 交给 AI 进行隔离演练和分角色安装。

- macOS、Linux、Windows 提供 arm64 和 amd64 原生程序。两个 Linux Docker 镜像归档可直接用 `docker load` 导入。
- 接入预热、TLS 1.3 会话恢复、目标拨号与首包转发并行、按需扩容。每次注册仍核对客户端身份与路由授权。
- `doctor -config access/bridge.yaml` 从接入端验证目标 TCP 拨号。管理页可查看预热、弹性空闲和 TLS 恢复计数。
- 新建配置启用 8 个基础槽和最多 16 个临时槽。已有配置保留原限速，按需添加 `burst_pool`。三端建议一起升级，先在模拟环境演练。

本次验收为本地模拟，真实跨境网络、真实 Orca 配对和 Windows 真机仍需验证。不要上传私钥、口令或配对链接。
