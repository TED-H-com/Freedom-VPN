# Contributing / 參與開發

Read [AGENTS.md](AGENTS.md) before editing. It is the binding engineering
contract. Link changes to the [spec](docs/spec/PROJECT_SPEC.zh-TW.md)
and cover both success and failure. Keep contracts, examples and guides current.

修改前請先讀完 [AGENTS.md](AGENTS.md)，所有貢獻者都須遵守這份工程規範。
請標明對應的[規格](docs/spec/PROJECT_SPEC.zh-TW.md)項目、測試成功與失敗情境，並同步更新契約、範例與文件。

## Before opening a pull request / 提交合併請求前

- Run `make go-verify` at the root for formatting, vet, staticcheck, tests,
  builds and module checks. Run the relevant area gates in `mk/`.
  在根目錄執行 `make go-verify`，並依 `mk/` 執行變更範圍的檢查。
- For portal changes, run `npm ci`, `npm run typecheck`, `npm run lint`,
  `npm test` and `npm run build` in `apps/portal`.
  修改入口網站時，請在 `apps/portal` 依序執行上述指令。
- For release changes run `make release-checks`. Review the diff against
  AGENTS.md §8. Report results and any untested platforms.
  發行相關變更請執行 `make release-checks`。依工程規範 §8 檢查差異，列出結果與尚未測試的平台。

Use this commit subject and trailer / 提交訊息請採用以下標題與結尾格式

```text
<area>: <summary>

Agent: <cli>/<model>
```
