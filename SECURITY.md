# Security / 資安通報

We support **v1.0.x** for security fixes. The superseded preview is unsupported.

[Report a vulnerability privately on GitHub](https://github.com/TED-H-com/Freedom-VPN/security/advisories/new).
Include the affected version, component, impact and steps to reproduce in a
test environment. Omit secrets and member data. Keep details out of public issues.

Scope includes the portal, API, worker, node software, installer, updates and
release tooling, including how Freedom VPN integrates third-party components.
Report flaws confined to upstream software to its maintainer.

v1.0.0 has no operator signing key or operator signature. Check `SHA256SUMS`,
the GitHub Actions run and any available build provenance using the
[verification guide](packaging/distribution/VERIFY.md). Exit nodes use
[separately signed updates](docs/updates/release-process.md).

## 繁體中文

安全性修補支援 **v1.0.x**，不含已由正式版取代的預覽版。請透過
[GitHub 私密通報](https://github.com/TED-H-com/Freedom-VPN/security/advisories/new)
提供版本、元件、影響與測試環境的重現步驟。請移除機密與會員資料，勿在公開議題揭露細節。

範圍涵蓋入口網站、API、背景工作、節點程式、安裝、更新、發行工具及第三方整合。
若問題只出在上游軟體，請向該專案通報。v1.0.0 沒有營運者簽章金鑰，壓縮檔未經營運者簽署。
請依[驗證指南](packaging/distribution/VERIFY.md)核對 `SHA256SUMS`、GitHub Actions 建置紀錄及可用的建置來源證明。出口節點另走簽章更新流程。
